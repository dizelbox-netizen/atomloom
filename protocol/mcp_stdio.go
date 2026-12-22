package protocol

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	mcpVersion    = "2025-11-25"
	mcpFrameBytes = 256 << 10
	mcpFrameLimit = 256
	mcpIDBytes    = 128
)

// MCPTool is a preapproved typed tool; the caller must restrict Call to
// the appropriate pure execution authority before accepting any client bytes.
type MCPTool struct {
	Name          string
	Input, Output al.Inputs
	Call          func(context.Context, al.Inputs) (al.Inputs, error)
}

// MCPToolName checks the local subset of portable MCP tool names.
func MCPToolName(s string) bool {
	if len(s) == 0 || len(s) > 128 {
		return false
	}
	for _, c := range []byte(s) {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

type mcpSession struct {
	phase int
	tools []MCPTool
}

func mcpFail(id any, code int, message string) al.Inputs {
	return al.Inputs{"jsonrpc": "2.0", "id": id, "error": al.Inputs{"code": code, "message": message}}
}
func mcpOK(id, result any) al.Inputs {
	return al.Inputs{"jsonrpc": "2.0", "id": id, "result": result}
}
func mcpToolFailure(code al.Code) al.Inputs {
	return al.Inputs{"isError": true, "content": []any{al.Inputs{"type": "text", "text": string(code)}}}
}
func mcpKeys(o al.Inputs, allowed ...string) bool {
	for k := range o {
		ok := false
		for _, key := range allowed {
			if k == key {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}
func mcpString(v any, n int) bool {
	s, ok := v.(string)
	return ok && len(s) > 0 && len(s) <= n
}
func mcpID(v any) bool {
	switch x := v.(type) {
	case int64:
		return true
	case string:
		return len(x) <= mcpIDBytes
	}
	return false
}
func mcpInitParams(p al.Inputs) bool {
	if !mcpKeys(p, "protocolVersion", "capabilities", "clientInfo") || !mcpString(p["protocolVersion"], 64) {
		return false
	}
	caps, ok := p["capabilities"].(al.Inputs)
	info, hasInfo := p["clientInfo"].(al.Inputs)
	// Advertisements cannot enable any capability in this closed profile.
	return ok && caps != nil && hasInfo && mcpKeys(info, "name", "version", "title", "description", "websiteUrl", "icons") &&
		mcpString(info["name"], 128) && mcpString(info["version"], 128)
}

// The second return value is the request ID, used only for a bounded replacement
// tool error if a successful structured result would exceed a frame.
func (s *mcpSession) frame(ctx context.Context, raw []byte) (al.Inputs, any) {
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return mcpFail(nil, -32700, "Parse error"), nil
	}
	v, err := al.Decode(raw)
	f, ok := v.(al.Inputs)
	if err != nil || !ok || !mcpKeys(f, "jsonrpc", "id", "method", "params") || f["jsonrpc"] != "2.0" || !mcpString(f["method"], 128) {
		return mcpFail(nil, -32600, "Invalid Request"), nil
	}
	id, request := f["id"]
	if request && !mcpID(id) {
		return mcpFail(nil, -32600, "Invalid Request"), nil
	}
	params := al.Inputs{}
	if p, exists := f["params"]; exists {
		var ok bool
		params, ok = p.(al.Inputs)
		if !ok {
			if !request {
				return nil, nil
			}
			return mcpFail(id, -32602, "Invalid params"), nil
		}
	}
	method := f["method"].(string)
	if !request {
		if method == "notifications/initialized" && len(params) == 0 && s.phase == 1 {
			s.phase = 2
		}
		return nil, nil
	}
	paramsError := func() (al.Inputs, any) { return mcpFail(id, -32602, "Invalid params"), nil }
	switch method {
	case "initialize":
		if s.phase != 0 {
			return mcpFail(id, -32600, "Invalid Request"), nil
		}
		if !mcpInitParams(params) {
			return paramsError()
		}
		s.phase = 1
		return mcpOK(id, al.Inputs{"protocolVersion": mcpVersion,
			"capabilities": al.Inputs{"tools": al.Inputs{}},
			"serverInfo":   al.Inputs{"name": "atomloom", "version": "1"}}), nil
	case "ping":
		if len(params) != 0 {
			return paramsError()
		}
		return mcpOK(id, al.Inputs{}), nil
	case "tools/list", "tools/call":
		if s.phase != 2 {
			return mcpFail(id, -32002, "Not initialized"), nil
		}
	default:
		return mcpFail(id, -32601, "Method not found"), nil
	}
	if method == "tools/list" {
		if len(params) != 0 {
			return paramsError()
		}
		return mcpOK(id, al.Inputs{"tools": mcpToolList(s.tools)}), nil
	}
	if !mcpKeys(params, "name", "arguments") {
		return paramsError()
	}
	name, ok := params["name"].(string)
	if !ok {
		return paramsError()
	}
	var call func(context.Context, al.Inputs) (al.Inputs, error)
	for _, tool := range s.tools {
		if name == tool.Name {
			call = tool.Call
			break
		}
	}
	if call == nil {
		return paramsError()
	}
	args := al.Inputs{}
	if a, exists := params["arguments"]; exists {
		var ok bool
		args, ok = a.(al.Inputs)
		if !ok {
			return paramsError()
		}
	}
	output, err := call(ctx, args)
	if err != nil {
		return mcpOK(id, mcpToolFailure(al.CodeOf(err))), nil
	}
	if output == nil {
		return mcpOK(id, mcpToolFailure(al.Failed)), nil
	}
	encoded, err := json.Marshal(output)
	if err != nil {
		return mcpOK(id, mcpToolFailure(al.Failed)), nil
	}
	if len(encoded) > mcpFrameBytes {
		return mcpOK(id, mcpToolFailure(al.Limit)), nil
	}
	return mcpOK(id, al.Inputs{"structuredContent": output, "content": []any{al.Inputs{"type": "text", "text": string(encoded)}}}), id
}

func mcpToolList(tools []MCPTool) []any {
	list := make([]any, 0, len(tools))
	for _, tool := range tools {
		list = append(list, al.Inputs{"name": tool.Name, "inputSchema": tool.Input, "outputSchema": tool.Output})
	}
	return list
}

// ServeMCPTool serves a blocking, sequential, newline-delimited MCP session.
// Frame count and bytes are bounded. Stdin is caller-owned; cancellation
// cannot cancel an arbitrary Reader's outstanding Read.
func ServeMCPTool(ctx context.Context, in io.Reader, out io.Writer, tool MCPTool) error {
	return serveMCPTools(ctx, in, out, []MCPTool{tool})
}

// ServeMCPToolPair is the fixed two-tool profile, with the single-tool
// transport and lifecycle and no mutable roster.
func ServeMCPToolPair(ctx context.Context, in io.Reader, out io.Writer, tools [2]MCPTool) error {
	if tools[0].Name == tools[1].Name {
		return al.Reject(al.Conflict)
	}
	if tools[0].Name > tools[1].Name {
		tools[0], tools[1] = tools[1], tools[0]
	}
	return serveMCPTools(ctx, in, out, tools[:])
}

func serveMCPTools(ctx context.Context, in io.Reader, out io.Writer, tools []MCPTool) error {
	if ctx == nil || in == nil || out == nil {
		return al.Reject(al.Invalid)
	}
	for _, tool := range tools {
		if !MCPToolName(tool.Name) || tool.Input == nil || tool.Output == nil || tool.Call == nil {
			return al.Reject(al.Invalid)
		}
	}
	if len(tools) == 2 {
		// Reject a roster which cannot fit before reading a client frame.
		maxID := string(bytes.Repeat([]byte{0}, mcpIDBytes))
		b, err := json.Marshal(mcpOK(maxID, al.Inputs{"tools": mcpToolList(tools)}))
		if err != nil {
			return al.Reject(al.Failed)
		}
		if len(b) > mcpFrameBytes {
			return al.Reject(al.Limit)
		}
	}
	s := mcpSession{tools: tools}
	r := bufio.NewReaderSize(in, mcpFrameBytes+2)
	for i := 0; i < mcpFrameLimit; i++ {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		raw, err := r.ReadSlice('\n')
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if errors.Is(err, io.EOF) {
			if len(raw) == 0 {
				return nil
			}
			return al.Reject(al.Invalid)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			return al.Reject(al.Limit)
		}
		if err != nil {
			return al.Reject(al.Unavailable)
		}
		raw = bytes.TrimSuffix(bytes.TrimSuffix(raw, []byte("\n")), []byte("\r"))
		if len(raw) > mcpFrameBytes {
			return al.Reject(al.Limit)
		}
		response, toolID := s.frame(ctx, raw)
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if response == nil {
			continue
		}
		b, err := json.Marshal(response)
		if err != nil {
			return al.Reject(al.Failed)
		}
		if len(b) > mcpFrameBytes && toolID != nil {
			b, err = json.Marshal(mcpOK(toolID, mcpToolFailure(al.Limit)))
		}
		if err != nil {
			return al.Reject(al.Failed)
		}
		if len(b) > mcpFrameBytes {
			return al.Reject(al.Limit)
		}
		b = append(b, '\n')
		if n, err := out.Write(b); err != nil || n != len(b) {
			return al.Reject(al.Unavailable)
		}
	}
	// Do not wait for or consume a frame beyond policy.
	return al.Reject(al.Limit)
}

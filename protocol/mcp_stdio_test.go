package protocol

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

const mcpTestInit = `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"fixture","version":"1"}}}`
const mcpTestReady = `{"jsonrpc":"2.0","method":"notifications/initialized"}`
const mcpTestCall = `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"safe","arguments":{"n":9223372036854775807}}}`

func mcpTestTool(call func(context.Context, al.Inputs) (al.Inputs, error)) MCPTool {
	return MCPTool{Name: "safe", Input: al.Inputs{"type": "object"}, Output: al.Inputs{"type": "object"}, Call: call}
}

func TestMCPStdioLifecycleAndExactTool(t *testing.T) {
	var out bytes.Buffer
	calls := 0
	lines := []string{
		mcpTestReady, mcpTestCall, mcpTestInit, mcpTestCall, mcpTestReady,
		`{"jsonrpc":"2.0","method":"not/a/request","params":{"secret":"never-output"}}`,
		`{"jsonrpc":"2.0","id":3,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":5,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"other","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"safe","path":"/override"}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"safe","arguments":{"n":0}}}`,
		`{"jsonrpc":"2.0","id":9,"id":10,"method":"ping"}`,
		`not JSON`, mcpTestCall,
	}
	in := strings.NewReader(strings.Join(lines, "\r\n") + "\r\n")
	tool := mcpTestTool(func(_ context.Context, args al.Inputs) (al.Inputs, error) {
		calls++
		if args["n"] == int64(0) {
			return nil, &al.Error{Code: al.Invalid, Message: "never-output"}
		}
		if args["n"] != int64(9223372036854775807) {
			t.Fatalf("integer not exact: %T", args["n"])
		}
		return al.Inputs{"n": args["n"]}, nil
	})
	if err := ServeMCPTool(context.Background(), in, &out, tool); err != nil {
		t.Fatal(err)
	}
	raw := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if calls != 2 || len(raw) != 12 || strings.Contains(out.String(), "never-output") {
		t.Fatalf("calls=%d replies=%d", calls, len(raw))
	}
	replies := make([]al.Inputs, len(raw))
	for i, line := range raw {
		v, err := al.Decode([]byte(line))
		if err != nil {
			t.Fatal(err)
		}
		replies[i] = v.(al.Inputs)
	}
	codes := map[int]int64{0: -32002, 2: -32002, 5: -32601, 6: -32602, 7: -32602, 9: -32600, 10: -32700}
	for i, code := range codes {
		if e, ok := replies[i]["error"].(al.Inputs); !ok || e["code"] != code {
			t.Errorf("reply %d expected error %d", i, code)
		}
	}
	list := replies[4]["result"].(al.Inputs)["tools"].([]any)
	if len(list) != 1 || list[0].(al.Inputs)["name"] != "safe" {
		t.Fatal("tool list exceeded explicit selection")
	}
	if replies[8]["result"].(al.Inputs)["isError"] != true {
		t.Fatal("typed runtime failure not marked")
	}
	result := replies[11]["result"].(al.Inputs)
	if result["structuredContent"].(al.Inputs)["n"] != int64(9223372036854775807) ||
		result["content"].([]any)[0].(al.Inputs)["text"] != `{"n":9223372036854775807}` {
		t.Fatal("result changed integer or compatibility text")
	}
}

func TestMCPStdioFrameBounds(t *testing.T) {
	for _, c := range []struct {
		name, input string
		code        al.Code
	}{
		{"oversized", strings.Repeat("x", mcpFrameBytes+1) + "\n", al.Limit},
		{"unterminated", mcpTestInit, al.Invalid},
		{"frame count", strings.Repeat(mcpTestReady+"\n", mcpFrameLimit+1), al.Limit},
	} {
		t.Run(c.name, func(t *testing.T) {
			var out bytes.Buffer
			tool := mcpTestTool(func(context.Context, al.Inputs) (al.Inputs, error) { t.Fatal("unexpected call"); return nil, nil })
			err := ServeMCPTool(context.Background(), strings.NewReader(c.input), &out, tool)
			if al.CodeOf(err) != c.code || out.Len() != 0 {
				t.Fatalf("bad transport failure: %v", err)
			}
		})
	}
	var out bytes.Buffer
	tool := mcpTestTool(func(context.Context, al.Inputs) (al.Inputs, error) {
		return al.Inputs{"quoted": strings.Repeat("\"", mcpFrameBytes/4)}, nil
	})
	in := strings.NewReader(strings.Join([]string{mcpTestInit, mcpTestReady, mcpTestCall}, "\n") + "\n")
	if err := ServeMCPTool(context.Background(), in, &out, tool); err != nil {
		t.Fatal(err)
	}
	// The duplicated JSON content may amplify escape cost; a bounded tool
	// error is emitted instead of emitting a partial or unbounded response.
	raw := strings.Split(out.String(), "\n")
	if len(raw) != 3 || len(raw[1]) > mcpFrameBytes || !strings.Contains(raw[1], `"isError":true`) {
		t.Fatal("expected bounded tool error")
	}
}

type mcpBrokenWriter struct{}

func (mcpBrokenWriter) Write([]byte) (int, error) { return 0, errors.New("private path") }
func TestMCPStdioBrokenOutput(t *testing.T) {
	err := ServeMCPTool(context.Background(), strings.NewReader(mcpTestInit+"\n"), mcpBrokenWriter{},
		mcpTestTool(func(context.Context, al.Inputs) (al.Inputs, error) { t.Fatal("unexpected call"); return nil, nil }))
	if al.CodeOf(err) != al.Unavailable || strings.Contains(err.Error(), "private path") {
		t.Fatalf("unexpected transport error %v", err)
	}
}

func TestMCPStdioToolPairExactRouting(t *testing.T) {
	first, second := 0, 0
	a := mcpTestTool(func(_ context.Context, in al.Inputs) (al.Inputs, error) {
		first++
		return al.Inputs{"n": in["n"]}, nil
	})
	b := mcpTestTool(func(_ context.Context, in al.Inputs) (al.Inputs, error) {
		second++
		return al.Inputs{"n": in["n"]}, nil
	})
	b.Name = "earlier"
	lines := []string{mcpTestInit, mcpTestReady,
		`{"jsonrpc":"2.0","id":4,"method":"tools/list"}`, mcpTestCall,
		strings.Replace(mcpTestCall, "safe", "absent", 1),
		strings.Replace(mcpTestCall, "safe", "earlier", 1),
	}
	var out, reversed bytes.Buffer
	run := func(w *bytes.Buffer, x, y MCPTool) error {
		return ServeMCPToolPair(t.Context(), strings.NewReader(strings.Join(lines, "\n")+"\n"), w, [2]MCPTool{x, y})
	}
	if e := run(&out, a, b); e != nil {
		t.Fatal(e)
	}
	if e := run(&reversed, b, a); e != nil || reversed.String() != out.String() {
		t.Fatal(e)
	}
	if first != 2 || second != 2 || strings.Count(out.String(), `"structuredContent":{"n":9223372036854775807}`) != 2 ||
		!strings.Contains(out.String(), `"code":-32602`) || strings.Index(out.String(), `"name":"earlier"`) > strings.Index(out.String(), `"name":"safe"`) {
		t.Fatal(out.String(), first, second)
	}
	var rejected bytes.Buffer
	if e := run(&rejected, a, a); !al.Is(e, al.Conflict) || rejected.Len() != 0 {
		t.Fatal(e)
	}
	b.Input = al.Inputs{"word": strings.Repeat("x", mcpFrameBytes)}
	if e := run(&rejected, a, b); !al.Is(e, al.Limit) || rejected.Len() != 0 {
		t.Fatal(e)
	}
}

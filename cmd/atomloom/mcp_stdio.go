package main

import (
	"context"
	"io"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/protocol"
)

func mcpStdioApp(ctx context.Context, s al.Snapshot, args []string, in io.Reader, out io.Writer) error {
	if (len(args) != 11 && len(args) != 16) || in == nil || out == nil || !queueCLIPath(args[1]) || args[2] != "--lock" ||
		!queueCLIPath(args[3]) || args[4] != "--lock-sha256" || !formulaPin(args[5]) ||
		ctx == nil {
		return al.Reject(al.Invalid)
	}
	type selection struct{ name, method, path, pin, output string }
	selected := make([]selection, 0, 2)
	pure := args[6] == "--pure-tool"
	flag := "--tool"
	if pure {
		flag = "--pure-tool"
	}
	for i := 6; i < len(args); i += 5 {
		if args[i] != flag || !protocol.MCPToolName(args[i+1]) || !appLockPath(args[i+3]) || !formulaPin(args[i+4]) {
			return al.Reject(al.Invalid)
		}
		selected = append(selected, selection{name: args[i+1], method: args[i+2], path: args[i+3], pin: args[i+4]})
	}
	pair := len(selected) == 2
	if pair {
		left, right := selected[0], selected[1]
		if left.name == right.name || left.method == right.method && left.path == right.path {
			return al.Reject(al.Conflict)
		}
	}
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	raw, err := readHubFile(args[3], appLockMaxBytes)
	if err != nil {
		return al.Reject(al.CodeOf(err))
	}
	if appShadowSHA(raw) != args[5] {
		return al.Reject(al.Conflict)
	}
	lock, err := decodeAppLock(raw)
	if err != nil {
		return al.Reject(al.CodeOf(err))
	}
	for i, tool := range selected {
		for _, route := range lock.Routes {
			if route.Method == tool.method && route.Path == tool.path && route.Format == "json" {
				if route.PlanSHA256 != tool.pin {
					return al.Reject(al.Conflict)
				}
				selected[i].output = route.Output
				break
			}
		}
		if selected[i].output == "" {
			return al.Reject(al.Denied)
		}
	}
	app, current, err := rebuildAppLock(ctx, s, args[1], appCLIOptions{})
	if err != nil {
		return al.Reject(al.CodeOf(err))
	}
	if diffAppLocks(lock, current).Status != "unchanged" {
		return al.Reject(al.Conflict)
	}
	contract := app.Contract()
	tools := make([]protocol.MCPTool, 0, len(selected))
	for _, tool := range selected {
		if pure || pair {
			if e := app.CheckPureJSONRoute(ctx, tool.method, tool.path, tool.pin); e != nil {
				return al.Reject(al.CodeOf(e))
			}
		}
		for _, route := range contract.Routes {
			if route.Method == tool.method && route.Path == tool.path && route.PlanHash == tool.pin && route.ResponseType == "application/json" {
				tools = append(tools, protocol.MCPTool{
					Name: tool.name, Input: route.InputSchema,
					Output: al.Inputs{"type": "object", "properties": al.Inputs{tool.output: route.OutputSchema},
						"required": []string{tool.output}, "additionalProperties": false},
					Call: func(ctx context.Context, input al.Inputs) (al.Inputs, error) {
						return app.InvokeRoute(ctx, tool.method, tool.path, tool.pin, input)
					},
				})
				break
			}
		}
	}
	if len(tools) != len(selected) {
		return al.Reject(al.Denied)
	}
	if pair {
		return protocol.ServeMCPToolPair(ctx, in, out, [2]protocol.MCPTool{tools[0], tools[1]})
	}
	return protocol.ServeMCPTool(ctx, in, out, tools[0])
}

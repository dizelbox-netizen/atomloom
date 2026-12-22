package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestMCPStdioAppPreflight(t *testing.T) {
	const base = "../../examples/workbench-capacity-app/"
	raw, err := os.ReadFile(base + "app.lock.json")
	if err != nil {
		t.Fatal(err)
	}
	lock, err := decodeAppLock(raw)
	if err != nil {
		t.Fatal(err)
	}
	route := lock.Routes[1]
	argv := []string{"mcp-stdio-app", base + "app.json", "--lock", base + "app.lock.json", "--lock-sha256", appShadowSHA(raw), "--tool", "capacity", route.Method, route.Path, route.PlanSHA256}
	s := std.Registry().Snapshot()
	for _, c := range []struct {
		i    int
		v    string
		code al.Code
	}{
		{5, strings.Repeat("0", 64), al.Conflict},
		{10, strings.Repeat("0", 64), al.Conflict},
		{9, "/api/unlisted", al.Denied},
		{7, "not/a/tool", al.Invalid},
	} {
		bad := append([]string(nil), argv...)
		bad[c.i] = c.v
		var out bytes.Buffer
		if err := mcpStdioApp(t.Context(), s, bad, appInvokeUnread{t}, &out); !al.Is(err, c.code) || out.Len() != 0 {
			t.Fatalf("expected %s before stdin at argument %d, got %v", c.code, c.i, err)
		}
	}
}

func TestMCPStdioAppPairPreflight(t *testing.T) {
	const base = "../../examples/workbench-capacity-app/"
	raw, err := os.ReadFile(base + "app.lock.json")
	if err != nil {
		t.Fatal(err)
	}
	lock, err := decodeAppLock(raw)
	if err != nil {
		t.Fatal(err)
	}
	r0, r1 := lock.Routes[0], lock.Routes[1]
	args := []string{"mcp-stdio-app", base + "app.json", "--lock", base + "app.lock.json", "--lock-sha256", appShadowSHA(raw),
		"--tool", "zzz", r0.Method, r0.Path, r0.PlanSHA256, "--tool", "aaa", r1.Method, r1.Path, r1.PlanSHA256}
	s := std.Registry().Snapshot()
	for _, tc := range []struct {
		i    int
		v    string
		code al.Code
	}{
		{15, strings.Repeat("0", 64), al.Conflict}, {14, "/api/other", al.Denied},
		{12, "zzz", al.Conflict}, {14, r0.Path, al.Conflict}, {11, "--extra", al.Invalid},
	} {
		bad := append([]string(nil), args...)
		bad[tc.i] = tc.v
		var out bytes.Buffer
		if err := mcpStdioApp(t.Context(), s, bad, appInvokeUnread{t}, &out); !al.Is(err, tc.code) || out.Len() != 0 {
			t.Fatalf("preflight %d: %v", tc.i, err)
		}
	}
	lines := []string{
		`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"aaa","arguments":{"window":{},"demands":[]}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"absent","arguments":{"sentinel":"ignored"}}}`,
	}
	var out bytes.Buffer
	if err := mcpStdioApp(t.Context(), s, args, strings.NewReader(strings.Join(lines, "\n")+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	replies := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(replies) != 4 || strings.Contains(out.String(), "sentinel") {
		t.Fatal(out.String())
	}
	parse := func(n int) al.Inputs {
		v, e := al.Decode([]byte(replies[n]))
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	tools := parse(1)["result"].(al.Inputs)["tools"].([]any)
	if len(tools) != 2 || tools[0].(al.Inputs)["name"] != "aaa" || tools[1].(al.Inputs)["name"] != "zzz" {
		t.Fatal(tools)
	}
	if parse(2)["result"].(al.Inputs)["isError"] != true || parse(3)["error"].(al.Inputs)["code"] != int64(-32602) {
		t.Fatal(out.String())
	}
}

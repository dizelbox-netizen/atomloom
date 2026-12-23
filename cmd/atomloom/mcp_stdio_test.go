package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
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

func TestMCPStdioExplicitPureTool(t *testing.T) {
	const base = "../../examples/workbench-capacity-app/"
	raw, e := os.ReadFile(base + "app.lock.json")
	if e != nil {
		t.Fatal(e)
	}
	lock, e := decodeAppLock(raw)
	if e != nil {
		t.Fatal(e)
	}
	s := std.Registry().Snapshot()
	args := []string{"mcp-stdio-app", base + "app.json", "--lock", base + "app.lock.json", "--lock-sha256", appShadowSHA(raw), "--pure-tool", "one", lock.Routes[0].Method, lock.Routes[0].Path, lock.Routes[0].PlanSHA256}
	lines := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":1,"method":"tools/list"}
`
	var out bytes.Buffer
	if e = mcpStdioApp(t.Context(), s, args, strings.NewReader(lines), &out); e != nil || !strings.Contains(out.String(), `"name":"one"`) {
		t.Fatal(e, out.String())
	}
	mixed := append(append([]string(nil), args...), "--tool", "two", lock.Routes[1].Method, lock.Routes[1].Path, lock.Routes[1].PlanSHA256)
	out.Reset()
	if e = mcpStdioApp(t.Context(), s, mixed, appInvokeUnread{t}, &out); !al.Is(e, al.Invalid) || out.Len() != 0 {
		t.Fatal(e, out.String())
	}
	bad := append([]string(nil), args...)
	bad[10] = strings.Repeat("0", 64)
	if e = mcpStdioApp(t.Context(), s, bad, appInvokeUnread{t}, &out); !al.Is(e, al.Conflict) || out.Len() != 0 {
		t.Fatal(e, out.String())
	}
}

func TestMCPStdioPureToolNoPrematureHandlers(t *testing.T) {
	const manifest = `{"schema":1,"name":"fixture","operations":{"local.read@1.0.0":{"schema":1,"name":"fixture","inputs":{"n":"int64"},"steps":[{"id":"value","use":"fixture.ok@1.0.0","control":{"op":"if","cases":{"else":"fixture.echo@1.0.0"}},"with":{"when":{"value":true},"n":{"ref":"inputs.n"}}}],"outputs":{"result":{"ref":"steps.value"}}}},"routes":[{"method":"POST","path":"/run","format":"json","use":"local.read@1.0.0","output":"result"}]}`
	var pure, effect al.Registry
	calls := 0
	for _, fixture := range []struct {
		r      *al.Registry
		effect al.Effect
		caps   []string
	}{{&pure, al.Pure, nil}, {&effect, al.Read, []string{"fixture.read"}}} {
		if e := fixture.r.Register(al.Func{Descriptor: al.Spec{Name: "fixture.ok", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure}, Apply: func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["n"], nil }}); e != nil {
			t.Fatal(e)
		}
		if e := fixture.r.Register(al.Func{Descriptor: al.Spec{Name: "fixture.echo", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: fixture.effect, Capabilities: fixture.caps}, Apply: func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["n"], nil }}); e != nil {
			t.Fatal(e)
		}
	}
	// Pure-with-capability is not registerable in the core, even before planning.
	if e := pure.Register(al.Func{Descriptor: al.Spec{Name: "fixture.invalid", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure, Capabilities: []string{"fixture.read"}}, Apply: func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["n"], nil }}); !al.Is(e, al.Denied) {
		t.Fatal(e)
	}
	dir := t.TempDir()
	app, lock := filepath.Join(dir, "app.json"), filepath.Join(dir, "lock.json")
	if e := os.WriteFile(app, []byte(manifest), 0600); e != nil {
		t.Fatal(e)
	}
	rawLock, e := appLockCommand(t.Context(), pure.Snapshot(), []string{"app-lock", app})
	if e != nil {
		t.Fatal(e)
	}
	b, e := json.Marshal(rawLock)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(lock, b, 0600); e != nil {
		t.Fatal(e)
	}
	args := []string{"mcp-stdio-app", app, "--lock", lock, "--lock-sha256", appShadowSHA(b), "--pure-tool", "fixture", "POST", "/run", rawLock.(appLock).Routes[0].PlanSHA256}
	var out bytes.Buffer
	if e = mcpStdioApp(t.Context(), effect.Snapshot(), args, appInvokeUnread{t}, &out); e == nil || out.Len() != 0 || calls != 0 {
		t.Fatal(e, out.String(), calls)
	}
	const ready = `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":1,"method":"tools/list"}
`
	if e = mcpStdioApp(t.Context(), pure.Snapshot(), args, strings.NewReader(ready), &out); e != nil || calls != 0 {
		t.Fatal(e, calls)
	}
	out.Reset()
	if e = mcpStdioApp(t.Context(), pure.Snapshot(), args, strings.NewReader(ready+`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"fixture","arguments":{"n":9223372036854775807}}}
`), &out); e != nil || calls != 1 || !strings.Contains(out.String(), `"structuredContent":{"result":9223372036854775807}`) {
		t.Fatal(e, calls, out.String())
	}
}

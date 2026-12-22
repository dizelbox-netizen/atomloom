package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestLockedAppRouteWorkspaceExactAndCompileOnly(t *testing.T) {
	const literal = "editor-retains-source-literal"
	const source = `{"schema":2,"name":"reverse","operations":{
 "local.inner@1.0.0":{"schema":1,"name":"nested","inputs":{"n":"int64"},"steps":[{"id":"n","use":"test.echo@1.0.0","with":{"n":{"ref":"inputs.n"},"tag":{"value":"` + literal + `"}}}],"outputs":{"value":{"ref":"steps.n"}}},
 "local.route@1.0.0":{"schema":1,"name":"entry","inputs":{"n":"int64"},"steps":[{"id":"wrapped","use":"local.inner@1.0.0","with":{"n":{"ref":"inputs.n"}}}],"outputs":{"result":{"ref":"steps.wrapped"}}},
 "local.private@1.0.0":{"schema":1,"name":"private","inputs":{},"steps":[],"outputs":{"other":{"value":"not-a-reachable-sibling-literal"}}}
 },"routes":[{"method":"POST","path":"/run","use":"local.route@1.0.0","format":"json","output":"result"}]}`
	reg := std.Registry()
	calls := 0
	if e := reg.Register(al.Func{Descriptor: al.Spec{Name: "test.echo", Version: "1.0.0", Inputs: al.Ports{"n": al.Int, "tag": al.String}, Output: al.Int, Effect: al.Pure}, Apply: func(_ context.Context, in al.Inputs) (any, error) {
		calls++
		if in["tag"] != literal {
			t.Fatal("source literal changed")
		}
		return in["n"], nil
	}}); e != nil {
		t.Fatal(e)
	}
	atoms := reg.Snapshot()
	d := t.TempDir()
	app, lock := filepath.Join(d, "app.json"), filepath.Join(d, "app.lock.json")
	save := func(f, data string) {
		t.Helper()
		if e := os.WriteFile(f, []byte(data), 0600); e != nil {
			t.Fatal(e)
		}
	}
	lockArgs := func(s, method, path string) []string {
		t.Helper()
		save(app, s)
		value, e := appLockCommand(t.Context(), atoms, []string{"app-lock", app})
		if e != nil {
			t.Fatal(e)
		}
		b, e := json.Marshal(value)
		if e != nil {
			t.Fatal(e)
		}
		save(lock, string(b))
		var pin string
		for _, r := range value.(appLock).Routes {
			if r.Method == method && r.Path == path {
				pin = r.PlanSHA256
				break
			}
		}
		if pin == "" {
			t.Fatal("fixture route missing")
		}
		return []string{"app-route-workspace", app, method, path, "--lock", lock, "--lock-sha256", appShadowSHA(b), "--expect-plan", pin}
	}
	args := lockArgs(source, "POST", "/run")
	reject := func(args []string, code al.Code, in string, read bool) {
		t.Helper()
		if read {
			if got, e := appInvokeCommand(t.Context(), atoms, args, strings.NewReader(in)); got != nil || !al.Is(e, code) {
				t.Fatalf("bad refusal %s: %v", code, e)
			}
		} else {
			if got, e := appInvokeCommand(t.Context(), atoms, args, appInvokeUnread{t}); got != nil || !al.Is(e, code) {
				t.Fatalf("bad gate %s: %v", code, e)
			}
		}
	}
	for _, i := range []int{7, 9} {
		wrong := append([]string{}, args...)
		wrong[i] = strings.Repeat("0", 64)
		reject(wrong, al.Conflict, "", false)
	}
	wrong := append([]string{}, args...)
	wrong[3] = "/not-found"
	reject(wrong, al.Denied, "", false)
	reject(append(append([]string{}, args...), "--pack", "untouched.json"), al.Invalid, "", false)
	reject(append(append([]string{}, args...), "--pinned-pack", "missing", "invalid"), al.Invalid, "", false)
	save(app, source+"\n")
	reject(args, al.Conflict, "", false)
	save(app, source)
	reject(args, al.Invalid, `{"n":1,"n":2}`, true)
	reject(args, al.Invalid, `{"n":"9223372036854775807"}`, true)
	reject(args, al.Limit, strings.Repeat(" ", appInvokeInputBytes+1), true)
	for _, x := range []struct {
		s, method string
		code      al.Code
	}{
		{strings.Replace(source, `"format":"json"`, `"format":"text"`, 1), "POST", al.Denied},
		{strings.Replace(source, `"method":"POST"`, `"method":"GET"`, 1), "GET", al.Invalid},
		{strings.Replace(source, `"outputs":{"result":`, `"outputs":{"hidden":{"value":"unpublished"},"result":`, 1), "POST", al.Denied},
	} {
		fixed := x.s
		if strings.Contains(fixed, `"format":"text"`) {
			fixed = strings.Replace(fixed, `"result":{"ref":"steps.wrapped"}`, `"result":{"value":"fixed"}`, 1)
		}
		reject(lockArgs(fixed, x.method, "/run"), x.code, "", false)
	}
	guard := `{"schema":2,"name":"guard","operations":{"local.copy@1.0.0":{"schema":1,"name":"copy","inputs":{"rows":"records"},"steps":[],"outputs":{"rows":{"ref":"inputs.rows"}}}},"routes":[{"method":"POST","path":"/run","use":"local.copy@1.0.0","format":"json","output":"rows","request_records":{"rows":{"max_items":2,"fields":{"n":"int64"}}}}]}`
	reject(lockArgs(guard, "POST", "/run"), al.Denied, "", false)
	if calls != 0 {
		t.Fatal("preflight invoked a handler")
	}
	args = lockArgs(source, "POST", "/run")
	for _, sample := range []string{`{"n":9223372036854775807}`, `{"n":-9223372036854775808}`} {
		got, e := appInvokeCommand(t.Context(), atoms, args, strings.NewReader(sample))
		if e != nil || calls != 0 {
			t.Fatal("export dispatched", e)
		}
		w := got.(al.Inputs)
		formula, _ := w["formula"].(string)
		if len(w) != 4 || w["inputs"] != sample || w["format"] != "atomloom.studio.workspace" || w["version"] != int64(1) ||
			!strings.Contains(formula, literal) || strings.Contains(formula, "not-a-reachable-sibling-literal") {
			t.Fatal("wrong workspace boundary")
		}
		plan, e := textdsl.CompileWorkflowDocument([]byte(formula), al.Compiler{Atoms: atoms})
		if e != nil || plan.Hash() != args[9] || len(plan.Outputs()) != 1 || plan.Outputs()["result"] != al.Object {
			t.Fatal("portable route plan drift", e)
		}
	}
}

package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestWorkspaceAppPairNeverDispatches(t *testing.T) {
	r := new(al.Registry)
	calls := 0
	for _, effect := range []al.Effect{al.Pure, al.Write} {
		name, caps := "test.spy", []string(nil)
		if effect == al.Write {
			name, caps = "test.write", []string{"test.write"}
		}
		e := r.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: al.Ports{"x": al.Int}, Output: al.Int, Effect: effect, Capabilities: caps}, Apply: func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["x"], nil }})
		if e != nil {
			t.Fatal(e)
		}
	}
	atoms := r.Snapshot()
	const source = `loom 1; formula reviewed; input n:int64; let read = test.spy@1.0.0(x=$inputs.n); output result=$steps.read;`
	const alternate = `loom 1; formula alternate; input x:string; output result=$inputs.x;`
	stage := func(name, formula string) []string {
		t.Helper()
		raw, e := json.Marshal(al.Inputs{"version": 1, "format": "atomloom.studio.workspace", "formula": formula, "inputs": "not-an-execution-secret"})
		if e != nil {
			t.Fatal(e)
		}
		file := filepath.Join(t.TempDir(), name)
		if e = os.WriteFile(file, raw, 0600); e != nil {
			t.Fatal(e)
		}
		pin := strings.Repeat("0", 64)
		if p, e := compileFlatWorkspaceApp(atoms, []byte(formula)); e == nil {
			pin = p.Hash()
		}
		return []string{"--method", name, file, appShadowSHA(raw), pin, "result"}
	}
	a, b := stage("one", source), stage("two", alternate)
	run := func(a, b []string, code al.Code) {
		t.Helper()
		args := append(append([]string{"workspace-app-pair", "reviewed"}, a...), b...)
		v, e := workspaceAppPairCommand(t.Context(), atoms, args)
		if calls != 0 || code != "" && (!al.Is(e, code) || v != nil) || code == "" && (e != nil || v == nil) {
			t.Fatalf("dispatch/refusal: count=%d code=%s e=%v", calls, code, e)
		}
	}
	run(a, b, "")
	run(a, a, al.Conflict)
	run(a, stage("two", strings.Replace(source, "test.spy", "test.write", 1)), al.Denied)
	run(a, stage("two", "loom bundle 1; entry {"+alternate+"}"), al.Denied)
	b[4] = strings.Repeat("0", 64)
	run(a, b, al.Conflict)
}

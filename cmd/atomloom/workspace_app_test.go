package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestWorkspaceAppOnlyCompileAndChooseOutput(t *testing.T) {
	const source = `loom 1; formula authored;
 input x: int64;
 input ordinary: string;
 let selected = test.spy@1.0.0(x=$inputs.x);
 output value=$steps.selected;
 output separate=$inputs.ordinary;`
	r := new(al.Registry)
	count := 0
	for _, effect := range []al.Effect{al.Pure, al.Write} {
		name := "test.spy"
		var caps []string
		if effect != al.Pure {
			name = "test.write"
			caps = []string{"test.write"}
		}
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: al.Ports{"x": al.Int}, Output: al.Int, Effect: effect, Capabilities: caps}, Apply: func(_ context.Context, in al.Inputs) (any, error) { count++; return in["x"], nil }}); e != nil {
			t.Fatal(e)
		}
	}
	atoms := r.Snapshot()
	p, e := textdsl.CompileWorkflowDocument([]byte(source), al.Compiler{Atoms: atoms})
	if e != nil {
		t.Fatal(e)
	}
	pin := p.Hash()
	workspace := func(f, s string) []byte {
		b, e := json.Marshal(al.Inputs{"format": "atomloom.studio.workspace", "version": 1, "formula": f, "inputs": s})
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	secret := "synthetic-studio-sample-Иголка"
	w := workspace(source, `{"x":-9223372036854775808,"ordinary":"`+secret+`"}`)
	artifact, e := exportWorkspaceApp(t.Context(), atoms, w, appShadowSHA(w), pin, "value")
	if e != nil || count != 0 {
		t.Fatalf("export dispatched or failed: %v", e)
	}
	if bytes.Contains(artifact, []byte(secret)) || bytes.Contains(artifact, []byte("-9223372036854775808")) {
		t.Fatal("sample included")
	}
	for _, raw := range [][]byte{workspace(source, "other opaque sample"), workspace(string(p.Canonical()), "")} {
		other, e := exportWorkspaceApp(t.Context(), atoms, raw, appShadowSHA(raw), pin, "value")
		if e != nil || !bytes.Equal(other, artifact) || count != 0 {
			t.Fatalf("not deterministic across source/profile: %v", e)
		}
	}
	app, e := apphost.Compile(artifact, atoms)
	if e != nil {
		t.Fatal(e)
	}
	out, e := app.InvokeRoute(t.Context(), "POST", "/api/run", pin, al.Inputs{"x": int64(9223372036854775807), "ordinary": "unrelated"})
	if e != nil || len(out) != 1 || out["value"] != int64(9223372036854775807) || count != 1 {
		t.Fatalf("wrong exact invoke: %v", e)
	}
	check := func(raw []byte, wantWP, wantPP, port string) {
		t.Helper()
		if got, e := exportWorkspaceApp(t.Context(), atoms, raw, wantWP, wantPP, port); e == nil || len(got) != 0 || count != 1 {
			t.Fatal("bad workspace dispatched or emitted artifact", e)
		}
	}
	check(w, strings.Repeat("0", 64), pin, "value")
	check(w, appShadowSHA(w), strings.Repeat("0", 64), "value")
	check(w, appShadowSHA(w), pin, "all")
	for _, raw := range [][]byte{
		workspace(strings.Replace(source, "test.spy", "test.write", 1), ""),
		workspace("loom bundle 1; entry {"+source+"}", ""),
		[]byte(`{"format":"atomloom.studio.workspace","version":1,"inputs":"","inputs":"duplicate","formula":"x"}`),
		[]byte(`{"format":"atomloom.studio.workspace","version":1,"inputs":0,"formula":"x"}`),
	} {
		check(raw, appShadowSHA(raw), pin, "value")
	}
}

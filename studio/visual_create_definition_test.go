package studio

import (
	"context"
	"maps"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestVisualCreateIdentityDefinitionExact(t *testing.T) {
	const origin = "http://127.0.0.1:7071"
	const source = "loom bundle 1;\r\n" +
		"def local.old@1.0.0 { loom 1; formula old; output keep=true; }\r\n" +
		"entry { loom 1; formula root; input x:int64; let check=fixture.observe@1.0.0(n=$inputs.x); output out=$steps.check; }\r\n" +
		"# Comment with no terminal newline: é"
	const name = "local.projection@2.0.0"
	var registry al.Registry
	var calls atomic.Int64
	if err := registry.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.observe", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			return in["n"], nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	wb := &local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	describe := func(src, section string) al.Inputs {
		t.Helper()
		return sendVisualIterateRequest(t, wb, "authoring", origin, al.Inputs{"action": "visual_describe", "formula": src, "section": section}, 200)
	}
	first, old := describe(source, ""), describe(source, "local.old@1.0.0")
	if first["create_definition_bundle_sha256"] != visualBundleIdentity(source) || old["create_definition_bundle_sha256"] != nil {
		t.Fatal("creation available only on the pinned entry view")
	}
	req := al.Inputs{"action": "visual_create_definition", "bundle": source, "expected_bundle": first["create_definition_bundle_sha256"],
		"expected_entry": first["hash"], "operation": name, "input": "reading", "kind": "int64", "output": "reported"}
	got := sendVisualIterateRequest(t, wb, "authoring", origin, req, 200)
	const draft = "  loom 1;\n  formula identity_definition;\n  input reading:int64;\n  output reported=$inputs.reading;"
	want := source + "\ndef " + name + " {\n" + draft + "\n}\n"
	if len(got) != 6 || got["formula"] != want || got["operation"] != name ||
		got["entry_plan_sha256"] != first["hash"] || got["bundle_sha256"] != first["create_definition_bundle_sha256"] ||
		got["source_sha256"] != visualBundleIdentity(draft) || got["definition_plan_sha256"] != describe(want, name)["hash"] ||
		describe(want, "")["hash"] != first["hash"] || describe(want, "local.old@1.0.0")["hash"] != old["hash"] {
		t.Fatal("not an exact unchanged prefix, entry and sibling")
	}
	for _, key := range []string{"expected_bundle", "expected_entry"} {
		bad := maps.Clone(req)
		bad[key] = strings.Repeat("0", 64)
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	}
	for _, op := range []string{"local.old@1.0.0", "fixture.observe@1.0.0"} {
		bad := maps.Clone(req)
		bad["operation"] = op
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	}
	for key, value := range map[string]string{"kind": "any", "input": "x; let", "output": "", "operation": "local.unknown"} {
		bad := maps.Clone(req)
		bad[key] = value
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 400)
	}
	sendVisualIterateRequest(t, wb, "authoring", "http://127.0.0.1:7072", req, 403)
	if calls.Load() != 0 {
		t.Fatal("authoring called a runtime handler")
	}
	p, err := textdsl.Parse([]byte(draft))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := al.Compile(wb.snapshot, p)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int64{-9223372036854775808, 9223372036854775807} {
		out, err := plan.Execute(t.Context(), al.Inputs{"reading": n}, al.Limits{})
		if err != nil || out["reported"] != n {
			t.Fatal("generated identity changed the exact typed input", err)
		}
	}
}

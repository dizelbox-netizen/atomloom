package studio

import (
	"maps"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestVisualInsertLocalCallExact(t *testing.T) {
	const origin = "http://127.0.0.1:7071"
	const caller = "local.caller@1.0.0"
	const child = "local.worker@2.0.0"
	const unsafe = "local.parent@1.0.0"
	const source = "loom bundle 1;\r\n" +
		"def local.worker@2.0.0 { loom 1; formula worker; input n:int64; output pass=$inputs.n; }\r\n" +
		"def local.caller@1.0.0 {\r\n  loom 1; formula caller; input x:int64; input y:int64; input marker:string;\r\n" +
		"  # output is just a comment\r\n\toutput pass=$inputs.x;\r\n}\r\n" +
		"def local.parent@1.0.0 { loom 1; formula parent; input x:int64; input y:int64; input marker:string;\r\n" +
		"  let existing=local.caller@1.0.0(x=$inputs.x,y=$inputs.y,marker=$inputs.marker); output pass=$steps.existing; }\r\n" +
		"entry { loom 1; formula root; input x:int64; input y:int64; input marker:string;\r\n" +
		"  let existing=local.parent@1.0.0(x=$inputs.x,y=$inputs.y,marker=$inputs.marker); output pass=$steps.existing; }\r\n"
	var registry al.Registry
	wb := &local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	describe := func(src, section string) al.Inputs {
		t.Helper()
		return sendVisualIterateRequest(t, wb, "authoring", origin, al.Inputs{"action": "visual_describe", "formula": src, "section": section}, 200)
	}
	entry, selected, target := describe(source, ""), describe(source, caller), describe(source, child)
	offers := selected["insert_local_calls"].(al.Inputs)
	if offers["entry_plan_sha256"] != entry["hash"] {
		t.Fatal("unbound entry pin")
	}
	rows := offers["targets"].([]any)
	if len(rows) != 1 || rows[0].(al.Inputs)["key"] != child || rows[0].(al.Inputs)["plan_sha256"] != target["hash"] {
		t.Fatal("wrong local target coverage: self and indirect cycle must not be offered")
	}
	req := al.Inputs{"action": "visual_insert_local_call", "formula": source, "section": caller,
		"expected_bundle": selected["insert_bundle_sha256"], "expected_plan": selected["hash"],
		"expected_entry_plan": entry["hash"], "expected_target_plan": target["hash"],
		"id": "existing", "operation": child, "bindings": al.Inputs{"n": "inputs.y"}}
	want := strings.Replace(source, "\toutput pass=$inputs.x;", "\tlet existing = local.worker@2.0.0(n = $inputs.y);\r\n\toutput pass=$inputs.x;", 1)
	out := sendVisualIterateRequest(t, wb, "authoring", origin, req, 200)
	if len(out) != 2 || out["formula"] != want || out["hash"] == selected["hash"] ||
		out["hash"] != describe(want, caller)["hash"] || describe(want, child)["hash"] != target["hash"] {
		t.Fatal("not an exact byte insertion with unchanged target")
	}
	for _, key := range []string{"expected_bundle", "expected_plan", "expected_entry_plan", "expected_target_plan"} {
		bad := maps.Clone(req)
		bad[key] = strings.Repeat("0", 64)
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	}
	for _, binding := range []al.Inputs{{}, {"n": "inputs.marker"}, {"n": "steps.existing"}, {"n": "inputs.x", "y": "inputs.y"}} {
		bad := maps.Clone(req)
		bad["bindings"] = binding
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	}
	for _, op := range []string{caller, unsafe, "local.worker@1.0.0"} {
		bad := maps.Clone(req)
		bad["operation"] = op
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	}
	sendVisualIterateRequest(t, wb, "authoring", "http://127.0.0.1:7072", req, 403)
}

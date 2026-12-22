package studio

import (
	"maps"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestVisualRemoveUnusedNamedInputExact(t *testing.T) {
	const origin = "http://127.0.0.1:7071"
	const candidate = "local.candidate@1.0.0"
	const called = "local.called@1.0.0"
	const statement = "input # comment inside input\r\n spare:int64;"
	const raw = "loom bundle 1;\r\n# é $inputs.spare is not a reference\r\n" +
		"def local.identity@1.0.0 { loom 1; formula identity; input n:int64; output n=$inputs.n; }\r\n" +
		"def local.candidate@1.0.0 { loom 1; formula candidate; " + statement +
		" input gate:bool; input argument:int64; input direct:int64; input plain:int64;\r\n" +
		"  let ordinary=local.identity@1.0.0(n=$inputs.plain);\r\n" +
		"  if condition when $inputs.gate then local.identity@1.0.0 else local.identity@1.0.0(n=$inputs.argument);\r\n" +
		"  output kept=$inputs.direct; output literal=\"$inputs.spare\"; output result=$steps.condition; output base=$steps.ordinary; }\r\n" +
		"def local.called@1.0.0 { loom 1; formula called; input unused:int64; output fixed=true; }\r\n" +
		"def local.owner@1.0.0 { loom 1; formula owner; let lookup=local.called@1.0.0(unused=0); output result=$steps.lookup; }\r\n" +
		"entry { loom 1; formula root; output fixed=true; }\r\n"
	var registry al.Registry
	wb := &local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	describe := func(src, section string) al.Inputs {
		t.Helper()
		return sendVisualIterateRequest(t, wb, "authoring", origin, al.Inputs{"action": "visual_describe", "formula": src, "section": section}, 200)
	}
	root, selected, sibling := describe(raw, ""), describe(raw, candidate), describe(raw, called)
	spans := selected["unused_input_spans"].(al.Inputs)
	if len(spans) != 1 || sibling["unused_input_spans"] != nil || root["unused_input_spans"] != nil {
		t.Fatal("used input or called section marked eligible")
	}
	at := strings.Index(raw, statement)
	end := at + len(statement)
	cut := spans["spare"].([]any)
	if len(cut) != 2 || cut[0] != int64(at) || cut[1] != int64(end) {
		t.Fatal("wrong grammar declaration span")
	}
	req := al.Inputs{"action": "visual_remove_unused_input", "formula": raw, "section": candidate, "input": "spare",
		"expected_bundle": visualBundleIdentity(raw), "expected_entry_plan": root["hash"], "expected_definition_plan": selected["hash"]}
	got := sendVisualIterateRequest(t, wb, "authoring", origin, req, 200)
	want := strings.Replace(raw, statement, "", 1)
	after := describe(want, candidate)
	if len(got) != 4 || got["start"] != int64(at) || got["end"] != int64(end) || got["hash"] != after["hash"] ||
		got["entry_plan_sha256"] != root["hash"] || describe(want, "")["hash"] != root["hash"] ||
		describe(want, called)["hash"] != sibling["hash"] {
		t.Fatal("wrong removal report or changed surviving plan")
	}
	for _, input := range []string{"gate", "argument", "direct", "plain", "missing"} {
		bad := maps.Clone(req)
		bad["input"] = input
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	}
	for _, pin := range []string{"expected_bundle", "expected_entry_plan", "expected_definition_plan"} {
		bad := maps.Clone(req)
		bad[pin] = strings.Repeat("0", 64)
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	}
	bad := maps.Clone(req)
	bad["section"], bad["input"], bad["expected_definition_plan"] = called, "unused", sibling["hash"]
	sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	sendVisualIterateRequest(t, wb, "authoring", "http://127.0.0.1:7072", req, 403)
}

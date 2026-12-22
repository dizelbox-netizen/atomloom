package studio

import (
	"maps"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestVisualRenameUncalledNamedInputExact(t *testing.T) {
	const origin = "http://127.0.0.1:7071"
	const candidate = "local.candidate@1.0.0"
	const called = "local.target@1.0.0"
	const raw = "loom bundle 1;\r\n# café $inputs.n stays\r\n" +
		"def local.target@1.0.0 { loom 1; formula target; input n:int64; output sample=$inputs.n; }\r\n" +
		"def local.candidate@1.0.0 { loom 1; formula candidate; input n:int64; input gate:bool;\r\n" +
		"  let first=local.target@1.0.0(n=$inputs.n);\r\n" +
		"  if choose when $inputs.gate then local.target@1.0.0 else local.target@1.0.0(n=$inputs.n);\r\n" +
		"  output copied=$inputs.n; output n=\"$inputs.n\"; output first=$steps.first; output choice=$steps.choose; }\r\n" +
		"entry { loom 1; formula root; output fixed=true; }\r\n"
	var registry al.Registry
	wb := &local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	describe := func(src, section string) al.Inputs {
		t.Helper()
		return sendVisualIterateRequest(t, wb, "authoring", origin, al.Inputs{"action": "visual_describe", "formula": src, "section": section}, 200)
	}
	root, selected, sibling := describe(raw, ""), describe(raw, candidate), describe(raw, called)
	if selected["unused_definition_span"] == nil || sibling["unused_definition_span"] != nil {
		t.Fatal("expected rename eligibility to follow incoming-reference proof")
	}
	req := al.Inputs{"action": "visual_rename_uncalled_input", "formula": raw, "section": candidate, "input": "n", "new": "reading",
		"expected_bundle": visualBundleIdentity(raw), "expected_entry_plan": root["hash"], "expected_definition_plan": selected["hash"]}
	got := sendVisualIterateRequest(t, wb, "authoring", origin, req, 200)
	var b strings.Builder
	cursor := 0
	spans := got["spans"].([]any)
	if len(spans) != 4 {
		t.Fatal("expected one declaration and three real references")
	}
	for _, item := range spans {
		rangePair := item.([]any)
		start, end := int(rangePair[0].(int64)), int(rangePair[1].(int64))
		if start < cursor || end != start+1 || raw[start:end] != "n" {
			t.Fatal("not an exact ordered native identifier span")
		}
		b.WriteString(raw[cursor:start])
		b.WriteString("reading")
		cursor = end
	}
	b.WriteString(raw[cursor:])
	want := strings.Replace(raw, "formula candidate; input n:", "formula candidate; input reading:", 1)
	want = strings.ReplaceAll(want, "(n=$inputs.n);", "(n=$inputs.reading);")
	want = strings.Replace(want, "copied=$inputs.n;", "copied=$inputs.reading;", 1)
	final := b.String()
	if final != want || got["entry_plan_sha256"] != root["hash"] || got["hash"] != describe(want, candidate)["hash"] ||
		describe(want, "")["hash"] != root["hash"] || describe(want, called)["hash"] != sibling["hash"] {
		t.Fatal("wrong exact rename or changed unrelated call")
	}
	for _, pin := range []string{"expected_bundle", "expected_entry_plan", "expected_definition_plan"} {
		bad := maps.Clone(req)
		bad[pin] = strings.Repeat("0", 64)
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	}
	bad := maps.Clone(req)
	bad["new"] = "gate"
	sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	bad = maps.Clone(req)
	bad["section"], bad["expected_definition_plan"] = called, sibling["hash"]
	sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	sendVisualIterateRequest(t, wb, "authoring", "http://127.0.0.1:7072", req, 403)
}

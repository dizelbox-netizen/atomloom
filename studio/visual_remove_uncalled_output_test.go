package studio

import (
	"maps"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestVisualRemoveUncalledNamedOutputExact(t *testing.T) {
	const origin = "http://127.0.0.1:7071"
	const selected = "local.review@1.0.0"
	const called = "local.called@1.0.0"
	const single = "local.single@1.0.0"
	const statement = "output # comment inside declaration\r\n remove=$inputs.x;"
	const raw = "loom bundle 1;\r\n# é output remove mentioned but not declared\r\n" +
		"def local.review@1.0.0 { loom 1; formula review; input x:int64;\r\n\t" + statement +
		"\r\n\toutput keep=\"output remove=$inputs.x;\";\r\n}\r\n" +
		"def local.called@1.0.0 { loom 1; formula called; input x:int64; output remove=$inputs.x; output keep=true; }\r\n" +
		"def local.single@1.0.0 { loom 1; formula single; input x:int64; output remove=$inputs.x; }\r\n" +
		"def local.orphan@1.0.0 { loom 1; formula orphan; let old=local.called@1.0.0(x=0); output out=$steps.old; }\r\n" +
		"entry { loom 1; formula root; output ready=true; }\r\n"
	var registry al.Registry
	wb := &local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	describe := func(src, sec string) al.Inputs {
		t.Helper()
		return sendVisualIterateRequest(t, wb, "authoring", origin, al.Inputs{"action": "visual_describe", "formula": src, "section": sec}, 200)
	}
	root, before, sibling, last := describe(raw, ""), describe(raw, selected), describe(raw, called), describe(raw, single)
	if root["uncalled_output_spans"] != nil || sibling["uncalled_output_spans"] != nil || last["uncalled_output_spans"] != nil {
		t.Fatal("entry, last output, or dormant called definition not protected")
	}
	at := strings.Index(raw, statement)
	end := at + len(statement)
	spans := before["uncalled_output_spans"].(al.Inputs)
	cut := spans["remove"].([]any)
	if len(spans) != 2 || len(cut) != 2 || cut[0] != int64(at) || cut[1] != int64(end) {
		t.Fatal("wrong exact output range")
	}
	req := al.Inputs{"action": "visual_remove_uncalled_output", "formula": raw, "section": selected, "output": "remove",
		"expected_bundle": visualBundleIdentity(raw), "expected_entry_plan": root["hash"], "expected_definition_plan": before["hash"]}
	got := sendVisualIterateRequest(t, wb, "authoring", origin, req, 200)
	want := strings.Replace(raw, statement, "", 1)
	after := describe(want, selected)
	graph := after["graph"].(al.Inputs)
	if len(got) != 4 || got["start"] != int64(at) || got["end"] != int64(end) || got["hash"] != after["hash"] ||
		got["entry_plan_sha256"] != root["hash"] || !maps.Equal(graph["outputs"].(al.Inputs), al.Inputs{"keep": "string"}) ||
		!maps.Equal(graph["inputs"].(al.Inputs), al.Inputs{"x": "int64"}) || after["uncalled_output_spans"] != nil ||
		describe(want, "")["hash"] != root["hash"] || describe(want, called)["hash"] != sibling["hash"] {
		t.Fatal("wrong typed removal or change in unrelated plan")
	}
	for _, pin := range []string{"expected_bundle", "expected_entry_plan", "expected_definition_plan"} {
		bad := maps.Clone(req)
		bad[pin] = strings.Repeat("0", 64)
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	}
	for key, hash := range map[string]any{called: sibling["hash"], single: last["hash"]} {
		bad := maps.Clone(req)
		bad["section"], bad["expected_definition_plan"] = key, hash
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	}
	sendVisualIterateRequest(t, wb, "authoring", "http://127.0.0.1:7072", req, 403)
}

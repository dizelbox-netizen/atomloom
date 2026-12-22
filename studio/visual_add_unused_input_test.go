package studio

import (
	"maps"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestVisualAddUnusedNamedInputExact(t *testing.T) {
	const origin = "http://127.0.0.1:7071"
	const source = "loom bundle 1;\r\n# é stays\r\n" +
		"def local.work@1.0.0 { loom 1; formula work; input x:int64;\r\n" +
		"\t# input here is a comment\r\n\toutput original=$inputs.x;\r\n}\r\n" +
		"def local.empty@1.0.0 { loom 1; formula empty;\r\n\toutput state=true;\r\n}\r\n" +
		"def local.called@1.0.0 { loom 1; formula called; input x:int64;\r\n\toutput original=$inputs.x;\r\n}\r\n" +
		"def local.orphan@1.0.0 { loom 1; formula orphan; input x:int64;\r\n" +
		"\tlet peer=local.called@1.0.0(x=$inputs.x); output out=$steps.peer; }\r\n" +
		"entry { loom 1; formula root; output ready=true; }\r\n"
	const section = "local.work@1.0.0"
	const called = "local.called@1.0.0"
	var registry al.Registry
	wb := &local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	describe := func(src, key string) al.Inputs {
		t.Helper()
		return sendVisualIterateRequest(t, wb, "authoring", origin, al.Inputs{"action": "visual_describe", "formula": src, "section": key}, 200)
	}
	root, selected, other := describe(source, ""), describe(source, section), describe(source, called)
	at := strings.Index(source, "output original=")
	if selected["unused_input_append_offset"] != int64(at) || other["unused_input_append_offset"] != nil ||
		describe(source, "local.empty@1.0.0")["unused_input_append_offset"] == nil {
		t.Fatal("anchor requires an uncalled declaration, not an existing input")
	}
	body := al.Inputs{"action": "visual_add_unused_input", "formula": source, "section": section, "expected_bundle": visualBundleIdentity(source),
		"expected_entry_plan": root["hash"], "expected_definition_plan": selected["hash"], "input": "secondary", "kind": "string"}
	want := source[:at] + "input secondary:string;\r\n\t" + source[at:]
	got := sendVisualIterateRequest(t, wb, "authoring", origin, body, 200)
	named := describe(want, section)
	graph := named["graph"].(al.Inputs)
	inputs := graph["inputs"].(al.Inputs)
	outputs := graph["outputs"].(al.Inputs)
	refs := graph["output_refs"].(al.Inputs)
	if got["formula"] != want || got["hash"] != named["hash"] || got["hash"] == selected["hash"] ||
		len(inputs) != 2 || inputs["x"] != "int64" || inputs["secondary"] != "string" ||
		len(outputs) != 1 || outputs["original"] != "int64" || refs["original"] != "inputs.x" ||
		describe(want, "")["hash"] != root["hash"] || describe(want, called)["hash"] != other["hash"] {
		t.Fatal("wrong exact typed input or altered existing outputs/plans")
	}
	for key, value := range map[string]string{"expected_bundle": strings.Repeat("0", 64), "expected_entry_plan": strings.Repeat("0", 64),
		"expected_definition_plan": strings.Repeat("0", 64), "input": "x"} {
		bad := maps.Clone(body)
		bad[key] = value
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	}
	bad := maps.Clone(body)
	bad["section"], bad["expected_definition_plan"] = called, other["hash"]
	sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	bad = maps.Clone(body)
	bad["default"] = "should never be accepted"
	sendVisualIterateRequest(t, wb, "authoring", origin, bad, 400)
	sendVisualIterateRequest(t, wb, "authoring", "http://127.0.0.1:7072", body, 403)
}

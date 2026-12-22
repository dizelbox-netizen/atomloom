package studio

import (
	"maps"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestVisualAddUnusedNamedOutputExact(t *testing.T) {
	const origin = "http://127.0.0.1:7071"
	const raw = "loom bundle 1;\r\n# é stays\r\n" +
		"def local.work@1.0.0 { loom 1; formula work; input x:int64; input y:int64;\r\n" +
		"\t# output here is a comment\r\n\toutput original=$inputs.x;\r\n}\r\n" +
		"def local.called@1.0.0 { loom 1; formula called; input x:int64; input y:int64;\r\n\toutput original=$inputs.x;\r\n}\r\n" +
		"def local.orphan@1.0.0 { loom 1; formula orphan; input x:int64; input y:int64;\r\n" +
		"\tlet old=local.called@1.0.0(x=$inputs.x,y=$inputs.y); output out=$steps.old; }\r\n" +
		"entry { loom 1; formula root; output ready=true; }\r\n"
	const section = "local.work@1.0.0"
	const called = "local.called@1.0.0"
	var registry al.Registry
	wb := &local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	describe := func(src, key string) al.Inputs {
		t.Helper()
		return sendVisualIterateRequest(t, wb, "authoring", origin, al.Inputs{"action": "visual_describe", "formula": src, "section": key}, 200)
	}
	root, selected, other := describe(raw, ""), describe(raw, section), describe(raw, called)
	at := strings.Index(raw, "output original=")
	if selected["unused_output_append_offset"] != int64(at) || other["unused_output_append_offset"] != nil {
		t.Fatal("anchor must be on the unused declaration and never an incoming target")
	}
	body := al.Inputs{"action": "visual_add_unused_output", "formula": raw, "section": section, "expected_bundle": visualBundleIdentity(raw),
		"expected_entry_plan": root["hash"], "expected_definition_plan": selected["hash"], "output": "secondary", "reference": "inputs.y", "kind": "int64"}
	want := raw[:at] + "output secondary = $inputs.y;\r\n\t" + raw[at:]
	got := sendVisualIterateRequest(t, wb, "authoring", origin, body, 200)
	named := describe(want, section)
	graph := named["graph"].(al.Inputs)
	outputs := graph["outputs"].(al.Inputs)
	refs := graph["output_refs"].(al.Inputs)
	if got["formula"] != want || got["hash"] != named["hash"] || got["hash"] == selected["hash"] ||
		len(outputs) != 2 || outputs["original"] != "int64" || outputs["secondary"] != "int64" ||
		refs["original"] != "inputs.x" || refs["secondary"] != "inputs.y" ||
		describe(want, "")["hash"] != root["hash"] || describe(want, called)["hash"] != other["hash"] {
		t.Fatal("wrong exact typed extension or changed surviving plan")
	}
	for key, value := range map[string]string{"expected_bundle": strings.Repeat("0", 64), "expected_entry_plan": strings.Repeat("0", 64),
		"expected_definition_plan": strings.Repeat("0", 64), "output": "original", "reference": "steps.fake", "kind": "string"} {
		bad := maps.Clone(body)
		bad[key] = value
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	}
	bad := maps.Clone(body)
	bad["section"], bad["expected_definition_plan"] = called, other["hash"]
	sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	sendVisualIterateRequest(t, wb, "authoring", "http://127.0.0.1:7072", body, 403)
}

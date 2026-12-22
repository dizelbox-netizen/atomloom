package studio

import (
	"maps"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestVisualRenameUncalledNamedOutputExact(t *testing.T) {
	const origin = "http://127.0.0.1:7071"
	const target = "local.report@1.0.0"
	const used = "local.used@1.0.0"
	const sole = "local.sole@1.0.0"
	const declaration = "output # reading to stay\r\n\treading=$inputs.n;"
	const raw = "loom bundle 1;\r\n# café reading\r\n" +
		"def local.report@1.0.0 { loom 1; formula report; input n:int64;\r\n\t" + declaration +
		"\r\n\toutput word=\"reading\";\r\n}\r\n" +
		"def local.used@1.0.0 { loom 1; formula used; input n:int64; output reading=$inputs.n; }\r\n" +
		"def local.sole@1.0.0 { loom 1; formula sole; input n:int64; output reading=$inputs.n; }\r\n" +
		"def local.dormant@1.0.0 { loom 1; formula dormant; let saved=local.used@1.0.0(n=0); output answer=$steps.saved; }\r\n" +
		"entry { loom 1; formula root; output ready=true; }\r\n"
	var registry al.Registry
	wb := &local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	describe := func(src, section string) al.Inputs {
		t.Helper()
		return sendVisualIterateRequest(t, wb, "authoring", origin, al.Inputs{"action": "visual_describe", "formula": src, "section": section}, 200)
	}
	root, before, called, single := describe(raw, ""), describe(raw, target), describe(raw, used), describe(raw, sole)
	if called["uncalled_output_name_spans"] != nil || single["uncalled_output_name_spans"] == nil ||
		single["uncalled_output_spans"] != nil {
		t.Fatal("sole output may be renamed but not removed; called targets are protected")
	}
	start := strings.Index(raw, declaration) + strings.LastIndex(declaration, "reading=")
	end := start + len("reading")
	spans := before["uncalled_output_name_spans"].(al.Inputs)
	token := spans["reading"].([]any)
	if len(token) != 2 || token[0] != int64(start) || token[1] != int64(end) {
		t.Fatal("wrong grammar output-name token")
	}
	req := al.Inputs{"action": "visual_rename_uncalled_output", "formula": raw, "section": target,
		"output": "reading", "new": "observed", "expected_bundle": visualBundleIdentity(raw),
		"expected_entry_plan": root["hash"], "expected_definition_plan": before["hash"]}
	got := sendVisualIterateRequest(t, wb, "authoring", origin, req, 200)
	want := strings.Replace(raw, declaration, strings.Replace(declaration, "reading=", "observed=", 1), 1)
	after := describe(want, target)
	graph := after["graph"].(al.Inputs)
	if len(got) != 4 || got["start"] != int64(start) || got["end"] != int64(end) || got["hash"] != after["hash"] ||
		got["entry_plan_sha256"] != root["hash"] || raw[:start]+"observed"+raw[end:] != want ||
		!maps.Equal(graph["outputs"].(al.Inputs), al.Inputs{"observed": "int64", "word": "string"}) ||
		!maps.Equal(graph["output_refs"].(al.Inputs), al.Inputs{"observed": "inputs.n", "word": ""}) ||
		describe(want, "")["hash"] != root["hash"] || describe(want, used)["hash"] != called["hash"] {
		t.Fatal("wrong exact token rename, producer, kind or other plan")
	}
	for _, pin := range []string{"expected_bundle", "expected_entry_plan", "expected_definition_plan"} {
		bad := maps.Clone(req)
		bad[pin] = strings.Repeat("0", 64)
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	}
	bad := maps.Clone(req)
	bad["new"] = "word"
	sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	bad = maps.Clone(req)
	bad["section"], bad["expected_definition_plan"] = used, called["hash"]
	sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	sendVisualIterateRequest(t, wb, "authoring", "http://127.0.0.1:7072", req, 403)
}

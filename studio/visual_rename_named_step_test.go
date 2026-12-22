package studio

import (
	"maps"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestVisualRenameNamedStepExact(t *testing.T) {
	const origin = "http://127.0.0.1:7071"
	const section = "local.report@1.0.0"
	const oldPart = "let gather=local.projection@1.0.0(n=$inputs.n); let relay=local.object@1.0.0(x=$steps.gather) after gather; output direct=$steps.gather;"
	const newPart = "let observed=local.projection@1.0.0(n=$inputs.n); let relay=local.object@1.0.0(x=$steps.observed) after observed; output direct=$steps.observed;"
	const raw = "loom bundle 1;\r\n# café gather $steps.gather\r\n" +
		"def local.projection@1.0.0 { loom 1; formula projection; input n:int64; output result=$inputs.n; }\r\n" +
		"def local.object@1.0.0 { loom 1; formula identity; input x:object; output result=$inputs.x; }\r\n" +
		"def local.report@1.0.0 { loom 1; formula report; input n:int64; " + oldPart + " output label=\"gather\"; }\r\n" +
		"def local.dormant@1.0.0 { loom 1; formula dormant; let gather=local.report@1.0.0(n=0); output answer=$steps.gather; }\r\n" +
		"entry { loom 1; formula root; let gather=local.report@1.0.0(n=9223372036854775807); output ready=$steps.gather; }"
	var registry al.Registry
	wb := &local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	describe := func(src, key string) al.Inputs {
		t.Helper()
		return sendVisualIterateRequest(t, wb, "authoring", origin, al.Inputs{"action": "visual_describe", "formula": src, "section": key}, 200)
	}
	want := strings.Replace(raw, oldPart, newPart, 1)
	root, before := describe(raw, ""), describe(raw, section)
	req := al.Inputs{"action": "visual_rename_named_step", "formula": raw, "section": section, "step": "gather", "new": "observed",
		"expected_bundle": visualBundleIdentity(raw), "expected_entry_plan": root["hash"], "expected_definition_plan": before["hash"]}
	got := sendVisualIterateRequest(t, wb, "authoring", origin, req, 200)
	after := describe(want, section)
	var spans [][2]int
	for _, pair := range got["spans"].([]any) {
		row := pair.([]any)
		spans = append(spans, [2]int{int(row[0].(int64)), int(row[1].(int64))})
	}
	if actual, ok := replaceCalledInputSites(raw, "gather", "observed", spans); !ok || actual != want || len(spans) != 4 ||
		got["entry_plan_sha256"] != describe(want, "")["hash"] || got["hash"] != after["hash"] ||
		!maps.Equal(before["graph"].(al.Inputs)["outputs"].(al.Inputs), after["graph"].(al.Inputs)["outputs"].(al.Inputs)) ||
		len(before["named_step_rename"].(al.Inputs)["gather"].([]any)) != 4 {
		t.Fatal("wrong exact lexical edit, offer, or plan pins")
	}
	for _, k := range []string{"expected_bundle", "expected_entry_plan", "expected_definition_plan"} {
		bad := maps.Clone(req)
		bad[k] = strings.Repeat("0", 64)
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	}
	bad := maps.Clone(req)
	bad["new"] = "relay"
	sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	sendVisualIterateRequest(t, wb, "authoring", "http://127.0.0.1:7072", req, 403)
}

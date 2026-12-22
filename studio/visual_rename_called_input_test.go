package studio

import (
	"maps"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestVisualRenameCalledInputExact(t *testing.T) {
	const origin = "http://127.0.0.1:7071"
	const target = "local.report@1.0.0"
	const alt = "local.report@2.0.0"
	const raw = "loom bundle 1;\r\n# café n=$inputs.n\r\n" +
		"def local.report@1.0.0 { loom 1; formula report; input n:int64; output reading=$inputs.n; output word=\"n\"; }\r\n" +
		"def local.report@2.0.0 { loom 1; formula other; input n:int64; output reading=$inputs.n; output word=\"n\"; }\r\n" +
		"def local.dormant@1.0.0 { loom 1; formula dormant; if hidden when false then local.report@1.0.0 else local.report@1.0.0(n=9223372036854775807); output result=$steps.hidden; }\r\n" +
		"entry { loom 1; formula root; input n:int64; let same=local.report@2.0.0(n=0); let chosen=local.report@1.0.0(n=$inputs.n); output result=$steps.chosen; }\r\n"
	var registry al.Registry
	wb := &local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	describe := func(src, section string) al.Inputs {
		t.Helper()
		return sendVisualIterateRequest(t, wb, "authoring", origin, al.Inputs{"action": "visual_describe", "formula": src, "section": section}, 200)
	}
	makeRequest := func(src string) al.Inputs {
		return al.Inputs{"action": "visual_rename_called_input", "formula": src, "section": target, "input": "n", "new": "reading",
			"expected_bundle": visualBundleIdentity(src), "expected_entry_plan": describe(src, "")["hash"],
			"expected_definition_plan": describe(src, target)["hash"]}
	}
	before := describe(raw, target)
	req := makeRequest(raw)
	got := sendVisualIterateRequest(t, wb, "authoring", origin, req, 200)
	want := strings.Replace(raw, "formula report; input n:int64; output reading=$inputs.n;", "formula report; input reading:int64; output reading=$inputs.reading;", 1)
	want = strings.Replace(want, "1.0.0(n=9223372036854775807)", "1.0.0(reading=9223372036854775807)", 1)
	want = strings.Replace(want, "1.0.0(n=$inputs.n)", "1.0.0(reading=$inputs.n)", 1)
	var spans [][2]int
	for _, pair := range got["spans"].([]any) {
		span := pair.([]any)
		spans = append(spans, [2]int{int(span[0].(int64)), int(span[1].(int64))})
	}
	if actual, ok := replaceCalledInputSites(raw, "n", "reading", spans); !ok || actual != want || len(spans) != 4 ||
		got["caller_count"] != int64(2) || got["entry_plan_sha256"] != describe(want, "")["hash"] ||
		got["hash"] != describe(want, target)["hash"] || describe(raw, alt)["hash"] != describe(want, alt)["hash"] ||
		len(before["called_input_rename"].(al.Inputs)["n"].([]any)) != 4 {
		t.Fatal("wrong lexical edits, offers, or plan pins")
	}
	for _, pin := range []string{"expected_bundle", "expected_entry_plan", "expected_definition_plan"} {
		bad := maps.Clone(req)
		bad[pin] = strings.Repeat("0", 64)
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	}
	mixed := strings.Replace(raw, "else local.report@1.0.0", "else local.report@2.0.0", 1)
	if describe(mixed, target)["called_input_rename"] != nil {
		t.Fatal("mixed-target shared syntax must not offer an edit")
	}
	sendVisualIterateRequest(t, wb, "authoring", origin, makeRequest(mixed), 422)
	sendVisualIterateRequest(t, wb, "authoring", "http://127.0.0.1:7072", req, 403)
}

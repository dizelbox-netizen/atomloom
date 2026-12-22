package studio

import (
	"maps"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestVisualRemoveUnusedDefinitionExact(t *testing.T) {
	const origin = "http://127.0.0.1:7071"
	const unused = "local.unused@1.0.0"
	const protected = "local.protected@1.0.0"
	const used = "local.used@1.0.0"
	const declaration = "def # comment within declaration\r\n local.unused@1.0.0 { loom 1; formula unused; output flag=false; }"
	const raw = "loom bundle 1;\r\n# Café: def local.unused outside\r\n" + declaration + "\r\n" +
		"# This neighbour comment must stay.\r\n" +
		"def local.protected@1.0.0 { loom 1; formula protected; output flag=false; }\r\n" +
		"def local.used@1.0.0 { loom 1; formula used; output flag=true; }\r\n" +
		"def local.orphan@1.0.0 { loom 1; formula orphan; if choose when true then local.used@1.0.0 else local.protected@1.0.0(); output out=$steps.choose; }\r\n" +
		"entry { loom 1; formula root; let choose=local.used@1.0.0(); output out=$steps.choose; }\r\n"
	var registry al.Registry
	wb := &local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	describe := func(src, section string) al.Inputs {
		t.Helper()
		return sendVisualIterateRequest(t, wb, "authoring", origin, al.Inputs{"action": "visual_describe", "formula": src, "section": section}, 200)
	}
	root, selected := describe(raw, ""), describe(raw, unused)
	span, ok := selected["unused_definition_span"].(al.Inputs)
	start := strings.Index(raw, declaration)
	end := start + len(declaration)
	if !ok || span["start"] != int64(start) || span["end"] != int64(end) ||
		describe(raw, protected)["unused_definition_span"] != nil || describe(raw, used)["unused_definition_span"] != nil {
		t.Fatal("wrong parsed range or failure to consider an incoming call")
	}
	body := al.Inputs{"action": "visual_remove_unused_definition", "formula": raw, "section": unused,
		"expected_bundle": visualBundleIdentity(raw), "expected_entry_plan": root["hash"], "expected_definition_plan": selected["hash"]}
	got := sendVisualIterateRequest(t, wb, "authoring", origin, body, 200)
	if len(got) != 3 || got["start"] != int64(start) || got["end"] != int64(end) || got["entry_plan_sha256"] != root["hash"] {
		t.Fatal("wrong compile-only removal receipt")
	}
	want := strings.Replace(raw, declaration, "", 1)
	if raw[:start]+raw[end:] != want || describe(want, "")["hash"] != root["hash"] ||
		describe(want, protected)["hash"] != describe(raw, protected)["hash"] {
		t.Fatal("removing exact span should leave all surviving semantics")
	}
	for _, key := range []string{"expected_bundle", "expected_entry_plan", "expected_definition_plan"} {
		bad := maps.Clone(body)
		bad[key] = strings.Repeat("0", 64)
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	}
	for _, peer := range []string{protected, used} {
		bad := maps.Clone(body)
		bad["section"] = peer
		bad["expected_definition_plan"] = describe(raw, peer)["hash"]
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	}
	sendVisualIterateRequest(t, wb, "authoring", "http://127.0.0.1:7072", body, 403)
}

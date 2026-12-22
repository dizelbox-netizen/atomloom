package studio

import (
	"context"
	"maps"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestVisualSwitchLocalCallExact(t *testing.T) {
	var registry al.Registry
	var calls atomic.Int64
	err := registry.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.int", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			return in["n"], nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	const origin = "http://127.0.0.1:7071"
	const old = "local.bound@1.0.0"
	const next = "local.bound@2.0.0"
	const otherType = "local.bound@3.0.0"
	const otherName = "local.alternate@1.0.0"
	const source = "loom bundle 1;\r\n" +
		"def local.bound@1.0.0 { loom 1; formula first_version; input n:int64; let cap=fixture.int@1.0.0(n=9223372036854775807); output cap=$steps.cap; }\r\n" +
		"def local.bound@2.0.0 { loom 1; formula second_version; input n:int64; let cap=fixture.int@1.0.0(n=-9223372036854775808); output cap=$steps.cap; }\r\n" +
		"def local.bound@3.0.0 { loom 1; formula wrong_output; input n:int64; output cap=\"not an int64\"; }\r\n" +
		"def local.alternate@1.0.0 { loom 1; formula other_name; input n:int64; output cap=$inputs.n; }\r\n" +
		"entry { loom 1; formula report; input n:int64;\r\n" +
		"let sibling = local.bound@1.0.0(n=$inputs.n);\r\n" +
		"let chosen = # comment: local.bound@1.0.0\r\n\tlocal.bound@1.0.0 (n=$inputs.n) after sibling;\r\n" +
		"output chosen=$steps.chosen; output sibling=$steps.sibling; output marker=\"local.bound@1.0.0\"; }\r\n"
	wb := &local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	describe := func(src, section string) al.Inputs {
		t.Helper()
		return sendVisualIterateRequest(t, wb, "authoring", origin, al.Inputs{"action": "visual_describe", "formula": src, "section": section}, 200)
	}
	info := describe(source, "")
	if info["switch_local_bundle_sha256"] != visualBundleIdentity(source) {
		t.Fatal("missing exact raw entry metadata")
	}
	count := 0
	for _, raw := range info["statements"].([]any) {
		row := raw.(al.Inputs)
		if row["role"] != "step" {
			if row["local_versions"] != nil {
				t.Fatal("offers on a non-step row")
			}
			continue
		}
		if row["name"] == "chosen" || row["name"] == "sibling" {
			values, ok := row["local_versions"].([]any)
			if !ok || len(values) != 1 || values[0] != next {
				t.Fatal("wrong compatible choices")
			}
			count++
		}
	}
	if count != 2 || describe(source, old)["switch_local_bundle_sha256"] != nil {
		t.Fatal("switch should expose only current entry calls")
	}
	body := al.Inputs{"action": "visual_switch_local_call", "formula": source, "expected_bundle": info["switch_local_bundle_sha256"],
		"expected_plan": info["hash"], "step": "chosen", "expected_operation": old, "operation": next}
	draft := sendVisualIterateRequest(t, wb, "authoring", origin, body, 200)
	want := strings.Replace(source, "\tlocal.bound@1.0.0 (", "\tlocal.bound@2.0.0 (", 1)
	if len(draft) != 2 || draft["formula"] != want || draft["hash"] == info["hash"] {
		t.Fatal("edit must replace only selected token and recompile")
	}
	for k, val := range map[string]string{"operation": otherType, "expected_plan": strings.Repeat("0", 64),
		"expected_bundle": strings.Repeat("0", 64), "expected_operation": next, "step": "fake"} {
		bad := maps.Clone(body)
		bad[k] = val
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	}
	mismatch := maps.Clone(body)
	mismatch["operation"] = otherName
	sendVisualIterateRequest(t, wb, "authoring", origin, mismatch, 422)
	sendVisualIterateRequest(t, wb, "authoring", "http://127.0.0.1:7072", body, 403)
	if calls.Load() != 0 {
		t.Fatal("inspection or replacement executed a handler")
	}
	// Explicit test-only execution; second call remains the old version.
	p, err := textdsl.CompileWorkflowDocument([]byte(want), al.Compiler{Atoms: wb.snapshot})
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Execute(t.Context(), al.Inputs{"n": int64(0)}, al.Limits{})
	if err != nil || calls.Load() != 2 || out["chosen"].(al.Inputs)["cap"] != int64(-9223372036854775808) ||
		out["sibling"].(al.Inputs)["cap"] != int64(9223372036854775807) {
		t.Fatalf("wrong exact signed-boundary result: %v", err)
	}
}

func TestVisualSwitchLocalCallNamedSection(t *testing.T) {
	const origin = "http://127.0.0.1:7071"
	const caller = "local.caller@1.0.0"
	const sibling = "local.sibling@1.0.0"
	const old = "local.limit@1.0.0"
	const next = "local.limit@2.0.0"
	const source = "loom bundle 1;\r\n" +
		"def local.limit@1.0.0 { loom 1; formula first; output cap=9223372036854775807; }\r\n" +
		"def local.limit@2.0.0 { loom 1; formula second; output cap=-9223372036854775808; }\r\n" +
		"def local.caller@1.0.0 { loom 1; formula chosen_caller;\r\nlet chosen = # local.limit@1.0.0\r\n\tlocal.limit@1.0.0(); output result=$steps.chosen; }\r\n" +
		"def local.sibling@1.0.0 { loom 1; formula sibling_caller; let chosen=local.limit@1.0.0(); output result=$steps.chosen; }\r\n" +
		"entry { loom 1; formula root_report; let call=local.caller@1.0.0(); let ref=local.sibling@1.0.0(); output call=$steps.call; output ref=$steps.ref; }\r\n"
	var registry al.Registry
	wb := &local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	describe := func(src, section string) al.Inputs {
		t.Helper()
		return sendVisualIterateRequest(t, wb, "authoring", origin, al.Inputs{"action": "visual_describe", "formula": src, "section": section}, 200)
	}
	entry, named, other := describe(source, ""), describe(source, caller), describe(source, sibling)
	if entry["switch_local_entry_plan_sha256"] != nil ||
		named["switch_local_entry_plan_sha256"] != entry["hash"] || named["switch_local_bundle_sha256"] != visualBundleIdentity(source) ||
		named["hash"] == entry["hash"] || named["hash"] == other["hash"] {
		t.Fatal("root or selected section metadata not independently bound")
	}
	body := al.Inputs{"action": "visual_switch_local_call", "formula": source, "expected_bundle": named["switch_local_bundle_sha256"],
		"expected_entry_plan": entry["hash"], "expected_plan": named["hash"], "section": caller, "step": "chosen", "expected_operation": old, "operation": next}
	for key, value := range map[string]string{"expected_bundle": strings.Repeat("0", 64), "expected_entry_plan": strings.Repeat("0", 64),
		"expected_plan": strings.Repeat("0", 64), "section": sibling, "step": "call"} {
		bad := maps.Clone(body)
		bad[key] = value
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	}
	for _, key := range []string{"section", "expected_entry_plan"} {
		bad := maps.Clone(body)
		delete(bad, key)
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 400)
	}
	beforeHash := other["hash"]
	got := sendVisualIterateRequest(t, wb, "authoring", origin, body, 200)
	want := strings.Replace(source, "\tlocal.limit@1.0.0();", "\tlocal.limit@2.0.0();", 1)
	if got["formula"] != want || got["hash"] == named["hash"] || len(got) != 2 ||
		got["hash"] != describe(want, caller)["hash"] || describe(want, sibling)["hash"] != beforeHash ||
		describe(want, "")["hash"] == entry["hash"] {
		t.Fatal("not an exact one-section remap with selected plan receipt")
	}
	p, err := textdsl.CompileWorkflowDocument([]byte(want), al.Compiler{Atoms: wb.snapshot})
	if err != nil {
		t.Fatal(err)
	}
	result, err := p.Execute(t.Context(), al.Inputs{}, al.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if result["call"].(al.Inputs)["result"].(al.Inputs)["cap"] != int64(-9223372036854775808) ||
		result["ref"].(al.Inputs)["result"].(al.Inputs)["cap"] != int64(9223372036854775807) {
		t.Fatal("wrong isolated nested result")
	}
}

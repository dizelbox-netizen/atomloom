package studio

import (
	"maps"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestVisualEditNamedScalarExact(t *testing.T) {
	const origin = "http://127.0.0.1:7071"
	const key = "local.review@1.0.0"
	const old = "-9223372036854775808"
	const next = "9223372036854775807"
	const beforeArg = "b= # keep -9223372036854775808\r\n\t" + old
	const afterArg = "b= # keep -9223372036854775808\r\n\t" + next
	const raw = "loom bundle 1;\r\n# café: " + old + "\r\n" +
		"def local.identity@1.0.0 { loom 1; formula identity; input b:bool; output value=$inputs.b; }\r\n" +
		"def local.review@1.0.0 { loom 1; formula review; input n:int64; " +
		"let check=logic.greater@1.0.0(a=$inputs.n," + beforeArg + "); " +
		"if choice when $steps.check then local.identity@1.0.0 else local.identity@1.0.0(b=$steps.check); " +
		"let note=text.trim@1.0.0(text=\" " + old + " \") after choice; output result=$steps.choice; }\r\n" +
		"def local.dormant@1.0.0 { loom 1; formula dormant; output value=" + old + "; }\r\n" +
		"entry { loom 1; formula root; input n:int64; let review=local.review@1.0.0(n=$inputs.n); output result=$steps.review; }"
	var registry al.Registry
	if e := std.Register(&registry); e != nil {
		t.Fatal(e)
	}
	wb := &local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	describe := func(src, section string) al.Inputs {
		t.Helper()
		return sendVisualIterateRequest(t, wb, "authoring", origin, al.Inputs{"action": "visual_describe", "formula": src, "section": section}, 200)
	}
	root, before := describe(raw, ""), describe(raw, key)
	offers := before["named_scalar_ports"].(al.Inputs)
	check := offers["check"].(al.Inputs)
	if len(check) != 1 || offers["choice"] != nil || offers["note"].(al.Inputs)["text"].(al.Inputs)["kind"] != "string" {
		t.Fatal("not exact scalar eligibility")
	}
	token := check["b"].(al.Inputs)
	span := token["span"].([]any)
	start := strings.Index(raw, beforeArg) + strings.LastIndex(beforeArg, old)
	end := start + len(old)
	if token["kind"] != "int64" || span[0] != int64(start) || span[1] != int64(end) {
		t.Fatal("wrong scalar span")
	}
	req := al.Inputs{"action": "visual_edit_named_scalar", "formula": raw, "section": key, "step": "check", "port": "b", "literal": next,
		"expected_bundle": visualBundleIdentity(raw), "expected_entry_plan": root["hash"], "expected_definition_plan": before["hash"]}
	reply := sendVisualIterateRequest(t, wb, "authoring", origin, req, 200)
	want := strings.Replace(raw, beforeArg, afterArg, 1)
	returned := reply["span"].([]any)
	if len(reply) != 3 || returned[0] != int64(start) || returned[1] != int64(end) || raw[:start]+next+raw[end:] != want ||
		reply["hash"] != describe(want, key)["hash"] || reply["entry_plan_sha256"] != describe(want, "")["hash"] ||
		describe(want, "local.dormant@1.0.0")["hash"] != describe(raw, "local.dormant@1.0.0")["hash"] {
		t.Fatal("wrong exact edit or plans")
	}
	for _, value := range []string{old, "\"1\"", "9223372036854775808", "-0", "1e0", "1 ", "$inputs.n", "true", "null", "[]", "{}"} {
		bad := maps.Clone(req)
		bad["literal"] = value
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	}
	bad := maps.Clone(req)
	bad["port"] = "a"
	sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	bad = maps.Clone(req)
	bad["step"] = "choice"
	sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	for _, pin := range []string{"expected_bundle", "expected_entry_plan", "expected_definition_plan"} {
		bad := maps.Clone(req)
		bad[pin] = strings.Repeat("0", 64)
		sendVisualIterateRequest(t, wb, "authoring", origin, bad, 422)
	}
	bad = maps.Clone(req)
	bad["literal"] = strings.Repeat("0", visualScalarMaxBytes+1)
	sendVisualIterateRequest(t, wb, "authoring", origin, bad, 413)
	sendVisualIterateRequest(t, wb, "authoring", "http://127.0.0.1:7072", req, 403)
	for _, tc := range []struct {
		s  string
		k  al.Kind
		ok bool
	}{
		{"false", al.Bool, true}, {"null", al.Bool, false}, {"true", al.String, false}, {`" café "`, al.String, true}, {"$", al.String, false},
	} {
		if _, ok := visualScalar(tc.s, tc.k); ok != tc.ok {
			t.Fatal("wrong scalar admission")
		}
	}
}

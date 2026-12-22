package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestVisualIterateLimitPinnedNamedAndEntry(t *testing.T) {
	const selected = "local.chosen@1.0.0"
	const source = "loom bundle 1;\r\n" +
		"def local.round@1.0.0 { loom 1; formula round; input state:object; let done = test.spy@1.0.0(); output state=$inputs.state; output done=$steps.done; }\r\n" +
		"def " + selected + " { loom 1; formula chosen; input state:object; iterate loop limit # число\r\n4 # имя и число 4\r\nthen local.round@1.0.0(state=$inputs.state); output out=$steps.loop; }\r\n" +
		"def local.sibling@1.0.0 { loom 1; formula sibling; input state:object; iterate loop limit 4 then local.round@1.0.0(state=$inputs.state); output out=$steps.loop; }\r\n" +
		"entry { loom 1; formula entry; input state:object; iterate loop limit 4 # только вход\r\nthen local.round@1.0.0(state=$inputs.state); output out=$steps.loop; }"
	calls := 0
	reg := std.Registry()
	for _, name := range []string{"test.spy", "test.read"} {
		d := al.Spec{Name: name, Version: "1.0.0", Inputs: al.Ports{}, Output: al.Bool, Effect: al.Pure}
		if name == "test.read" {
			d.Effect = al.Read
			d.Capabilities = []string{"read.fixture"}
		}
		if e := reg.Register(al.Func{Descriptor: d, Apply: func(context.Context, al.Inputs) (any, error) { calls++; return false, nil }}); e != nil {
			t.Fatal(e)
		}
	}
	wb := local{snapshot: reg.Snapshot(), slots: make(chan struct{}, 1)}
	describe := func(src, section string) al.Inputs {
		t.Helper()
		return sendVisualIterateRequest(t, &wb, "authoring", "", al.Inputs{"action": "visual_describe", "formula": src, "section": section}, 200)
	}
	for _, section := range []string{"", selected} {
		describeView := describe(source, section)
		pin := describeView["hash"].(string)
		srcPin := visualBundleIdentity(source)
		if describeView["iterate_source_sha256"] != srcPin || calls != 0 {
			t.Fatal("wrong advertised binding")
		}
		request := func() al.Inputs {
			m := al.Inputs{"action": "visual_set_iterate_limit", "formula": source, "step": "loop",
				"expected_source": srcPin, "expected_plan": pin, "limit": int64(64)}
			if section != "" {
				m["section"] = section
			}
			return m
		}
		changed := sendVisualIterateRequest(t, &wb, "authoring", "http://127.0.0.1:7071", request(), 200)
		needle := "4 # только вход"
		if section != "" {
			needle = "4 # имя и число"
		}
		expected := strings.Replace(source, needle, "6"+needle, 1)
		if len(changed) != 2 || changed["formula"] != expected || changed["hash"] == pin || calls != 0 {
			t.Fatal("edit changed unrelated bytes or dispatched")
		}
		if info := describe(expected, section); info["hash"] != changed["hash"] || info["iterate_source_sha256"] != visualBundleIdentity(expected) || calls != 0 {
			t.Fatal("new pins not verified")
		}
		for _, name := range []string{"foreign-origin", "wrong-source", "format-only-stale", "wrong-plan", "wrong-step", "over-cap", "no-op", "bad-limit", "extra", "effect"} {
			m := request()
			status, origin := 422, ""
			switch name {
			case "foreign-origin":
				status, origin = 403, "http://foreign.test"
			case "wrong-source":
				m["expected_source"] = strings.Repeat("0", 64)
			case "format-only-stale":
				m["formula"] = strings.Replace(source, "formula sibling;", "formula sibling; ", 1)
			case "wrong-plan":
				m["expected_plan"] = strings.Repeat("0", 64)
			case "wrong-step":
				m["step"] = "absent"
			case "over-cap":
				m["limit"], status = int64(65), 400
			case "no-op":
				m["limit"] = int64(4)
			case "bad-limit":
				m["limit"], status = "64", 400
			case "extra":
				m["sample"], status = al.Inputs{}, 400
			case "effect":
				src := strings.Replace(source, "input state:object; iterate loop limit 4 then", "input state:object; let external = test.read@1.0.0(); iterate loop limit 4 then", 1)
				m["formula"], m["expected_source"] = src, visualBundleIdentity(src)
			}
			response := sendVisualIterateRequest(t, &wb, "authoring", origin, m, status)
			if _, has := response["formula"]; has || calls != 0 {
				t.Fatalf("%s leaked edit or dispatched", name)
			}
		}
	}
}

func TestVisualIterateLimitRealReadinessExplicitPreview(t *testing.T) {
	raw, e := os.ReadFile("../examples/alternate-document-readiness/flow.loom")
	if e != nil {
		t.Fatal(e)
	}
	input, e := os.ReadFile("../examples/alternate-document-readiness/input.json")
	if e != nil {
		t.Fatal(e)
	}
	source := string(raw)
	wb := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	d := sendVisualIterateRequest(t, &wb, "authoring", "", al.Inputs{"formula": source, "action": "visual_describe", "section": ""}, 200)
	changed := sendVisualIterateRequest(t, &wb, "authoring", "", al.Inputs{"action": "visual_set_iterate_limit",
		"formula": source, "step": "saturate", "expected_source": d["iterate_source_sha256"], "expected_plan": d["hash"], "limit": int64(2)}, 200)
	if len(changed) != 2 || changed["formula"] != strings.Replace(source, "iterate saturate limit 4", "iterate saturate limit 2", 1) {
		t.Fatal("unexpected readiness source")
	}
	for _, check := range []struct {
		formula   any
		rounds    int64
		saturated bool
		count     int
	}{
		{source, 4, true, 5}, {changed["formula"], 2, false, 4},
	} {
		reply := sendVisualIterateRequest(t, &wb, "preview", "", al.Inputs{"formula": check.formula, "execute": true, "inputs": string(input)}, 200)
		data, e := al.Decode([]byte(reply["outputs"].(string)))
		if e != nil {
			t.Fatal(e)
		}
		out := data.(al.Inputs)
		if out["rounds"] != check.rounds || out["saturated"] != check.saturated || len(out["known"].([]any)) != check.count {
			t.Fatal("wrong post-edit manual preview")
		}
	}
}

func sendVisualIterateRequest(t *testing.T, wb *local, endpoint, origin string, body al.Inputs, want int) al.Inputs {
	t.Helper()
	b, e := json.Marshal(body)
	if e != nil {
		t.Fatal(e)
	}
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/"+endpoint, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	wb.ServeHTTP(rec, req)
	if rec.Code != want {
		t.Fatalf("%s got %d want %d: %s", endpoint, rec.Code, want, rec.Body.String())
	}
	data, e := al.Decode(rec.Body.Bytes())
	if e != nil {
		t.Fatal(e)
	}
	return data.(al.Inputs)
}

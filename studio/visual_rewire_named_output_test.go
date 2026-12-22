package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioRewireNamedOutputParallelExactSpan(t *testing.T) {
	const chosen = "local.chosen@1.0.0"
	const other = "local.other@1.0.0"
	const old = "$steps.first # retain $steps.second in comment"
	const next = "$steps.second # retain $steps.second in comment"
	const source = "loom bundle 1;\r\ndef " + chosen + ` {
	loom 1;
	formula chosen;
	let first = text.trim@1.0.0(text = " one ");
	let second = text.trim@1.0.0(text = " two ");
	let wrong = integer.add@1.0.0(left = 1, right = 2);
	output value = ` + old + `
	  ;
	}
	def ` + other + ` { loom 1; formula other; let first = fixture.spy@1.0.0(); output value = $steps.first; }
	entry {
	loom 1;
	formula entry;
	parallel both workers 2 first ` + chosen + ` case sibling = ` + other + `();
	output result = $steps.both;
	}`
	var spy atomic.Int32
	r := std.Registry()
	if e := r.Register(al.Func{Descriptor: al.Spec{Name: "fixture.spy", Version: "1.0.0", Inputs: al.Ports{}, Output: al.Int, Effect: al.Pure},
		Apply: func(context.Context, al.Inputs) (any, error) { spy.Add(1); return int64(9223372036854775807), nil },
	}); e != nil {
		t.Fatal(e)
	}
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	post := func(path string, body al.Inputs, want int) al.Inputs {
		t.Helper()
		raw, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://127.0.0.1:7071")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("got %d want %d, %s", w.Code, want, w.Body.String())
		}
		data, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		return data.(al.Inputs)
	}
	const author = "/api/authoring"
	describe := func(section string) al.Inputs {
		return post(author, al.Inputs{"action": "visual_describe", "formula": source, "section": section}, 200)
	}
	spec := describe(chosen)
	sibling := describe(other)
	if spec["rewire_output_bundle_sha256"] != visualBundleIdentity(source) || sibling["rewire_output_bundle_sha256"] != nil {
		t.Fatal("bad eligibility")
	}
	outputRef := func(described al.Inputs) any {
		t.Helper()
		for _, value := range described["statements"].([]any) {
			row := value.(al.Inputs)
			if row["role"] == "output" && row["name"] == "value" {
				return row["output_ref"]
			}
		}
		t.Fatal("missing value output")
		return nil
	}
	if outputRef(spec) != "$steps.first" || outputRef(sibling) != nil {
		t.Fatal("incorrect current output metadata")
	}
	makeRequest := func() al.Inputs {
		return al.Inputs{"action": "visual_rewire_output", "formula": source, "section": chosen,
			"expected_bundle": spec["rewire_output_bundle_sha256"], "expected_plan": spec["hash"], "output": "value", "ref": "$steps.second"}
	}
	for k, v := range map[string]string{"ref": "$steps.first", "output": "missing", "section": other,
		"expected_plan": strings.Repeat("0", 64), "formula": source + " # cosmetic"} {
		bad := makeRequest()
		bad[k] = v
		post(author, bad, 422)
	}
	for _, ref := range []string{"$steps.wrong", "$steps.both", "$inputs.unknown"} {
		bad := makeRequest()
		bad["ref"] = ref
		post(author, bad, 422)
	}
	reply := post(author, makeRequest(), 200)
	edited := strings.Replace(source, old, next, 1)
	if len(reply) != 2 || reply["formula"] != edited || reply["hash"] == spec["hash"] || spy.Load() != 0 {
		t.Fatalf("unexpected edit or early dispatch: %d", spy.Load())
	}
	changedDescription := post(author, al.Inputs{"action": "visual_describe", "formula": edited, "section": chosen}, 200)
	if outputRef(changedDescription) != "$steps.second" || changedDescription["rewire_output_bundle_sha256"] != visualBundleIdentity(edited) {
		t.Fatal("edited output metadata did not change")
	}
	// Explicit test-only evaluation compares the entire parallel result.
	for _, tc := range []struct{ formula, label string }{{source, "one"}, {edited, "two"}} {
		res := post("/api/preview", al.Inputs{"formula": tc.formula, "inputs": "{}", "execute": true}, 200)
		decoded, e := al.Decode([]byte(res["outputs"].(string)))
		if e != nil {
			t.Fatal(e)
		}
		want := al.Inputs{"result": al.Inputs{"main": al.Inputs{"value": tc.label},
			"sibling": al.Inputs{"value": int64(9223372036854775807)}}}
		if !reflect.DeepEqual(decoded, want) {
			t.Fatal(decoded)
		}
	}
	if spy.Load() != 2 {
		t.Fatal("only explicit previews may dispatch")
	}
}

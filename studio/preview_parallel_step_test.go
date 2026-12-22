package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestStudioParallelStepDetailExactRole(t *testing.T) {
	var r al.Registry
	var calls atomic.Int32
	for _, name := range []string{"echo", "fail"} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: "test." + name, Version: "1.0.0", Inputs: al.Ports{"in": al.Int}, Output: al.Int, Effect: al.Pure},
			Apply: func(_ context.Context, in al.Inputs) (any, error) {
				calls.Add(1)
				if name == "fail" {
					return nil, al.Reject(al.Invalid)
				}
				return in["in"], nil
			}}); e != nil {
			t.Fatal(e)
		}
	}
	const first = "local.first@1.0.0"
	const second = "local.second@1.0.0"
	const bad = "local.bad@1.0.0"
	const source = `loom bundle 1;
 def local.first@1.0.0 { loom 1; formula first; let hit = test.echo@1.0.0(in=-9223372036854775808); output value=$steps.hit; }
 def local.second@1.0.0 { loom 1; formula second; let hit = test.echo@1.0.0(in=9223372036854775807); output value=$steps.hit; }
 def local.bad@1.0.0 { loom 1; formula bad; let hit = test.fail@1.0.0(in=0); output value=$steps.hit; }
 entry { loom 1; formula root; parallel fan workers 4 first local.first@1.0.0 case alpha = local.second@1.0.0 case beta = local.second@1.0.0(); output result=$steps.fan; }`
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	makeRequest := func(s, section string, role any) al.Inputs {
		t.Helper()
		p, e := wb.compileOneStepEntryBundle(s)
		if e != nil {
			t.Fatal(e)
		}
		detail := al.Inputs{"call_id": "fan", "section": section, "id": "hit", "expected_bundle": visualBundleIdentity(s), "expected_plan": p.Hash()}
		if role != nil {
			detail["role"] = role
		}
		return al.Inputs{"formula": s, "inputs": "{}", "execute": true, "nested_step_detail": detail}
	}
	post := func(m al.Inputs, want int) al.Inputs {
		t.Helper()
		raw, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		q := httptest.NewRequest("POST", "http://127.0.0.1:7071/api/preview", bytes.NewReader(raw))
		q.Header.Set("Content-Type", "application/json")
		q.Header.Set("Origin", "http://127.0.0.1:7071")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, q)
		v, e := al.Decode(w.Body.Bytes())
		if w.Code != want || e != nil {
			t.Fatalf("%d vs %d: %s", w.Code, want, w.Body.String())
		}
		reply := v.(al.Inputs)
		if len(reply) != 1 || (want != 200 && reply["nested_step_detail"] != nil) {
			t.Fatal(reply)
		}
		return reply
	}
	for _, tc := range []struct {
		section string
		role    any
		code    int
	}{
		{first, nil, 422}, {first, "alpha", 422}, {second, "main", 422}, {second, "missing", 422},
		{second, "call", 400}, {second, "alpha.hit", 400}, {second, int64(1), 400},
	} {
		post(makeRequest(source, tc.section, tc.role), tc.code)
	}
	ordinary := strings.Replace(source, "parallel fan workers 4 first local.first@1.0.0 case alpha = local.second@1.0.0 case beta = local.second@1.0.0()", "let fan = local.first@1.0.0()", 1)
	post(makeRequest(ordinary, first, "main"), 422)
	many := strings.Replace(source, "case beta = local.second@1.0.0()", "case beta = local.second@1.0.0 case c = local.second@1.0.0 case d = local.second@1.0.0 case e = local.second@1.0.0 case f = local.second@1.0.0 case g = local.second@1.0.0 case h = local.second@1.0.0()", 1)
	fail := post(makeRequest(many, first, "main"), 422)
	if fail["error"].(al.Inputs)["code"] != "limit" || calls.Load() != 0 {
		t.Fatal(fail, calls.Load())
	}
	for _, tc := range []struct{ section, role, value string }{
		{first, "main", "-9223372036854775808"}, {second, "alpha", "9223372036854775807"}, {second, "beta", "9223372036854775807"},
	} {
		before := calls.Load()
		result := post(makeRequest(source, tc.section, tc.role), 200)
		want := al.Inputs{"nested_step_detail": al.Inputs{"call_id": "fan", "section": tc.section, "role": tc.role, "id": "hit",
			"args": al.Inputs{"status": "shown", "json": `{"in":` + tc.value + `}`}, "result": al.Inputs{"status": "shown", "json": tc.value}}}
		if !reflect.DeepEqual(result, want) || calls.Load() != before+3 {
			t.Fatal(result, calls.Load())
		}
	}
	late := strings.Replace(source, "case beta = local.second@1.0.0()", "case beta = local.second@1.0.0 case zzz = "+bad+"()", 1)
	post(makeRequest(late, first, "main"), 422)
	if calls.Load() != 13 {
		t.Fatal("late sibling did not run after selection", calls.Load())
	}
	out := post(makeRequest(ordinary, first, nil), 200)["nested_step_detail"].(al.Inputs)
	if len(out) != 5 || out["role"] != nil || calls.Load() != 14 {
		t.Fatal("ordinary response changed", out, calls.Load())
	}
}

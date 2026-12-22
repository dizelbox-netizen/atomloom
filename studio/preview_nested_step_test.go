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

func TestStudioNestedStepDetailExactSingleRootRun(t *testing.T) {
	var r al.Registry
	var calls atomic.Int32
	var cancelOnSecond context.CancelFunc
	requestContext := t.Context()
	origin := "http://127.0.0.1:7071"
	for _, f := range []al.Func{
		{Descriptor: al.Spec{Name: "test.echo", Version: "1.0.0", Inputs: al.Ports{"in": al.Int}, Output: al.Int, Effect: al.Pure},
			Apply: func(_ context.Context, in al.Inputs) (any, error) {
				calls.Add(1)
				if cancelOnSecond != nil && in["in"] == int64(9223372036854775807) {
					cancelOnSecond()
				}
				return in["in"], nil
			}},
		{Descriptor: al.Spec{Name: "test.large", Version: "1.0.0", Inputs: al.Ports{"in": al.String}, Output: al.String, Effect: al.Pure},
			Apply: func(_ context.Context, in al.Inputs) (any, error) { calls.Add(1); return in["in"], nil }},
		{Descriptor: al.Spec{Name: "test.fail", Version: "1.0.0", Inputs: al.Ports{}, Output: al.Int, Effect: al.Pure},
			Apply: func(context.Context, al.Inputs) (any, error) { calls.Add(1); return nil, al.Reject(al.Invalid) }},
	} {
		if e := r.Register(f); e != nil {
			t.Fatal(e)
		}
	}
	const child = "local.child@1.0.0"
	const source = `loom bundle 1;
 def local.child@1.0.0 {
   loom 1; formula inner; input n:int64; let echo = test.echo@1.0.0(in=$inputs.n); output n = $steps.echo;
 }
 entry {
   loom 1; formula outer; let a = local.child@1.0.0(n=-9223372036854775808);
   let b = local.child@1.0.0(n=9223372036854775807);
   output left = $steps.a; output right = $steps.b;
 }`
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	makeRequest := func(source, inputs, call, section, id string) al.Inputs {
		t.Helper()
		p, e := wb.compileOneStepEntryBundle(source)
		if e != nil {
			t.Fatal(e)
		}
		return al.Inputs{"formula": source, "inputs": inputs, "execute": true, "nested_step_detail": al.Inputs{
			"call_id": call, "section": section, "id": id, "expected_plan": p.Hash(), "expected_bundle": visualBundleIdentity(source),
		}}
	}
	post := func(m al.Inputs, want int) al.Inputs {
		t.Helper()
		raw, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest("POST", "http://127.0.0.1:7071/api/preview", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		req = req.WithContext(requestContext)
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		v, e := al.Decode(w.Body.Bytes())
		if w.Code != want || e != nil {
			t.Fatal(w.Code, w.Body.String(), e)
		}
		reply := v.(al.Inputs)
		if want != 200 && (reply["nested_step_detail"] != nil || len(reply) != 1) {
			t.Fatal("failure leaked values")
		}
		return reply
	}
	for k, v := range map[string]string{"call_id": "missing", "section": "local.other@1.0.0", "id": "missing", "expected_plan": strings.Repeat("0", 64), "expected_bundle": strings.Repeat("0", 64)} {
		m := makeRequest(source, "{}", "a", child, "echo")
		m["nested_step_detail"].(al.Inputs)[k] = v
		post(m, 422)
	}
	origin = "http://127.0.0.1:7072"
	post(makeRequest(source, "{}", "a", child, "echo"), 403)
	origin = "http://127.0.0.1:7071"
	if calls.Load() != 0 {
		t.Fatal("preflight dispatched")
	}
	for _, p := range []struct{ call, n string }{{"a", "-9223372036854775808"}, {"b", "9223372036854775807"}} {
		before := calls.Load()
		result := post(makeRequest(source, "{}", p.call, child, "echo"), 200)
		want := al.Inputs{"nested_step_detail": al.Inputs{"call_id": p.call, "section": child, "id": "echo",
			"args": al.Inputs{"status": "shown", "json": `{"in":` + p.n + `}`}, "result": al.Inputs{"status": "shown", "json": p.n}}}
		if !reflect.DeepEqual(result, want) || calls.Load() != before+2 {
			t.Fatal(result, calls.Load())
		}
	}
	late := strings.Replace(source, "output left =", "let z = test.fail@1.0.0() after b; output left =", 1)
	post(makeRequest(late, "{}", "a", child, "echo"), 422)
	if calls.Load() != 7 {
		t.Fatal("unexpected late failure dispatch count", calls.Load())
	}
	const large = `loom bundle 1;
 def local.child@1.0.0 { loom 1; formula inner; input n:string; let inspect = test.large@1.0.0(in=$inputs.n); output result = $steps.inspect; }
 entry { loom 1; formula outer; input n:string; let a = local.child@1.0.0(n=$inputs.n); output result = $steps.a; }`
	payload, _ := json.Marshal(al.Inputs{"n": strings.Repeat("X", 4097)})
	d := post(makeRequest(large, string(payload), "a", child, "inspect"), 200)["nested_step_detail"].(al.Inputs)
	for _, k := range []string{"args", "result"} {
		if !reflect.DeepEqual(d[k], al.Inputs{"status": "too_large"}) {
			t.Fatal(d)
		}
	}
	cancelContext, cancel := context.WithCancel(t.Context())
	defer cancel()
	requestContext, cancelOnSecond = cancelContext, cancel
	before := calls.Load()
	reply := post(makeRequest(source, "{}", "a", child, "echo"), 422)
	if calls.Load() != before+2 || reply["error"].(al.Inputs)["code"] != "canceled" {
		t.Fatal(reply, calls.Load())
	}

}

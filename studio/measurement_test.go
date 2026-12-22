package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestStudioMeasurementIsCountersOnly(t *testing.T) {
	reg := new(al.Registry)
	var calls, forbidden atomic.Int64
	for _, op := range []struct {
		name   string
		effect al.Effect
		apply  func(context.Context, al.Inputs) (any, error)
	}{
		{"fixture.echo", al.Pure, func(_ context.Context, in al.Inputs) (any, error) { calls.Add(1); return in["n"], nil }},
		{"fixture.fail", al.Pure, func(context.Context, al.Inputs) (any, error) { return nil, errors.New("private-source-value") }},
		{"fixture.read", al.Read, func(context.Context, al.Inputs) (any, error) { forbidden.Add(1); return int64(0), nil }},
	} {
		spec := al.Spec{Name: op.name, Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: op.effect}
		if op.effect != al.Pure {
			spec.Capabilities = []string{"fixture.read"}
		}
		if e := reg.Register(al.Func{Descriptor: spec, Apply: op.apply}); e != nil {
			t.Fatal(e)
		}
	}
	wb := &local{snapshot: reg.Snapshot(), slots: make(chan struct{}, 2)}
	post := func(m al.Inputs, site string, status int) al.Inputs {
		t.Helper()
		raw, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest("POST", "http://127.0.0.1/api/measure", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", site)
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("status=%d %s; want %d", w.Code, w.Body.String(), status)
		}
		if strings.Contains(w.Body.String(), "9223372036854775807") ||
			strings.Contains(w.Body.String(), "private-source-value") || strings.Contains(w.Body.String(), "fixture.") ||
			strings.Contains(w.Body.String(), "private_input") || strings.Contains(w.Body.String(), "first_record") {
			t.Fatalf("source or values leaked: %s", w.Body.String())
		}
		v, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		m = v.(al.Inputs)
		if status != 200 && len(m) != 1 {
			t.Fatalf("failed measurement returned partial counters %v", m)
		}
		return m
	}
	makePlan := func(cached bool) string {
		t.Helper()
		f := al.New("measure_fixture", al.Ports{"private_input": al.Int})
		for _, id := range []string{"first_record", "second_record"} {
			args := al.Args{"n": al.Ref("inputs.private_input")}
			if cached {
				f.Outputs[id] = f.Block(id, "fixture.echo@1.0.0", args, al.Control{Op: "cache"})
			} else {
				f.Outputs[id] = f.Add(id, "fixture.echo@1.0.0", args)
			}
		}
		b, e := json.Marshal(f)
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	input := `{"private_input":9223372036854775807}`
	expectedOutput, _ := json.Marshal(al.Inputs{"first_record": int64(math.MaxInt64), "second_record": int64(math.MaxInt64)})
	for _, tc := range []struct {
		cached      bool
		native, hit int64
	}{{false, 2, 0}, {true, 1, 1}, {true, 1, 1}} {
		before := calls.Load()
		got := post(al.Inputs{"formula": makePlan(tc.cached), "inputs": input}, "same-origin", 200)
		want := al.Inputs{"schema": int64(1), "step_budget_used": int64(2), "native_calls": tc.native, "cache_hits": tc.hit, "output_byte_budget_used": 38 + int64(len(expectedOutput))}
		if !reflect.DeepEqual(got, want) || calls.Load()-before != tc.native {
			t.Fatalf("got %v actual %d; want %v", got, calls.Load()-before, want)
		}
	}
	const bundle = `loom bundle 1;
def fixture.wrapper@1.0.0 {
  loom 1;
  formula wrapper;
  input n: int64;
  let innermost = fixture.echo@1.0.0(n = $inputs.n);
  output value = $steps.innermost;
}
entry {
  loom 1;
  formula outer;
  input private_input: int64;
  let hidden = fixture.wrapper@1.0.0(n = $inputs.private_input);
  output result = $steps.hidden;
}
`
	p, isBundle, e := wb.compilePreviewDocument(bundle)
	if e != nil || !isBundle {
		t.Fatalf("fixture did not compile: %v", e)
	}
	portable, e := p.PortableJSON()
	if e != nil {
		t.Fatal(e)
	}
	orig := calls.Load()
	bundleStats := post(al.Inputs{"formula": bundle, "inputs": input}, "same-origin", 200)
	portableStats := post(al.Inputs{"formula": string(portable), "inputs": input}, "same-origin", 200)
	if !reflect.DeepEqual(bundleStats, portableStats) || bundleStats["native_calls"] != int64(1) ||
		bundleStats["step_budget_used"] != int64(2) || calls.Load()-orig != 2 {
		t.Fatalf("mismatched bundle counters: %v vs %v, calls %d", bundleStats, portableStats, calls.Load()-orig)
	}
	baseline := calls.Load()
	get := func(m al.Inputs, site string, status int, code string) {
		t.Helper()
		v := post(m, site, status)
		if v["error"].(al.Inputs)["code"] != code {
			t.Fatal(v)
		}
	}
	get(al.Inputs{"formula": makePlan(true), "inputs": `{"private_input":"private-source-value"}`}, "same-origin", 422, "invalid_input")
	get(al.Inputs{"formula": makePlan(true), "inputs": input, "execute": true}, "same-origin", 400, "invalid_input")
	get(al.Inputs{"formula": makePlan(true), "inputs": input}, "cross-site", 403, "policy_denied")
	get(al.Inputs{"formula": strings.Repeat("x", maxFormula+1), "inputs": input}, "same-origin", 413, "limit")
	get(al.Inputs{"formula": makePlan(true), "inputs": strings.Repeat(" ", maxInputs+1)}, "same-origin", 413, "limit")
	effectful := `{"schema":1,"name":"unsafe","inputs":{"private_input":"int64"},"steps":[{"id":"hidden","use":"fixture.echo@1.0.0","with":{"n":{"ref":"inputs.private_input"},"when":{"value":true}},"control":{"op":"if","cases":{"else":"fixture.read@1.0.0"}}}],"outputs":{"private_label":{"ref":"steps.hidden"}}}`
	get(al.Inputs{"formula": effectful, "inputs": input}, "same-origin", 422, "policy_denied")
	get(al.Inputs{"formula": strings.Replace(bundle, "fixture.echo@1.0.0", "fixture.read@1.0.0", 1), "inputs": input}, "same-origin", 422, "policy_denied")
	if calls.Load() != baseline || forbidden.Load() != 0 {
		t.Fatalf("invalid requests dispatched: %d %d", calls.Load()-baseline, forbidden.Load())
	}
	failsAfterOne := `{"schema":1,"name":"fails","inputs":{"private_input":"int64"},"steps":[{"id":"first_record","use":"fixture.echo@1.0.0","with":{"n":{"ref":"inputs.private_input"}}},{"id":"late","use":"fixture.fail@1.0.0","with":{"n":{"ref":"steps.first_record"}}}],"outputs":{"result":{"ref":"steps.late"}}}`
	get(al.Inputs{"formula": failsAfterOne, "inputs": input}, "same-origin", 422, "failed")
	if calls.Load() != baseline+1 {
		t.Fatalf("partial-result fixture failed to exercise initial call: %d", calls.Load()-baseline)
	}
}

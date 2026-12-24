package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestInspectionWave93Fixture(t *testing.T) {
	load := func(name string) al.Inputs {
		b, e := os.ReadFile("../examples/inspection-wave93/" + name)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	in, want, doc := load("input.json"), load("expected.json"), load("formula.json")
	reg := new(al.Registry)
	if e := registerInspectionWave93(reg); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: reg.Snapshot()}
	for _, v := range doc["steps"].([]any) {
		s := v.(al.Inputs)
		id := s["id"].(string)
		if id == "feasible" {
			continue
		}
		x := al.Inputs{}
		for k, r := range s["with"].(al.Inputs) {
			ref := r.(al.Inputs)["ref"].(string)
			x[k] = in[ref[len("inputs."):]]
		}
		got, e := c.Invoke(t.Context(), s["use"].(string), x, al.Limits{})
		if e != nil {
			t.Fatal(id, e)
		}
		a, e := json.Marshal(got)
		if e != nil {
			t.Fatal(e)
		}
		b, e := json.Marshal(want[id])
		if e != nil || !bytes.Equal(a, b) {
			t.Fatalf("%s got %s want %s", id, a, b)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, e = c.Invoke(ctx, s["use"].(string), x, al.Limits{}); !al.Is(e, al.Canceled) {
			t.Fatal(id, "cancel", e)
		}
	}
}
func TestInspectionWave93Boundaries(t *testing.T) {
	ratio := func(n, d int64) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	invalid := []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{i93Single, al.Inputs{"population": int64(5), "defects": int64(6), "sample": int64(1), "accept_max": int64(0)}},
		{i93Sequential, al.Inputs{"population": int64(5), "defects": int64(1), "stages": []any{al.Inputs{"draw": int64(2), "accept_max": int64(0), "reject_min": int64(2)}}}},
		{i93Invert, al.Inputs{"population": int64(5), "sample": int64(2), "observed": int64(1), "tail": ratio(1, 2)}},
		{i93MinPlan, al.Inputs{"population": int64(5), "good_defects": int64(1), "bad_defects": int64(1), "max_good_reject": ratio(1, 2), "max_bad_accept": ratio(1, 2)}},
		{i93AOQ, al.Inputs{"population": int64(5), "sample": int64(2), "accept_max": int64(3)}},
		{i93Strat, al.Inputs{"strata": []any{al.Inputs{"population": int64(2), "defects": int64(1), "sample": true}}}},
		{i93Alloc, al.Inputs{"strata": []any{al.Inputs{"population": int64(2), "defects": int64(1), "unit_cost": int64(0)}}, "maximum_cost": int64(2), "minimum_detection": ratio(1, 2)}},
		{i93Screen, al.Inputs{"trials": int64(2), "reject_min": int64(3), "defective_prior": ratio(1, 2), "true_positive": ratio(1, 2), "false_positive": ratio(1, 2)}},
		{i93Alarm, al.Inputs{"window": int64(2), "minimum_ones": int64(3), "horizon": int64(3), "p": ratio(1, 2)}},
		{i93EWMA, al.Inputs{"initial": int64(0), "samples": []any{true}, "lower": int64(-1), "upper": int64(1), "alpha": ratio(1, 2)}},
		{i93Policy, al.Inputs{"population": int64(5), "prior": []any{al.Inputs{"defects": int64(1), "weight": int64(1)}, al.Inputs{"defects": int64(1), "weight": int64(1)}}, "good_max": int64(1), "max_draws": int64(1), "draw_cost": int64(1), "bad_accept_cost": int64(1), "good_reject_cost": int64(1)}},
	}
	for i, c := range invalid {
		if _, e := c.f(t.Context(), c.in); !al.Is(e, al.Invalid) {
			t.Fatal(i, e)
		}
	}
	rows := make([]any, 9)
	if _, e := i93Strat(t.Context(), al.Inputs{"strata": rows}); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
	// Exact zero-detection and complete census endpoints.
	p, e := i93Single(t.Context(), al.Inputs{"population": int64(128), "defects": int64(128), "sample": int64(128), "accept_max": int64(128)})
	if e != nil || p.(al.Inputs)["expected_outgoing_defects"] != "0" || p.(al.Inputs)["accept"] != "1" {
		t.Fatal(p, e)
	}
	a, e := i93Alarm(t.Context(), al.Inputs{"window": int64(8), "minimum_ones": int64(8), "horizon": int64(64), "p": ratio(1, 1)})
	if e != nil || a.(al.Inputs)["expected_truncated_ticks"] != "8" {
		t.Fatal(a, e)
	}
}

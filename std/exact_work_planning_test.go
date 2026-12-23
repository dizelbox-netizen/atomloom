package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactWorkPlanning(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-work-planning/" + name)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	x, y := read("input.json"), read("expected.json")
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for _, v := range []struct {
		name, op string
		in       al.Inputs
	}{
		{"tardiness", "optimization.minimum_weighted_tardiness_int@1.0.0", al.Inputs{"jobs": x["weighted"]}},
		{"edf", "optimization.preemptive_deadline_feasibility_int@1.0.0", al.Inputs{"jobs": x["released"]}},
		{"swaps", "optimization.permutation_minimum_swaps_int@1.0.0", al.Inputs{"order": x["order"]}},
		{"reuse", "metrics.reference_reuse_distance_int@1.0.0", al.Inputs{"references": x["references"]}},
		{"shares", "optimization.capped_integer_max_min_shares_int@1.0.0", al.Inputs{"demands": x["demands"], "budget": x["budget"]}},
		{"merges", "optimization.minimum_adjacent_merge_cost_int@1.0.0", al.Inputs{"weights": x["weights"]}},
	} {
		t.Run(v.name, func(t *testing.T) {
			limits := al.Limits{Steps: 2, Bytes: 2 << 20}
			got, e := c.Invoke(t.Context(), v.op, v.in, limits)
			a, ae := json.Marshal(got)
			b, be := json.Marshal(y[v.name])
			if e != nil || ae != nil || be != nil || string(a) != string(b) {
				t.Fatalf("got %s want %s: %v", a, b, e)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := c.Invoke(ctx, v.op, v.in, limits); e == nil || got != nil {
				t.Fatalf("canceled: got %v (%v)", got, e)
			}
		})
	}
}

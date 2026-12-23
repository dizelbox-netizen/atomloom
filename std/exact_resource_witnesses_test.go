package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactResourceWitnesses(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-resource-witnesses/" + name)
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
		{"cover", "optimization.minimum_cost_multicover_int@1.0.0", al.Inputs{"requirements": x["requirements"], "sets": x["sets"]}},
		{"stable", "optimization.stable_ordinal_preferences@1.0.0", al.Inputs{"left": x["left"], "right": x["right"]}},
		{"fuel", "optimization.minimum_refuel_stops_int@1.0.0", al.Inputs{"target": x["target"], "initial": x["initial"], "stations": x["stations"]}},
		{"trace", "metrics.nested_trace_exclusive_ticks_int@1.0.0", al.Inputs{"events": x["events"]}},
		{"assignment", "optimization.bottleneck_perfect_assignment_int@1.0.0", al.Inputs{"matrix": x["matrix"]}},
		{"pruning", "optimization.maximum_fixed_cardinality_tree_pruning_int@1.0.0", al.Inputs{"nodes": x["nodes"], "count": x["count"]}},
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

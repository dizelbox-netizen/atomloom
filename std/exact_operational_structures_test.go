package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactOperationalStructures(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-operational-structures/" + name)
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
		{"dag", "optimization.count_dag_complete_orders@1.0.0", al.Inputs{"node_count": x["node_count"], "arcs": x["arcs"]}},
		{"cache", "metrics.offline_penalty_optimal_cache_int@1.0.0", al.Inputs{"penalties": x["penalties"], "requests": x["requests"], "capacity": x["capacity"]}},
		{"rectangle", "optimization.maximum_signed_grid_rectangle_int@1.0.0", al.Inputs{"grid": x["grid"]}},
		{"sensitivity", "metrics.nearest_rank_delete_one_sensitivity_int@1.0.0", al.Inputs{"values": x["values"], "numerator": x["numerator"], "denominator": x["denominator"]}},
		{"live", "optimization.minimum_dag_live_output_peak_int@1.0.0", al.Inputs{"sizes": x["sizes"], "arcs": x["arcs"]}},
		{"pivotal", "metrics.count_weighted_quorum_pivotal_coalitions_int@1.0.0", al.Inputs{"weights": x["weights"], "threshold": x["threshold"]}},
	} {
		t.Run(v.name, func(t *testing.T) {
			l := al.Limits{Steps: 2, Bytes: 2 << 20}
			got, e := c.Invoke(t.Context(), v.op, v.in, l)
			a, ae := json.Marshal(got)
			b, be := json.Marshal(y[v.name])
			if e != nil || ae != nil || be != nil || string(a) != string(b) {
				t.Fatalf("got %s want %s: %v", a, b, e)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := c.Invoke(ctx, v.op, v.in, l); e == nil || got != nil {
				t.Fatalf("canceled: got %v (%v)", got, e)
			}
		})
	}
}

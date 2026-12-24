package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactOperationalWave45(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-operational-wave45/" + name)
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
	for _, q := range []struct {
		name, op string
		in       al.Inputs
	}{
		{"band", "optimization.minimum_undirected_graph_bandwidth@1.0.0", al.Inputs{"node_count": x["band_node_count"], "edges": x["band_edges"]}},
		{"packing", "optimization.maximum_weight_disjoint_set_packing_int@1.0.0", al.Inputs{"sets": x["packing_sets"], "weights": x["packing_weights"]}},
		{"robust", "optimization.minimum_worst_scenario_assignment_int@1.0.0", al.Inputs{"scenarios": x["robust_scenarios"]}},
		{"disp", "optimization.maximum_fixed_cardinality_pair_dispersion_int@1.0.0", al.Inputs{"distances": x["disp_distances"], "count": x["disp_count"]}},
		{"degree", "optimization.maximum_weight_degree_bounded_subgraph_int@1.0.0", al.Inputs{"degrees": x["degree_degrees"], "edges": x["degree_edges"]}},
		{"machines", "optimization.minimum_unrelated_two_machine_weighted_completion_int@1.0.0", al.Inputs{"jobs": x["machines_jobs"]}},
	} {
		t.Run(q.name, func(t *testing.T) {
			l := al.Limits{Steps: 2, Bytes: 2 << 20}
			got, e := c.Invoke(t.Context(), q.op, q.in, l)
			a, ae := json.Marshal(got)
			b, be := json.Marshal(y[q.name])
			if e != nil || ae != nil || be != nil || string(a) != string(b) {
				t.Fatalf("got %s want %s: %v", a, b, e)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := c.Invoke(ctx, q.op, q.in, l); e == nil || got != nil {
				t.Fatalf("canceled got %v (%v)", got, e)
			}
		})
	}
}

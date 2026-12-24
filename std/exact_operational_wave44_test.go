package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactOperationalWave44(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-operational-wave44/" + name)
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
		{"feedback", "optimization.minimum_weighted_feedback_arc_order_int@1.0.0", al.Inputs{"node_count": x["feedback_node_count"], "arcs": x["feedback_arcs"]}},
		{"intervals", "optimization.maximum_weight_capacity_interval_subset_int@1.0.0", al.Inputs{"intervals": x["intervals_intervals"], "capacity": x["intervals_capacity"]}},
		{"super", "sequence.shortest_contiguous_token_superstring_int@1.0.0", al.Inputs{"strings": x["super_strings"]}},
		{"setup", "optimization.minimum_setup_weighted_completion_int@1.0.0", al.Inputs{"jobs": x["setup_jobs"], "initial_setup": x["setup_initial_setup"], "setup": x["setup_setup"]}},
		{"labels", "optimization.minimum_graph_label_disagreement_int@1.0.0", al.Inputs{"unary": x["labels_unary"], "edges": x["labels_edges"]}},
		{"path", "optimization.minimum_hamiltonian_path_cost_int@1.0.0", al.Inputs{"costs": x["path_costs"], "start": x["path_start"], "end": x["path_end"]}},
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

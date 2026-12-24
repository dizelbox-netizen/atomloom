package std

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestExactOperationalWave48(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-operational-wave48/" + name)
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
		ports    []string
	}{
		{"commodity", "optimization.minimum_unsplittable_commodity_route_cost_int", []string{"node_count", "arcs", "commodities"}},
		{"intervals", "optimization.minimum_cost_resource_interval_assignment_int", []string{"resource_count", "requests"}},
		{"augment", "optimization.minimum_cost_two_edge_connected_augmentation_int", []string{"node_count", "base_edges", "candidate_edges"}},
		{"tree", "optimization.minimum_cost_capacity_tree_partition_int", []string{"parents", "demands", "cut_costs", "capacity"}},
	} {
		t.Run(q.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, p := range q.ports {
				in[p] = x[q.name+"_"+p]
			}
			l := al.Limits{Steps: 2, Bytes: 2 << 20}
			got, e := c.Invoke(t.Context(), q.op+"@1.0.0", in, l)
			a, ae := json.Marshal(got)
			b, be := json.Marshal(y[q.name])
			if e != nil || ae != nil || be != nil || string(a) != string(b) {
				t.Fatalf("got %s want %s: %v", a, b, e)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := c.Invoke(ctx, q.op+"@1.0.0", in, l); e == nil || got != nil {
				t.Fatalf("canceled got %v (%v)", got, e)
			}
		})
	}
}

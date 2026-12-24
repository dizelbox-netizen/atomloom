package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactOperationalComposition(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-operational-composition/" + name)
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
		{"connector", "optimization.minimum_node_cost_terminal_connector_int@1.0.0", al.Inputs{"weights": x["weights"], "edges": x["edges"], "terminals": x["terminals"]}},
		{"partition", "optimization.minimum_peak_prefix_partition_imbalance_int@1.0.0", al.Inputs{"weights": x["loads"]}},
		{"precedence", "metrics.audit_observed_precedence_gaps_int@1.0.0", al.Inputs{"nodes": x["nodes"], "arcs": x["arcs"]}},
		{"hausdorff", "metrics.discrete_hausdorff_witness_int@1.0.0", al.Inputs{"first": x["first"], "second": x["second"]}},
		{"matching", "optimization.maximum_weight_noncrossing_matching_int@1.0.0", al.Inputs{"node_count": x["node_count"], "edges": x["pair_edges"]}},
		{"nested", "sequence.longest_well_nested_event_block_int@1.0.0", al.Inputs{"events": x["events"]}},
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

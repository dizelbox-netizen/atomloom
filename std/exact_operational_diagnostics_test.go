package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactOperationalDiagnostics(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-operational-diagnostics/" + name)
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
		{"balance", "design.count_balanced_binary_allocations_int@1.0.0", al.Inputs{"rows": x["rows"], "treated": x["treated"], "bound_a": x["bound_a"], "bound_b": x["bound_b"]}},
		{"inversion", "metrics.audit_priority_inversion_overlap_int@1.0.0", al.Inputs{"waits": x["waits"], "running": x["running"]}},
		{"connectivity", "optimization.replay_dynamic_undirected_connectivity@1.0.0", al.Inputs{"node_count": x["node_count"], "events": x["events"]}},
		{"cover", "optimization.minimum_weight_bipartite_vertex_cover_int@1.0.0", al.Inputs{"left_weights": x["left_weights"], "right_weights": x["right_weights"], "edges": x["edges"]}},
		{"subtrees", "records.compare_unordered_labeled_subtree_inventory_int@1.0.0", al.Inputs{"first": x["first_tree"], "second": x["second_tree"]}},
		{"supersequence", "sequence.shortest_three_way_supersequence_int@1.0.0", al.Inputs{"first": x["first"], "second": x["second"], "third": x["third"]}},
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

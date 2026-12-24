package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactCoordinationModels(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-coordination-models/" + name)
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
		{"grid", "optimization.minimum_synchronized_two_token_grid_steps@1.0.0", al.Inputs{"grid": x["grid"], "start_a": x["start_a"], "start_b": x["start_b"], "goal_a": x["goal_a"], "goal_b": x["goal_b"]}},
		{"completion", "optimization.minimum_precedence_weighted_completion_int@1.0.0", al.Inputs{"jobs": x["jobs"], "arcs": x["arcs"]}},
		{"serial", "records.audit_conflict_serializability_int@1.0.0", al.Inputs{"observations": x["observations"]}},
		{"banker", "optimization.audit_banker_safe_completion_int@1.0.0", al.Inputs{"available": x["available"], "claims": x["claims"]}},
		{"leaf", "optimization.minimum_binary_tree_leaf_order_cost_int@1.0.0", al.Inputs{"nodes": x["nodes"], "costs": x["costs"]}},
		{"coverage", "optimization.minimum_undirected_closed_edge_coverage_int@1.0.0", al.Inputs{"node_count": x["node_count"], "edges": x["edges"]}},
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

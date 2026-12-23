package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactOperationalDesigns(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-operational-designs/" + name)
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
		{"restart", "optimization.minimum_weighted_restart_work_int@1.0.0", al.Inputs{"steps": x["steps"], "checkpoints": x["checkpoints"]}},
		{"probe", "optimization.minimum_binary_probe_depth@1.0.0", al.Inputs{"signatures": x["signatures"]}},
		{"convexity", "metrics.discrete_convexity_witness_int@1.0.0", al.Inputs{"points": x["points"]}},
		{"centers", "optimization.minimum_tree_k_center_radius_hops@1.0.0", al.Inputs{"parents": x["parents"], "count": x["count"]}},
		{"conflicts", "records.audit_parallel_stage_access_conflicts_int@1.0.0", al.Inputs{"operations": x["operations"]}},
		{"stock", "optimization.minimum_initial_stock_order_int@1.0.0", al.Inputs{"actions": x["actions"]}},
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

package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactOperationalCosts(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-operational-costs/" + name)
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
		{"arrangement", "optimization.minimum_weighted_graph_linear_arrangement_int@1.0.0", al.Inputs{"node_count": x["node_count"], "edges": x["edges"]}},
		{"prefix", "optimization.minimum_length_limited_prefix_code_int@1.0.0", al.Inputs{"weights": x["weights"], "max_length": x["max_length"]}},
		{"extents", "optimization.minimum_budgeted_read_extents_int@1.0.0", al.Inputs{"ranges": x["ranges"], "extra_budget": x["extra_budget"]}},
		{"references", "records.audit_reference_count_events_int@1.0.0", al.Inputs{"events": x["events"]}},
		{"trail", "optimization.directed_euler_edge_trail@1.0.0", al.Inputs{"node_count": x["node_count"], "arcs": x["arcs"]}},
		{"clipping", "metrics.replay_finite_stock_clipping_int@1.0.0", al.Inputs{"deltas": x["deltas"], "capacity": x["capacity"], "initial": x["initial"]}},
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

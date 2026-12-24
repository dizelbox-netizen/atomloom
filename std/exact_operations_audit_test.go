package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactOperationsAudit(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-operations-audit/" + name)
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
		{"separator", "optimization.minimum_terminal_vertex_separator_int@1.0.0", al.Inputs{"weights": x["weights"], "edges": x["edges"], "left": x["left"], "right": x["right"]}},
		{"layout", "optimization.minimum_fixed_lifetime_storage_layout_int@1.0.0", al.Inputs{"items": x["items"]}},
		{"detection", "metrics.audit_polling_outage_detection_int@1.0.0", al.Inputs{"transitions": x["transitions"], "polls": x["polls"], "horizon": x["horizon"]}},
		{"schedule", "optimization.maximum_release_deadline_reward_int@1.0.0", al.Inputs{"jobs": x["jobs"], "start_tick": x["start_tick"]}},
		{"cycle", "optimization.fixed_cycle_initial_stock_bounds_int@1.0.0", al.Inputs{"actions": x["actions"], "capacity": x["capacity"]}},
		{"frontier", "records.audit_dag_completion_frontier@1.0.0", al.Inputs{"node_count": x["nodes"], "arcs": x["arcs"], "events": x["events"]}},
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

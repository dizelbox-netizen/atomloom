package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactOperationalTraces(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-operational-traces/" + name)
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
		{"pipeline", "optimization.replay_blocked_tandem_int@1.0.0", al.Inputs{"durations": x["durations"]}},
		{"regions", "optimization.true_grid_regions@1.0.0", al.Inputs{"grid": x["grid"]}},
		{"fairness", "metrics.audit_weighted_service_prefix_int@1.0.0", al.Inputs{"weights": x["weights"], "work": x["work"]}},
		{"layout", "optimization.layout_aligned_power_of_two_blocks_int@1.0.0", al.Inputs{"sizes": x["sizes"], "base": x["origin"]}},
		{"phase", "optimization.minimize_cyclic_aggregate_peak_int@1.0.0", al.Inputs{"base": x["baseline"], "shifted": x["shifted"]}},
		{"pairs", "optimization.maximum_disjoint_pairs_under_sum_int@1.0.0", al.Inputs{"values": x["values"], "limit": x["limit"]}},
	} {
		t.Run(v.name, func(t *testing.T) {
			limits := al.Limits{Steps: 2, Bytes: 2 << 20}
			got, e := c.Invoke(t.Context(), v.op, v.in, limits)
			a, ae := json.Marshal(got)
			b, be := json.Marshal(y[v.name])
			if e != nil || ae != nil || be != nil || string(a) != string(b) {
				t.Fatalf("got %s want %s: %v", a, b, e)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := c.Invoke(ctx, v.op, v.in, limits); e == nil || got != nil {
				t.Fatalf("canceled: got %v (%v)", got, e)
			}
		})
	}
}

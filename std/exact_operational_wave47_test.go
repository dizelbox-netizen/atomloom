package std

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestExactOperationalWave47(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-operational-wave47/" + name)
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
		{"layout", "optimization.minimum_quadratic_facility_assignment_int", []string{"flows", "distances"}},
		{"storage", "optimization.minimum_cost_battery_dispatch_int", []string{"demand", "prices", "capacity", "initial", "terminal", "max_change"}},
		{"batches", "optimization.minimum_capacity_incompatible_batches_int", []string{"weights", "capacity", "incompatibilities"}},
		{"cycles", "optimization.minimum_mean_directed_cycle_int", []string{"node_count", "edges"}},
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

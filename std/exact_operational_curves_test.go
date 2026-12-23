package std

import (
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactOperationalCurves(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-operational-curves/" + name)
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
		{"envelope", "empirical_service_envelope_int", al.Inputs{"service": x["service"]}},
		{"queue", "replay_reflected_queue_int", al.Inputs{"rows": x["queue_rows"], "initial": x["initial"]}},
		{"mean", "interval_mean_identification_bounds_int", al.Inputs{"rows": x["bounds"]}},
		{"transit", "transit_variation_int", al.Inputs{"rows": x["transit_rows"]}},
		{"lorenz", "lorenz_concentration_curve_int", al.Inputs{"loads": x["loads"]}},
		{"incidence", "two_cause_cumulative_incidence_int", al.Inputs{"observations": x["observations"]}},
	} {
		t.Run(v.op, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), "metrics."+v.op+"@1.0.0", v.in, al.Limits{Steps: 2, Bytes: 2 << 20})
			a, ae := json.Marshal(got)
			b, be := json.Marshal(y[v.name])
			if e != nil || ae != nil || be != nil || string(a) != string(b) {
				t.Fatalf("got %s want %s: %v", a, b, e)
			}
		})
	}
}

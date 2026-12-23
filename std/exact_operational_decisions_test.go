package std

import (
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactOperationalDecisions(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-operational-decisions/" + name)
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
		{"censored", "censored_latency_slo_bounds_int", al.Inputs{"rows": x["latency"], "limit": x["limit"]}},
		{"priority", "simulate_priority_service_int", al.Inputs{"jobs": x["jobs"]}},
		{"violation", "shortest_rate_violation_int", al.Inputs{"rows": x["rates"], "failure_ceiling_basis_points": x["failure_ceiling_basis_points"], "minimum_rows": x["minimum_rows"]}},
		{"cohort_report", "cohort_activity_bounds_int", al.Inputs{"cohort": x["cohort"], "max_age": x["max_age"]}},
		{"balance", "capacity_normalized_jain_exact", al.Inputs{"workers": x["workers"]}},
		{"refinement", "audit_histogram_refinement_int", al.Inputs{"coarse": x["coarse"], "fine": x["fine"]}},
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

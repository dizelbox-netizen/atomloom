package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactOperationalWave46(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-operational-wave46/" + name)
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
		in       al.Inputs
	}{
		{"roster", "optimization.minimum_cost_worker_shift_roster_int@1.0.0", al.Inputs{"costs": x["roster_costs"], "max_shifts": x["roster_max_shifts"]}},
		{"shop", "optimization.minimum_job_shop_makespan_int@1.0.0", al.Inputs{"jobs": x["shop_jobs"], "machine_count": x["shop_machine_count"]}},
		{"routes", "optimization.minimum_capacitated_vehicle_routes_int@1.0.0", al.Inputs{"costs": x["routes_costs"], "demands": x["routes_demands"], "capacity": x["routes_capacity"], "vehicle_count": x["routes_vehicle_count"]}},
		{"project", "optimization.minimum_resource_constrained_project_makespan_int@1.0.0", al.Inputs{"tasks": x["project_tasks"], "capacity": x["project_capacity"], "horizon": x["project_horizon"]}},
		{"facility", "optimization.minimum_capacitated_facility_location_int@1.0.0", al.Inputs{"costs": x["facility_costs"], "demands": x["facility_demands"], "capacities": x["facility_capacities"], "opening_costs": x["facility_opening_costs"]}},
		{"selection", "optimization.maximum_dependency_reliable_project_selection_int@1.0.0", al.Inputs{"projects": x["selection_projects"], "budget": x["selection_budget"], "minimum_reliability_per_million": x["selection_minimum_reliability_per_million"]}},
	} {
		t.Run(q.name, func(t *testing.T) {
			l := al.Limits{Steps: 2, Bytes: 2 << 20}
			got, e := c.Invoke(t.Context(), q.op, q.in, l)
			a, ae := json.Marshal(got)
			b, be := json.Marshal(y[q.name])
			if e != nil || ae != nil || be != nil || string(a) != string(b) {
				t.Fatalf("got %s want %s: %v", a, b, e)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := c.Invoke(ctx, q.op, q.in, l); e == nil || got != nil {
				t.Fatalf("canceled got %v (%v)", got, e)
			}
		})
	}
}

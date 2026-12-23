package std

import (
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactOperationalFeasibility(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-operational-feasibility/" + name)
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
		{"rectangle", "optimization.maximum_true_grid_rectangle", al.Inputs{"grid": x["grid"]}},
		{"paths", "optimization.minimum_dag_path_cover", al.Inputs{"node_count": x["nodes"], "edges": x["edges"]}},
		{"bins", "optimization.first_fit_two_resource_bins_int", al.Inputs{"items": x["items"], "capacity_a": x["capacity_a"], "capacity_b": x["capacity_b"]}},
		{"matching", "optimization.maximum_interval_slot_matching_int", al.Inputs{"requests": x["requests"], "slots": x["slots"]}},
		{"constraints", "optimization.solve_difference_constraints_int", al.Inputs{"variable_count": x["variables"], "constraints": x["constraints"]}},
		{"replicas", "metrics.audit_replica_failure_scenarios_int", al.Inputs{"node_count": x["replica_nodes"], "required": x["required"], "placements": x["placements"], "scenarios": x["scenarios"]}},
	} {
		t.Run(v.op, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), v.op+"@1.0.0", v.in, al.Limits{Steps: 2, Bytes: 2 << 20})
			a, ae := json.Marshal(got)
			b, be := json.Marshal(y[v.name])
			if e != nil || ae != nil || be != nil || string(a) != string(b) {
				t.Fatalf("got %s want %s: %v", a, b, e)
			}
		})
	}
}

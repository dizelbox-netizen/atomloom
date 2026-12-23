package std

import (
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestRobustOperationsEvidence(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/robust-operations-evidence/" + name)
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
		{"transport", "circular_transport_cost_int", al.Inputs{"rows": x["circle"], "period": x["period"]}},
		{"support", "importance_weight_support_exact", al.Inputs{"weights": x["weights"]}},
		{"contrast", "paired_binary_contrast_bounds", al.Inputs{"pairs": x["pairs"]}},
		{"failure_sets", "minimal_failure_witness_sets", al.Inputs{"sets": x["sets"]}},
		{"wrap", "bounded_single_wrap_counter_delta", al.Inputs{"width": x["width"], "rows": x["counter_rows"], "max_increment": x["max_increment"]}},
		{"clock", "audit_two_anchor_clock_residuals_int", al.Inputs{"anchors": x["anchors"], "samples": x["samples"]}},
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

package std

import (
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactOperationalBounds(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-operational-bounds/" + name)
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
		{"queue", "audit_finite_queue_area_int", al.Inputs{"windows": x["windows"]}},
		{"padding", "aligned_batch_padding_int", al.Inputs{"batches": x["batches"], "alignment": x["alignment"]}},
		{"marginals", "marginal_union_intersection_bounds_int", al.Inputs{"marginal_basis_points": x["marginal_basis_points"]}},
		{"objective", "interval_linear_objective_bounds_int", al.Inputs{"terms": x["terms"]}},
		{"exposure", "top_k_tie_exposure_bounds_int", al.Inputs{"rows": x["top_rows"], "k": x["k"]}},
		{"crossover", "two_period_crossover_contrasts_int", al.Inputs{"rows": x["period_rows"]}},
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

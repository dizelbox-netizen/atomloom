package std

import (
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactDesignDiagnostics(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-design-diagnostics/" + name)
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
		{"shop", "optimization.two_stage_flow_shop_int", al.Inputs{"jobs": x["jobs"]}},
		{"scaling", "metrics.parallel_scaling_profile_int", al.Inputs{"rows": x["scaling_rows"], "serial_ticks": x["serial_ticks"]}},
		{"rank_hist", "metrics.ensemble_rank_tie_histogram_int", al.Inputs{"cases": x["cases"]}},
		{"crossings", "metrics.audit_quantile_crossings_int", al.Inputs{"levels_basis_points": x["levels_basis_points"], "rows": x["quantile_rows"]}},
		{"aliases", "metrics.audit_binary_design_aliases_int", al.Inputs{"runs": x["runs"]}},
		{"latin", "metrics.audit_latin_square_balance_int", al.Inputs{"schedule": x["schedule"]}},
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

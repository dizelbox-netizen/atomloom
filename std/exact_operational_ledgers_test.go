package std

import (
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactOperationalLedgers(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-operational-ledgers/" + name)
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
		{"due", "optimization.minimum_late_jobs_int", al.Inputs{"jobs": x["due_jobs"]}},
		{"weighted", "optimization.weighted_completion_order_int", al.Inputs{"jobs": x["weighted_jobs"]}},
		{"flow", "metrics.audit_directed_flow_balance_int", al.Inputs{"expected_net_out": x["expected_net_out"], "edges": x["edges"]}},
		{"triangles", "metrics.audit_directed_latency_triangles_int", al.Inputs{"latencies": x["latencies"]}},
		{"coverage", "metrics.audit_binary_rule_coverage_int", al.Inputs{"feature_count": x["feature_count"], "rules": x["rules"]}},
		{"swaps", "metrics.audit_assignment_pair_swaps_int", al.Inputs{"costs": x["costs"], "assignment": x["assignment"]}},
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

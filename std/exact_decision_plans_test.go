package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactDecisionPlans(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-decision-plans/" + name)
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
		{"chain", "optimization.minimum_matrix_chain_scalar_work_int@1.0.0", al.Inputs{"dimensions": x["dimensions"]}},
		{"route", "optimization.directed_capacity_bottleneck_route_int@1.0.0", al.Inputs{"node_count": x["node_count"], "arcs": x["capacity_arcs"], "source": x["source"], "target": x["target"]}},
		{"tree", "optimization.minimum_rooted_arborescence_int@1.0.0", al.Inputs{"node_count": x["node_count"], "arcs": x["cost_arcs"], "root": x["source"]}},
		{"precedence", "metrics.uncertain_time_precedence_int@1.0.0", al.Inputs{"windows": x["windows"]}},
		{"ranking", "optimization.minimum_kemeny_disagreements_int@1.0.0", al.Inputs{"candidate_count": x["candidate_count"], "ballots": x["ballots"]}},
		{"sequence", "optimization.minimum_directional_changeover_order_int@1.0.0", al.Inputs{"costs": x["costs"]}},
	} {
		t.Run(v.name, func(t *testing.T) {
			l := al.Limits{Steps: 2, Bytes: 2 << 20}
			got, e := c.Invoke(t.Context(), v.op, v.in, l)
			a, ae := json.Marshal(got)
			b, be := json.Marshal(y[v.name])
			if e != nil || ae != nil || be != nil || string(a) != string(b) {
				t.Fatalf("got %s want %s: %v", a, b, e)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := c.Invoke(ctx, v.op, v.in, l); e == nil || got != nil {
				t.Fatalf("canceled: got %v (%v)", got, e)
			}
		})
	}
}

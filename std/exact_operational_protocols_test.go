package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactOperationalProtocols(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-operational-protocols/" + name)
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
		{"walk", "optimization.minimum_exact_hop_walk_int@1.0.0", al.Inputs{"node_count": x["node_count"], "arcs": x["arcs"], "source": x["source"], "target": x["target"], "hops": x["hops"]}},
		{"commit", "records.audit_two_phase_commit_observations@1.0.0", al.Inputs{"participants": x["participants"], "events": x["events"]}},
		{"dfa", "optimization.minimize_reachable_dfa@1.0.0", al.Inputs{"transitions": x["dfa_transitions"], "accepting": x["accepting"], "start": x["start"]}},
		{"tree", "optimization.minimum_cost_rooted_tree_labels_int@1.0.0", al.Inputs{"parents": x["parents"], "unary": x["unary"], "transitions": x["label_transitions"]}},
		{"round_robin", "metrics.replay_per_job_quantum_round_robin_int@1.0.0", al.Inputs{"jobs": x["jobs"]}},
		{"cnf", "optimization.count_cnf_satisfying_assignments@1.0.0", al.Inputs{"variable_count": x["variable_count"], "clauses": x["clauses"]}},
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

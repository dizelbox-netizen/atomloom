package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactRuntimeModels(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-runtime-models/" + name)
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
		{"path", "optimization.minimum_resource_budgeted_dag_path_int@1.0.0", al.Inputs{"node_count": x["node_count"], "arcs": x["path_arcs"], "source": x["source"], "target": x["target"], "budget": x["budget"]}},
		{"blocks", "records.model_retained_block_copy_on_write@1.0.0", al.Inputs{"slot_count": x["slot_count"], "versions": x["versions"]}},
		{"parallel", "optimization.minimum_parallel_dag_makespan_int@1.0.0", al.Inputs{"durations": x["durations"], "arcs": x["schedule_arcs"], "workers": x["workers"]}},
		{"controlled", "optimization.finite_horizon_controlled_reward_int@1.0.0", al.Inputs{"state_count": x["state_count"], "actions": x["actions"], "horizon": x["policy_horizon"]}},
		{"batch", "metrics.replay_count_or_timeout_batches_int@1.0.0", al.Inputs{"arrivals": x["batch_arrivals"], "batch_size": x["batch_size"], "timeout": x["timeout"], "horizon": x["batch_horizon"]}},
		{"barriers", "metrics.audit_barrier_arrival_waits_int@1.0.0", al.Inputs{"participants": x["participants"], "arrivals": x["barrier_arrivals"]}},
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

package std

import (
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactMonitoringEvidence(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-monitoring-evidence/" + name)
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
		{"delta", "cumulative_histogram_delta_int", al.Inputs{"rows": x["snapshots"]}},
		{"bounds", "histogram_threshold_bounds_int", al.Inputs{"buckets": x["buckets"], "threshold": x["threshold"]}},
		{"queue", "audit_queue_conservation_int", al.Inputs{"rows": x["stock"]}},
		{"admission", "audit_token_bucket_schedule_int", al.Inputs{"rows": x["schedule"], "start": x["start"], "capacity": x["capacity"], "initial": x["initial"], "refill_per_tick": x["refill_per_tick"]}},
		{"sli", "reconcile_partitioned_sli_int", al.Inputs{"rows": x["partitions"], "reported_total": x["reported_total"], "reported_failed": x["reported_failed"]}},
		{"latency", "decompose_latency_stages_int", al.Inputs{"ticks": x["ticks"]}},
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

package std

import (
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactOpsAttribution(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-ops-attribution/" + name)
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
		{"lru", "replay_lru_cache", al.Inputs{"accesses": x["accesses"], "capacity": x["cache_capacity"]}},
		{"offline", "offline_optimal_cache_misses", al.Inputs{"accesses": x["accesses"], "capacity": x["cache_capacity"]}},
		{"leases", "replay_capacity_leases_int", al.Inputs{"events": x["events"], "capacity": x["lease_capacity"]}},
		{"shift", "decompose_rate_shift_share_int", al.Inputs{"strata": x["strata"]}},
		{"split", "best_mean_split_sse_int", al.Inputs{"samples": x["samples"], "minimum_side": x["minimum_side"]}},
		{"equal_error", "bracket_equal_error_threshold_int", al.Inputs{"points": x["points"], "positives": x["positives"], "negatives": x["negatives"]}},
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

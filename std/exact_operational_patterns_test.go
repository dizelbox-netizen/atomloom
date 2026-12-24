package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactOperationalPatterns(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-operational-patterns/" + name)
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
		{"repeat", "sequence.longest_repeated_nonoverlap_block_int@1.0.0", al.Inputs{"tokens": x["tokens"]}},
		{"binary", "optimization.minimum_run_limited_binary_penalty_int@1.0.0", al.Inputs{"costs": x["costs"], "min_run": x["min_run"], "max_run": x["max_run"]}},
		{"path", "optimization.maximum_label_distinct_dag_path_int@1.0.0", al.Inputs{"nodes": x["nodes"], "arcs": x["arcs"]}},
		{"shares", "metrics.dominant_two_resource_shares_int@1.0.0", al.Inputs{"rows": x["rows"], "capacity_a": x["capacity_a"], "capacity_b": x["capacity_b"]}},
		{"ratio", "metrics.adjacent_likelihood_ratio_order_int@1.0.0", al.Inputs{"bins": x["bins"]}},
		{"grid", "optimization.minimum_monotone_grid_path_int@1.0.0", al.Inputs{"grid": x["grid"]}},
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

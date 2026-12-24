package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactOperationalModels(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-operational-models/" + name)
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
		{"segmentation", "optimization.minimum_token_dictionary_segmentation_int@1.0.0", al.Inputs{"tokens": x["tokens"], "dictionary": x["dictionary"]}},
		{"partition", "optimization.minimum_pair_evidence_partition_int@1.0.0", al.Inputs{"node_count": x["node_count"], "evidence": x["evidence"]}},
		{"chain", "optimization.maximum_weight_strict_coordinate_chain_int@1.0.0", al.Inputs{"points": x["points"]}},
		{"cut", "optimization.minimum_fixed_cardinality_undirected_cut_int@1.0.0", al.Inputs{"node_count": x["node_count"], "left_count": x["left_count"], "edges": x["edges"]}},
		{"integral", "metrics.overlapping_step_signal_product_integral_int@1.0.0", al.Inputs{"first": x["signal_a"], "second": x["signal_b"]}},
		{"common", "sequence.count_distinct_shared_subsequences_int@1.0.0", al.Inputs{"first": x["first"], "second": x["second"], "length": x["length"]}},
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

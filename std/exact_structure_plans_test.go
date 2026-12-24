package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactStructurePlans(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-structure-plans/" + name)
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
		{"alignment", "sequence.local_affine_gap_alignment_int@1.0.0", al.Inputs{"first": x["first"], "second": x["second"], "match": x["match_score"], "mismatch_penalty": x["mismatch_penalty"], "gap_open": x["gap_open"], "gap_extend": x["gap_extend"]}},
		{"matching", "optimization.maximum_weight_general_matching_int@1.0.0", al.Inputs{"node_count": x["nodes"], "edges": x["weighted_edges"]}},
		{"cut", "optimization.minimum_undirected_global_cut_int@1.0.0", al.Inputs{"node_count": x["nodes"], "edges": x["cut_edges"]}},
		{"fill", "optimization.symbolic_minimum_degree_fill@1.0.0", al.Inputs{"node_count": x["nodes"], "edges": x["fill_edges"]}},
		{"route", "optimization.minimum_turn_grid_route@1.0.0", al.Inputs{"grid": x["grid"], "start": x["start"], "goal": x["goal"]}},
		{"stabbing", "optimization.minimum_circular_interval_stabbing_int@1.0.0", al.Inputs{"period": x["period"], "arcs": x["arcs"]}},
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

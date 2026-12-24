package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"os"
	"testing"
)

func TestDecisionWave144Example(t *testing.T) {
	read := func(p string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	data := read("../examples/decision-wave144/input.json")
	want := read("../examples/decision-wave144/expected.json")
	for _, q := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"induce", f144Induce, []string{"features", "classes", "rows", "max_depth", "node_penalty"}},
		{"prune", f144Prune, []string{"nodes", "alphas"}},
		{"disagreement", f144Disagreement, []string{"model"}},
		{"votes", f144Profile, []string{"model"}},
		{"shapley", f144Shapley, []string{"model", "point", "target_class", "weights"}},
		{"certificates", f144Certificates, []string{"model", "point"}},
		{"counter", f144Counter, []string{"model", "point", "target_class", "weights"}},
		{"monotone", f144Monotone, []string{"model", "directions"}},
		{"subset", f144Subset, []string{"model", "costs"}},
		{"decision_list", f144DecisionList, []string{"domains", "classes", "rows", "rules", "max_rules"}},
		{"leaf_regions", f144LeafRegions, []string{"model"}},
	} {
		t.Run(q.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range q.keys {
				in[k] = data[q.name+"_"+k]
			}
			before, _ := json.Marshal(in)
			got, e := q.fn(t.Context(), in)
			if e != nil {
				t.Fatal(e)
			}
			a, _ := json.Marshal(got)
			b, _ := json.Marshal(want[q.name])
			if !bytes.Equal(a, b) {
				t.Fatalf("got %s want %s", a, b)
			}
			after, _ := json.Marshal(in)
			if !bytes.Equal(before, after) {
				t.Fatal("input mutated")
			}
			cancel, stop := context.WithCancel(t.Context())
			stop()
			if _, e := q.fn(cancel, in); e == nil {
				t.Fatal("canceled model accepted")
			}
			if _, e := q.fn(t.Context(), al.Inputs{}); e == nil {
				t.Fatal("missing input accepted")
			}
		})
	}
}
func TestDecisionWave144WideCountsAndLexical(t *testing.T) {
	ds := []any{}
	for i := 0; i < 8; i++ {
		ds = append(ds, []any{int64(-1000000), int64(1000000)})
	}
	tree := func(k int64) al.Inputs { return al.Inputs{"weight": int64(1), "nodes": []any{[]any{"leaf", k}}} }
	m := al.Inputs{"classes": int64(2), "domains": ds, "trees": []any{tree(0), tree(1)}}
	v, e := f144Disagreement(t.Context(), al.Inputs{"model": m})
	if e != nil {
		t.Fatal(e)
	}
	want := new(big.Int).Exp(big.NewInt(2000001), big.NewInt(8), nil).String()
	if v.(al.Inputs)["disagreement_count"] != want {
		t.Fatalf("wide count %v want %s", v, want)
	}
	for _, s := range []string{"1e999999", "2/4", "-0", "1/0", "1.0", "0001"} {
		if _, e := f144Rat(s); e == nil {
			t.Fatalf("accepted %s", s)
		}
	}
}

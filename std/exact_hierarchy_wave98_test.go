package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestHierarchyWave98Example(t *testing.T) {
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
	d := read("../examples/hierarchy-wave98/input.json")
	want := read("../examples/hierarchy-wave98/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"upgma", h98UPGMA, []string{"distances"}},
		{"nj", h98NJ, []string{"distances"}},
		{"four", h98FourPoint, []string{"distances"}},
		{"cophenetic", h98Cophenetic, []string{"tree", "heights", "distances"}},
		{"rf", h98RF, []string{"left", "right"}},
		{"quartet", h98Quartet, []string{"left", "right"}},
		{"consensus", h98Consensus, []string{"trees"}},
		{"support", h98Support, []string{"tree", "leaf_states", "transition_costs"}},
		{"edit", h98Edit, []string{"left", "right"}},
		{"mast", h98MAST, []string{"left", "right"}},
		{"reconcile", h98Reconcile, []string{"lineage", "reference", "leaf_mapping"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range c.keys {
				in[k] = d[c.name+"_"+k]
			}
			got, e := c.fn(t.Context(), in)
			if e != nil {
				t.Fatal(e)
			}
			a, e := json.Marshal(got)
			if e != nil {
				t.Fatal(e)
			}
			b, e := json.Marshal(want[c.name])
			if e != nil {
				t.Fatal(e)
			}
			av, e := al.Decode(a)
			if e != nil {
				t.Fatal(e)
			}
			bv, e := al.Decode(b)
			if e != nil {
				t.Fatal(e)
			}
			a, _ = json.Marshal(av)
			b, _ = json.Marshal(bv)
			if !bytes.Equal(a, b) {
				t.Fatal(string(a), string(b))
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, e = c.fn(ctx, in); al.CodeOf(e) != al.Canceled {
				t.Fatal("cancellation", e)
			}
		})
	}
}
func TestHierarchyWave98Boundaries(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{h98UPGMA, `{"distances":[[0,1],[2,0]]}`, al.Invalid},
		{h98NJ, `{"distances":[[0,1,3],[1,0,1],[3,1,0]]}`, al.Invalid},
		{h98FourPoint, `{"distances":[[0,0],[0,0]]}`, al.Invalid},
		{h98Cophenetic, `{"tree":{"parents":[-1,0,0],"labels":[-1,0,1]},"heights":[0,1,0],"distances":[[0,2],[2,0]]}`, al.Invalid},
		{h98RF, `{"left":{"parents":[-1,0,0],"labels":[-1,0,1]},"right":{"parents":[-1,0,0,0,0],"labels":[-1,0,1,2,3]}}`, al.Invalid},
		{h98Quartet, `{"left":{"parents":[-1,0],"labels":[-1,0]},"right":{"parents":[-1,0,0],"labels":[-1,0,1]}}`, al.Invalid},
		{h98Consensus, `{"trees":[]}`, al.Invalid},
		{h98Support, `{"tree":{"parents":[-1,0,0],"labels":[-1,0,1]},"leaf_states":[0,2],"transition_costs":[[0,1],[1,0]]}`, al.Invalid},
		{h98Edit, `{"left":{"parents":[-1,1],"labels":[0,1]},"right":{"parents":[-1],"labels":[0]}}`, al.Invalid},
		{h98MAST, `{"left":{"parents":[-1,0,0],"labels":[-1,0,1]},"right":{"parents":[-1,0,0,1,1,2,2],"labels":[-1,-1,-1,0,1,2,3]}}`, al.Invalid},
		{h98Reconcile, `{"lineage":{"parents":[-1,0,0,0,0],"labels":[-1,0,1,2,3]},"reference":{"parents":[-1,0,0,1,1,2,2],"labels":[-1,-1,-1,0,1,2,3]},"leaf_mapping":[0,1,2,3]}`, al.Invalid},
		{h98UPGMA, `{"distances":[[0,1000000001],[1000000001,0]]}`, al.Limit},
	} {
		v, e := al.Decode([]byte(c.raw))
		if e != nil {
			t.Fatal(e)
		}
		got, e := c.fn(t.Context(), v.(al.Inputs))
		if got != nil || al.CodeOf(e) != c.code {
			t.Fatal(c.raw, got, e)
		}
	}
	// Zero cost ties must retain both possible root labels with fixed leaves.
	v, e := al.Decode([]byte(`{"tree":{"parents":[-1,0,0],"labels":[-1,0,1]},"leaf_states":[0,1],"transition_costs":[[0,0],[0,0]]}`))
	if e != nil {
		t.Fatal(e)
	}
	got, e := h98Support(t.Context(), v.(al.Inputs))
	if e != nil || got.(al.Inputs)["optimal_assignments"] != "2" {
		t.Fatal(got, e)
	}
}

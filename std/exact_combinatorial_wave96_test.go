package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestCombinatorialWave96Example(t *testing.T) {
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
	d := read("../examples/combinatorial-wave96/input.json")
	want := read("../examples/combinatorial-wave96/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"standard", c96Standard, []string{"shape"}}, {"semi", c96Semi, []string{"shape", "alphabet"}}, {"rsk", c96RSK, []string{"permutation"}}, {"inversions", c96Inversions, []string{"multiset"}}, {"rooks", c96Rooks, []string{"board"}}, {"orbits", c96GroupOrbits, []string{"degree", "generators"}}, {"cycle", c96CycleIndex, []string{"degree", "generators"}}, {"color", c96Color, []string{"degree", "generators", "counts"}}, {"matroid", c96MatroidReport, []string{"ground_size", "bases"}}, {"greedy", c96Greedy, []string{"ground_size", "bases", "weights"}}, {"intersection", c96Intersection, []string{"ground_size", "left_bases", "right_bases"}},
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
			var av, bv any
			av, e = al.Decode(a)
			if e != nil {
				t.Fatal(e)
			}
			bv, e = al.Decode(b)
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
func TestCombinatorialWave96Boundaries(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{c96Standard, `{"shape":[65]}`, al.Limit}, {c96Standard, `{"shape":[1,2]}`, al.Invalid},
		{c96Semi, `{"shape":[2],"alphabet":65}`, al.Limit}, {c96RSK, `{"permutation":[0,0]}`, al.Invalid},
		{c96Inversions, `{"multiset":[0,0,0,0,0,0,0,0,0,0,0,0,0]}`, al.Limit},
		{c96Rooks, `{"board":[[1,0],[1]]}`, al.Invalid},
		{c96GroupOrbits, `{"degree":8,"generators":[[1,2,3,4,5,6,7,0],[1,0,2,3,4,5,6,7]]}`, al.Limit},
		{c96CycleIndex, `{"degree":3,"generators":[[1,2,0],[1,2,0]]}`, al.Invalid},
		{c96Color, `{"degree":3,"generators":[],"counts":[1,1]}`, al.Invalid},
		{c96MatroidReport, `{"ground_size":3,"bases":[[0],[0]]}`, al.Invalid},
		{c96Greedy, `{"ground_size":4,"bases":[[0,1],[2,3]],"weights":[1,2,3,4]}`, al.Invalid},
		{c96Intersection, `{"ground_size":11,"left_bases":[[]],"right_bases":[[]]}`, al.Limit},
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
	// Exact signed extrema cannot overflow the greedy total, and ties use index.
	v, e := al.Decode([]byte(`{"ground_size":3,"bases":[[0,1],[0,2],[1,2]],"weights":[9223372036854775807,9223372036854775807,-9223372036854775808]}`))
	if e != nil {
		t.Fatal(e)
	}
	got, e := c96Greedy(t.Context(), v.(al.Inputs))
	if e != nil || got.(al.Inputs)["weight"] != "18446744073709551614" {
		t.Fatal(got, e)
	}
}

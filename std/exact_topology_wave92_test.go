package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestTopologyWave92ExactExample(t *testing.T) {
	read := func(p string) al.Inputs {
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
	d := read("../examples/topology-wave92/input.json")
	want := read("../examples/topology-wave92/expected.json")
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"betti", t92Betti, []string{"simplices"}},
		{"basis", t92Basis, []string{"simplices", "dimension"}},
		{"persistence", t92Persistence, []string{"filtration"}},
		{"relative", t92Relative, []string{"simplices", "subcomplex"}},
		{"inclusion", t92Inclusion, []string{"simplices", "subcomplex", "dimension"}},
		{"rips", t92Rips, []string{"distances", "threshold", "max_dimension"}},
		{"nerve", t92Nerve, []string{"sets", "max_dimension"}},
		{"collapse", t92Collapse, []string{"simplices"}},
		{"hodge", t92Hodge, []string{"simplices", "dimension"}},
		{"bottleneck", t92Bottleneck, []string{"left", "right"}},
		{"landscape", t92Landscape, []string{"diagram", "ranks"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range c.keys {
				in[k] = d[c.name+"_"+k]
			}
			got, e := c.fn(t.Context(), in)
			a, _ := json.Marshal(got)
			b, _ := json.Marshal(want[c.name])
			if e != nil || !bytes.Equal(a, b) {
				t.Fatal(e, string(a), string(b))
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if v, e := c.fn(ctx, in); v != nil || !al.Is(e, al.Canceled) {
				t.Fatal("cancel", v, e)
			}
		})
	}
}
func TestTopologyWave92Boundaries(t *testing.T) {
	reject := func(f func(context.Context, al.Inputs) (any, error), in al.Inputs, code al.Code) {
		t.Helper()
		if v, e := f(t.Context(), in); v != nil || !al.Is(e, code) {
			t.Fatal(v, e)
		}
	}
	v := func(nums ...int64) []any {
		a := []any{}
		for _, n := range nums {
			a = append(a, n)
		}
		return a
	}
	bar := func(b, d int64) al.Inputs { return al.Inputs{"birth": b, "death": d} }
	reject(t92Betti, al.Inputs{"simplices": []any{v(0, 1)}}, al.Invalid)
	reject(t92Basis, al.Inputs{"simplices": []any{v(0)}, "dimension": int64(4)}, al.Invalid)
	reject(t92Persistence, al.Inputs{"filtration": []any{al.Inputs{"simplex": v(0), "time": int64(1)}, al.Inputs{"simplex": v(1), "time": int64(0)}, al.Inputs{"simplex": v(0, 1), "time": int64(0)}}}, al.Invalid)
	reject(t92Relative, al.Inputs{"simplices": []any{v(0)}, "subcomplex": []any{v(1)}}, al.Invalid)
	reject(t92Inclusion, al.Inputs{"simplices": []any{v(0)}, "subcomplex": []any{v(1)}, "dimension": int64(0)}, al.Invalid)
	reject(t92Rips, al.Inputs{"distances": []any{v(0, 1, 4), v(1, 0, 1), v(4, 1, 0)}, "threshold": int64(4), "max_dimension": int64(2)}, al.Invalid)
	reject(t92Nerve, al.Inputs{"sets": []any{v(1, 1)}, "max_dimension": int64(2)}, al.Invalid)
	reject(t92Collapse, al.Inputs{"simplices": []any{v(0), v(0)}}, al.Invalid)
	reject(t92Hodge, al.Inputs{"simplices": []any{v(0)}, "dimension": int64(-1)}, al.Invalid)
	reject(t92Bottleneck, al.Inputs{"left": []any{bar(1, 0)}, "right": []any{}}, al.Invalid)
	reject(t92Landscape, al.Inputs{"diagram": []any{bar(0, 2)}, "ranks": int64(2)}, al.Invalid)
	// Prefix-dominating bottleneck cost: global lexicographic tie must choose
	// right0 even though suffix right1 has lower local cost.
	got, e := t92Bottleneck(t.Context(), al.Inputs{"left": []any{bar(0, 20), bar(1, 2)}, "right": []any{bar(1, 3), bar(1, 2)}})
	if e != nil {
		t.Fatal(e)
	}
	a, _ := json.Marshal(got)
	b, _ := json.Marshal(map[string]any{"distance": "10", "left_matches": []any{map[string]any{"left": int64(0), "right": nil}, map[string]any{"left": int64(1), "right": int64(0)}}, "unmatched_right": []any{int64(1)}})
	if !bytes.Equal(a, b) {
		t.Fatal(string(a), string(b))
	}
}

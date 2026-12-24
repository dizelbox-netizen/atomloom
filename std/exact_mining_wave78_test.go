package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"os"
	"testing"
)

func TestMiningWave78ExactExample(t *testing.T) {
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
	d := read("../examples/mining-wave78/input.json")
	want := read("../examples/mining-wave78/expected.json")
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"concept", m78Concept, []string{"attribute_count", "objects"}}, {"basis", m78Basis, []string{"attribute_count", "objects"}}, {"sequential", m78Sequential, []string{"alphabet_size", "sequences", "minimum_support", "maximum_length", "maximum_gap"}}, {"absent", m78Absent, []string{"alphabet_size", "sequences", "maximum_length"}}, {"motifs", m78Motifs, []string{"alphabet_size", "sequences", "minimum_support", "maximum_length"}}, {"subgroup", m78Subgroup, []string{"rows", "minimum_support", "maximum_terms", "limit"}}, {"distinguish", m78Distinguish, []string{"query", "contrast"}}, {"dbscan", m78DBSCAN, []string{"points", "radius_squared", "minimum_points"}}, {"lof", m78LOF, []string{"points", "k"}}, {"graphlet", m78Graphlet, []string{"node_count", "edges"}}, {"depth", m78Depth, []string{"points", "queries"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range c.keys {
				v := k
				if k == "points" {
					v = c.name + "_" + k
				}
				if c.name == "subgroup" && k == "minimum_support" {
					v = "subgroup_minimum_support"
				}
				in[k] = d[v]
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
func TestMiningWave78Boundaries(t *testing.T) {
	ints := func(x ...int64) []any {
		a := []any{}
		for _, v := range x {
			a = append(a, v)
		}
		return a
	}
	reject := func(f func(context.Context, al.Inputs) (any, error), in al.Inputs, code al.Code) {
		t.Helper()
		if v, e := f(t.Context(), in); v != nil || !al.Is(e, code) {
			t.Fatal(v, e)
		}
	}
	check := func(f func(context.Context, al.Inputs) (any, error), in al.Inputs, w any) {
		t.Helper()
		v, e := f(t.Context(), in)
		a, _ := json.Marshal(v)
		b, _ := json.Marshal(w)
		if e != nil || !bytes.Equal(a, b) {
			t.Fatal(e, string(a), string(b))
		}
	}
	check(m78Concept, al.Inputs{"attribute_count": int64(2), "objects": []any{}}, al.Inputs{"concepts": []any{al.Inputs{"ordinal": int64(0), "intent": ints(0, 1), "extent": []any{}}}, "intent_cover_edges": []any{}})
	check(m78Basis, al.Inputs{"attribute_count": int64(2), "objects": []any{}}, []any{al.Inputs{"premise": []any{}, "conclusion": ints(0, 1)}})
	reject(m78Sequential, al.Inputs{"alphabet_size": int64(2), "sequences": []any{ints(2)}, "minimum_support": int64(1), "maximum_length": int64(1), "maximum_gap": int64(0)}, al.Invalid)
	check(m78Absent, al.Inputs{"alphabet_size": int64(2), "sequences": []any{ints()}, "maximum_length": int64(2)}, []any{al.Inputs{"word": ints(0)}, al.Inputs{"word": ints(1)}})
	check(m78Motifs, al.Inputs{"alphabet_size": int64(2), "sequences": []any{ints(0, 1, 0), ints(0, 1, 0)}, "minimum_support": int64(2), "maximum_length": int64(2)}, []any{})
	reject(m78Subgroup, al.Inputs{"rows": []any{al.Inputs{"features": ints(1), "positive": int64(1)}}, "minimum_support": int64(1), "maximum_terms": int64(1), "limit": int64(1)}, al.Invalid)
	check(m78Distinguish, al.Inputs{"query": ints(1, 1), "contrast": []any{}}, []any{al.Inputs{"features": []any{}}})
	check(m78Distinguish, al.Inputs{"query": ints(1, 1), "contrast": []any{ints(1, 1)}}, []any{})
	x := al.Inputs{"points": []any{ints(-2, 0), ints(-2, 1), ints(-2, -1), ints(-3, 0), ints(2, 0), ints(2, 1), ints(2, -1), ints(3, 0), ints(0, 0)}, "radius_squared": int64(4), "minimum_points": int64(4)}
	a, e := m78DBSCAN(t.Context(), x)
	if e != nil {
		t.Fatal(e)
	}
	p := a.(al.Inputs)["points"].([]any)[8].(al.Inputs)
	if p["kind"] != "ambiguous_border" {
		t.Fatal(p)
	}
	got, _ := json.Marshal(p["components"])
	if string(got) != "[0,4]" {
		t.Fatal(string(got))
	}
	reject(m78LOF, al.Inputs{"points": []any{ints(0), ints(0)}, "k": int64(1)}, al.Invalid)
	check(m78Graphlet, al.Inputs{"node_count": int64(4), "edges": []any{}}, []any{al.Inputs{"canonical_code": int64(0), "induced_count": int64(1)}})
	check(m78Depth, al.Inputs{"points": []any{ints(math.MinInt64, 0), ints(math.MaxInt64, 0), ints(0, 0), ints(0, 0)}, "queries": []any{ints(0, 0)}}, []any{al.Inputs{"ordinal": int64(0), "depth_count": int64(3), "coincident_count": int64(2), "depth_fraction": "3/4"}})
}

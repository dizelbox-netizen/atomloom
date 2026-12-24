package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestNetworkWave90ExactExample(t *testing.T) {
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
	d := read("../examples/network-wave90/input.json")
	want := read("../examples/network-wave90/expected.json")
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"between", n90Between, []string{"node_count", "edges"}},
		{"harmonic", n90Harmonic, []string{"node_count", "edges"}},
		{"katz", n90Katz, []string{"node_count", "edges", "alpha_numerator", "alpha_denominator"}},
		{"pagerank", n90PageRank, []string{"node_count", "edges", "damping_numerator", "damping_denominator"}},
		{"modularity", n90Modularity, []string{"node_count", "edges", "labels"}},
		{"greedy", n90Greedy, []string{"node_count", "edges"}},
		{"cut", n90Cut, []string{"node_count", "edges"}},
		{"truss", n90Truss, []string{"node_count", "edges"}},
		{"triad", n90Triad, []string{"node_count", "edges"}},
		{"burt", n90Burt, []string{"node_count", "edges"}},
		{"assort", n90Assort, []string{"node_count", "edges"}},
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
func TestNetworkWave90Boundaries(t *testing.T) {
	reject := func(f func(context.Context, al.Inputs) (any, error), in al.Inputs, code al.Code) {
		t.Helper()
		if v, e := f(t.Context(), in); v != nil || !al.Is(e, code) {
			t.Fatal(v, e)
		}
	}
	edge := func(u, v int64) al.Inputs { return al.Inputs{"from": u, "to": v} }
	reject(n90Between, al.Inputs{"node_count": int64(2), "edges": []any{edge(0, 1), edge(1, 0)}}, al.Invalid)
	reject(n90Harmonic, al.Inputs{"node_count": int64(2), "edges": []any{edge(0, 0)}}, al.Invalid)
	reject(n90Katz, al.Inputs{"node_count": int64(2), "edges": []any{edge(0, 1)}, "alpha_numerator": int64(1), "alpha_denominator": int64(1)}, al.Invalid)
	reject(n90PageRank, al.Inputs{"node_count": int64(2), "edges": []any{}, "damping_numerator": int64(1), "damping_denominator": int64(1)}, al.Invalid)
	reject(n90Modularity, al.Inputs{"node_count": int64(2), "edges": []any{}, "labels": []any{int64(0), int64(1)}}, al.Invalid)
	reject(n90Greedy, al.Inputs{"node_count": int64(2), "edges": []any{}}, al.Invalid)
	reject(n90Cut, al.Inputs{"node_count": int64(17), "edges": []any{}}, al.Limit)
	reject(n90Cut, al.Inputs{"node_count": int64(2), "edges": []any{}}, al.Invalid)
	reject(n90Truss, al.Inputs{"node_count": int64(2), "edges": []any{edge(0, 2)}}, al.Invalid)
	reject(n90Triad, al.Inputs{"node_count": int64(41), "edges": []any{}}, al.Limit)
	reject(n90Burt, al.Inputs{"node_count": int64(2), "edges": []any{edge(0, 0)}}, al.Invalid)
	reject(n90Assort, al.Inputs{"node_count": int64(2), "edges": []any{edge(0, 1), edge(1, 0)}}, al.Invalid)
	// A square has two shortest alternatives between opposite nodes, each vertex contributes 1/2.
	got, e := n90Between(t.Context(), al.Inputs{"node_count": int64(4), "edges": []any{edge(0, 1), edge(1, 2), edge(2, 3), edge(3, 0)}})
	if e != nil {
		t.Fatal(e)
	}
	a, _ := json.Marshal(got.(map[string]any)["vertex_betweenness"])
	if string(a) != "[\"1/2\",\"1/2\",\"1/2\",\"1/2\"]" {
		t.Fatal(string(a))
	}
	got, e = n90Triad(t.Context(), al.Inputs{"node_count": int64(2), "edges": []any{edge(0, 1), edge(1, 0)}})
	if e != nil {
		t.Fatal(e)
	}
	triads := got.(map[string]any)["triads"].([]any)
	if len(triads) != 16 {
		t.Fatal(len(triads))
	}
	for _, r := range triads {
		if r.(map[string]any)["count"] != int64(0) {
			t.Fatal(r)
		}
	}
}

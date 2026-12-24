package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestPlanarWave143Example(t *testing.T) {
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
	data := read("../examples/planar-wave143/input.json")
	want := read("../examples/planar-wave143/expected.json")
	for _, q := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"intersection", p143Intersection, []string{"left", "right"}},
		{"coverage", p143Coverage, []string{"polygons"}},
		{"noding", p143Noding, []string{"segments"}},
		{"walks", p143Walks, []string{"vertices", "edges"}},
		{"clip", p143ClipSegment, []string{"polygon", "segment"}},
		{"visibility", p143VisGraph, []string{"polygon"}},
		{"nesting", p143Nesting, []string{"rings", "queries"}},
		{"boolean", p143Boolean, []string{"polygons", "operation"}},
		{"grid", p143Grid, []string{"polygon", "x_boundaries", "y_boundaries"}},
		{"triangulation", p143MinTri, []string{"polygon"}},
		{"rectangles", p143RectPartition, []string{"grid"}},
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
	n, e := p143Noding(t.Context(), al.Inputs{"segments": data["noding_segments"]})
	if e != nil {
		t.Fatal(e)
	}
	q := n.(al.Inputs)
	w, e := p143Walks(t.Context(), al.Inputs{"vertices": q["vertices"], "edges": q["edges"]})
	if e != nil {
		t.Fatal(e)
	}
	a, _ := json.Marshal(w)
	b, _ := json.Marshal(want["walks"])
	if !bytes.Equal(a, b) {
		t.Fatalf("composed walks got %s want %s", a, b)
	}
}
func TestPlanarWave143RationalLexical(t *testing.T) {
	for _, s := range []string{"1e999999", "2/4", "-0", "1/0", "1.0", "0001"} {
		if _, e := p143Q(s); e == nil {
			t.Fatalf("accepted %s", s)
		}
	}
	for _, s := range []string{"0", "1", "-1", "-1/2", "100000000000000000000000000000000000000"} {
		q, e := p143Q(s)
		if e != nil || q.RatString() != s {
			t.Fatalf("refused %s", s)
		}
	}
}

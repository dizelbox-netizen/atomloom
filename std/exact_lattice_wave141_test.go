package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestLatticeWave141Example(t *testing.T) {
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
	data := read("../examples/lattice-wave141/input.json")
	want := read("../examples/lattice-wave141/expected.json")
	for _, q := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"dual", l141Dual, []string{"basis"}},
		{"lll", l141LLL, []string{"basis", "delta"}},
		{"hnf", l141Canonical, []string{"generators"}},
		{"cvp", l141CVP, []string{"basis", "target"}},
		{"intersection", l141Intersection, []string{"left", "right"}},
		{"congruence", l141Composite, []string{"modulus", "variables", "matrix", "rhs"}},
		{"affine", l141Affine, []string{"dimension", "modulus", "point", "generators"}},
		{"shells", l141Shells, []string{"basis", "radius"}},
		{"difference", l141Difference, []string{"moduli", "points"}},
		{"polyhedron", l141Poly, []string{"lower", "upper", "inequalities"}},
		{"voronoi", l141Voronoi, []string{"basis"}},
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
func TestLatticeWave141RationalAndBound(t *testing.T) {
	for _, s := range []string{"1e999999", "1/0", "2/4", "-0", "1.0", "0001"} {
		if _, e := l141Rat(s); e == nil {
			t.Fatalf("accepted %s", s)
		}
	}
	for _, s := range []string{"0", "1", "-1", "-1/2", "281474976710655"} {
		v, e := l141Rat(s)
		if e != nil || v.RatString() != s {
			t.Fatalf("refused %s", s)
		}
	}
	for _, tc := range []struct {
		q    string
		want int64
	}{{"0", 0}, {"1", 1}, {"2", 2}, {"9/4", 2}, {"16", 4}, {"17", 5}} {
		v, _ := l141Rat(tc.q)
		got, e := l141CeilSqrt(v)
		if e != nil || got != tc.want {
			t.Fatalf("ceil sqrt %s: %v %v", tc.q, got, e)
		}
	}
}

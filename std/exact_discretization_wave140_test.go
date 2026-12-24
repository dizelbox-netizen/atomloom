package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestDiscretizationWave140Example(t *testing.T) {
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
	data := read("../examples/discretization-wave140/input.json")
	want := read("../examples/discretization-wave140/expected.json")
	for _, q := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"assemble", d140Assemble, []string{"mesh", "diffusivity", "source"}},
		{"condense", d140Condense, []string{"matrix", "rhs", "equalities", "fixed"}},
		{"jump", d140Jump, []string{"mesh", "values", "diffusivity"}},
		{"refine", d140Refine, []string{"mesh", "marked_edges"}},
		{"remap", d140Remap, []string{"source_mesh", "target_mesh", "source_values"}},
		{"volume", d140Volume, []string{"boundaries", "diffusivity", "source", "left", "right"}},
		{"flux", d140Flux, []string{"balances", "edges"}},
		{"quad", d140Quad, []string{"vertices"}},
		{"recover", d140Recover, []string{"mesh", "values"}},
		{"prolong", d140Prolong, []string{"coarse_mesh", "points"}},
		{"level", d140Level, []string{"mesh", "values", "level"}},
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
				t.Fatal("missing inputs accepted")
			}
		})
	}
}

func TestDiscretizationWave140ConflictAndRationalLexical(t *testing.T) {
	for _, s := range []string{"1e999999", "-0", "2/4", "1/0", "1.0", "0001", "1234567890123456", "1/-2"} {
		if _, e := d140Rat(s); e == nil {
			t.Fatalf("accepted %s", s)
		}
	}
	for _, s := range []string{"0", "-1", "1/2", "-1/2", "281474976710655"} {
		q, e := d140Rat(s)
		if e != nil || q.RatString() != s {
			t.Fatalf("refused %s", s)
		}
	}
	decode := func(s string) al.Inputs {
		t.Helper()
		v, e := al.Decode([]byte(s))
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	for _, tc := range []struct{ input, status string }{
		{`{"matrix":[[1,0],[0,1]],"rhs":[0,0],"equalities":[[0,1,1],[0,1,2]],"fixed":[]}`, "inconsistent_equality"},
		{`{"matrix":[[1,0],[0,1]],"rhs":[0,0],"equalities":[[0,1,1]],"fixed":[[0,0],[1,0]]}`, "inconsistent_fixed"},
	} {
		v, e := d140Condense(t.Context(), decode(tc.input))
		if e != nil {
			t.Fatal(e)
		}
		if v.(al.Inputs)["status"] != tc.status {
			t.Fatalf("wrong contradiction %v", v)
		}
	}
}

package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExpressionWave142Example(t *testing.T) {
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
	data := read("../examples/expression-wave142/input.json")
	want := read("../examples/expression-wave142/expected.json")
	for _, q := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"gradient", e142Gradient, []string{"model", "point"}},
		{"hessian", e142Hessian, []string{"model", "point", "direction"}},
		{"taylor", e142Taylor, []string{"model", "point", "direction", "order"}},
		{"polynomial", e142Polynomial, []string{"model"}},
		{"identity", e142Identity, []string{"left", "right"}},
		{"interval", e142IntervalEval, []string{"model", "box"}},
		{"affine", e142Affine, []string{"model", "box"}},
		{"contract", e142Contract, []string{"model", "box", "target", "iterations"}},
		{"bernstein", e142Bernstein, []string{"model", "box"}},
		{"interval_gradient", e142IntervalGradient, []string{"model", "box"}},
		{"branch", e142Branch, []string{"model", "box", "leaf_limit"}},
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
func TestExpressionWave142RationalLexical(t *testing.T) {
	for _, s := range []string{"1e999999", "2/4", "-0", "1/0", "1.0", "0001"} {
		if _, e := e142Rat(s); e == nil {
			t.Fatalf("accepted %s", s)
		}
	}
	for _, s := range []string{"0", "1", "-1", "-1/2", "281474976710655"} {
		q, e := e142Rat(s)
		if e != nil || q.RatString() != s {
			t.Fatalf("refused %s", s)
		}
	}
}

package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestNumericalWave122Example(t *testing.T) {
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
	d := read("../examples/numerical-wave122/input.json")
	want := read("../examples/numerical-wave122/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"pchip", n122PCHIP, []string{"points"}},
		{"quad", n122Quadrature, []string{"nodes", "moments"}},
		{"rich", n122Richardson, []string{"samples", "ratio", "order"}},
		{"newton", n122Newton, []string{"coefficients", "lower", "upper"}},
		{"minimax", n122Minimax, []string{"points", "degree"}},
		{"envelope", n122Envelope, []string{"lines", "lower", "upper"}},
		{"regret", n122Regret, []string{"lines", "lower", "upper"}},
		{"morris", n122Morris, []string{"trajectories"}},
		{"sobol", n122Sobol, []string{"levels", "responses"}},
		{"shapley", n122Shapley, []string{"rows"}},
		{"coord", n122Coordinate, []string{"levels", "objective", "initial", "max_sweeps"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range c.keys {
				in[k] = d[c.name+"_"+k]
			}
			before, _ := json.Marshal(in)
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
			if !bytes.Equal(a, b) {
				t.Fatal(string(a), string(b))
			}
			after, _ := json.Marshal(in)
			if !bytes.Equal(before, after) {
				t.Fatal("mutation")
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, e = c.fn(ctx, in); al.CodeOf(e) != al.Canceled {
				t.Fatal("cancellation", e)
			}
		})
	}
}
func TestNumericalWave122Refusals(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{n122PCHIP, `{"points":false}`, al.Invalid},
		{n122Quadrature, `{"nodes":false,"moments":[{"numerator":2,"denominator":1},{"numerator":0,"denominator":1},{"numerator":2,"denominator":3},{"numerator":0,"denominator":1},{"numerator":2,"denominator":5}]}`, al.Invalid},
		{n122Richardson, `{"samples":false,"ratio":2,"order":1}`, al.Invalid},
		{n122Newton, `{"coefficients":false,"lower":1,"upper":2}`, al.Invalid},
		{n122Minimax, `{"points":false,"degree":2}`, al.Invalid},
		{n122Envelope, `{"lines":false,"lower":-1,"upper":4}`, al.Invalid},
		{n122Regret, `{"lines":false,"lower":-1,"upper":4}`, al.Invalid},
		{n122Morris, `{"trajectories":false}`, al.Invalid},
		{n122Sobol, `{"levels":false,"responses":[0,1,2,4,6,8]}`, al.Invalid},
		{n122Shapley, `{"rows":false}`, al.Invalid},
		{n122Coordinate, `{"levels":false,"objective":[5,3,4,2,4,1],"initial":[0,0],"max_sweeps":3}`, al.Invalid},
		{n122Quadrature, `{"nodes":[1,1],"moments":[{"numerator":1,"denominator":1},{"numerator":1,"denominator":1}]}`, al.Invalid},
		{n122Minimax, `{"points":[{"x":0,"y":1},{"x":1,"y":2}],"degree":2}`, al.Invalid},
		{n122Coordinate, `{"levels":[2,2],"objective":[1,2,3,4],"initial":[2,0],"max_sweeps":1}`, al.Invalid},

		{n122Quadrature, `{"nodes":[0,1,2,3,4,5,6,7,8],"moments":[{"numerator":1,"denominator":1}]}`, al.Limit},
		{n122Minimax, `{"points":[{"x":0,"y":1},{"x":1,"y":2}],"degree":4}`, al.Limit},
		{n122Sobol, `{"levels":[8,8,8],"responses":[]}`, al.Limit},
		{n122Coordinate, `{"levels":[8,8,8,8,8],"objective":[],"initial":[0,0,0,0,0],"max_sweeps":1}`, al.Limit},
	} {
		v, e := al.Decode([]byte(c.raw))
		if e != nil {
			t.Fatal(e)
		}
		got, e := c.fn(t.Context(), v.(al.Inputs))
		if got != nil || al.CodeOf(e) != c.code {
			t.Fatalf("%s: result=%v got %v want %v", c.raw, got, e, c.code)
		}
	}
}

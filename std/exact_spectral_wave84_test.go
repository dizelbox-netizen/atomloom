package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestSpectralWave84ExactExample(t *testing.T) {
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
	d := read("../examples/spectral-wave84/input.json")
	want := read("../examples/spectral-wave84/expected.json")
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"plu", m84PLU, []string{"matrix"}},
		{"minimal", m84Minimal, []string{"matrix"}},
		{"jordan", m84Jordan, []string{"matrix", "eigenvalues"}},
		{"drazin", m84Drazin, []string{"matrix"}},
		{"projectors", m84Projectors, []string{"matrix", "eigenvalues"}},
		{"cg", m84CG, []string{"matrix", "rhs", "initial", "iterations"}},
		{"sor", m84SOR, []string{"matrix", "rhs", "initial", "iterations", "omega_numerator", "omega_denominator"}},
		{"lanczos", m84Lanczos, []string{"matrix", "seed", "iterations"}},
		{"gersh", m84Gersh, []string{"matrix"}},
		{"exponential", m84Exp, []string{"matrix"}},
		{"schur", m84Schur, []string{"matrix", "split"}},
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
func TestSpectralWave84Boundaries(t *testing.T) {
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
	reject(m84PLU, al.Inputs{"matrix": []any{v(1, 2), v(2, 4)}}, al.Invalid)
	reject(m84Minimal, al.Inputs{"matrix": []any{v(1, 2)}}, al.Invalid)
	reject(m84Jordan, al.Inputs{"matrix": []any{v(0, 0), v(0, 1)}, "eigenvalues": v(0)}, al.Invalid)
	reject(m84Drazin, al.Inputs{"matrix": []any{[]any{true}}}, al.Invalid)
	reject(m84Projectors, al.Inputs{"matrix": []any{v(0, 1), v(0, 0)}, "eigenvalues": v(0)}, al.Invalid)
	reject(m84Projectors, al.Inputs{"matrix": []any{v(1, 0), v(0, 1)}, "eigenvalues": v(1, 2)}, al.Invalid)
	reject(m84CG, al.Inputs{"matrix": []any{v(0, 1), v(1, 0)}, "rhs": v(1, 1), "initial": v(0, 0), "iterations": int64(2)}, al.Invalid)
	reject(m84SOR, al.Inputs{"matrix": []any{v(0)}, "rhs": v(1), "initial": v(0), "iterations": int64(2), "omega_numerator": int64(1), "omega_denominator": int64(1)}, al.Invalid)
	reject(m84SOR, al.Inputs{"matrix": []any{v(1)}, "rhs": v(1), "initial": v(0), "iterations": int64(17), "omega_numerator": int64(1), "omega_denominator": int64(1)}, al.Limit)
	reject(m84Lanczos, al.Inputs{"matrix": []any{v(1)}, "seed": v(0), "iterations": int64(1)}, al.Invalid)
	reject(m84Gersh, al.Inputs{"matrix": []any{v(1, 1), v(0, 1)}}, al.Invalid)
	reject(m84Exp, al.Inputs{"matrix": []any{v(1)}}, al.Invalid)
	reject(m84Schur, al.Inputs{"matrix": []any{v(0, 1), v(1, 0)}, "split": int64(1)}, al.Invalid)
}

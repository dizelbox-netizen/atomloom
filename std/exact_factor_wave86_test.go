package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestFactorWave86ExactExample(t *testing.T) {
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
	d := read("../examples/factor-wave86/input.json")
	want := read("../examples/factor-wave86/expected.json")
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"eliminate", f86Eliminate, []string{"domains", "factors", "evidence", "eliminate"}},
		{"schedule", f86Schedule, []string{"domains", "scopes"}},
		{"map", f86MAP, []string{"domains", "factors", "evidence", "count"}},
		{"tree", f86Tree, []string{"domains", "factors", "evidence"}},
		{"loopy", f86Loopy, []string{"domains", "factors", "evidence", "rounds"}},
		{"gradient", f86Gradient, []string{"domains", "factors", "evidence"}},
		{"cnf", f86CNF, []string{"true_weights", "scale", "clauses"}},
		{"em", f86EM, []string{"counts", "component_weights", "category_weights"}},
		{"ds", f86DS, []string{"frame_size", "left", "right", "queries"}},
		{"coupling", f86Coupling, []string{"left", "right"}},
		{"credal", f86Credal, []string{"intervals", "scale", "likelihood", "event"}},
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
func TestFactorWave86Boundaries(t *testing.T) {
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
	factor := func(s, w []any) al.Inputs { return al.Inputs{"scope": s, "weights": w} }
	mass := func(m, w int64) al.Inputs { return al.Inputs{"mask": m, "weight": w} }
	reject(f86Eliminate, al.Inputs{"domains": v(2), "factors": []any{factor(v(0), v(0, 0))}, "evidence": v(), "eliminate": v()}, al.Invalid)
	reject(f86Schedule, al.Inputs{"domains": v(2, 2), "scopes": []any{v(0, 0)}}, al.Invalid)
	reject(f86Schedule, al.Inputs{"domains": v(4, 4, 4, 4, 4, 4, 4), "scopes": []any{v(0)}}, al.Limit)
	reject(f86MAP, al.Inputs{"domains": v(2), "factors": []any{factor(v(0), v(1, 1))}, "evidence": v(), "count": int64(65)}, al.Limit)
	reject(f86Tree, al.Inputs{"domains": v(2, 2), "factors": []any{factor(v(0, 1), v(1, 1, 1, 1)), factor(v(0, 1), v(1, 1, 1, 1))}, "evidence": v()}, al.Invalid)
	reject(f86Loopy, al.Inputs{"domains": v(2), "factors": []any{factor(v(0), v(1, 1))}, "evidence": v(), "rounds": int64(5)}, al.Limit)
	reject(f86Gradient, al.Inputs{"domains": v(2), "factors": []any{factor(v(0), v(1))}, "evidence": v()}, al.Invalid)
	reject(f86CNF, al.Inputs{"true_weights": v(1), "scale": int64(2), "clauses": []any{v(0)}}, al.Invalid)
	reject(f86EM, al.Inputs{"counts": v(1, 0), "component_weights": v(1, 1), "category_weights": []any{v(1, 0), v(0, 1)}}, al.Invalid)
	reject(f86DS, al.Inputs{"frame_size": int64(2), "left": []any{mass(1, 1)}, "right": []any{mass(2, 1)}, "queries": v(1)}, al.Invalid)
	reject(f86Coupling, al.Inputs{"left": v(0, 0), "right": v(1, 1)}, al.Invalid)
	reject(f86Credal, al.Inputs{"intervals": []any{al.Inputs{"lower": int64(0), "upper": int64(1)}}, "scale": int64(1), "likelihood": v(0, 1), "event": []any{false, true}}, al.Invalid)
	reject(f86Credal, al.Inputs{"intervals": []any{al.Inputs{"lower": int64(0), "upper": int64(1)}}, "scale": int64(1), "likelihood": v(1, 1), "event": []any{int64(0), true}}, al.Invalid)
}

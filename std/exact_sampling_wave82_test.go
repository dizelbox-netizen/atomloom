package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestSamplingWave82ExactExample(t *testing.T) {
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
	d := read("../examples/sampling-wave82/input.json")
	want := read("../examples/sampling-wave82/expected.json")
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"rejective", s82Rejective, []string{"weights", "count"}},
		{"pps", s82PPS, []string{"sizes", "count"}},
		{"twostage", s82TwoStage, []string{"population", "draws", "units_per_cluster"}},
		{"hh", s82HH, []string{"values", "weights", "draws"}},
		{"difference", s82Difference, []string{"sample", "population_size", "auxiliary_total", "coefficient_numerator", "coefficient_denominator"}},
		{"calibration", s82Calibration, []string{"features", "base_weights", "target", "allow_negative"}},
		{"rr", s82RR, []string{"positive_count", "sample_count", "yes_if_true", "yes_if_false", "scale", "true_prevalence"}},
		{"aoptimal", s82AOptimal, []string{"candidates", "count"}},
		{"coptimal", s82COptimal, []string{"candidates", "count", "contrast"}},
		{"lhs", s82LHS, []string{"ranks"}},
		{"oa", s82OA, []string{"runs", "levels", "strength"}},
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
func TestSamplingWave82Boundaries(t *testing.T) {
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
	reject(s82Rejective, al.Inputs{"weights": v(0, 1), "count": int64(1)}, al.Invalid)
	reject(s82Rejective, al.Inputs{"weights": []any{true, int64(1)}, "count": int64(1)}, al.Invalid)
	reject(s82PPS, al.Inputs{"sizes": v(65536, 1), "count": int64(1)}, al.Limit)
	reject(s82PPS, al.Inputs{"sizes": v(3, 1), "count": int64(2)}, al.Invalid)
	reject(s82TwoStage, al.Inputs{"population": []any{v(1, 2), v(3, 4)}, "draws": []any{v(0, 1), v(0, 0)}, "units_per_cluster": int64(1)}, al.Invalid)
	reject(s82HH, al.Inputs{"values": v(1), "weights": v(1), "draws": v(0)}, al.Invalid)
	reject(s82RR, al.Inputs{"positive_count": int64(1), "sample_count": int64(2), "yes_if_true": int64(1), "yes_if_false": int64(1), "scale": int64(1), "true_prevalence": int64(0)}, al.Invalid)
	reject(s82Calibration, al.Inputs{"features": []any{v(1), v(1)}, "base_weights": v(1, 1), "target": v(-1), "allow_negative": false}, al.Invalid)
	reject(s82AOptimal, al.Inputs{"candidates": []any{v(1, 1), v(1, 1)}, "count": int64(2)}, al.Invalid)
	reject(s82COptimal, al.Inputs{"candidates": []any{v(1, 0), v(0, 1)}, "count": int64(2), "contrast": v(1)}, al.Invalid)
	reject(s82LHS, al.Inputs{"ranks": []any{v(0, 0), v(1, 0)}}, al.Invalid)
	reject(s82OA, al.Inputs{"runs": []any{v(0, 0, 0)}, "levels": int64(8), "strength": int64(3)}, al.Limit)
	reject(s82OA, al.Inputs{"runs": []any{v(0, 2)}, "levels": int64(2), "strength": int64(1)}, al.Invalid)
}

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

func TestRobustWave80ExactExample(t *testing.T) {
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
	d := read("../examples/robust-wave80/input.json")
	want := read("../examples/robust-wave80/expected.json")
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"variance", r80Variance, []string{"intervals"}}, {"covariance", r80Cov, []string{"pairs"}}, {"kendall", r80Kendall, []string{"pairs"}}, {"mom", r80MoM, []string{"groups"}}, {"scales", r80Scales, []string{"samples"}}, {"mcd", r80MCD, []string{"points", "keep"}}, {"lts", r80LTS, []string{"pairs", "keep"}}, {"quantile", r80Quantile, []string{"pairs", "tau_numerator", "tau_denominator"}}, {"minimax", r80Minimax, []string{"pairs"}}, {"consensus", r80Consensus, []string{"pairs", "tolerance"}}, {"deletion", r80Delete, []string{"samples", "delete_count"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range c.keys {
				v := k
				if k == "pairs" {
					v = "line_pairs"
					if c.name == "covariance" || c.name == "kendall" {
						v = "interval_pairs"
					}
				}
				if k == "keep" {
					v = c.name + "_" + k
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
func TestRobustWave80Boundaries(t *testing.T) {
	ints := func(x ...int64) []any {
		a := []any{}
		for _, v := range x {
			a = append(a, v)
		}
		return a
	}
	interval := func(a, b int64) al.Inputs { return al.Inputs{"lower": a, "upper": b} }
	pair := func(a, b, c, d int64) al.Inputs {
		return al.Inputs{"x_lower": a, "x_upper": b, "y_lower": c, "y_upper": d}
	}
	point := func(x, y int64) al.Inputs { return al.Inputs{"x": x, "y": y} }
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
	check(r80Variance, al.Inputs{"intervals": []any{interval(0, 2), interval(1, 3)}}, al.Inputs{"minimum_variance": "0", "minimum_witness": []any{"1", "1"}, "maximum_variance": "9/2", "maximum_witness": ints(0, 3)})
	reject(r80Cov, al.Inputs{"pairs": []any{pair(1, 0, 0, 1), pair(0, 1, 0, 1)}}, al.Invalid)
	reject(r80Kendall, al.Inputs{"pairs": []any{pair(0, 65536, 0, 0), pair(0, 0, 0, 0)}}, al.Limit)
	check(r80MoM, al.Inputs{"groups": []any{ints(math.MinInt64, math.MaxInt64), ints(1)}}, al.Inputs{"group_means": []any{"-1/2", "1"}, "median_of_means": "1/4"})
	check(r80Scales, al.Inputs{"samples": ints(math.MinInt64, math.MaxInt64)}, al.Inputs{"pair_count": int64(1), "qn_order_ordinal_one_based": int64(1), "qn_raw": "18446744073709551615", "sn_raw": "18446744073709551615", "shamos_raw": "18446744073709551615"})
	check(r80MCD, al.Inputs{"points": []any{ints(0), ints(0), ints(1)}, "keep": int64(2)}, al.Inputs{"kept_ordinals": ints(0, 1), "mean": []any{"0"}, "sample_covariance": []any{[]any{"0"}}, "determinant": "0", "singular": true})
	check(r80LTS, al.Inputs{"pairs": []any{point(1, 1), point(1, 1), point(2, 5)}, "keep": int64(2)}, al.Inputs{"kept_ordinals": ints(0, 1), "intercept": "1", "slope": "0", "trimmed_sse": "0", "subset_slope_identifiable": false})
	reject(r80Quantile, al.Inputs{"pairs": []any{point(0, 0), point(0, 1)}, "tau_numerator": int64(1), "tau_denominator": int64(2)}, al.Invalid)
	check(r80Minimax, al.Inputs{"pairs": []any{point(0, 0), point(1, 1), point(2, 0)}}, al.Inputs{"intercept": "1/2", "slope": "0", "maximum_absolute_residual": "1/2", "slope_seed_pair": ints(0, 2)})
	reject(r80Consensus, al.Inputs{"pairs": []any{point(0, 0), point(1, 1)}, "tolerance": int64(-1)}, al.Invalid)
	check(r80Delete, al.Inputs{"samples": ints(5, 5, 5), "delete_count": int64(1)}, al.Inputs{"subset_count": int64(3), "minimum_variance": "0", "maximum_variance": "0", "minimum_kept_ordinals": ints(0, 1), "maximum_kept_ordinals": ints(0, 1)})
}

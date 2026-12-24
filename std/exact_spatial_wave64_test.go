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

func TestSpatialWave64ExactExample(t *testing.T) {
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
	d := read("../examples/spatial-wave64/input.json")
	want := read("../examples/spatial-wave64/expected.json")
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"local", s64LocalMoran, []string{"values", "edges"}}, {"geary", s64Geary, []string{"values", "edges"}}, {"join_counts", s64Join, []string{"labels", "edges"}}, {"quadrat", s64Quadrat, []string{"points", "rectangle", "columns", "rows"}}, {"ripley", s64Ripley, []string{"points", "rectangle", "upper_squared"}}, {"idw", s64IDW, []string{"stations", "queries"}}, {"mantel", s64Mantel, []string{"left", "right"}}, {"directional", s64Directional, []string{"points", "upper_squared", "direction", "tan_numerator", "tan_denominator"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range c.keys {
				v := k
				if c.name == "directional" && k == "points" {
					v = "valued_points"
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
func TestSpatialWave64Boundaries(t *testing.T) {
	p := func(x, y int64) al.Inputs { return al.Inputs{"x": x, "y": y} }
	v := func(x, y, z int64) al.Inputs { return al.Inputs{"x": x, "y": y, "value": z} }
	rect := func(x0, y0, x1, y1 int64) al.Inputs { return al.Inputs{"xmin": x0, "ymin": y0, "xmax": x1, "ymax": y1} }
	edge := func(i, j, w int64) al.Inputs { return al.Inputs{"from": i, "to": j, "weight": w} }
	ints := func(x ...int64) []any {
		a := []any{}
		for _, v := range x {
			a = append(a, v)
		}
		return a
	}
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
	reject(s64LocalMoran, al.Inputs{"values": ints(1, 1), "edges": []any{edge(0, 1, 1)}}, al.Invalid)
	reject(s64Geary, al.Inputs{"values": ints(0, 1), "edges": []any{edge(0, 1, 1), edge(0, 1, 1)}}, al.Invalid)
	check(s64Join, al.Inputs{"labels": ints(0, 1, 0), "edges": []any{edge(0, 1, math.MaxInt64), edge(1, 2, math.MaxInt64)}}, al.Inputs{"zero_zero_count": int64(0), "mixed_count": int64(2), "one_one_count": int64(0), "zero_zero_weight": "0", "mixed_weight": "18446744073709551614", "one_one_weight": "0"})
	reject(s64Quadrat, al.Inputs{"points": []any{p(4, 1)}, "rectangle": rect(0, 0, 4, 4), "columns": int64(2), "rows": int64(2)}, al.Invalid)
	check(s64Quadrat, al.Inputs{"points": []any{p(0, 0), p(2, 2)}, "rectangle": rect(0, 0, 4, 4), "columns": int64(2), "rows": int64(2)}, al.Inputs{"counts_row_major": ints(1, 0, 0, 1), "pearson_dispersion": "2", "variance_to_mean": "2/3"})
	reject(s64Ripley, al.Inputs{"points": []any{p(0, 0), p(0, 0)}, "rectangle": rect(0, 0, 4, 4), "upper_squared": ints(1)}, al.Invalid)
	check(s64Ripley, al.Inputs{"points": []any{p(0, 0), p(1, 0)}, "rectangle": rect(0, 0, 4, 4), "upper_squared": ints(1)}, []any{al.Inputs{"upper_squared": int64(1), "ordered_pair_count": int64(2), "translation_k": "64/3"}})
	reject(s64IDW, al.Inputs{"stations": []any{v(0, 0, 1), v(0, 0, 2)}, "queries": []any{p(1, 0)}}, al.Invalid)
	check(s64IDW, al.Inputs{"stations": []any{v(math.MinInt64, 0, math.MinInt64), v(math.MaxInt64, 0, math.MaxInt64)}, "queries": []any{p(math.MinInt64, 0)}}, []any{al.Inputs{"ordinal": int64(0), "prediction": "-9223372036854775808", "coincident_station": int64(0)}})
	reject(s64Mantel, al.Inputs{"left": []any{ints(0, 1, 1), ints(1, 0, 1), ints(1, 1, 0)}, "right": []any{ints(0, 1, 2), ints(1, 0, 3), ints(2, 3, 0)}}, al.Invalid)
	check(s64Directional, al.Inputs{"points": []any{v(0, 0, 0), v(1, 1, 2)}, "upper_squared": ints(2), "direction": p(1, 0), "tan_numerator": int64(1), "tan_denominator": int64(1)}, al.Inputs{"bins": []any{al.Inputs{"upper_squared": int64(2), "pair_count": int64(1), "semivariance": "2"}}, "coincident_pair_count": int64(0), "angular_excluded_pair_count": int64(0), "radial_excluded_pair_count": int64(0)})
}

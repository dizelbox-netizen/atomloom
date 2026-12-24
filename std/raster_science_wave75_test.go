package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"math/big"
	"reflect"
	"testing"
)

func w75A(v ...any) []any {
	if v == nil {
		return []any{}
	}
	return v
}
func w75Row(v ...int64) []any {
	o := []any{}
	for _, x := range v {
		o = append(o, x)
	}
	return o
}
func TestRasterScienceWave75(t *testing.T) {
	a, r := w75A, w75Row
	g := a(r(1, 2), r(3, 4))
	k := al.Inputs{"grid": g, "radius": int64(0), "k_numerator": int64(0), "k_denominator": int64(1)}
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		key  string
		want any
	}{
		{w75Area, al.Inputs{"grid": g, "rows": int64(1), "columns": int64(1)}, "samples", a(a("5/2"))},
		{w75Wave, al.Inputs{"grid": a(r(1, 2, 3)), "inverse": false}, "grid", a(r(1, 3, 0))},
		{w75Radon, al.Inputs{"grid": g, "dx": int64(1), "dy": int64(0)}, "bins", a(al.Inputs{"offset": int64(0), "count": int64(2), "sum": "3"}, al.Inputs{"offset": int64(1), "count": int64(2), "sum": "7"})},
		{w75NCC, al.Inputs{"grid": a(r(1, 2, 1)), "template": a(r(1, 2))}, "scores", a(a("1", "-1"))},
		{w75Reconstruct, al.Inputs{"marker": a(r(3, 0, 0)), "mask": a(r(3, 1, 3)), "connectivity": int64(4), "mode": "dilation"}, "grid", a(r(3, 1, 1))},
		{w75Flood, al.Inputs{"grid": a(r(0, 2, 0)), "seeds": a(al.Inputs{"row": int64(0), "column": int64(0), "label": int64(1)}, al.Inputs{"row": int64(0), "column": int64(2), "label": int64(2)}), "connectivity": int64(4)}, "tie_counts", a(r(1, 2, 1))},
		{w75GLCM, al.Inputs{"grid": a(r(0, 1, 0)), "levels": int64(2), "dx": int64(1), "dy": int64(0)}, "contrast", "1"},
		{w75Sauvola, al.Inputs{"grid": g, "radius": int64(0), "k_numerator": int64(0), "k_denominator": int64(1), "dynamic_range": int64(1)}, "dark", a(a(true, true), a(true, true))},
		{w75Harris, k, "tensor", a(a(al.Inputs{"xx": "1", "yy": "4", "xy": "2", "response": "0"}, al.Inputs{"xx": "1", "yy": "4", "xy": "2", "response": "0"}), a(al.Inputs{"xx": "1", "yy": "4", "xy": "2", "response": "0"}, al.Inputs{"xx": "1", "yy": "4", "xy": "2", "response": "0"}))},
		{w75Persistence, al.Inputs{"grid": a(r(3, 1, 3)), "connectivity": int64(4)}, "intervals", a(al.Inputs{"row": int64(0), "column": int64(0), "birth": int64(3), "death": nil, "persistence": nil}, al.Inputs{"row": int64(0), "column": int64(2), "birth": int64(3), "death": int64(1), "persistence": "2"})},
		{w75Region, al.Inputs{"grid": a(r(1, 1), r(0, 1)), "background": int64(0)}, "regions", a(al.Inputs{"label": int64(1), "area": int64(3), "perimeter": int64(8), "min_row": int64(0), "min_column": int64(0), "end_row": int64(2), "end_column": int64(2), "centroid_row": "1/3", "centroid_column": "2/3", "variance_row": "2/9", "variance_column": "2/9", "covariance": "1/9"})},
	} {
		got, e := x.fn(t.Context(), x.in)
		if e != nil || !reflect.DeepEqual(got.(al.Inputs)[x.key], x.want) {
			t.Fatal(x.key, got, e, x.want)
		}
	}
	// Exhaustive signed 2x3 binary grids, independent area integral and CDF round trip.
	for m := 0; m < 64; m++ {
		g := a(r(), r())
		var sum int64
		for i := 0; i < 6; i++ {
			v := int64(-2)
			if m>>i&1 != 0 {
				v = 3
			}
			sum += v
			row := g[i/3].([]any)
			g[i/3] = append(row, v)
		}
		f, e := w75Wave(t.Context(), al.Inputs{"grid": g, "inverse": false})
		if e != nil {
			t.Fatal(m, e)
		}
		z, e := w75Wave(t.Context(), al.Inputs{"grid": f.(al.Inputs)["grid"], "inverse": true})
		if e != nil || !reflect.DeepEqual(z.(al.Inputs)["grid"], g) {
			t.Fatal(m, z, e)
		}
		v, e := w75Area(t.Context(), al.Inputs{"grid": g, "rows": int64(1), "columns": int64(1)})
		if e != nil || v.(al.Inputs)["samples"].([]any)[0].([]any)[0] != new(big.Rat).SetFrac64(sum, 6).RatString() {
			t.Fatal(m, v, e)
		}
	}
	// All 81 valid 2x2 marker/mask binary pairs, brute synchronous dilation fixed point.
	for m := 0; m < 81; m++ {
		z := m
		av, bv := [4]int64{}, [4]int64{}
		for i := 0; i < 4; i++ {
			d := z % 3
			z /= 3
			if d > 0 {
				bv[i] = 1
			}
			if d == 2 {
				av[i] = 1
			}
		}
		marker := a(r(av[:2]...), r(av[2:]...))
		mask := a(r(bv[:2]...), r(bv[2:]...))
		for {
			next := av
			for i := 0; i < 4; i++ {
				for _, j := range []int{i ^ 1, i ^ 2} {
					next[i] = max(next[i], min(av[j], bv[i]))
				}
			}
			if next == av {
				break
			}
			av = next
		}
		got, e := w75Reconstruct(t.Context(), al.Inputs{"marker": marker, "mask": mask, "mode": "dilation", "connectivity": int64(4)})
		if e != nil || !reflect.DeepEqual(got.(al.Inputs)["grid"], a(r(av[:2]...), r(av[2:]...))) {
			t.Fatal(m, got, e)
		}
	}
	got, e := w75Area(t.Context(), al.Inputs{"grid": a(r(math.MinInt64, math.MaxInt64)), "rows": int64(1), "columns": int64(1)})
	if e != nil || !reflect.DeepEqual(got.(al.Inputs)["samples"], a(a("-1/2"))) {
		t.Fatal(got, e)
	}
	for _, x := range []struct {
		fn func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{w75Wave, al.Inputs{"grid": a(r(math.MinInt64, math.MaxInt64)), "inverse": false}},
		{w75Radon, al.Inputs{"grid": g, "dx": int64(2), "dy": int64(2)}},
		{w75Reconstruct, al.Inputs{"marker": a(r(1)), "mask": a(r(0)), "mode": "dilation", "connectivity": int64(4)}},
		{w75NCC, al.Inputs{"grid": g, "template": a(r(1))}},
	} {
		if _, e := x.fn(t.Context(), x.in); e == nil {
			t.Fatal("invalid admitted", x.in)
		}
	}
}

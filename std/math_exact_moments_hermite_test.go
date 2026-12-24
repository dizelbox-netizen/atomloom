package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestExactMomentsHermite(t *testing.T) {
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for i, x := range v {
			a[i] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	p := func(x, y int64) al.Inputs { return al.Inputs{"x": x, "y": y} }
	v := func(x, y, z int64) al.Inputs { return al.Inputs{"x": x, "y": y, "z": z} }
	h := func(x, y, d int64) al.Inputs { return al.Inputs{"x": x, "y": y, "derivative": d} }
	trial := func(n, d int64) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	type fn func(context.Context, al.Inputs) (any, error)
	for _, tt := range []struct {
		name string
		f    fn
		in   al.Inputs
		want any
	}{
		{"polygon", math36Polygon, al.Inputs{"points": []any{p(0, 0), p(2, 0), p(2, 2), p(0, 2)}}, al.Inputs{"area": rat("4", "1"), "centroid": al.Inputs{"x": rat("1", "1"), "y": rat("1", "1")}, "origin": al.Inputs{"xx": rat("16", "3"), "yy": rat("16", "3"), "xy": rat("4", "1")}, "central": al.Inputs{"xx": rat("4", "3"), "yy": rat("4", "3"), "xy": rat("0", "1")}}},
		{"triangle", math36Triangle, al.Inputs{"vertices": []any{v(0, 0, 0), v(2, 0, 0), v(0, 2, 0)}}, al.Inputs{"area_squared": rat("4", "1"), "oriented_double_area_vector": []any{"0", "0", "4"}, "degenerate": false}},
		{"triangle_degenerate", math36Triangle, al.Inputs{"vertices": []any{v(0, 0, 0), v(1, 1, 1), v(2, 2, 2)}}, al.Inputs{"area_squared": rat("0", "1"), "oriented_double_area_vector": []any{"0", "0", "0"}, "degenerate": true}},
		{"hermite", math36Hermite, al.Inputs{"points": []any{h(0, 0, 0), h(1, 1, 2)}}, []any{rat("0", "1"), rat("0", "1"), rat("1", "1"), rat("0", "1")}},
		{"matrix_sum", math36MatrixSum, al.Inputs{"matrix": []any{ints(1, 1), ints(0, 1)}, "exponent": int64(2)}, []any{[]any{"3", "3"}, []any{"0", "3"}}},
		{"conditional", math36Conditional, al.Inputs{"trials": []any{trial(1, 2), trial(1, 3)}, "successes": int64(1)}, al.Inputs{"conditioning_probability": rat("1", "2"), "defined": true, "marginals": []any{al.Inputs{"trial": int64(0), "conditional_success": rat("2", "3")}, al.Inputs{"trial": int64(1), "conditional_success": rat("1", "3")}}}},
		{"conditional_impossible", math36Conditional, al.Inputs{"trials": []any{trial(0, 1)}, "successes": int64(1)}, al.Inputs{"conditioning_probability": rat("0", "1"), "defined": false, "marginals": []any{al.Inputs{"trial": int64(0), "conditional_success": nil}}}},
		{"copula", math36Copula, al.Inputs{"rows": []any{p(1, 2), p(2, 1)}, "bins": int64(2)}, al.Inputs{"count": int64(2), "bins": int64(2), "counts": []any{ints(0, 1), ints(1, 0)}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, e := tt.f(t.Context(), tt.in)
			if e != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tt.want)
			}
			ctx, stop := context.WithCancel(t.Context())
			stop()
			if got, e := tt.f(ctx, tt.in); got != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("cancel %v %v", got, e)
			}
		})
	}
	for _, tt := range []struct {
		f    fn
		in   al.Inputs
		code al.Code
	}{
		{math36Polygon, al.Inputs{"points": []any{p(0, 0), p(2, 2), p(0, 2), p(2, 0)}}, al.Invalid},
		{math36Triangle, al.Inputs{"vertices": []any{v(0, 0, 0), v(1, 1, 1)}}, al.Invalid},
		{math36Hermite, al.Inputs{"points": []any{h(0, 0, 0), h(0, 1, 2)}}, al.Invalid},
		{math36MatrixSum, al.Inputs{"matrix": []any{ints(1, 2)}, "exponent": int64(2)}, al.Invalid},
		{math36Conditional, al.Inputs{"trials": []any{trial(2, 1)}, "successes": int64(1)}, al.Invalid},
		{math36Copula, al.Inputs{"rows": []any{p(0, 0)}, "bins": int64(17)}, al.Limit},
	} {
		if got, e := tt.f(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal got %v %v want %v", got, e, tt.code)
		}
	}
}

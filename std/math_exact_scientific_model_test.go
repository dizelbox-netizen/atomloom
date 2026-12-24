package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestExactScientificModel(t *testing.T) {
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for i, x := range v {
			a[i] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	point := func(x, y int64) al.Inputs { return al.Inputs{"x": x, "y": y} }
	p3 := func(x, y, z int64) al.Inputs { return al.Inputs{"x": x, "y": y, "z": z} }
	rows := []any{al.Inputs{"value": int64(1), "weight": int64(2)}, al.Inputs{"value": int64(5), "weight": int64(3)}}
	vertices := []any{p3(0, 0, 0), p3(2, 0, 0), p3(0, 2, 0), p3(0, 0, 2)}
	type fn func(context.Context, al.Inputs) (any, error)
	for _, tt := range []struct {
		name string
		f    fn
		in   al.Inputs
		want any
	}{
		{"spline", sci35Spline, al.Inputs{"points": []any{point(0, 0), point(1, 1), point(2, 0)}}, []any{al.Inputs{"left": int64(0), "right": int64(1), "a": rat("0", "1"), "b": rat("3", "2"), "c": rat("0", "1"), "d": rat("-1", "2")}, al.Inputs{"left": int64(1), "right": int64(2), "a": rat("1", "1"), "b": rat("0", "1"), "c": rat("-3", "2"), "d": rat("1", "2")}}},
		{"kron", sci35Kronecker, al.Inputs{"left": []any{ints(1, 2)}, "right": []any{ints(3), ints(4)}}, []any{[]any{"3", "6"}, []any{"4", "8"}}},
		{"jacobi", sci35Jacobi, al.Inputs{"matrix": []any{ints(2, 1), ints(1, 2)}, "rhs": ints(3, 3), "initial": ints(0, 0), "iterations": int64(1)}, []any{al.Inputs{"iteration": int64(0), "values": []any{rat("0", "1"), rat("0", "1")}, "residual_squared": rat("18", "1")}, al.Inputs{"iteration": int64(1), "values": []any{rat("3", "2"), rat("3", "2")}, "residual_squared": rat("9", "2")}}},
		{"circle", sci35Circle, al.Inputs{"points": []any{point(0, 0), point(2, 0), point(0, 2)}}, al.Inputs{"center": al.Inputs{"x": rat("1", "1"), "y": rat("1", "1")}, "radius_squared": rat("2", "1")}},
		{"tetra", sci35Tetrahedron, al.Inputs{"vertices": vertices, "point": p3(1, 0, 0)}, al.Inputs{"weights": []any{rat("1", "2"), rat("1", "2"), rat("0", "1"), rat("0", "1")}, "inside_or_boundary": true, "signed_six_volume": "8"}},
		{"tail", sci35Tail, al.Inputs{"rows": rows, "numerator": int64(1), "denominator": int64(2), "upper": false}, al.Inputs{"mean": rat("9", "5"), "mass": rat("5", "2"), "cutoff": int64(5), "cutoff_used_mass": rat("1", "2"), "total_weight": "5"}},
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
		{sci35Spline, al.Inputs{"points": []any{point(0, 1), point(0, 2)}}, al.Invalid},
		{sci35Kronecker, al.Inputs{"left": []any{ints(1), ints(2, 3)}, "right": []any{ints(1)}}, al.Invalid},
		{sci35Jacobi, al.Inputs{"matrix": []any{ints(0)}, "rhs": ints(1), "initial": ints(0), "iterations": int64(1)}, al.Invalid},
		{sci35Circle, al.Inputs{"points": []any{point(0, 0), point(1, 1), point(2, 2)}}, al.Invalid},
		{sci35Tetrahedron, al.Inputs{"vertices": []any{p3(0, 0, 0), p3(0, 0, 0), p3(0, 0, 0), p3(0, 0, 0)}, "point": p3(1, 0, 0)}, al.Invalid},
		{sci35Tail, al.Inputs{"rows": rows, "numerator": int64(0), "denominator": int64(1), "upper": false}, al.Invalid},
	} {
		if got, e := tt.f(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal got %v %v want %v", got, e, tt.code)
		}
	}
}

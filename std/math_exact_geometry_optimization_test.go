package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactGeometryOptimization(t *testing.T) {
	i := func(v int64) int64 { return v }
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for j, x := range v {
			a[j] = x
		}
		return a
	}
	p := func(x, y int64) al.Inputs { return al.Inputs{"x": x, "y": y} }
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	rp := func(xn, xd, yn, yd string) al.Inputs { return al.Inputs{"x": rat(xn, xd), "y": rat(yn, yd)} }
	rect := func(x1, y1, x2, y2 int64) al.Inputs { return al.Inputs{"x1": x1, "y1": y1, "x2": x2, "y2": y2} }
	ring := func(x1, y1, x2, y2 int64) []any { return []any{p(x1, y1), p(x2, y1), p(x2, y2), p(x1, y2)} }
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	box := rect(0, 0, 2, 2)
	clip := func(a, b al.Inputs) al.Inputs { return al.Inputs{"a": a, "b": b, "rectangle": box} }
	clipOut := func(kind string, l, h, s, e any) al.Inputs {
		return al.Inputs{"kind": kind, "t_start": l, "t_end": h, "start": s, "end": e}
	}
	for _, tt := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{"lattice", geom22Lattice, al.Inputs{"points": ring(0, 0, 2, 2)}, al.Inputs{"twice_area": "8", "boundary_points": "8", "interior_points": "1"}},
		{"lattice_triangle", geom22Lattice, al.Inputs{"points": []any{p(0, 0), p(3, 0), p(0, 3)}}, al.Inputs{"twice_area": "9", "boundary_points": "9", "interior_points": "1"}},
		{"clip", geom22Clip, clip(p(-1, 1), p(3, 1)), clipOut("segment", rat("1", "4"), rat("3", "4"), rp("0", "1", "1", "1"), rp("2", "1", "1", "1"))},
		{"clip_none", geom22Clip, clip(p(-1, -1), p(3, -1)), clipOut("none", nil, nil, nil, nil)},
		{"clip_touch", geom22Clip, clip(p(-1, 1), p(1, -1)), clipOut("point", rat("1", "2"), rat("1", "2"), rp("0", "1", "0", "1"), rp("0", "1", "0", "1"))},
		{"clip_degenerate", geom22Clip, clip(p(1, 1), p(1, 1)), clipOut("point", rat("0", "1"), rat("1", "1"), rp("1", "1", "1", "1"), rp("1", "1", "1", "1"))},
		{"intersection", geom22ConvexIntersection, al.Inputs{"left": ring(0, 0, 2, 2), "right": ring(1, 1, 3, 3)}, al.Inputs{"intersection_area": rat("1", "1"), "union_area": rat("7", "1")}},
		{"intersection_touch", geom22ConvexIntersection, al.Inputs{"left": ring(0, 0, 2, 2), "right": ring(2, 0, 4, 2)}, al.Inputs{"intersection_area": rat("0", "1"), "union_area": rat("8", "1")}},
		{"bezier", geom22Bezier, al.Inputs{"points": []any{p(0, 0), p(0, 2), p(2, 2)}, "numerator": i(1), "denominator": i(2)}, rp("1", "2", "3", "2")},
		{"bezier_wide", geom22Bezier, al.Inputs{"points": []any{p(lo, hi), p(hi, lo)}, "numerator": i(1), "denominator": i(2)}, rp("-1", "2", "-1", "2")},
		{"huffman", geom22Huffman, al.Inputs{"weights": ints(1, 2, 3)}, al.Inputs{"lengths": ints(2, 2, 1), "weighted_length": "9"}},
		{"huffman_tie", geom22Huffman, al.Inputs{"weights": ints(1, 1, 1)}, al.Inputs{"lengths": ints(2, 2, 1), "weighted_length": "5"}},
		{"huffman_single", geom22Huffman, al.Inputs{"weights": ints(hi)}, al.Inputs{"lengths": ints(0), "weighted_length": "0"}},
		{"subarray", geom22Subarray, al.Inputs{"samples": ints(-1, 3, 2), "min_length": i(1), "max_length": i(2)}, al.Inputs{"start": i(1), "end": i(3), "sum": "5"}},
		{"subarray_tie", geom22Subarray, al.Inputs{"samples": ints(0, 0, 0), "min_length": i(1), "max_length": i(2)}, al.Inputs{"start": i(0), "end": i(1), "sum": "0"}},
		{"subarray_wide", geom22Subarray, al.Inputs{"samples": ints(hi, hi), "min_length": i(2), "max_length": i(2)}, al.Inputs{"start": i(0), "end": i(2), "sum": "18446744073709551614"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, e := tt.fn(t.Context(), tt.in)
			if e != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tt.want)
			}
			ctx, stop := context.WithCancel(t.Context())
			stop()
			if got, e := tt.fn(ctx, tt.in); got != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("cancel %v %v", got, e)
			}
		})
	}
	for j, tt := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{geom22Lattice, al.Inputs{"points": []any{p(0, 0), p(2, 2), p(0, 2), p(2, 0)}}, al.Invalid},
		{geom22Lattice, al.Inputs{"points": make([]any, 257)}, al.Limit},
		{geom22Clip, al.Inputs{"a": p(0, 0), "b": p(1, 1), "rectangle": rect(1, 0, 0, 1)}, al.Invalid},
		{geom22ConvexIntersection, al.Inputs{"left": []any{p(0, 0), p(2, 0), p(1, 1), p(2, 2), p(0, 2)}, "right": ring(0, 0, 2, 2)}, al.Invalid},
		{geom22Bezier, al.Inputs{"points": []any{p(0, 0)}, "numerator": i(2), "denominator": i(1)}, al.Invalid},
		{geom22Bezier, al.Inputs{"points": make([]any, 33), "numerator": i(1), "denominator": i(2)}, al.Limit},
		{geom22Huffman, al.Inputs{"weights": ints(1, 0)}, al.Invalid},
		{geom22Huffman, al.Inputs{"weights": make([]any, 129)}, al.Limit},
		{geom22Subarray, al.Inputs{"samples": ints(1, 2), "min_length": i(2), "max_length": i(1)}, al.Invalid},
	} {
		if got, e := tt.fn(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal %d %v %v", j, got, e)
		}
	}
}

package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactPlanarGeometry(t *testing.T) {
	i := func(v int64) int64 { return v }
	p := func(a, b int64) al.Inputs { return al.Inputs{"x": a, "y": b} }
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	rp := func(xn, xd, yn, yd string) al.Inputs { return al.Inputs{"x": rat(xn, xd), "y": rat(yn, yd)} }
	rect := func(a, b, c, d int64) al.Inputs { return al.Inputs{"x1": a, "y1": b, "x2": c, "y2": d} }
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	tests := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		key  string
		cap  int
	}{
		{"hull", planarHull, al.Inputs{"points": []any{p(1, 1), p(0, 0), p(2, 0), p(2, 2), p(0, 2), p(0, 0)}}, al.Inputs{"ordinals": []any{i(1), i(2), i(3), i(4)}, "twice_area": "8"}, "points", 4096},
		{"cross", planarIntersection, al.Inputs{"a": p(0, 0), "b": p(1, 1), "c": p(0, 1), "d": p(1, 0)}, al.Inputs{"kind": "point", "point": rp("1", "2", "1", "2"), "overlap": nil}, "", 0},
		{"overlap", planarIntersection, al.Inputs{"a": p(4, 4), "b": p(0, 0), "c": p(1, 1), "d": p(5, 5)}, al.Inputs{"kind": "overlap", "point": nil, "overlap": []any{rp("1", "1", "1", "1"), rp("4", "1", "4", "1")}}, "", 0},
		{"closest", planarClosestPair, al.Inputs{"points": []any{p(lo, lo), p(hi, hi)}}, al.Inputs{"left_ordinal": i(0), "right_ordinal": i(1), "distance_squared": "680564733841876926852962238568698216450"}, "points", 1024},
		{"projection", planarPointDistance, al.Inputs{"point": p(0, 1), "a": p(0, 0), "b": p(1, 1)}, al.Inputs{"t": rat("1", "2"), "point": rp("1", "2", "1", "2"), "distance_squared": rat("1", "2")}, "", 0},
		{"union", planarRectangleUnion, al.Inputs{"rectangles": []any{rect(0, 0, 2, 2), rect(1, 1, 3, 3)}}, "7", "rectangles", 256},
		{"simplify", planarSimplify, al.Inputs{"points": []any{p(0, 0), p(1, 0), p(2, 2), p(3, 0), p(4, 0)}, "tolerance_squared": i(1)}, al.Inputs{"ordinals": []any{i(0), i(2), i(4)}}, "points", 1024},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, e := tt.fn(t.Context(), tt.in)
			if e != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tt.want)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			got, e = tt.fn(ctx, tt.in)
			if got != nil || !al.Is(e, al.Canceled) {
				t.Fatal("cancel", e)
			}
			if tt.key != "" {
				over := al.Inputs{}
				for k, v := range tt.in {
					over[k] = v
				}
				over[tt.key] = make([]any, tt.cap+1)
				got, e = tt.fn(t.Context(), over)
				if got != nil || !al.Is(e, al.Limit) {
					t.Fatal("cap", e)
				}
			}
		})
	}
	bad := []struct {
		fn func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{planarHull, al.Inputs{"points": []any{al.Inputs{"x": i(1)}}}},
		{planarIntersection, al.Inputs{"a": p(0, 0), "b": p(1, 1), "c": p(0, 1), "d": al.Inputs{"x": true, "y": i(1)}}},
		{planarClosestPair, al.Inputs{"points": []any{p(1, 1)}}},
		{planarPointDistance, al.Inputs{"a": p(0, 0), "b": p(1, 1), "point": al.Inputs{"x": i(0), "y": i(0), "z": i(1)}}},
		{planarRectangleUnion, al.Inputs{"rectangles": []any{rect(1, 0, 0, 1)}}},
		{planarSimplify, al.Inputs{"points": []any{p(0, 0)}, "tolerance_squared": i(-1)}},
	}
	for j, tt := range bad {
		got, e := tt.fn(t.Context(), tt.in)
		if got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("bad %d: %v %v", j, got, e)
		}
	}
}

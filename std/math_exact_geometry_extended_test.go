package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestExactPlanarGeometryExtended(t *testing.T) {
	i := func(v int64) int64 { return v }
	p := func(a, b int64) al.Inputs { return al.Inputs{"x": a, "y": b} }
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	rp := func(xn, xd, yn, yd string) al.Inputs { return al.Inputs{"x": rat(xn, xd), "y": rat(yn, yd)} }
	rect := func(a, b, c, d int64) al.Inputs { return al.Inputs{"x1": a, "y1": b, "x2": c, "y2": d} }
	correspondence := func(a, b al.Inputs) al.Inputs { return al.Inputs{"source": a, "target": b} }
	affine := []any{correspondence(p(0, 0), p(1, 2)), correspondence(p(2, 0), p(2, 2)), correspondence(p(0, 2), p(1, 6))}
	tests := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		key  string
		cap  int
	}{
		{"centroid", extendedPlanarCentroid, al.Inputs{"points": []any{p(0, 0), p(0, 2), p(2, 0)}}, al.Inputs{"signed_twice_area": "-4", "area": rat("2", "1"), "centroid": rp("2", "3", "2", "3")}, "points", 256},
		{"iou", extendedPlanarIoU, al.Inputs{"left": rect(0, 0, 2, 2), "right": rect(1, 1, 3, 3)}, al.Inputs{"intersection_area": "1", "union_area": "7", "iou": rat("1", "7")}, "", 0},
		{"barycentric", extendedPlanarBarycentric, al.Inputs{"point": p(1, 1), "a": p(0, 0), "b": p(2, 0), "c": p(0, 2)}, al.Inputs{"weights": []any{rat("0", "1"), rat("1", "2"), rat("1", "2")}, "inside": true}, "", 0},
		{"affine", extendedPlanarAffine, al.Inputs{"correspondences": affine, "queries": []any{p(1, 1)}}, al.Inputs{"determinant": rat("1", "1"), "mapped": []any{al.Inputs{"ordinal": i(0), "point": rp("3", "2", "4", "1")}}}, "queries", 64},
		{"rectangle", extendedPlanarRectangle, al.Inputs{"points": []any{p(0, 0), p(1, 1), p(0, 2), p(-1, 1)}}, al.Inputs{"area": rat("2", "1"), "edge_ordinals": []any{i(3), i(0)}, "corners": []any{rp("-1", "1", "1", "1"), rp("0", "1", "0", "1"), rp("1", "1", "1", "1"), rp("0", "1", "2", "1")}}, "points", 256},
		{"distance", extendedPlanarSegmentDistance, al.Inputs{"a": p(0, 0), "b": p(2, 0), "c": p(1, 1), "d": p(1, 2)}, al.Inputs{"distance_squared": rat("1", "1"), "left_point": rp("1", "1", "0", "1"), "right_point": rp("1", "1", "1", "1")}, "", 0},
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
		{extendedPlanarCentroid, al.Inputs{"points": []any{p(0, 0), p(2, 2), p(0, 2), p(2, 0)}}},
		{extendedPlanarIoU, al.Inputs{"left": rect(0, 0, 0, 1), "right": rect(1, 1, 2, 2)}},
		{extendedPlanarBarycentric, al.Inputs{"point": p(0, 0), "a": p(0, 0), "b": p(1, 1), "c": p(2, 2)}},
		{extendedPlanarAffine, al.Inputs{"correspondences": []any{affine[0], affine[0], affine[2]}, "queries": []any{p(1, 1)}}},
		{extendedPlanarRectangle, al.Inputs{"points": []any{}}},
		{extendedPlanarSegmentDistance, al.Inputs{"a": p(0, 0), "b": p(1, 1), "c": p(1, 1), "d": al.Inputs{"x": i(0)}}},
	}
	for j, tt := range bad {
		got, e := tt.fn(t.Context(), tt.in)
		if got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("bad %d: %v %v", j, got, e)
		}
	}
}

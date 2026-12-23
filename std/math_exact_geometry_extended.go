package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
)

func registerExactPlanarGeometryExtended(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "math.planar_polygon_centroid_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: extendedPlanarCentroid},
		{Descriptor: al.Spec{Name: "math.planar_rectangle_iou_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Object, "right": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: extendedPlanarIoU},
		{Descriptor: al.Spec{Name: "math.planar_triangle_barycentric_int", Version: "1.0.0", Inputs: al.Ports{"point": al.Object, "a": al.Object, "b": al.Object, "c": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: extendedPlanarBarycentric},
		{Descriptor: al.Spec{Name: "math.planar_affine_map_int", Version: "1.0.0", Inputs: al.Ports{"correspondences": al.Records, "queries": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: extendedPlanarAffine},
		{Descriptor: al.Spec{Name: "math.planar_minimum_area_rectangle_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: extendedPlanarRectangle},
		{Descriptor: al.Spec{Name: "math.planar_segment_distance_int", Version: "1.0.0", Inputs: al.Ports{"a": al.Object, "b": al.Object, "c": al.Object, "d": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: extendedPlanarSegmentDistance},
	} {
		if e := r.Register(spec); e != nil {
			return e
		}
	}
	return nil
}
func extendedPlanarIntersects(a, b, c, d planarPoint) bool {
	ab1, ab2, cd1, cd2 := planarOrient(a, b, c).Sign(), planarOrient(a, b, d).Sign(), planarOrient(c, d, a).Sign(), planarOrient(c, d, b).Sign()
	return ab1*ab2 < 0 && cd1*cd2 < 0 || ab1 == 0 && planarOn(a, b, c) || ab2 == 0 && planarOn(a, b, d) || cd1 == 0 && planarOn(c, d, a) || cd2 == 0 && planarOn(c, d, b)
}
func extendedPlanarCentroid(ctx context.Context, in al.Inputs) (any, error) {
	x, e := planarPoints(ctx, in["points"], 256, false)
	if e != nil {
		return nil, e
	}
	n := len(x)
	if len(in) != 1 || n < 3 {
		return nil, al.Reject(al.Invalid)
	}
	seen := map[planarPoint]bool{}
	for _, p := range x {
		if seen[p] {
			return nil, al.Reject(al.Invalid)
		}
		seen[p] = true
	}
	area, sx, sy := new(big.Int), new(big.Int), new(big.Int)
	for i, a := range x {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		b, c := x[(i+1)%n], x[(i+2)%n]
		// Adjacent edges may share only the common endpoint; reject backtracking.
		if planarOrient(a, b, c).Sign() == 0 && (planarOn(a, b, c) || planarOn(b, c, a)) {
			return nil, al.Reject(al.Invalid)
		}
		for j := i + 2; j < n; j++ {
			if i == 0 && j == n-1 {
				continue
			}
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if extendedPlanarIntersects(a, b, x[j], x[(j+1)%n]) {
				return nil, al.Reject(al.Invalid)
			}
		}
		cross := planarCross(big.NewInt(a.x), big.NewInt(a.y), big.NewInt(b.x), big.NewInt(b.y))
		area.Add(area, cross)
		sx.Add(sx, new(big.Int).Mul(new(big.Int).Add(big.NewInt(a.x), big.NewInt(b.x)), cross))
		sy.Add(sy, new(big.Int).Mul(new(big.Int).Add(big.NewInt(a.y), big.NewInt(b.y)), cross))
	}
	if area.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	den := new(big.Int).Mul(area, big.NewInt(3))
	return planarFinish(ctx, al.Inputs{"signed_twice_area": area.String(), "area": planarRat(new(big.Rat).SetFrac(new(big.Int).Abs(area), big.NewInt(2))), "centroid": planarRatPoint(new(big.Rat).SetFrac(sx, den), new(big.Rat).SetFrac(sy, den))})
}
func extendedPlanarReadRect(ctx context.Context, v any) (planarRect, error) {
	if ctx.Err() != nil {
		return planarRect{}, al.Reject(al.Canceled)
	}
	o, ok := v.(al.Inputs)
	a, aok := o["x1"].(int64)
	b, bok := o["y1"].(int64)
	c, cok := o["x2"].(int64)
	d, dok := o["y2"].(int64)
	if !ok || len(o) != 4 || !aok || !bok || !cok || !dok || a >= c || b >= d {
		return planarRect{}, al.Reject(al.Invalid)
	}
	return planarRect{a, b, c, d}, nil
}
func extendedPlanarIoU(ctx context.Context, in al.Inputs) (any, error) {
	a, e := extendedPlanarReadRect(ctx, in["left"])
	if e != nil {
		return nil, e
	}
	b, e := extendedPlanarReadRect(ctx, in["right"])
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	area := func(r planarRect) *big.Int { return new(big.Int).Mul(planarDiff(r.x2, r.x1), planarDiff(r.y2, r.y1)) }
	intersect := new(big.Int)
	x1, x2 := max(a.x1, b.x1), min(a.x2, b.x2)
	y1, y2 := max(a.y1, b.y1), min(a.y2, b.y2)
	if x1 < x2 && y1 < y2 {
		intersect.Mul(planarDiff(x2, x1), planarDiff(y2, y1))
	}
	union := new(big.Int).Sub(new(big.Int).Add(area(a), area(b)), intersect)
	return planarFinish(ctx, al.Inputs{"intersection_area": intersect.String(), "union_area": union.String(), "iou": planarRat(new(big.Rat).SetFrac(intersect, union))})
}
func extendedPlanarWeights(p, a, b, c planarPoint, den *big.Int) []*big.Rat {
	return []*big.Rat{new(big.Rat).SetFrac(planarOrient(p, b, c), den), new(big.Rat).SetFrac(planarOrient(a, p, c), den), new(big.Rat).SetFrac(planarOrient(a, b, p), den)}
}
func extendedPlanarBarycentric(ctx context.Context, in al.Inputs) (any, error) {
	p, e := planarReadPoint(ctx, in["point"])
	if e != nil {
		return nil, e
	}
	a, e := planarReadPoint(ctx, in["a"])
	if e != nil {
		return nil, e
	}
	b, e := planarReadPoint(ctx, in["b"])
	if e != nil {
		return nil, e
	}
	c, e := planarReadPoint(ctx, in["c"])
	if e != nil {
		return nil, e
	}
	if len(in) != 4 {
		return nil, al.Reject(al.Invalid)
	}
	den := planarOrient(a, b, c)
	if den.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	weights := extendedPlanarWeights(p, a, b, c, den)
	out := make([]any, len(weights))
	inside := true
	for i, w := range weights {
		out[i] = planarRat(w)
		inside = inside && w.Sign() >= 0
	}
	return planarFinish(ctx, al.Inputs{"weights": out, "inside": inside})
}
func extendedPlanarAffine(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, ok := in["correspondences"].([]any)
	if len(in) != 2 || !ok || len(raw) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	q, e := planarPoints(ctx, in["queries"], 64, false)
	if e != nil {
		return nil, e
	}
	src, dst := make([]planarPoint, 3), make([]planarPoint, 3)
	for i, v := range raw {
		o, ok := v.(al.Inputs)
		if !ok || len(o) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		a, e := planarReadPoint(ctx, o["source"])
		if e != nil {
			return nil, e
		}
		b, e := planarReadPoint(ctx, o["target"])
		if e != nil {
			return nil, e
		}
		src[i], dst[i] = a, b
	}
	den := planarOrient(src[0], src[1], src[2])
	if den.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	det := new(big.Rat).SetFrac(planarOrient(dst[0], dst[1], dst[2]), den)
	out := make([]any, len(q))
	for i, p := range q {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		w := extendedPlanarWeights(p, src[0], src[1], src[2], den)
		x, y := new(big.Rat), new(big.Rat)
		for j, v := range w {
			x.Add(x, new(big.Rat).Mul(v, new(big.Rat).SetInt64(dst[j].x)))
			y.Add(y, new(big.Rat).Mul(v, new(big.Rat).SetInt64(dst[j].y)))
		}
		out[i] = al.Inputs{"ordinal": int64(i), "point": planarRatPoint(x, y)}
	}
	return planarFinish(ctx, al.Inputs{"determinant": planarRat(det), "mapped": out})
}
func extendedPlanarRectangle(ctx context.Context, in al.Inputs) (any, error) {
	x, e := planarPoints(ctx, in["points"], 256, false)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	h, e := planarHull(ctx, in)
	if e != nil {
		return nil, e
	}
	ids := h.(al.Inputs)["ordinals"].([]any)
	if len(ids) == 1 {
		a := planarIntegerPoint(x[int(ids[0].(int64))])
		return planarFinish(ctx, al.Inputs{"area": planarRat(new(big.Rat)), "edge_ordinals": nil, "corners": []any{a, a, a, a}})
	}
	var best *big.Rat
	var bestCorners []any
	var edge []any
	for i, v := range ids {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		j := ids[(i+1)%len(ids)]
		a, b := x[int(v.(int64))], x[int(j.(int64))]
		dx, dy := planarDiff(b.x, a.x), planarDiff(b.y, a.y)
		norm := new(big.Int).Add(new(big.Int).Mul(dx, dx), new(big.Int).Mul(dy, dy))
		var minD, maxD, minC, maxC *big.Int
		for _, q := range x {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			dot := new(big.Int).Add(new(big.Int).Mul(dx, big.NewInt(q.x)), new(big.Int).Mul(dy, big.NewInt(q.y)))
			cross := planarCross(dx, dy, big.NewInt(q.x), big.NewInt(q.y))
			if minD == nil || dot.Cmp(minD) < 0 {
				minD = dot
			}
			if maxD == nil || dot.Cmp(maxD) > 0 {
				maxD = dot
			}
			if minC == nil || cross.Cmp(minC) < 0 {
				minC = cross
			}
			if maxC == nil || cross.Cmp(maxC) > 0 {
				maxC = cross
			}
		}
		area := new(big.Rat).SetFrac(new(big.Int).Mul(new(big.Int).Sub(maxD, minD), new(big.Int).Sub(maxC, minC)), norm)
		if best == nil || area.Cmp(best) < 0 {
			best = area
			edge = []any{v, j}
			bestCorners = []any{}
			for _, pair := range [][2]*big.Int{{minD, minC}, {maxD, minC}, {maxD, maxC}, {minD, maxC}} {
				dot, cross := pair[0], pair[1]
				px := new(big.Int).Sub(new(big.Int).Mul(dx, dot), new(big.Int).Mul(dy, cross))
				py := new(big.Int).Add(new(big.Int).Mul(dy, dot), new(big.Int).Mul(dx, cross))
				bestCorners = append(bestCorners, planarRatPoint(new(big.Rat).SetFrac(px, norm), new(big.Rat).SetFrac(py, norm)))
			}
		}
	}
	return planarFinish(ctx, al.Inputs{"area": planarRat(best), "edge_ordinals": edge, "corners": bestCorners})
}
func extendedPlanarSegmentDistance(ctx context.Context, in al.Inputs) (any, error) {
	a, e := planarReadPoint(ctx, in["a"])
	if e != nil {
		return nil, e
	}
	b, e := planarReadPoint(ctx, in["b"])
	if e != nil {
		return nil, e
	}
	c, e := planarReadPoint(ctx, in["c"])
	if e != nil {
		return nil, e
	}
	d, e := planarReadPoint(ctx, in["d"])
	if e != nil {
		return nil, e
	}
	if len(in) != 4 {
		return nil, al.Reject(al.Invalid)
	}
	hit, e := planarIntersection(ctx, in)
	if e != nil {
		return nil, e
	}
	h := hit.(al.Inputs)
	if h["kind"] != "none" {
		p := h["point"]
		if h["kind"] == "overlap" {
			p = h["overlap"].([]any)[0]
		}
		return planarFinish(ctx, al.Inputs{"distance_squared": planarRat(new(big.Rat)), "left_point": p, "right_point": p})
	}
	var best *big.Rat
	var left, right al.Inputs
	for i, q := range []planarPoint{a, b, c, d} {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		u, v := c, d
		if i >= 2 {
			u, v = a, b
		}
		_, x, y, dist := planarProjection(q, u, v)
		if best == nil || dist.Cmp(best) < 0 {
			best = dist
			fixed, projection := planarIntegerPoint(q), planarRatPoint(x, y)
			if i < 2 {
				left, right = fixed, projection
			} else {
				left, right = projection, fixed
			}
		}
	}
	return planarFinish(ctx, al.Inputs{"distance_squared": planarRat(best), "left_point": left, "right_point": right})
}

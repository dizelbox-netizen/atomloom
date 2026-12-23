package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"slices"
	"sort"
)

func registerExactPlanarGeometry(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "math.planar_convex_hull_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: planarHull},
		{Descriptor: al.Spec{Name: "math.planar_segment_intersection_int", Version: "1.0.0", Inputs: al.Ports{"a": al.Object, "b": al.Object, "c": al.Object, "d": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: planarIntersection},
		{Descriptor: al.Spec{Name: "math.planar_closest_pair_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: planarClosestPair},
		{Descriptor: al.Spec{Name: "math.planar_point_segment_distance_int", Version: "1.0.0", Inputs: al.Ports{"point": al.Object, "a": al.Object, "b": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: planarPointDistance},
		{Descriptor: al.Spec{Name: "math.planar_rectangle_union_area_int", Version: "1.0.0", Inputs: al.Ports{"rectangles": al.Records}, Output: al.String, Effect: al.Pure}, Apply: planarRectangleUnion},
		{Descriptor: al.Spec{Name: "math.planar_simplify_polyline_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Records, "tolerance_squared": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: planarSimplify},
	} {
		if e := r.Register(spec); e != nil {
			return e
		}
	}
	return nil
}

type planarPoint struct{ x, y int64 }

func planarReadPoint(ctx context.Context, v any) (planarPoint, error) {
	if ctx.Err() != nil {
		return planarPoint{}, al.Reject(al.Canceled)
	}
	o, ok := v.(al.Inputs)
	x, xok := o["x"].(int64)
	y, yok := o["y"].(int64)
	if !ok || len(o) != 2 || !xok || !yok {
		return planarPoint{}, al.Reject(al.Invalid)
	}
	return planarPoint{x, y}, nil
}
func planarPoints(ctx context.Context, raw any, cap int, empty bool) ([]planarPoint, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := raw.([]any)
	if !ok || (!empty && len(rows) == 0) {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > cap {
		return nil, al.Reject(al.Limit)
	}
	x := make([]planarPoint, len(rows))
	for i, v := range rows {
		p, e := planarReadPoint(ctx, v)
		if e != nil {
			return nil, e
		}
		x[i] = p
	}
	return x, nil
}
func planarFinish(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func planarDiff(a, b int64) *big.Int { return new(big.Int).Sub(big.NewInt(a), big.NewInt(b)) }
func planarCross(ax, ay, bx, by *big.Int) *big.Int {
	return new(big.Int).Sub(new(big.Int).Mul(ax, by), new(big.Int).Mul(ay, bx))
}
func planarOrient(a, b, c planarPoint) *big.Int {
	return planarCross(planarDiff(b.x, a.x), planarDiff(b.y, a.y), planarDiff(c.x, a.x), planarDiff(c.y, a.y))
}
func planarSquared(a, b planarPoint) *big.Int {
	x, y := planarDiff(a.x, b.x), planarDiff(a.y, b.y)
	return new(big.Int).Add(x.Mul(x, x), y.Mul(y, y))
}
func planarCmp(a, b planarPoint) int {
	if a.x < b.x {
		return -1
	}
	if a.x > b.x {
		return 1
	}
	if a.y < b.y {
		return -1
	}
	if a.y > b.y {
		return 1
	}
	return 0
}
func planarRat(v *big.Rat) al.Inputs {
	return al.Inputs{"numerator": v.Num().String(), "denominator": v.Denom().String()}
}
func planarRatPoint(x, y *big.Rat) al.Inputs { return al.Inputs{"x": planarRat(x), "y": planarRat(y)} }
func planarIntegerPoint(a planarPoint) al.Inputs {
	return planarRatPoint(new(big.Rat).SetInt64(a.x), new(big.Rat).SetInt64(a.y))
}
func planarHull(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := planarPoints(ctx, in["points"], 4096, true)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	order := make([]int, len(raw))
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(i, j int) bool {
		c := planarCmp(raw[order[i]], raw[order[j]])
		return c < 0 || c == 0 && order[i] < order[j]
	})
	distinct := order[:0]
	for _, j := range order {
		if len(distinct) == 0 || raw[j] != raw[distinct[len(distinct)-1]] {
			distinct = append(distinct, j)
		}
	}
	chain := func(order []int) ([]int, error) {
		out := []int{}
		for _, v := range order {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			for len(out) >= 2 && planarOrient(raw[out[len(out)-2]], raw[out[len(out)-1]], raw[v]).Sign() <= 0 {
				out = out[:len(out)-1]
			}
			out = append(out, v)
		}
		return out, nil
	}
	hull := distinct
	if len(distinct) > 1 {
		lower, e := chain(distinct)
		if e != nil {
			return nil, e
		}
		reverse := slices.Clone(distinct)
		slices.Reverse(reverse)
		upper, e := chain(reverse)
		if e != nil {
			return nil, e
		}
		hull = append(lower[:len(lower)-1], upper[:len(upper)-1]...)
	}
	area := new(big.Int)
	out := make([]any, len(hull))
	for i, j := range hull {
		out[i] = int64(j)
		a, b := raw[j], raw[hull[(i+1)%len(hull)]]
		area.Add(area, planarCross(big.NewInt(a.x), big.NewInt(a.y), big.NewInt(b.x), big.NewInt(b.y)))
	}
	return planarFinish(ctx, al.Inputs{"ordinals": out, "twice_area": area.Abs(area).String()})
}
func planarOn(a, b, p planarPoint) bool {
	return planarOrient(a, b, p).Sign() == 0 && p.x >= min(a.x, b.x) && p.x <= max(a.x, b.x) && p.y >= min(a.y, b.y) && p.y <= max(a.y, b.y)
}
func planarAt(a, b planarPoint, t *big.Rat) (*big.Rat, *big.Rat) {
	x := new(big.Rat).Add(new(big.Rat).SetInt64(a.x), new(big.Rat).Mul(t, new(big.Rat).SetInt(planarDiff(b.x, a.x))))
	y := new(big.Rat).Add(new(big.Rat).SetInt64(a.y), new(big.Rat).Mul(t, new(big.Rat).SetInt(planarDiff(b.y, a.y))))
	return x, y
}
func planarIntersection(ctx context.Context, in al.Inputs) (any, error) {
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
	none := al.Inputs{"kind": "none", "point": nil, "overlap": nil}
	point := func(p planarPoint) al.Inputs {
		return al.Inputs{"kind": "point", "point": planarIntegerPoint(p), "overlap": nil}
	}
	if a == b {
		if planarOn(c, d, a) {
			return planarFinish(ctx, point(a))
		}
		return planarFinish(ctx, none)
	}
	if c == d {
		if planarOn(a, b, c) {
			return planarFinish(ctx, point(c))
		}
		return planarFinish(ctx, none)
	}
	rx, ry, sx, sy := planarDiff(b.x, a.x), planarDiff(b.y, a.y), planarDiff(d.x, c.x), planarDiff(d.y, c.y)
	denom := planarCross(rx, ry, sx, sy)
	if denom.Sign() == 0 {
		if planarOrient(a, b, c).Sign() != 0 {
			return planarFinish(ctx, none)
		}
		if planarCmp(a, b) > 0 {
			a, b = b, a
		}
		if planarCmp(c, d) > 0 {
			c, d = d, c
		}
		l, u := a, b
		if planarCmp(c, l) > 0 {
			l = c
		}
		if planarCmp(d, u) < 0 {
			u = d
		}
		switch planarCmp(l, u) {
		case 1:
			return planarFinish(ctx, none)
		case 0:
			return planarFinish(ctx, point(l))
		default:
			return planarFinish(ctx, al.Inputs{"kind": "overlap", "point": nil, "overlap": []any{planarIntegerPoint(l), planarIntegerPoint(u)}})
		}
	}
	qx, qy := planarDiff(c.x, a.x), planarDiff(c.y, a.y)
	t := new(big.Rat).SetFrac(planarCross(qx, qy, sx, sy), denom)
	u := new(big.Rat).SetFrac(planarCross(qx, qy, rx, ry), denom)
	one := big.NewRat(1, 1)
	if t.Sign() < 0 || u.Sign() < 0 || t.Cmp(one) > 0 || u.Cmp(one) > 0 {
		return planarFinish(ctx, none)
	}
	x, y := planarAt(a, b, t)
	return planarFinish(ctx, al.Inputs{"kind": "point", "point": planarRatPoint(x, y), "overlap": nil})
}
func planarClosestPair(ctx context.Context, in al.Inputs) (any, error) {
	x, e := planarPoints(ctx, in["points"], 1024, false)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(x) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	var best *big.Int
	var a, b int64
	for i := 0; i < len(x); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := i + 1; j < len(x); j++ {
			v := planarSquared(x[i], x[j])
			if best == nil || v.Cmp(best) < 0 {
				best = v
				a, b = int64(i), int64(j)
			}
			if best.Sign() == 0 {
				return planarFinish(ctx, al.Inputs{"left_ordinal": a, "right_ordinal": b, "distance_squared": best.String()})
			}
		}
	}
	return planarFinish(ctx, al.Inputs{"left_ordinal": a, "right_ordinal": b, "distance_squared": best.String()})
}
func planarProjection(p, a, b planarPoint) (*big.Rat, *big.Rat, *big.Rat, *big.Rat) {
	dx, dy := planarDiff(b.x, a.x), planarDiff(b.y, a.y)
	len2 := new(big.Int).Add(new(big.Int).Mul(dx, dx), new(big.Int).Mul(dy, dy))
	t := new(big.Rat)
	if len2.Sign() > 0 {
		dot := new(big.Int).Add(new(big.Int).Mul(dx, planarDiff(p.x, a.x)), new(big.Int).Mul(dy, planarDiff(p.y, a.y)))
		t.SetFrac(dot, len2)
		if t.Sign() < 0 {
			t.SetInt64(0)
		} else if t.Cmp(big.NewRat(1, 1)) > 0 {
			t.SetInt64(1)
		}
	}
	x, y := planarAt(a, b, t)
	ux, uy := new(big.Rat).Sub(new(big.Rat).SetInt64(p.x), x), new(big.Rat).Sub(new(big.Rat).SetInt64(p.y), y)
	dist := new(big.Rat).Add(ux.Mul(ux, ux), uy.Mul(uy, uy))
	return t, x, y, dist
}
func planarPointDistance(ctx context.Context, in al.Inputs) (any, error) {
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
	if len(in) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	t, x, y, d := planarProjection(p, a, b)
	return planarFinish(ctx, al.Inputs{"t": planarRat(t), "point": planarRatPoint(x, y), "distance_squared": planarRat(d)})
}

type planarRect struct{ x1, y1, x2, y2 int64 }

func planarRectangleUnion(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, ok := in["rectangles"].([]any)
	if len(in) != 1 || !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 256 {
		return nil, al.Reject(al.Limit)
	}
	rects := make([]planarRect, len(raw))
	xs := []int64{}
	for i, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		o, ok := v.(al.Inputs)
		a, aok := o["x1"].(int64)
		b, bok := o["y1"].(int64)
		c, cok := o["x2"].(int64)
		d, dok := o["y2"].(int64)
		if !ok || len(o) != 4 || !aok || !bok || !cok || !dok || a >= c || b >= d {
			return nil, al.Reject(al.Invalid)
		}
		rects[i] = planarRect{a, b, c, d}
		xs = append(xs, a, c)
	}
	slices.Sort(xs)
	xs = slices.Compact(xs)
	area := new(big.Int)
	type seg struct{ a, b int64 }
	for i := 1; i < len(xs); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		ys := []seg{}
		for _, r := range rects {
			if r.x1 <= xs[i-1] && r.x2 >= xs[i] {
				ys = append(ys, seg{r.y1, r.y2})
			}
		}
		if len(ys) == 0 {
			continue
		}
		sort.Slice(ys, func(i, j int) bool { return ys[i].a < ys[j].a })
		l, u := ys[0].a, ys[0].b
		length := new(big.Int)
		for _, v := range ys[1:] {
			if v.a > u {
				length.Add(length, planarDiff(u, l))
				l, u = v.a, v.b
			} else {
				u = max(u, v.b)
			}
		}
		length.Add(length, planarDiff(u, l))
		area.Add(area, new(big.Int).Mul(length, planarDiff(xs[i], xs[i-1])))
	}
	return planarFinish(ctx, area.String())
}
func planarSimplify(ctx context.Context, in al.Inputs) (any, error) {
	x, e := planarPoints(ctx, in["points"], 1024, false)
	if e != nil {
		return nil, e
	}
	tol, ok := in["tolerance_squared"].(int64)
	if len(in) != 2 || !ok || tol < 0 {
		return nil, al.Reject(al.Invalid)
	}
	threshold := new(big.Rat).SetInt64(tol)
	n := len(x)
	keep := make([]bool, n)
	keep[0] = true
	keep[n-1] = true
	type span struct{ a, b int }
	stack := []span{{0, n - 1}}
	for len(stack) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		best := threshold
		index := -1
		for j := s.a + 1; j < s.b; j++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			_, _, _, d := planarProjection(x[j], x[s.a], x[s.b])
			if d.Cmp(best) > 0 {
				best = d
				index = j
			}
		}
		if index >= 0 {
			keep[index] = true
			stack = append(stack, span{s.a, index}, span{index, s.b})
		}
	}
	out := []any{}
	for i, yes := range keep {
		if yes {
			out = append(out, int64(i))
		}
	}
	return planarFinish(ctx, al.Inputs{"ordinals": out})
}

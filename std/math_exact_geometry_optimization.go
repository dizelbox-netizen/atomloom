package std

import (
	"context"
	"math/big"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactGeometryOptimization(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "math.planar_polygon_lattice_counts_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: geom22Lattice},
		{Descriptor: al.Spec{Name: "math.planar_clip_segment_rectangle_int", Version: "1.0.0", Inputs: al.Ports{"a": al.Object, "b": al.Object, "rectangle": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: geom22Clip},
		{Descriptor: al.Spec{Name: "math.planar_convex_intersection_area_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: geom22ConvexIntersection},
		{Descriptor: al.Spec{Name: "math.bezier_evaluate_rational_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Records, "numerator": al.Int, "denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: geom22Bezier},
		{Descriptor: al.Spec{Name: "optimization.huffman_code_lengths_int", Version: "1.0.0", Inputs: al.Ports{"weights": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: geom22Huffman},
		{Descriptor: al.Spec{Name: "optimization.maximum_bounded_subarray_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "min_length": al.Int, "max_length": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: geom22Subarray},
	} {
		if err := r.Register(spec); err != nil {
			return err
		}
	}
	return nil
}
func geom22Lattice(ctx context.Context, in al.Inputs) (any, error) {
	p, e := planarPoints(ctx, in["points"], 256, false)
	if e != nil {
		return nil, e
	}
	// Reuse the established exact simple-ring validation; area/centroid
	// computation also rejects nonpositive-dimensional, intersecting rings.
	if _, e := extendedPlanarCentroid(ctx, in); e != nil {
		return nil, e
	}
	area, boundary := new(big.Int), new(big.Int)
	for i, a := range p {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		b := p[(i+1)%len(p)]
		area.Add(area, planarCross(big.NewInt(a.x), big.NewInt(a.y), big.NewInt(b.x), big.NewInt(b.y)))
		boundary.Add(boundary, new(big.Int).GCD(nil, nil, planarDiff(b.x, a.x), planarDiff(b.y, a.y)))
	}
	area.Abs(area)
	v := new(big.Int).Add(new(big.Int).Sub(area, boundary), big.NewInt(2))
	interior, rem := new(big.Int), new(big.Int)
	interior.QuoRem(v, big.NewInt(2), rem)
	if rem.Sign() != 0 || interior.Sign() < 0 {
		return nil, al.Reject(al.Failed)
	}
	return planarFinish(ctx, al.Inputs{"twice_area": area.String(), "boundary_points": boundary.String(), "interior_points": interior.String()})
}
func geom22Clip(ctx context.Context, in al.Inputs) (any, error) {
	a, e := planarReadPoint(ctx, in["a"])
	if e != nil {
		return nil, e
	}
	b, e := planarReadPoint(ctx, in["b"])
	if e != nil {
		return nil, e
	}
	r, e := extendedPlanarReadRect(ctx, in["rectangle"])
	if e != nil {
		return nil, e
	}
	if len(in) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	low, high := big.NewRat(0, 1), big.NewRat(1, 1)
	none := al.Inputs{"kind": "none", "t_start": nil, "t_end": nil, "start": nil, "end": nil}
	for _, v := range [][4]int64{{a.x, b.x, r.x1, r.x2}, {a.y, b.y, r.y1, r.y2}} {
		d := planarDiff(v[1], v[0])
		if d.Sign() == 0 {
			if v[0] < v[2] || v[0] > v[3] {
				return planarFinish(ctx, none)
			}
			continue
		}
		p := new(big.Rat).SetFrac(planarDiff(v[2], v[0]), d)
		q := new(big.Rat).SetFrac(planarDiff(v[3], v[0]), d)
		if p.Cmp(q) > 0 {
			p, q = q, p
		}
		if p.Cmp(low) > 0 {
			low = p
		}
		if q.Cmp(high) < 0 {
			high = q
		}
		if low.Cmp(high) > 0 {
			return planarFinish(ctx, none)
		}
	}
	kind := "segment"
	if a == b || low.Cmp(high) == 0 {
		kind = "point"
	}
	sx, sy := planarAt(a, b, low)
	ex, ey := planarAt(a, b, high)
	return planarFinish(ctx, al.Inputs{"kind": kind, "t_start": planarRat(low), "t_end": planarRat(high), "start": planarRatPoint(sx, sy), "end": planarRatPoint(ex, ey)})
}

type geom22RatPoint struct{ x, y *big.Rat }

func geom22RPoint(p planarPoint) geom22RatPoint {
	return geom22RatPoint{new(big.Rat).SetInt64(p.x), new(big.Rat).SetInt64(p.y)}
}
func geom22Convex(ctx context.Context, raw any) ([]planarPoint, error) {
	p, e := planarPoints(ctx, raw, 64, false)
	if e != nil {
		return nil, e
	}
	if len(p) < 3 {
		return nil, al.Reject(al.Invalid)
	}
	direction := planarOrient(p[0], p[1], p[2]).Sign()
	if direction == 0 {
		return nil, al.Reject(al.Invalid)
	}
	for i, a := range p {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		j := (i + 1) % len(p)
		b := p[j]
		for k, c := range p {
			if k != i && k != j && planarOrient(a, b, c).Sign() != direction {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	if direction < 0 {
		for i, j := 0, len(p)-1; i < j; i, j = i+1, j-1 {
			p[i], p[j] = p[j], p[i]
		}
	}
	return p, nil
}
func geom22Side(a, b planarPoint, p geom22RatPoint) *big.Rat {
	dx, dy := new(big.Rat).SetInt(planarDiff(b.x, a.x)), new(big.Rat).SetInt(planarDiff(b.y, a.y))
	x, y := new(big.Rat).Sub(p.x, new(big.Rat).SetInt64(a.x)), new(big.Rat).Sub(p.y, new(big.Rat).SetInt64(a.y))
	return new(big.Rat).Sub(new(big.Rat).Mul(dx, y), new(big.Rat).Mul(dy, x))
}
func geom22Interpolate(a, b geom22RatPoint, t *big.Rat) geom22RatPoint {
	return geom22RatPoint{new(big.Rat).Add(a.x, new(big.Rat).Mul(t, new(big.Rat).Sub(b.x, a.x))), new(big.Rat).Add(a.y, new(big.Rat).Mul(t, new(big.Rat).Sub(b.y, a.y)))}
}
func geom22Same(a, b geom22RatPoint) bool { return a.x.Cmp(b.x) == 0 && a.y.Cmp(b.y) == 0 }
func geom22Area(p []geom22RatPoint) *big.Rat {
	out := new(big.Rat)
	for i, a := range p {
		b := p[(i+1)%len(p)]
		out.Add(out, new(big.Rat).Sub(new(big.Rat).Mul(a.x, b.y), new(big.Rat).Mul(a.y, b.x)))
	}
	return out.Quo(out.Abs(out), big.NewRat(2, 1))
}
func geom22ConvexIntersection(ctx context.Context, in al.Inputs) (any, error) {
	a, e := geom22Convex(ctx, in["left"])
	if e != nil {
		return nil, e
	}
	b, e := geom22Convex(ctx, in["right"])
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	p, q := make([]geom22RatPoint, len(a)), make([]geom22RatPoint, len(b))
	for i, v := range a {
		p[i] = geom22RPoint(v)
	}
	for i, v := range b {
		q[i] = geom22RPoint(v)
	}
	leftArea, rightArea := geom22Area(p), geom22Area(q)
	for i, u := range b {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(p) == 0 {
			break
		}
		v := b[(i+1)%len(b)]
		next := []geom22RatPoint{}
		add := func(x geom22RatPoint) {
			if len(next) == 0 || !geom22Same(next[len(next)-1], x) {
				next = append(next, x)
			}
		}
		prev := p[len(p)-1]
		old := geom22Side(u, v, prev)
		for _, cur := range p {
			now := geom22Side(u, v, cur)
			if (old.Sign() >= 0) != (now.Sign() >= 0) {
				t := new(big.Rat).Quo(old, new(big.Rat).Sub(old, now))
				add(geom22Interpolate(prev, cur, t))
			}
			if now.Sign() >= 0 {
				add(cur)
			}
			prev, old = cur, now
		}
		if len(next) > 1 && geom22Same(next[0], next[len(next)-1]) {
			next = next[:len(next)-1]
		}
		p = next
	}
	intersection := geom22Area(p)
	union := new(big.Rat).Sub(new(big.Rat).Add(leftArea, rightArea), intersection)
	return planarFinish(ctx, al.Inputs{"intersection_area": planarRat(intersection), "union_area": planarRat(union)})
}
func geom22Bezier(ctx context.Context, in al.Inputs) (any, error) {
	p, e := planarPoints(ctx, in["points"], 32, false)
	if e != nil {
		return nil, e
	}
	n, nok := in["numerator"].(int64)
	d, dok := in["denominator"].(int64)
	if len(in) != 3 || !nok || !dok || d <= 0 || n < 0 || n > d {
		return nil, al.Reject(al.Invalid)
	}
	t := big.NewRat(n, d)
	q := make([]geom22RatPoint, len(p))
	for i, v := range p {
		q[i] = geom22RPoint(v)
	}
	for k := len(q) - 1; k > 0; k-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for i := 0; i < k; i++ {
			q[i] = geom22Interpolate(q[i], q[i+1], t)
		}
	}
	return planarFinish(ctx, planarRatPoint(q[0].x, q[0].y))
}

type geom22Node struct {
	weight *big.Int
	leaves []int
	first  int
}

func geom22Huffman(ctx context.Context, in al.Inputs) (any, error) {
	w, e := algebraInts(ctx, in["weights"], 128)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	nodes := make([]geom22Node, len(w))
	lengths := make([]int64, len(w))
	for i, x := range w {
		if x <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		nodes[i] = geom22Node{big.NewInt(x), []int{i}, i}
	}
	cost := new(big.Int)
	for len(nodes) > 1 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		sort.Slice(nodes, func(i, j int) bool {
			c := nodes[i].weight.Cmp(nodes[j].weight)
			if c != 0 {
				return c < 0
			}
			return nodes[i].first < nodes[j].first
		})
		a, b := nodes[0], nodes[1]
		leaves := append(append([]int(nil), a.leaves...), b.leaves...)
		for _, k := range leaves {
			lengths[k]++
		}
		sum := new(big.Int).Add(a.weight, b.weight)
		cost.Add(cost, sum)
		nodes = append(nodes[2:], geom22Node{sum, leaves, min(a.first, b.first)})
	}
	out := make([]any, len(lengths))
	for i, v := range lengths {
		out[i] = v
	}
	return planarFinish(ctx, al.Inputs{"lengths": out, "weighted_length": cost.String()})
}
func geom22Subarray(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraInts(ctx, in["samples"], 4096)
	if e != nil {
		return nil, e
	}
	minLen, mok := in["min_length"].(int64)
	maxLen, xok := in["max_length"].(int64)
	n := len(a)
	if len(in) != 3 || !mok || !xok || minLen < 1 || minLen > maxLen || maxLen > int64(n) {
		return nil, al.Reject(al.Invalid)
	}
	prefix := make([]*big.Int, n+1)
	prefix[0] = new(big.Int)
	for i, v := range a {
		prefix[i+1] = new(big.Int).Add(prefix[i], big.NewInt(v))
	}
	deque := make([]int, 0, n)
	var best *big.Int
	bs, be := 0, 0
	for end := int(minLen); end <= n; end++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for len(deque) > 0 && deque[0] < end-int(maxLen) {
			deque = deque[1:]
		}
		start := end - int(minLen)
		for len(deque) > 0 && prefix[deque[len(deque)-1]].Cmp(prefix[start]) > 0 {
			deque = deque[:len(deque)-1]
		}
		deque = append(deque, start)
		s := deque[0]
		sum := new(big.Int).Sub(prefix[end], prefix[s])
		if best == nil || sum.Cmp(best) > 0 || sum.Cmp(best) == 0 && (s < bs || s == bs && end < be) {
			best = sum
			bs, be = s, end
		}
	}
	return planarFinish(ctx, al.Inputs{"start": int64(bs), "end": int64(be), "sum": best.String()})
}

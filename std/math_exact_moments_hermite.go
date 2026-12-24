package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerExactMomentsHermite(r *al.Registry) error {
	for _, s := range []al.Func{
		{Descriptor: al.Spec{Name: "math.planar_polygon_area_moments_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: math36Polygon},
		{Descriptor: al.Spec{Name: "math.spatial_triangle_area_squared_int", Version: "1.0.0", Inputs: al.Ports{"vertices": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: math36Triangle},
		{Descriptor: al.Spec{Name: "math.hermite_interpolation_coefficients_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Records}, Output: al.Array, Effect: al.Pure}, Apply: math36Hermite},
		{Descriptor: al.Spec{Name: "math.matrix_geometric_sum_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array, "exponent": al.Int}, Output: al.Array, Effect: al.Pure}, Apply: math36MatrixSum},
		{Descriptor: al.Spec{Name: "probability.bernoulli_conditional_success_marginals_int", Version: "1.0.0", Inputs: al.Ports{"trials": al.Records, "successes": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: math36Conditional},
		{Descriptor: al.Spec{Name: "metrics.empirical_copula_grid_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "bins": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: math36Copula},
	} {
		if e := r.Register(s); e != nil {
			return e
		}
	}
	return nil
}
func math36Polygon(ctx context.Context, in al.Inputs) (any, error) {
	p, e := planarPoints(ctx, in["points"], 128, false)
	if e != nil {
		return nil, e
	}
	if _, e = extendedPlanarCentroid(ctx, in); e != nil {
		return nil, e
	}
	a, sx, sy, xx, yy, xy := new(big.Int), new(big.Int), new(big.Int), new(big.Int), new(big.Int), new(big.Int)
	mul := func(x, y *big.Int) *big.Int { return new(big.Int).Mul(x, y) }
	add := func(x, y *big.Int) *big.Int { return new(big.Int).Add(x, y) }
	squareSum := func(x, y *big.Int) *big.Int { return add(add(mul(x, x), mul(x, y)), mul(y, y)) }
	for i, v := range p {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		w := p[(i+1)%len(p)]
		x, y, u, z := big.NewInt(v.x), big.NewInt(v.y), big.NewInt(w.x), big.NewInt(w.y)
		c := planarCross(x, y, u, z)
		a.Add(a, c)
		sx.Add(sx, mul(add(x, u), c))
		sy.Add(sy, mul(add(y, z), c))
		xx.Add(xx, mul(squareSum(x, u), c))
		yy.Add(yy, mul(squareSum(y, z), c))
		term := add(add(mul(big.NewInt(2), mul(x, y)), mul(x, z)), add(mul(u, y), mul(big.NewInt(2), mul(u, z))))
		xy.Add(xy, mul(term, c))
	}
	sign := int64(a.Sign())
	area := new(big.Rat).SetFrac(new(big.Int).Abs(a), big.NewInt(2))
	cx := new(big.Rat).SetFrac(sx, mul(a, big.NewInt(3)))
	cy := new(big.Rat).SetFrac(sy, mul(a, big.NewInt(3)))
	x2 := new(big.Rat).SetFrac(mul(xx, big.NewInt(sign)), big.NewInt(12))
	y2 := new(big.Rat).SetFrac(mul(yy, big.NewInt(sign)), big.NewInt(12))
	cross := new(big.Rat).SetFrac(mul(xy, big.NewInt(sign)), big.NewInt(24))
	central := func(v, q, r *big.Rat) *big.Rat {
		return new(big.Rat).Sub(v, new(big.Rat).Mul(area, new(big.Rat).Mul(q, r)))
	}
	return inferenceFinish(ctx, al.Inputs{"area": inferenceRat(area), "centroid": planarRatPoint(cx, cy), "origin": al.Inputs{"xx": inferenceRat(x2), "yy": inferenceRat(y2), "xy": inferenceRat(cross)}, "central": al.Inputs{"xx": inferenceRat(central(x2, cx, cx)), "yy": inferenceRat(central(y2, cy, cy)), "xy": inferenceRat(central(cross, cx, cy))}})
}
func math36Triangle(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["vertices"], 3)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(raw) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	p := make([][]int64, 3)
	for i, r := range raw {
		p[i], e = inferenceRow(ctx, r, "x", "y", "z")
		if e != nil {
			return nil, e
		}
	}
	a, b := make([]*big.Int, 3), make([]*big.Int, 3)
	for i := range a {
		a[i] = new(big.Int).Sub(big.NewInt(p[1][i]), big.NewInt(p[0][i]))
		b[i] = new(big.Int).Sub(big.NewInt(p[2][i]), big.NewInt(p[0][i]))
	}
	norm := new(big.Int)
	out := []any{}
	for i := 0; i < 3; i++ {
		j, k := (i+1)%3, (i+2)%3
		c := new(big.Int).Sub(new(big.Int).Mul(a[j], b[k]), new(big.Int).Mul(a[k], b[j]))
		out = append(out, c.String())
		norm.Add(norm, new(big.Int).Mul(c, c))
	}
	return inferenceFinish(ctx, al.Inputs{"area_squared": inferenceRatio(norm, big.NewInt(4)), "oriented_double_area_vector": out, "degenerate": norm.Sign() == 0})
}
func math36Hermite(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["points"], 8)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	n := 2 * len(raw)
	a := make([][]*big.Rat, n)
	seen := map[int64]bool{}
	for i, row := range raw {
		v, e := inferenceRow(ctx, row, "x", "y", "derivative")
		if e != nil {
			return nil, e
		}
		if seen[v[0]] {
			return nil, al.Reject(al.Invalid)
		}
		seen[v[0]] = true
		a[2*i], a[2*i+1] = make([]*big.Rat, n+1), make([]*big.Rat, n+1)
		power := big.NewInt(1)
		previous := new(big.Int)
		for j := 0; j < n; j++ {
			a[2*i][j] = new(big.Rat).SetInt(power)
			a[2*i+1][j] = new(big.Rat).SetInt(new(big.Int).Mul(big.NewInt(int64(j)), previous))
			previous.Set(power)
			power.Mul(power, big.NewInt(v[0]))
		}
		a[2*i][n] = new(big.Rat).SetInt64(v[1])
		a[2*i+1][n] = new(big.Rat).SetInt64(v[2])
	}
	pivots, _, e := algebraReduce(ctx, a, n)
	if e != nil {
		return nil, e
	}
	if len(pivots) != n {
		return nil, al.Reject(al.Failed)
	}
	out := []any{}
	for _, r := range a {
		out = append(out, inferenceRat(r[n]))
	}
	return inferenceFinish(ctx, out)
}
func math36MatrixSum(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["matrix"], 6)
	if e != nil {
		return nil, e
	}
	k, ok := in["exponent"].(int64)
	n := len(a)
	if len(in) != 2 || !ok || k < 0 || len(a[0]) != n {
		return nil, al.Reject(al.Invalid)
	}
	if k > 12 {
		return nil, al.Reject(al.Limit)
	}
	identity := func() [][]*big.Int {
		m := make([][]*big.Int, n)
		for i := range m {
			m[i] = make([]*big.Int, n)
			for j := range m[i] {
				m[i][j] = new(big.Int)
			}
			m[i][i].SetInt64(1)
		}
		return m
	}
	power, sum := identity(), identity()
	for t := int64(1); t <= k; t++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := make([][]*big.Int, n)
		for i := range next {
			next[i] = make([]*big.Int, n)
			for j := range next[i] {
				next[i][j] = new(big.Int)
				for l := 0; l < n; l++ {
					next[i][j].Add(next[i][j], new(big.Int).Mul(power[i][l], big.NewInt(a[l][j])))
				}
				sum[i][j].Add(sum[i][j], next[i][j])
			}
		}
		power = next
	}
	out := []any{}
	for _, r := range sum {
		row := []any{}
		for _, v := range r {
			row = append(row, v.String())
		}
		out = append(out, row)
	}
	return inferenceFinish(ctx, out)
}
func math36Conditional(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["trials"], 32)
	if e != nil {
		return nil, e
	}
	k, ok := in["successes"].(int64)
	n := len(raw)
	if len(in) != 2 || !ok || k < 0 || k > int64(n) {
		return nil, al.Reject(al.Invalid)
	}
	p := make([]*big.Rat, n)
	for i, row := range raw {
		v, e := inferenceRow(ctx, row, "numerator", "denominator")
		if e != nil {
			return nil, e
		}
		if v[0] < 0 || v[1] <= 0 || v[0] > v[1] {
			return nil, al.Reject(al.Invalid)
		}
		p[i] = big.NewRat(v[0], v[1])
	}
	// Distribution over remaining trials; leave-one-out polynomial coefficient.
	distribution := func(exclude int) ([]*big.Rat, error) {
		a := []*big.Rat{big.NewRat(1, 1)}
		for i, q := range p {
			if i == exclude {
				continue
			}
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			no := new(big.Rat).Sub(big.NewRat(1, 1), q)
			next := prob15Zeros(len(a) + 1)
			for j, v := range a {
				next[j].Add(next[j], new(big.Rat).Mul(v, no))
				next[j+1].Add(next[j+1], new(big.Rat).Mul(v, q))
			}
			a = next
		}
		return a, nil
	}
	all, e := distribution(-1)
	if e != nil {
		return nil, e
	}
	mass := all[k]
	out := []any{}
	for i, q := range p {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var v any
		if mass.Sign() != 0 {
			posterior := new(big.Rat)
			if k > 0 {
				leave, e := distribution(i)
				if e != nil {
					return nil, e
				}
				posterior.Quo(new(big.Rat).Mul(q, leave[k-1]), mass)
			}
			v = inferenceRat(posterior)
		}
		out = append(out, al.Inputs{"trial": int64(i), "conditional_success": v})
	}
	return inferenceFinish(ctx, al.Inputs{"conditioning_probability": inferenceRat(mass), "defined": mass.Sign() != 0, "marginals": out})
}
func math36Copula(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["rows"], 512)
	if e != nil {
		return nil, e
	}
	bins, ok := in["bins"].(int64)
	if len(in) != 2 || !ok || bins < 2 {
		return nil, al.Reject(al.Invalid)
	}
	if bins > 16 {
		return nil, al.Reject(al.Limit)
	}
	n := len(raw)
	a := make([][]int64, n)
	for i, row := range raw {
		a[i], e = inferenceRow(ctx, row, "x", "y")
		if e != nil {
			return nil, e
		}
	}
	ranks := make([][]int64, 2)
	for axis := 0; axis < 2; axis++ {
		idx := make([]int, n)
		for i := range idx {
			idx[i] = i
		}
		sort.Slice(idx, func(i, j int) bool { return a[idx[i]][axis] < a[idx[j]][axis] })
		ranks[axis] = make([]int64, n)
		for i := 0; i < n; {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			j := i + 1
			for j < n && a[idx[j]][axis] == a[idx[i]][axis] {
				j++
			}
			for _, v := range idx[i:j] {
				ranks[axis][v] = int64(i + j + 1)
			}
			i = j
		}
	}
	counts := make([][]int64, bins)
	for i := range counts {
		counts[i] = make([]int64, bins)
	}
	den := int64(2 * n)
	for i := range a {
		x, y := (ranks[0][i]*bins-1)/den, (ranks[1][i]*bins-1)/den
		counts[x][y]++
	}
	out := []any{}
	for _, r := range counts {
		row := []any{}
		for _, v := range r {
			row = append(row, v)
		}
		out = append(out, row)
	}
	return inferenceFinish(ctx, al.Inputs{"count": int64(n), "bins": bins, "counts": out})
}

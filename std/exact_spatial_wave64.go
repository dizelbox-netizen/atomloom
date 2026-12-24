package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
)

func registerSpatialWave64(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.local_moran_contributions_int", Version: "1.0.0", Inputs: al.Ports{"values": al.Array, "edges": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: s64LocalMoran},
		{Descriptor: al.Spec{Name: "metrics.geary_spatial_autocorrelation_int", Version: "1.0.0", Inputs: al.Ports{"values": al.Array, "edges": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: s64Geary},
		{Descriptor: al.Spec{Name: "metrics.spatial_binary_join_counts_int", Version: "1.0.0", Inputs: al.Ports{"labels": al.Array, "edges": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: s64Join},
		{Descriptor: al.Spec{Name: "metrics.rectangular_quadrat_dispersion_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Records, "rectangle": al.Object, "columns": al.Int, "rows": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: s64Quadrat},
		{Descriptor: al.Spec{Name: "metrics.ripley_translation_k_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Records, "rectangle": al.Object, "upper_squared": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: s64Ripley},
		{Descriptor: al.Spec{Name: "metrics.planar_inverse_square_interpolation_int", Version: "1.0.0", Inputs: al.Ports{"stations": al.Records, "queries": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: s64IDW},
		{Descriptor: al.Spec{Name: "metrics.mantel_label_permutation_exact_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: s64Mantel},
		{Descriptor: al.Spec{Name: "metrics.directional_spatial_semivariogram_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Records, "upper_squared": al.Array, "direction": al.Object, "tan_numerator": al.Int, "tan_denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: s64Directional},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func s64Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func s64R(n int64) *big.Rat         { return new(big.Rat).SetInt64(n) }
func s64I(n int64) *big.Int         { return big.NewInt(n) }
func s64Sub(a, b int64) *big.Int    { return new(big.Int).Sub(s64I(a), s64I(b)) }
func s64Square(x *big.Int) *big.Int { return new(big.Int).Mul(x, x) }
func s64Rat(x *big.Int) *big.Rat    { return new(big.Rat).SetInt(x) }
func s64Ints(ctx context.Context, v any, min, max int) ([]int64, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	out := make([]int64, len(a))
	for i, v := range a {
		x, ok := v.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = x
	}
	return out, nil
}

type s64Edge struct {
	i, j int
	w    int64
}

func s64Edges(ctx context.Context, v any, n int) ([]s64Edge, error) {
	rows, e := inferenceArray(ctx, v, 2048)
	if e != nil {
		return nil, e
	}
	out := make([]s64Edge, 0, len(rows))
	seen := map[[2]int64]bool{}
	for _, r := range rows {
		a, e := inferenceRow(ctx, r, "from", "to", "weight")
		if e != nil {
			return nil, e
		}
		i, j, w := a[0], a[1], a[2]
		key := [2]int64{i, j}
		if i < 0 || j <= i || j >= int64(n) || w <= 0 || seen[key] {
			return nil, al.Reject(al.Invalid)
		}
		seen[key] = true
		out = append(out, s64Edge{int(i), int(j), w})
	}
	return out, nil
}
func s64Centered(x []int64) ([]*big.Int, *big.Int) {
	// Centered numerators n*x_i - sum(x), common denominator n.
	n := s64I(int64(len(x)))
	sum := new(big.Int)
	for _, v := range x {
		sum.Add(sum, s64I(v))
	}
	z := make([]*big.Int, len(x))
	ss := new(big.Int)
	for i, v := range x {
		z[i] = new(big.Int).Sub(new(big.Int).Mul(n, s64I(v)), sum)
		ss.Add(ss, s64Square(z[i]))
	}
	return z, ss
}
func s64LocalMoran(ctx context.Context, in al.Inputs) (any, error) {
	x, e := s64Ints(ctx, in["values"], 2, 256)
	if e != nil {
		return nil, e
	}
	edges, e := s64Edges(ctx, in["edges"], len(x))
	if e != nil {
		return nil, e
	}
	z, ss := s64Centered(x)
	if ss.Sign() == 0 {
		return s64Err(al.Invalid)
	}
	lag, weights := make([]*big.Int, len(x)), make([]*big.Int, len(x))
	for i := range lag {
		lag[i] = new(big.Int)
		weights[i] = new(big.Int)
	}
	for _, a := range edges {
		if ctx.Err() != nil {
			return s64Err(al.Canceled)
		}
		w := s64I(a.w)
		lag[a.i].Add(lag[a.i], new(big.Int).Mul(w, z[a.j]))
		lag[a.j].Add(lag[a.j], new(big.Int).Mul(w, z[a.i]))
		weights[a.i].Add(weights[a.i], w)
		weights[a.j].Add(weights[a.j], w)
	}
	n := s64I(int64(len(x)))
	out := []any{}
	for i, v := range z {
		if ctx.Err() != nil {
			return s64Err(al.Canceled)
		}
		p := new(big.Int).Mul(n, new(big.Int).Mul(v, lag[i]))
		out = append(out, al.Inputs{"ordinal": int64(i), "centered": new(big.Rat).SetFrac(v, n).RatString(), "weighted_lag": new(big.Rat).SetFrac(lag[i], n).RatString(), "weight_sum": weights[i].String(), "local_moran": new(big.Rat).SetFrac(p, ss).RatString()})
	}
	return wave12Finish(ctx, out)
}
func s64Geary(ctx context.Context, in al.Inputs) (any, error) {
	x, e := s64Ints(ctx, in["values"], 2, 256)
	if e != nil {
		return nil, e
	}
	edges, e := s64Edges(ctx, in["edges"], len(x))
	if e != nil {
		return nil, e
	}
	z, ss := s64Centered(x)
	if ss.Sign() == 0 {
		return s64Err(al.Invalid)
	}
	diff, weights := new(big.Int), new(big.Int)
	for _, a := range edges {
		if ctx.Err() != nil {
			return s64Err(al.Canceled)
		}
		w := s64I(a.w)
		d := new(big.Int).Sub(z[a.i], z[a.j])
		diff.Add(diff, new(big.Int).Mul(w, s64Square(d)))
		weights.Add(weights, w)
	}
	num := new(big.Int).Mul(s64I(int64(len(x)-1)), diff)
	den := new(big.Int).Mul(s64I(2), new(big.Int).Mul(weights, ss))
	return wave12Finish(ctx, al.Inputs{"geary_c": new(big.Rat).SetFrac(num, den).RatString(), "undirected_weight_sum": weights.String()})
}
func s64Join(ctx context.Context, in al.Inputs) (any, error) {
	x, e := s64Ints(ctx, in["labels"], 2, 256)
	if e != nil {
		return nil, e
	}
	for _, v := range x {
		if v != 0 && v != 1 {
			return s64Err(al.Invalid)
		}
	}
	edges, e := s64Edges(ctx, in["edges"], len(x))
	if e != nil {
		return nil, e
	}
	counts := [3]int64{}
	weights := [3]*big.Int{new(big.Int), new(big.Int), new(big.Int)}
	for _, a := range edges {
		if ctx.Err() != nil {
			return s64Err(al.Canceled)
		}
		k := x[a.i] + x[a.j]
		counts[k]++
		weights[k].Add(weights[k], s64I(a.w))
	}
	return wave12Finish(ctx, al.Inputs{"zero_zero_count": counts[0], "mixed_count": counts[1], "one_one_count": counts[2], "zero_zero_weight": weights[0].String(), "mixed_weight": weights[1].String(), "one_one_weight": weights[2].String()})
}

type s64Point struct{ x, y, v int64 }

func s64Points(ctx context.Context, v any, min, max int, value bool) ([]s64Point, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	out := make([]s64Point, len(a))
	for i, r := range a {
		keys := []string{"x", "y"}
		if value {
			keys = append(keys, "value")
		}
		x, e := inferenceRow(ctx, r, keys...)
		if e != nil {
			return nil, e
		}
		out[i] = s64Point{x: x[0], y: x[1]}
		if value {
			out[i].v = x[2]
		}
	}
	return out, nil
}
func s64Dist(a, b s64Point) *big.Int {
	return new(big.Int).Add(s64Square(s64Sub(a.x, b.x)), s64Square(s64Sub(a.y, b.y)))
}

type s64Rect struct {
	x0, y0, x1, y1 int64
	w, h           *big.Int
}

func s64Rectangle(ctx context.Context, v any) (s64Rect, error) {
	x, e := inferenceRow(ctx, v, "xmin", "ymin", "xmax", "ymax")
	if e != nil {
		return s64Rect{}, e
	}
	if x[0] >= x[2] || x[1] >= x[3] {
		return s64Rect{}, al.Reject(al.Invalid)
	}
	return s64Rect{x[0], x[1], x[2], x[3], s64Sub(x[2], x[0]), s64Sub(x[3], x[1])}, nil
}
func (r s64Rect) contains(p s64Point) bool {
	return p.x >= r.x0 && p.x < r.x1 && p.y >= r.y0 && p.y < r.y1
}
func s64Quadrat(ctx context.Context, in al.Inputs) (any, error) {
	p, e := s64Points(ctx, in["points"], 1, 4096, false)
	if e != nil {
		return nil, e
	}
	r, e := s64Rectangle(ctx, in["rectangle"])
	if e != nil {
		return nil, e
	}
	c, a := in["columns"].(int64)
	n, b := in["rows"].(int64)
	if !a || !b || c < 1 || n < 1 || c > 64 || n > 64 || c*n < 2 {
		return s64Err(al.Invalid)
	}
	// Equal-width half-open rational cells, no integer rounding of boundaries.
	counts := make([]int64, c*n)
	for _, v := range p {
		if ctx.Err() != nil {
			return s64Err(al.Canceled)
		}
		if !r.contains(v) {
			return s64Err(al.Invalid)
		}
		i := new(big.Int).Quo(new(big.Int).Mul(s64Sub(v.x, r.x0), s64I(c)), r.w).Int64()
		j := new(big.Int).Quo(new(big.Int).Mul(s64Sub(v.y, r.y0), s64I(n)), r.h).Int64()
		counts[j*c+i]++
	}
	sum := new(big.Int)
	out := []any{}
	for _, v := range counts {
		sum.Add(sum, s64Square(s64I(v)))
		out = append(out, v)
	}
	np := int64(len(p))
	k := c * n
	// Pearson concentration Q=Σ (N_i-N/k)^2/(N/k), index Q/(k-1).
	q := new(big.Rat).Sub(new(big.Rat).SetFrac(new(big.Int).Mul(s64I(k), sum), s64I(np)), s64R(np))
	return wave12Finish(ctx, al.Inputs{"counts_row_major": out, "pearson_dispersion": q.RatString(), "variance_to_mean": new(big.Rat).Quo(q, s64R(k-1)).RatString()})
}
func s64Bounds(ctx context.Context, v any, max int) ([]int64, error) {
	x, e := s64Ints(ctx, v, 1, max)
	if e != nil {
		return nil, e
	}
	for i, n := range x {
		if n <= 0 || i > 0 && n <= x[i-1] {
			return nil, al.Reject(al.Invalid)
		}
	}
	return x, nil
}
func s64Ripley(ctx context.Context, in al.Inputs) (any, error) {
	p, e := s64Points(ctx, in["points"], 2, 24, false)
	if e != nil {
		return nil, e
	}
	r, e := s64Rectangle(ctx, in["rectangle"])
	if e != nil {
		return nil, e
	}
	b, e := s64Bounds(ctx, in["upper_squared"], 16)
	if e != nil {
		return nil, e
	}
	if s64I(b[len(b)-1]).Cmp(s64Square(r.w)) >= 0 || s64I(b[len(b)-1]).Cmp(s64Square(r.h)) >= 0 {
		return s64Err(al.Invalid)
	}
	seen := map[[2]int64]bool{}
	for _, v := range p {
		key := [2]int64{v.x, v.y}
		if !r.contains(v) || seen[key] {
			return s64Err(al.Invalid)
		}
		seen[key] = true
	}
	area := new(big.Int).Mul(r.w, r.h)
	sums := make([]*big.Rat, len(b))
	counts := make([]int64, len(b))
	for k := range sums {
		sums[k] = new(big.Rat)
	}
	for i, v := range p {
		for j := i + 1; j < len(p); j++ {
			if ctx.Err() != nil {
				return s64Err(al.Canceled)
			}
			u := p[j]
			d := s64Dist(v, u)
			if d.Cmp(s64I(b[len(b)-1])) > 0 {
				continue
			}
			dx, dy := new(big.Int).Abs(s64Sub(v.x, u.x)), new(big.Int).Abs(s64Sub(v.y, u.y))
			overlap := new(big.Int).Mul(new(big.Int).Sub(r.w, dx), new(big.Int).Sub(r.h, dy))
			w := new(big.Rat).SetFrac(area, overlap)
			for k, t := range b {
				if d.Cmp(s64I(t)) <= 0 {
					counts[k] += 2
					sums[k].Add(sums[k], new(big.Rat).Mul(s64R(2), w))
				}
			}
		}
	}
	out := []any{}
	scale := new(big.Rat).SetFrac(area, s64I(int64(len(p)*(len(p)-1))))
	for i, t := range b {
		out = append(out, al.Inputs{"upper_squared": t, "ordered_pair_count": counts[i], "translation_k": new(big.Rat).Mul(scale, sums[i]).RatString()})
	}
	return wave12Finish(ctx, out)
}
func s64IDW(ctx context.Context, in al.Inputs) (any, error) {
	st, e := s64Points(ctx, in["stations"], 1, 64, true)
	if e != nil {
		return nil, e
	}
	qs, e := s64Points(ctx, in["queries"], 1, 64, false)
	if e != nil {
		return nil, e
	}
	seen := map[[2]int64]bool{}
	for _, p := range st {
		key := [2]int64{p.x, p.y}
		if seen[key] {
			return s64Err(al.Invalid)
		}
		seen[key] = true
	}
	out := []any{}
	for i, q := range qs {
		if ctx.Err() != nil {
			return s64Err(al.Canceled)
		}
		num, den := new(big.Rat), new(big.Rat)
		var match any
		var pred *big.Rat
		for j, p := range st {
			if ctx.Err() != nil {
				return s64Err(al.Canceled)
			}
			d := s64Dist(p, q)
			if d.Sign() == 0 {
				match = int64(j)
				pred = s64R(p.v)
				break
			}
			w := new(big.Rat).SetFrac(s64I(1), d)
			num.Add(num, new(big.Rat).Mul(w, s64R(p.v)))
			den.Add(den, w)
		}
		if pred == nil {
			pred = new(big.Rat).Quo(num, den)
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "prediction": pred.RatString(), "coincident_station": match})
	}
	return wave12Finish(ctx, out)
}
func s64Matrix(ctx context.Context, v any) ([][]int64, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := v.([]any)
	if !ok || len(a) < 3 || len(a) > 7 {
		return nil, al.Reject(al.Invalid)
	}
	n := len(a)
	z := make([][]int64, n)
	for i, r := range a {
		x, e := s64Ints(ctx, r, n, n)
		if e != nil {
			return nil, e
		}
		z[i] = x
	}
	for i := range z {
		for j, x := range z[i] {
			if x < 0 || i == j && x != 0 || x != z[j][i] {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	return z, nil
}
func s64Mantel(ctx context.Context, in al.Inputs) (any, error) {
	a, e := s64Matrix(ctx, in["left"])
	if e != nil {
		return nil, e
	}
	b, e := s64Matrix(ctx, in["right"])
	if e != nil {
		return nil, e
	}
	n := len(a)
	if len(b) != n {
		return s64Err(al.Invalid)
	}
	x, y := []int64{}, []int64{}
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			x = append(x, a[i][j])
			y = append(y, b[i][j])
		}
	}
	zx, sx := s64Centered(x)
	zy, sy := s64Centered(y)
	if sx.Sign() == 0 || sy.Sign() == 0 {
		return s64Err(al.Invalid)
	}
	obs := new(big.Int)
	for i, v := range zx {
		obs.Add(obs, new(big.Int).Mul(v, zy[i]))
	}
	threshold := new(big.Int).Abs(new(big.Int).Set(obs))
	sumY := new(big.Int)
	for _, v := range y {
		sumY.Add(sumY, s64I(v))
	}
	m := s64I(int64(len(y)))
	perm := make([]int, 0, n)
	var total, tail int64
	var visit func(uint) error
	visit = func(used uint) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if len(perm) == n {
			score := new(big.Int)
			k := 0
			for i := 0; i < n; i++ {
				for j := i + 1; j < n; j++ {
					v := new(big.Int).Sub(new(big.Int).Mul(m, s64I(b[perm[i]][perm[j]])), sumY)
					score.Add(score, new(big.Int).Mul(zx[k], v))
					k++
				}
			}
			total++
			if new(big.Int).Abs(score).Cmp(threshold) >= 0 {
				tail++
			}
			return nil
		}
		for i := 0; i < n; i++ {
			bit := uint(1) << i
			if used&bit == 0 {
				perm = append(perm, i)
				if e := visit(used | bit); e != nil {
					return e
				}
				perm = perm[:len(perm)-1]
			}
		}
		return nil
	}
	if e := visit(0); e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"correlation_squared": new(big.Rat).SetFrac(s64Square(obs), new(big.Int).Mul(sx, sy)).RatString(), "correlation_sign": int64(obs.Sign()), "permutation_count": total, "absolute_tail_count": tail, "absolute_tail_fraction": big.NewRat(tail, total).RatString()})
}
func s64Directional(ctx context.Context, in al.Inputs) (any, error) {
	p, e := s64Points(ctx, in["points"], 2, 256, true)
	if e != nil {
		return nil, e
	}
	bounds, e := s64Bounds(ctx, in["upper_squared"], 32)
	if e != nil {
		return nil, e
	}
	v, e := inferenceRow(ctx, in["direction"], "x", "y")
	if e != nil {
		return nil, e
	}
	if v[0] == 0 && v[1] == 0 {
		return s64Err(al.Invalid)
	}
	n, a := in["tan_numerator"].(int64)
	d, b := in["tan_denominator"].(int64)
	if !a || !b || n < 0 || d <= 0 {
		return s64Err(al.Invalid)
	}
	sums := make([]*big.Int, len(bounds))
	counts := make([]int64, len(bounds))
	for i := range sums {
		sums[i] = new(big.Int)
	}
	var coincident, outside, angular int64
	for i, q := range p {
		for j := i + 1; j < len(p); j++ {
			if ctx.Err() != nil {
				return s64Err(al.Canceled)
			}
			r := p[j]
			dx, dy := s64Sub(r.x, q.x), s64Sub(r.y, q.y)
			if dx.Sign() == 0 && dy.Sign() == 0 {
				coincident++
				continue
			}
			dot := new(big.Int).Add(new(big.Int).Mul(dx, s64I(v[0])), new(big.Int).Mul(dy, s64I(v[1])))
			cross := new(big.Int).Sub(new(big.Int).Mul(dx, s64I(v[1])), new(big.Int).Mul(dy, s64I(v[0])))
			if new(big.Int).Mul(new(big.Int).Abs(cross), s64I(d)).Cmp(new(big.Int).Mul(new(big.Int).Abs(dot), s64I(n))) > 0 {
				angular++
				continue
			}
			dist := s64Dist(q, r)
			k := 0
			for k < len(bounds) && dist.Cmp(s64I(bounds[k])) > 0 {
				k++
			}
			if k == len(bounds) {
				outside++
				continue
			}
			counts[k]++
			sums[k].Add(sums[k], s64Square(s64Sub(q.v, r.v)))
		}
	}
	out := []any{}
	for i, t := range bounds {
		var gamma any
		if counts[i] > 0 {
			gamma = new(big.Rat).SetFrac(sums[i], s64I(2*counts[i])).RatString()
		}
		out = append(out, al.Inputs{"upper_squared": t, "pair_count": counts[i], "semivariance": gamma})
	}
	return wave12Finish(ctx, al.Inputs{"bins": out, "coincident_pair_count": coincident, "angular_excluded_pair_count": angular, "radial_excluded_pair_count": outside})
}

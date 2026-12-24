package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerRobustWave80(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.sharp_interval_sample_variance_bounds_int", Version: "1.0.0", Inputs: al.Ports{"intervals": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: r80Variance},
		{Descriptor: al.Spec{Name: "metrics.sharp_interval_sample_covariance_bounds_int", Version: "1.0.0", Inputs: al.Ports{"pairs": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: r80Cov},
		{Descriptor: al.Spec{Name: "metrics.finite_interval_kendall_tau_a_bounds_int", Version: "1.0.0", Inputs: al.Ports{"pairs": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: r80Kendall},
		{Descriptor: al.Spec{Name: "metrics.explicit_group_median_of_means_int", Version: "1.0.0", Inputs: al.Ports{"groups": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: r80MoM},
		{Descriptor: al.Spec{Name: "metrics.unscaled_robust_pair_distance_scales_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: r80Scales},
		{Descriptor: al.Spec{Name: "metrics.minimum_covariance_determinant_subset_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Array, "keep": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: r80MCD},
		{Descriptor: al.Spec{Name: "metrics.least_trimmed_squares_line_int", Version: "1.0.0", Inputs: al.Ports{"pairs": al.Records, "keep": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: r80LTS},
		{Descriptor: al.Spec{Name: "metrics.affine_quantile_regression_exact_int", Version: "1.0.0", Inputs: al.Ports{"pairs": al.Records, "tau_numerator": al.Int, "tau_denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: r80Quantile},
		{Descriptor: al.Spec{Name: "metrics.minimax_absolute_residual_line_int", Version: "1.0.0", Inputs: al.Ports{"pairs": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: r80Minimax},
		{Descriptor: al.Spec{Name: "metrics.observed_pair_consensus_line_int", Version: "1.0.0", Inputs: al.Ports{"pairs": al.Records, "tolerance": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: r80Consensus},
		{Descriptor: al.Spec{Name: "metrics.delete_k_sample_variance_envelope_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "delete_count": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: r80Delete},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func r80Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func r80I(x int64) *big.Int         { return big.NewInt(x) }
func r80R(x int64) *big.Rat         { return new(big.Rat).SetInt64(x) }
func r80Add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func r80Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func r80Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func r80Div(a, b *big.Rat) *big.Rat { return new(big.Rat).Quo(a, b) }
func r80Sq(a *big.Rat) *big.Rat     { return r80Mul(a, a) }
func r80Diff(a, b int64) *big.Int   { return new(big.Int).Sub(r80I(a), r80I(b)) }
func r80Ints(ctx context.Context, v any, min, max int) ([]int64, error) {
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
func r80Pairs(ctx context.Context, v any, min, max int, keys ...string) ([][]int64, error) {
	a, e := inferenceArray(ctx, v, max)
	if e != nil {
		return nil, e
	}
	if len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	z := [][]int64{}
	for _, r := range a {
		x, e := inferenceRow(ctx, r, keys...)
		if e != nil {
			return nil, e
		}
		z = append(z, x)
	}
	return z, nil
}
func r80Mean(x []*big.Rat) *big.Rat {
	s := new(big.Rat)
	for _, v := range x {
		s.Add(s, v)
	}
	return s.Quo(s, r80R(int64(len(x))))
}
func r80Var(x []*big.Rat) *big.Rat {
	m := r80Mean(x)
	s := new(big.Rat)
	for _, v := range x {
		s.Add(s, r80Sq(r80Sub(v, m)))
	}
	return s.Quo(s, r80R(int64(len(x)-1)))
}
func r80IntVar(x []int64) *big.Rat {
	s, q := new(big.Int), new(big.Int)
	for _, v := range x {
		s.Add(s, r80I(v))
		q.Add(q, new(big.Int).Mul(r80I(v), r80I(v)))
	}
	n := int64(len(x))
	v := new(big.Int).Sub(new(big.Int).Mul(r80I(n), q), new(big.Int).Mul(s, s))
	return new(big.Rat).SetFrac(v, r80I(n*(n-1)))
}
func r80Wire(x []*big.Rat) []any {
	out := []any{}
	for _, v := range x {
		out = append(out, v.RatString())
	}
	return out
}
func r80IntWire(x []int64) []any {
	out := []any{}
	for _, v := range x {
		out = append(out, v)
	}
	return out
}
func r80Variance(ctx context.Context, in al.Inputs) (any, error) {
	z, e := r80Pairs(ctx, in["intervals"], 2, 16, "lower", "upper")
	if e != nil {
		return nil, e
	}
	n := len(z)
	seen := map[int64]bool{}
	for _, v := range z {
		if v[0] > v[1] {
			return r80Err(al.Invalid)
		}
		seen[v[0]] = true
		seen[v[1]] = true
	}
	ends := []int64{}
	for v := range seen {
		ends = append(ends, v)
	}
	sort.Slice(ends, func(i, j int) bool { return ends[i] < ends[j] })
	var best *big.Rat
	var minx []*big.Rat
	eval := func(m *big.Rat) {
		x := make([]*big.Rat, n)
		loss := new(big.Rat)
		for i, r := range z {
			v := m
			if m.Cmp(r80R(r[0])) < 0 {
				v = r80R(r[0])
			} else if m.Cmp(r80R(r[1])) > 0 {
				v = r80R(r[1])
			}
			x[i] = v
			loss.Add(loss, r80Sq(r80Sub(v, m)))
		}
		if best == nil || loss.Cmp(best) < 0 {
			best = loss
			minx = x
		}
	}
	for i, v := range ends {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		eval(r80R(v))
		if i+1 == len(ends) {
			break
		}
		w := ends[i+1]
		sum := new(big.Int)
		var cnt int64
		for _, r := range z {
			if r[1] <= v {
				sum.Add(sum, r80I(r[1]))
				cnt++
			} else if r[0] >= w {
				sum.Add(sum, r80I(r[0]))
				cnt++
			}
		}
		if cnt == 0 {
			continue
		}
		m := new(big.Rat).SetFrac(sum, r80I(cnt))
		if m.Cmp(r80R(v)) >= 0 && m.Cmp(r80R(w)) <= 0 {
			eval(m)
		}
	}
	// Convex variance on a box achieves maximum at a vertex.
	var max *big.Rat
	var maxx []int64
	for mask := uint(0); mask < uint(1)<<n; mask++ {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		x := make([]int64, n)
		for i, v := range z {
			x[i] = v[(mask>>i)&1]
		}
		s := r80IntVar(x)
		if max == nil || s.Cmp(max) > 0 {
			max = s
			maxx = x
		}
	}
	return wave12Finish(ctx, al.Inputs{"minimum_variance": r80Var(minx).RatString(), "minimum_witness": r80Wire(minx), "maximum_variance": max.RatString(), "maximum_witness": r80IntWire(maxx)})
}
func r80IntervalPairs(ctx context.Context, in al.Inputs) ([][]int64, error) {
	z, e := r80Pairs(ctx, in["pairs"], 2, 8, "x_lower", "x_upper", "y_lower", "y_upper")
	if e != nil {
		return nil, e
	}
	for _, v := range z {
		if v[0] > v[1] || v[2] > v[3] {
			return nil, al.Reject(al.Invalid)
		}
	}
	return z, nil
}
func r80Covariance(x, y []int64) *big.Rat {
	sx, sy, sxy := new(big.Int), new(big.Int), new(big.Int)
	for i, v := range x {
		sx.Add(sx, r80I(v))
		sy.Add(sy, r80I(y[i]))
		sxy.Add(sxy, new(big.Int).Mul(r80I(v), r80I(y[i])))
	}
	n := int64(len(x))
	num := new(big.Int).Sub(new(big.Int).Mul(r80I(n), sxy), new(big.Int).Mul(sx, sy))
	return new(big.Rat).SetFrac(num, r80I(n*(n-1)))
}
func r80PairWire(x, y []int64) []any {
	out := []any{}
	for i, v := range x {
		out = append(out, al.Inputs{"x": v, "y": y[i]})
	}
	return out
}
func r80Cov(ctx context.Context, in al.Inputs) (any, error) {
	z, e := r80IntervalPairs(ctx, in)
	if e != nil {
		return nil, e
	}
	n := len(z)
	var min, max *big.Rat
	var a, b []any
	for mask := uint(0); mask < uint(1)<<(2*n); mask++ {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		x, y := make([]int64, n), make([]int64, n)
		for i, r := range z {
			x[i] = r[(mask>>(2*i))&1]
			y[i] = r[2+(mask>>(2*i+1))&1]
		}
		v := r80Covariance(x, y)
		if min == nil || v.Cmp(min) < 0 {
			min = v
			a = r80PairWire(x, y)
		}
		if max == nil || v.Cmp(max) > 0 {
			max = v
			b = r80PairWire(x, y)
		}
	}
	return wave12Finish(ctx, al.Inputs{"minimum_covariance": min.RatString(), "minimum_witness": a, "maximum_covariance": max.RatString(), "maximum_witness": b})
}
func r80Kendall(ctx context.Context, in al.Inputs) (any, error) {
	z, e := r80IntervalPairs(ctx, in)
	if e != nil {
		return nil, e
	}
	n := len(z)
	lo, hi := []int64{}, []int64{}
	count := int64(1)
	width := []int64{}
	for _, r := range z {
		for j := 0; j < 4; j += 2 {
			w := new(big.Int).Add(r80Diff(r[j+1], r[j]), r80I(1))
			if w.Cmp(r80I(65536/count)) > 0 {
				return r80Err(al.Limit)
			}
			count *= w.Int64()
			lo = append(lo, r[j])
			hi = append(hi, r[j+1])
			width = append(width, w.Int64())
		}
	}
	flat := make([]int64, 2*n)
	var min, max int64
	var a, b []any
	first := true
	var visit func(int) error
	visit = func(i int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if i == len(flat) {
			x, y := make([]int64, n), make([]int64, n)
			for j := 0; j < n; j++ {
				x[j] = flat[2*j]
				y[j] = flat[2*j+1]
			}
			var score int64
			for j := 0; j < n; j++ {
				for k := j + 1; k < n; k++ {
					if x[j] == x[k] || y[j] == y[k] {
						continue
					}
					if (x[j] < x[k]) == (y[j] < y[k]) {
						score++
					} else {
						score--
					}
				}
			}
			if first || score < min {
				min = score
				a = r80PairWire(x, y)
			}
			if first || score > max {
				max = score
				b = r80PairWire(x, y)
			}
			first = false
			return nil
		}
		for j := int64(0); j < width[i]; j++ {
			flat[i] = lo[i] + j
			if e := visit(i + 1); e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(0); e != nil {
		return nil, e
	}
	den := int64(n * (n - 1) / 2)
	return wave12Finish(ctx, al.Inputs{"completion_count": count, "minimum_tau_a": big.NewRat(min, den).RatString(), "maximum_tau_a": big.NewRat(max, den).RatString(), "minimum_witness": a, "maximum_witness": b})
}
func r80MedianRat(x []*big.Rat) *big.Rat {
	z := append([]*big.Rat(nil), x...)
	sort.Slice(z, func(i, j int) bool { return z[i].Cmp(z[j]) < 0 })
	n := len(z)
	if n%2 == 1 {
		return z[n/2]
	}
	return r80Div(r80Add(z[n/2-1], z[n/2]), r80R(2))
}
func r80MoM(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return r80Err(al.Canceled)
	}
	a, ok := in["groups"].([]any)
	if !ok || len(a) < 1 || len(a) > 64 {
		return r80Err(al.Invalid)
	}
	means := []*big.Rat{}
	count := 0
	for _, v := range a {
		x, e := r80Ints(ctx, v, 1, 256)
		if e != nil {
			return nil, e
		}
		count += len(x)
		if count > 2048 {
			return r80Err(al.Limit)
		}
		s := new(big.Int)
		for _, v := range x {
			s.Add(s, r80I(v))
		}
		means = append(means, new(big.Rat).SetFrac(s, r80I(int64(len(x)))))
	}
	return wave12Finish(ctx, al.Inputs{"group_means": r80Wire(means), "median_of_means": r80MedianRat(means).RatString()})
}
func r80Scales(ctx context.Context, in al.Inputs) (any, error) {
	x, e := r80Ints(ctx, in["samples"], 2, 256)
	if e != nil {
		return nil, e
	}
	n := len(x)
	pairs := []*big.Int{}
	inner := []*big.Int{}
	for i, v := range x {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		row := []*big.Int{}
		for j, w := range x {
			d := new(big.Int).Abs(r80Diff(v, w))
			row = append(row, d)
			if i < j {
				pairs = append(pairs, d)
			}
		}
		sort.Slice(row, func(a, b int) bool { return row[a].Cmp(row[b]) < 0 })
		inner = append(inner, row[n/2])
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].Cmp(pairs[j]) < 0 })
	sort.Slice(inner, func(i, j int) bool { return inner[i].Cmp(inner[j]) < 0 })
	h := n/2 + 1
	k := h * (h - 1) / 2
	count := len(pairs)
	sh := new(big.Rat).SetInt(pairs[count/2])
	if count%2 == 0 {
		sh.SetFrac(new(big.Int).Add(pairs[count/2-1], pairs[count/2]), r80I(2))
	}
	return wave12Finish(ctx, al.Inputs{"pair_count": int64(count), "qn_order_ordinal_one_based": int64(k), "qn_raw": pairs[k-1].String(), "sn_raw": inner[(n-1)/2].String(), "shamos_raw": sh.RatString()})
}
func r80Combinations(ctx context.Context, n, k int, visit func([]int) error) error {
	z := []int{}
	var walk func(int) error
	walk = func(start int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if len(z) == k {
			return visit(z)
		}
		for i := start; i <= n-(k-len(z)); i++ {
			z = append(z, i)
			if e := walk(i + 1); e != nil {
				return e
			}
			z = z[:len(z)-1]
		}
		return nil
	}
	return walk(0)
}
func r80Ord(x []int) []any {
	out := []any{}
	for _, v := range x {
		out = append(out, int64(v))
	}
	return out
}
func r80Det(ctx context.Context, a [][]*big.Rat) (*big.Rat, error) {
	n := len(a)
	z := t68Matrix(n)
	for i := range z {
		for j := range z[i] {
			z[i][j].Set(a[i][j])
		}
	}
	det := r80R(1)
	for k := 0; k < n; k++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		pivot := k
		for pivot < n && z[pivot][k].Sign() == 0 {
			pivot++
		}
		if pivot == n {
			return new(big.Rat), nil
		}
		if pivot != k {
			z[k], z[pivot] = z[pivot], z[k]
			det.Neg(det)
		}
		v := z[k][k]
		det.Mul(det, v)
		for i := k + 1; i < n; i++ {
			f := r80Div(z[i][k], v)
			for j := k; j < n; j++ {
				z[i][j].Sub(z[i][j], r80Mul(f, z[k][j]))
			}
		}
	}
	return det, nil
}
func r80MCD(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return r80Err(al.Canceled)
	}
	raw, ok := in["points"].([]any)
	h, hok := in["keep"].(int64)
	if !ok || !hok || len(raw) < 2 || len(raw) > 12 {
		return r80Err(al.Invalid)
	}
	p := [][]int64{}
	for _, r := range raw {
		x, e := r80Ints(ctx, r, 1, 4)
		if e != nil {
			return nil, e
		}
		if len(p) > 0 && len(x) != len(p[0]) {
			return r80Err(al.Invalid)
		}
		p = append(p, x)
	}
	dim := len(p[0])
	if h < int64(dim+1) || h > int64(len(p)) {
		return r80Err(al.Invalid)
	}
	var best *big.Rat
	var out al.Inputs
	e := r80Combinations(ctx, len(p), int(h), func(ids []int) error {
		m := make([]*big.Rat, dim)
		for j := range m {
			s := new(big.Int)
			for _, i := range ids {
				s.Add(s, r80I(p[i][j]))
			}
			m[j] = new(big.Rat).SetFrac(s, r80I(h))
		}
		cov := t68Matrix(dim)
		for _, i := range ids {
			for j, v := range p[i] {
				a := r80Sub(r80R(v), m[j])
				for k, w := range p[i] {
					cov[j][k].Add(cov[j][k], r80Mul(a, r80Sub(r80R(w), m[k])))
				}
			}
		}
		for i := range cov {
			for j := range cov[i] {
				cov[i][j].Quo(cov[i][j], r80R(h-1))
			}
		}
		det, e := r80Det(ctx, cov)
		if e != nil {
			return e
		}
		if best == nil || det.Cmp(best) < 0 {
			best = det
			wire := []any{}
			for _, r := range cov {
				wire = append(wire, r80Wire(r))
			}
			out = al.Inputs{"kept_ordinals": r80Ord(ids), "mean": r80Wire(m), "sample_covariance": wire, "determinant": det.RatString(), "singular": det.Sign() == 0}
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, out)
}
func r80Line(p [][]int64, ids []int) (*big.Rat, *big.Rat, *big.Rat, bool) {
	x, y := []*big.Rat{}, []*big.Rat{}
	for _, i := range ids {
		x = append(x, r80R(p[i][0]))
		y = append(y, r80R(p[i][1]))
	}
	mx, my := r80Mean(x), r80Mean(y)
	xx, xy := new(big.Rat), new(big.Rat)
	for i, v := range x {
		dx := r80Sub(v, mx)
		xx.Add(xx, r80Sq(dx))
		xy.Add(xy, r80Mul(dx, r80Sub(y[i], my)))
	}
	slope := new(big.Rat)
	rank := xx.Sign() > 0
	if rank {
		slope.Quo(xy, xx)
	}
	intercept := r80Sub(my, r80Mul(slope, mx))
	sse := new(big.Rat)
	for i, v := range x {
		sse.Add(sse, r80Sq(r80Sub(y[i], r80Add(intercept, r80Mul(slope, v)))))
	}
	return intercept, slope, sse, rank
}
func r80LTS(ctx context.Context, in al.Inputs) (any, error) {
	p, e := r80Pairs(ctx, in["pairs"], 2, 12, "x", "y")
	if e != nil {
		return nil, e
	}
	h, ok := in["keep"].(int64)
	if !ok || h < 2 || h > int64(len(p)) {
		return r80Err(al.Invalid)
	}
	var best *big.Rat
	var out al.Inputs
	e = r80Combinations(ctx, len(p), int(h), func(ids []int) error {
		a, b, s, rank := r80Line(p, ids)
		if best == nil || s.Cmp(best) < 0 {
			best = s
			out = al.Inputs{"kept_ordinals": r80Ord(ids), "intercept": a.RatString(), "slope": b.RatString(), "trimmed_sse": s.RatString(), "subset_slope_identifiable": rank}
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, out)
}
func r80Slope(a, b []int64) *big.Rat {
	return new(big.Rat).SetFrac(r80Diff(b[1], a[1]), r80Diff(b[0], a[0]))
}
func r80Intercept(p []int64, b *big.Rat) *big.Rat { return r80Sub(r80R(p[1]), r80Mul(b, r80R(p[0]))) }
func r80SeedPairs(ctx context.Context, p [][]int64, visit func(int, int, *big.Rat) error) error {
	found := false
	for i, a := range p {
		for j := i + 1; j < len(p); j++ {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			if a[0] == p[j][0] {
				continue
			}
			found = true
			if e := visit(i, j, r80Slope(a, p[j])); e != nil {
				return e
			}
		}
	}
	if !found {
		return al.Reject(al.Invalid)
	}
	return nil
}
func r80Quantile(ctx context.Context, in al.Inputs) (any, error) {
	p, e := r80Pairs(ctx, in["pairs"], 2, 128, "x", "y")
	if e != nil {
		return nil, e
	}
	n, a := in["tau_numerator"].(int64)
	d, b := in["tau_denominator"].(int64)
	if !a || !b || n <= 0 || d <= n {
		return r80Err(al.Invalid)
	}
	tau := big.NewRat(n, d)
	other := r80Sub(r80R(1), tau)
	var best *big.Rat
	var out al.Inputs
	e = r80SeedPairs(ctx, p, func(i, j int, s *big.Rat) error {
		a := r80Intercept(p[i], s)
		loss := new(big.Rat)
		for _, q := range p {
			v := r80Sub(r80Intercept(q, s), a)
			if v.Sign() >= 0 {
				loss.Add(loss, r80Mul(tau, v))
			} else {
				loss.Add(loss, r80Mul(other, new(big.Rat).Neg(v)))
			}
		}
		if best == nil || loss.Cmp(best) < 0 {
			best = loss
			out = al.Inputs{"intercept": a.RatString(), "slope": s.RatString(), "pinball_loss": loss.RatString(), "seed_pair": []any{int64(i), int64(j)}}
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, out)
}
func r80Minimax(ctx context.Context, in al.Inputs) (any, error) {
	p, e := r80Pairs(ctx, in["pairs"], 2, 128, "x", "y")
	if e != nil {
		return nil, e
	}
	var best *big.Rat
	var out al.Inputs
	e = r80SeedPairs(ctx, p, func(i, j int, s *big.Rat) error {
		lo, hi := r80Intercept(p[0], s), r80Intercept(p[0], s)
		for _, q := range p[1:] {
			v := r80Intercept(q, s)
			if v.Cmp(lo) < 0 {
				lo = v
			}
			if v.Cmp(hi) > 0 {
				hi = v
			}
		}
		a := r80Div(r80Add(lo, hi), r80R(2))
		loss := r80Div(r80Sub(hi, lo), r80R(2))
		if best == nil || loss.Cmp(best) < 0 {
			best = loss
			out = al.Inputs{"intercept": a.RatString(), "slope": s.RatString(), "maximum_absolute_residual": loss.RatString(), "slope_seed_pair": []any{int64(i), int64(j)}}
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, out)
}
func r80Consensus(ctx context.Context, in al.Inputs) (any, error) {
	p, e := r80Pairs(ctx, in["pairs"], 2, 128, "x", "y")
	if e != nil {
		return nil, e
	}
	tol, ok := in["tolerance"].(int64)
	if !ok || tol < 0 {
		return r80Err(al.Invalid)
	}
	var best *big.Rat
	count := -1
	var out al.Inputs
	e = r80SeedPairs(ctx, p, func(i, j int, s *big.Rat) error {
		a := r80Intercept(p[i], s)
		loss := new(big.Rat)
		ids := []int{}
		for k, q := range p {
			v := new(big.Rat).Abs(r80Sub(r80Intercept(q, s), a))
			if v.Cmp(r80R(tol)) <= 0 {
				ids = append(ids, k)
				loss.Add(loss, v)
			}
		}
		if len(ids) > count || len(ids) == count && loss.Cmp(best) < 0 {
			count = len(ids)
			best = loss
			out = al.Inputs{"intercept": a.RatString(), "slope": s.RatString(), "inliers": r80Ord(ids), "inlier_count": int64(count), "inlier_absolute_residual_sum": loss.RatString(), "seed_pair": []any{int64(i), int64(j)}}
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, out)
}
func r80Delete(ctx context.Context, in al.Inputs) (any, error) {
	x, e := r80Ints(ctx, in["samples"], 2, 16)
	if e != nil {
		return nil, e
	}
	k, ok := in["delete_count"].(int64)
	if !ok || k < 0 || k > int64(len(x)-2) {
		return r80Err(al.Invalid)
	}
	var min, max *big.Rat
	var a, b []any
	var count int64
	e = r80Combinations(ctx, len(x), len(x)-int(k), func(ids []int) error {
		count++
		z := []int64{}
		for _, i := range ids {
			z = append(z, x[i])
		}
		v := r80IntVar(z)
		if min == nil || v.Cmp(min) < 0 {
			min = v
			a = r80Ord(ids)
		}
		if max == nil || v.Cmp(max) > 0 {
			max = v
			b = r80Ord(ids)
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"subset_count": count, "minimum_variance": min.RatString(), "maximum_variance": max.RatString(), "minimum_kept_ordinals": a, "maximum_kept_ordinals": b})
}

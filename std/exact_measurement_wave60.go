package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
)

func registerMeasurementWave60(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.crossed_gauge_random_effects_int", Version: "1.0.0", Inputs: al.Ports{"measurements": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: m60Cross},
		{Descriptor: al.Spec{Name: "metrics.nested_gauge_random_effects_int", Version: "1.0.0", Inputs: al.Ports{"measurements": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: m60Nested},
		{Descriptor: al.Spec{Name: "metrics.linear_covariance_uncertainty_int", Version: "1.0.0", Inputs: al.Ports{"coefficients": al.Array, "covariance": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: m60Uncertainty},
		{Descriptor: al.Spec{Name: "metrics.guarded_tolerance_decisions_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "lower": al.Int, "upper": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: m60Guard},
		{Descriptor: al.Spec{Name: "metrics.process_capability_squared_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "lower": al.Int, "upper": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: m60Capability},
		{Descriptor: al.Spec{Name: "metrics.mandel_interlaboratory_diagnostics_int", Version: "1.0.0", Inputs: al.Ports{"groups": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: m60Mandel},
		{Descriptor: al.Spec{Name: "metrics.cochran_variance_concentration_int", Version: "1.0.0", Inputs: al.Ports{"groups": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: m60Cochran},
		{Descriptor: al.Spec{Name: "metrics.deming_fit_algebraic_int", Version: "1.0.0", Inputs: al.Ports{"pairs": al.Records, "lambda_numerator": al.Int, "lambda_denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: m60Deming},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func m60Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func m60R(v int64) *big.Rat         { return new(big.Rat).SetInt64(v) }
func m60Add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func m60Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func m60Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func m60Div(a, b *big.Rat) *big.Rat { return new(big.Rat).Quo(a, b) }
func m60Sq(a *big.Rat) *big.Rat     { return m60Mul(a, a) }
func m60Text(a *big.Rat) string     { return a.RatString() }
func m60Ints(ctx context.Context, v any, low, high int) ([]int64, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := v.([]any)
	if !ok || len(a) < low || len(a) > high {
		return nil, al.Reject(al.Invalid)
	}
	z := make([]int64, len(a))
	for i, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, ok := x.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		z[i] = n
	}
	return z, nil
}
func m60Mean(x []int64) *big.Rat {
	s := m60R(0)
	for _, v := range x {
		s.Add(s, m60R(v))
	}
	return m60Div(s, m60R(int64(len(x))))
}
func m60SS(x []int64, mean *big.Rat) *big.Rat {
	s := m60R(0)
	for _, v := range x {
		s.Add(s, m60Sq(m60Sub(m60R(v), mean)))
	}
	return s
}
func m60Tensor(ctx context.Context, v any) ([][][]int64, int, int, int, error) {
	if ctx.Err() != nil {
		return nil, 0, 0, 0, al.Reject(al.Canceled)
	}
	a, ok := v.([]any)
	if !ok || len(a) < 2 || len(a) > 16 {
		return nil, 0, 0, 0, al.Reject(al.Invalid)
	}
	p, q, n := len(a), 0, 0
	z := make([][][]int64, p)
	for i, iv := range a {
		b, ok := iv.([]any)
		if !ok || len(b) < 2 || len(b) > 16 || i > 0 && len(b) != q {
			return nil, 0, 0, 0, al.Reject(al.Invalid)
		}
		q = len(b)
		z[i] = make([][]int64, q)
		for j, jv := range b {
			x, e := m60Ints(ctx, jv, 2, 16)
			if e != nil {
				return nil, 0, 0, 0, e
			}
			if i+j > 0 && len(x) != n {
				return nil, 0, 0, 0, al.Reject(al.Invalid)
			}
			n = len(x)
			z[i][j] = x
		}
	}
	return z, p, q, n, nil
}
func m60Summary(ctx context.Context, z [][][]int64, p, q, n int) (*big.Rat, []*big.Rat, []*big.Rat, [][]*big.Rat, *big.Rat, error) {
	grand := m60R(0)
	pm := make([]*big.Rat, p)
	qm := make([]*big.Rat, q)
	cells := make([][]*big.Rat, p)
	errSS := m60R(0)
	for j := range qm {
		qm[j] = m60R(0)
	}
	for i := 0; i < p; i++ {
		pm[i] = m60R(0)
		cells[i] = make([]*big.Rat, q)
		for j := 0; j < q; j++ {
			if ctx.Err() != nil {
				return nil, nil, nil, nil, nil, al.Reject(al.Canceled)
			}
			c := m60Mean(z[i][j])
			cells[i][j] = c
			pm[i].Add(pm[i], c)
			qm[j].Add(qm[j], c)
			grand.Add(grand, c)
			errSS.Add(errSS, m60SS(z[i][j], c))
		}
		pm[i].Quo(pm[i], m60R(int64(q)))
	}
	for j := range qm {
		qm[j].Quo(qm[j], m60R(int64(p)))
	}
	grand.Quo(grand, m60R(int64(p*q)))
	return grand, pm, qm, cells, errSS, nil
}
func m60MeanSquares(means []*big.Rat, grand *big.Rat, multiplicity, df int) *big.Rat {
	s := m60R(0)
	for _, m := range means {
		s.Add(s, m60Sq(m60Sub(m, grand)))
	}
	return m60Mul(s, big.NewRat(int64(multiplicity), int64(df)))
}
func m60Cross(ctx context.Context, in al.Inputs) (any, error) {
	z, p, q, n, e := m60Tensor(ctx, in["measurements"])
	if e != nil {
		return nil, e
	}
	g, pm, qm, c, ss, e := m60Summary(ctx, z, p, q, n)
	if e != nil {
		return nil, e
	}
	mp := m60MeanSquares(pm, g, q*n, p-1)
	mq := m60MeanSquares(qm, g, p*n, q-1)
	si := m60R(0)
	for i := 0; i < p; i++ {
		for j := 0; j < q; j++ {
			if ctx.Err() != nil {
				return m60Err(al.Canceled)
			}
			si.Add(si, m60Sq(m60Add(m60Sub(m60Sub(c[i][j], pm[i]), qm[j]), g)))
		}
	}
	mi := m60Mul(si, big.NewRat(int64(n), int64((p-1)*(q-1))))
	me := m60Div(ss, m60R(int64(p*q*(n-1))))
	vp := m60Div(m60Sub(mp, mi), m60R(int64(q*n)))
	vq := m60Div(m60Sub(mq, mi), m60R(int64(p*n)))
	vi := m60Div(m60Sub(mi, me), m60R(int64(n)))
	return inferenceFinish(ctx, al.Inputs{"part_mean_square": m60Text(mp), "operator_mean_square": m60Text(mq), "interaction_mean_square": m60Text(mi), "repeat_mean_square": m60Text(me), "part_variance": m60Text(vp), "operator_variance": m60Text(vq), "interaction_variance": m60Text(vi), "repeat_variance": m60Text(me)})
}
func m60Nested(ctx context.Context, in al.Inputs) (any, error) {
	z, p, q, n, e := m60Tensor(ctx, in["measurements"])
	if e != nil {
		return nil, e
	}
	g, pm, _, c, ss, e := m60Summary(ctx, z, p, q, n)
	if e != nil {
		return nil, e
	}
	ml := m60MeanSquares(pm, g, q*n, p-1)
	sp := m60R(0)
	for i := 0; i < p; i++ {
		for j := 0; j < q; j++ {
			if ctx.Err() != nil {
				return m60Err(al.Canceled)
			}
			sp.Add(sp, m60Sq(m60Sub(c[i][j], pm[i])))
		}
	}
	mp := m60Mul(sp, big.NewRat(int64(n), int64(p*(q-1))))
	me := m60Div(ss, m60R(int64(p*q*(n-1))))
	return inferenceFinish(ctx, al.Inputs{"lab_mean_square": m60Text(ml), "nested_part_mean_square": m60Text(mp), "repeat_mean_square": m60Text(me), "lab_variance": m60Text(m60Div(m60Sub(ml, mp), m60R(int64(q*n)))), "nested_part_variance": m60Text(m60Div(m60Sub(mp, me), m60R(int64(n)))), "repeat_variance": m60Text(me)})
}
func m60Uncertainty(ctx context.Context, in al.Inputs) (any, error) {
	c, e := m60Ints(ctx, in["coefficients"], 1, 16)
	if e != nil {
		return nil, e
	}
	n := len(c)
	rows, ok := in["covariance"].([]any)
	if !ok || len(rows) != n {
		return m60Err(al.Invalid)
	}
	a := make([][]*big.Rat, n)
	for i, row := range rows {
		x, e := m60Ints(ctx, row, n, n)
		if e != nil {
			return nil, e
		}
		a[i] = make([]*big.Rat, n)
		for j, v := range x {
			a[i][j] = m60R(v)
		}
	}
	sum := m60R(0)
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			if a[i][j].Cmp(a[j][i]) != 0 {
				return m60Err(al.Invalid)
			}
			sum.Add(sum, m60Mul(m60Mul(m60R(c[i]), a[i][j]), m60R(c[j])))
		}
	}
	// Exact Schur complements: zero diagonal requires the rest of its row zero.
	pivots := []any{}
	rank := int64(0)
	for k := 0; k < n; k++ {
		if ctx.Err() != nil {
			return m60Err(al.Canceled)
		}
		pivot := a[k][k]
		if pivot.Sign() < 0 {
			return m60Err(al.Invalid)
		}
		pivots = append(pivots, m60Text(pivot))
		if pivot.Sign() == 0 {
			for j := k + 1; j < n; j++ {
				if a[k][j].Sign() != 0 {
					return m60Err(al.Invalid)
				}
			}
			continue
		}
		rank++
		for i := k + 1; i < n; i++ {
			for j := k + 1; j < n; j++ {
				a[i][j] = m60Sub(a[i][j], m60Div(m60Mul(a[i][k], a[k][j]), pivot))
			}
		}
	}
	return inferenceFinish(ctx, al.Inputs{"variance": m60Text(sum), "rank": rank, "ldl_pivots": pivots})
}
func m60Limits(in al.Inputs) (int64, int64, bool) {
	lo, a := in["lower"].(int64)
	hi, b := in["upper"].(int64)
	return lo, hi, a && b && lo < hi
}
func m60Guard(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["rows"], 1024)
	if e != nil {
		return nil, e
	}
	lo, hi, ok := m60Limits(in)
	if !ok {
		return m60Err(al.Invalid)
	}
	out := []any{}
	for i, r := range rows {
		v, e := inferenceRow(ctx, r, "value", "uncertainty")
		if e != nil {
			return nil, e
		}
		if v[1] < 0 {
			return m60Err(al.Invalid)
		}
		a := m60Sub(m60R(v[0]), m60R(v[1]))
		b := m60Add(m60R(v[0]), m60R(v[1]))
		d := "indeterminate"
		if a.Cmp(m60R(lo)) >= 0 && b.Cmp(m60R(hi)) <= 0 {
			d = "inside"
		} else if b.Cmp(m60R(lo)) < 0 || a.Cmp(m60R(hi)) > 0 {
			d = "outside"
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "interval_lower": m60Text(a), "interval_upper": m60Text(b), "decision": d})
	}
	return inferenceFinish(ctx, out)
}
func m60Capability(ctx context.Context, in al.Inputs) (any, error) {
	x, e := m60Ints(ctx, in["samples"], 2, 1024)
	if e != nil {
		return nil, e
	}
	lo, hi, ok := m60Limits(in)
	if !ok {
		return m60Err(al.Invalid)
	}
	mean := m60Mean(x)
	v := m60Div(m60SS(x, mean), m60R(int64(len(x)-1)))
	var cp, cpk, sign any
	if v.Sign() > 0 {
		d := m60Sub(m60R(hi), m60R(lo))
		cp = m60Text(m60Div(m60Sq(d), m60Mul(m60R(36), v)))
		a, b := m60Sub(mean, m60R(lo)), m60Sub(m60R(hi), mean)
		if b.Cmp(a) < 0 {
			a = b
		}
		cpk = m60Text(m60Div(m60Sq(a), m60Mul(m60R(9), v)))
		sign = int64(a.Sign())
	}
	return inferenceFinish(ctx, al.Inputs{"mean": m60Text(mean), "sample_variance": m60Text(v), "cp_squared": cp, "cpk_squared": cpk, "cpk_sign": sign})
}
func m60Labs(ctx context.Context, v any) ([]*big.Rat, []*big.Rat, error) {
	if ctx.Err() != nil {
		return nil, nil, al.Reject(al.Canceled)
	}
	a, ok := v.([]any)
	if !ok || len(a) < 2 || len(a) > 32 {
		return nil, nil, al.Reject(al.Invalid)
	}
	means, vars := make([]*big.Rat, len(a)), make([]*big.Rat, len(a))
	n := 0
	for i, r := range a {
		x, e := m60Ints(ctx, r, 2, 64)
		if e != nil {
			return nil, nil, e
		}
		if i > 0 && len(x) != n {
			return nil, nil, al.Reject(al.Invalid)
		}
		n = len(x)
		means[i] = m60Mean(x)
		vars[i] = m60Div(m60SS(x, means[i]), m60R(int64(n-1)))
	}
	return means, vars, nil
}
func m60RatMean(x []*big.Rat) *big.Rat {
	s := m60R(0)
	for _, v := range x {
		s.Add(s, v)
	}
	return m60Div(s, m60R(int64(len(x))))
}
func m60Mandel(ctx context.Context, in al.Inputs) (any, error) {
	m, v, e := m60Labs(ctx, in["groups"])
	if e != nil {
		return nil, e
	}
	g := m60RatMean(m)
	sv := m60RatMean(v)
	bv := m60MeanSquares(m, g, 1, len(m)-1)
	out := []any{}
	for i, x := range m {
		if ctx.Err() != nil {
			return m60Err(al.Canceled)
		}
		d := m60Sub(x, g)
		var hs, ks, sign any
		if bv.Sign() > 0 {
			hs = m60Text(m60Div(m60Sq(d), bv))
			sign = int64(d.Sign())
		}
		if sv.Sign() > 0 {
			ks = m60Text(m60Div(v[i], sv))
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "h_squared": hs, "h_sign": sign, "k_squared": ks})
	}
	return inferenceFinish(ctx, out)
}
func m60Cochran(ctx context.Context, in al.Inputs) (any, error) {
	_, v, e := m60Labs(ctx, in["groups"])
	if e != nil {
		return nil, e
	}
	sum, max := m60R(0), m60R(0)
	ids := []any{}
	for i, x := range v {
		if ctx.Err() != nil {
			return m60Err(al.Canceled)
		}
		sum.Add(sum, x)
		if x.Cmp(max) > 0 {
			max = x
			ids = []any{int64(i)}
		} else if x.Cmp(max) == 0 {
			ids = append(ids, int64(i))
		}
	}
	var ratio any
	if sum.Sign() > 0 {
		ratio = m60Text(m60Div(max, sum))
	}
	return inferenceFinish(ctx, al.Inputs{"ratio": ratio, "largest_variance": m60Text(max), "largest_ordinals": ids})
}
func m60Deming(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["pairs"], 1024)
	if e != nil {
		return nil, e
	}
	if len(rows) < 2 {
		return m60Err(al.Invalid)
	}
	ln, a := in["lambda_numerator"].(int64)
	ld, b := in["lambda_denominator"].(int64)
	if !a || !b || ln <= 0 || ld <= 0 {
		return m60Err(al.Invalid)
	}
	lam := big.NewRat(ln, ld)
	x, y := []int64{}, []int64{}
	for _, r := range rows {
		v, e := inferenceRow(ctx, r, "x", "y")
		if e != nil {
			return nil, e
		}
		x = append(x, v[0])
		y = append(y, v[1])
	}
	mx, my := m60Mean(x), m60Mean(y)
	xx, yy := m60SS(x, mx), m60SS(y, my)
	xy := m60R(0)
	for i, v := range x {
		if ctx.Err() != nil {
			return m60Err(al.Canceled)
		}
		xy.Add(xy, m60Mul(m60Sub(m60R(v), mx), m60Sub(m60R(y[i]), my)))
	}
	if xy.Sign() == 0 {
		return m60Err(al.Invalid)
	}
	d := m60Sub(yy, m60Mul(lam, xx))
	rad := m60Add(m60Sq(d), m60Mul(m60Mul(m60R(4), lam), m60Sq(xy)))
	return inferenceFinish(ctx, al.Inputs{"x_mean": m60Text(mx), "y_mean": m60Text(my), "slope_offset": m60Text(d), "slope_radicand": m60Text(rad), "slope_divisor": m60Text(m60Mul(m60R(2), xy))})
}

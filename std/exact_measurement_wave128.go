package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerMeasurementWave128(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"metrics.fixed_order_statistic_tolerance_content_mass_int", al.Ports{"samples": al.Array, "lower_rank": al.Int, "upper_rank": al.Int, "content_numerator": al.Int, "content_denominator": al.Int}, v128Wilks},
		{"math.monotone_lipschitz_interval_calibration_envelope_int", al.Ports{"knots": al.Records, "queries": al.Array, "slope_numerator": al.Int, "slope_denominator": al.Int}, v128Lipschitz},
		{"metrics.three_cornered_hat_variance_int", al.Ports{"series": al.Array}, v128Corner},
		{"metrics.nonnegative_pair_noise_variance_projection_int", al.Ports{"instruments": al.Int, "pairs": al.Records}, v128Noise},
		{"metrics.pooled_covariance_determinant_power_ratio_int", al.Ports{"groups": al.Array}, v128Box},
		{"metrics.delete_k_multivariate_prediction_envelope_int", al.Ports{"matrix": al.Array, "response": al.Array, "queries": al.Array, "delete_count": al.Int}, v128Delete},
		{"metrics.affine_interval_calibration_region_int", al.Ports{"observations": al.Records, "slope_bounds": al.Array, "intercept_bounds": al.Array}, v128Affine},
		{"metrics.three_binary_tests_declared_latent_class_witness_int", al.Ports{"counts": al.Array, "prevalence_numerator": al.Int, "prevalence_denominator": al.Int}, v128Latent},
		{"metrics.finite_paired_vs_product_simulation_variance_int", al.Ports{"rows": al.Records}, v128Sim},
		{"metrics.stratified_simulation_cdf_discrepancy_int", al.Ports{"strata": al.Records}, v128CDF},
		{"metrics.interval_weight_normalized_mean_sharp_bounds_int", al.Ports{"rows": al.Records}, v128Weight},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func v128Start(c context.Context, in al.Inputs, n int) error {
	if c.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func v128N(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func v128A(v any, lo, hi int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func v128Ints(v any, lo, hi int, min, max int64) ([]int64, error) {
	a, e := v128A(v, lo, hi)
	if e != nil {
		return nil, e
	}
	b := make([]int64, len(a))
	for i, x := range a {
		b[i], e = v128N(x, min, max)
		if e != nil {
			return nil, e
		}
	}
	return b, nil
}
func v128Row(v any, keys ...string) (al.Inputs, error) {
	m, ok := v.(al.Inputs)
	if !ok || len(m) != len(keys) {
		return nil, al.Reject(al.Invalid)
	}
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return m, nil
}
func v128R(x int64) *big.Rat         { return new(big.Rat).SetInt64(x) }
func v128Q(a, b int64) *big.Rat      { return new(big.Rat).SetFrac64(a, b) }
func v128Add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func v128Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func v128Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func v128Div(a, b *big.Rat) *big.Rat { return new(big.Rat).Quo(a, b) }
func v128Sq(a *big.Rat) *big.Rat     { return v128Mul(a, a) }
func v128Str(a []*big.Rat) []any {
	o := make([]any, len(a))
	for i, x := range a {
		o[i] = x.RatString()
	}
	return o
}
func v128Zero(n int) []*big.Rat {
	o := make([]*big.Rat, n)
	for i := range o {
		o[i] = v128R(0)
	}
	return o
}
func v128Matrix(v any, lo, hi, dim int) ([][]int64, error) {
	a, e := v128A(v, lo, hi)
	if e != nil {
		return nil, e
	}
	o := make([][]int64, len(a))
	for i, x := range a {
		d := dim
		if d == 0 && i > 0 {
			d = len(o[0])
		}
		l, h := d, d
		if d == 0 {
			l, h = 1, 6
		}
		o[i], e = v128Ints(x, l, h, -1000000, 1000000)
		if e != nil {
			return nil, e
		}
	}
	return o, nil
}
func v128Wilks(c context.Context, in al.Inputs) (any, error) {
	if e := v128Start(c, in, 5); e != nil {
		return nil, e
	}
	s, e := v128Ints(in["samples"], 2, 128, -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	l, e := v128N(in["lower_rank"], 1, int64(len(s)))
	if e != nil {
		return nil, e
	}
	u, e := v128N(in["upper_rank"], 1, int64(len(s)))
	if e != nil {
		return nil, e
	}
	a, e := v128N(in["content_numerator"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	b, e := v128N(in["content_denominator"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	if u <= l || a >= b {
		return nil, al.Reject(al.Invalid)
	}
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	for i := 1; i < len(s); i++ {
		if s[i] == s[i-1] {
			return nil, al.Reject(al.Invalid)
		}
	}
	n := int64(len(s))
	num := new(big.Int)
	for k := int64(0); k < u-l; k++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		t := new(big.Int).Binomial(n, k)
		t.Mul(t, new(big.Int).Exp(big.NewInt(a), big.NewInt(k), nil))
		t.Mul(t, new(big.Int).Exp(big.NewInt(b-a), big.NewInt(n-k), nil))
		num.Add(num, t)
	}
	mass := new(big.Rat).SetFrac(num, new(big.Int).Exp(big.NewInt(b), big.NewInt(n), nil))
	return map[string]any{"lower": s[l-1], "upper": s[u-1], "content_confidence": mass.RatString()}, nil
}
func v128Lipschitz(c context.Context, in al.Inputs) (any, error) {
	if e := v128Start(c, in, 4); e != nil {
		return nil, e
	}
	a, e := v128A(in["knots"], 1, 128)
	if e != nil {
		return nil, e
	}
	q, e := v128Ints(in["queries"], 1, 128, -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	n, e := v128N(in["slope_numerator"], 0, 1000000)
	if e != nil {
		return nil, e
	}
	d, e := v128N(in["slope_denominator"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	L := v128Q(n, d)
	type knot struct{ x, lo, hi int64 }
	ks := make([]knot, len(a))
	for i, v := range a {
		m, e := v128Row(v, "x", "lower", "upper")
		if e != nil {
			return nil, e
		}
		k := &ks[i]
		k.x, e = v128N(m["x"], -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		k.lo, e = v128N(m["lower"], -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		k.hi, e = v128N(m["upper"], -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		if k.lo > k.hi {
			return nil, al.Reject(al.Invalid)
		}
	}
	envelope := func(x int64) (*big.Rat, *big.Rat) {
		var lo, hi *big.Rat
		for _, k := range ks {
			a, b := v128R(k.lo), v128R(k.hi)
			if k.x > x {
				a.Sub(a, v128Mul(L, v128R(k.x-x)))
			} else {
				b.Add(b, v128Mul(L, v128R(x-k.x)))
			}
			if lo == nil || a.Cmp(lo) > 0 {
				lo = a
			}
			if hi == nil || b.Cmp(hi) < 0 {
				hi = b
			}
		}
		return lo, hi
	}
	for _, k := range ks {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		l, u := envelope(k.x)
		if l.Cmp(u) > 0 {
			return map[string]any{"feasible": false, "rows": []any{}}, nil
		}
	}
	rows := []any{}
	for _, x := range q {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		l, u := envelope(x)
		rows = append(rows, map[string]any{"x": x, "lower": l.RatString(), "upper": u.RatString()})
	}
	return map[string]any{"feasible": true, "rows": rows}, nil
}
func v128Variance(a []int64) *big.Rat {
	n := int64(len(a))
	s, sq := int64(0), v128R(0)
	for _, x := range a {
		s += x
		sq.Add(sq, v128Sq(v128R(x)))
	}
	return v128Div(v128Sub(sq, v128Div(v128Sq(v128R(s)), v128R(n))), v128R(n-1))
}
func v128Corner(c context.Context, in al.Inputs) (any, error) {
	if e := v128Start(c, in, 1); e != nil {
		return nil, e
	}
	a, e := v128A(in["series"], 3, 3)
	if e != nil {
		return nil, e
	}
	s := make([][]int64, 3)
	for i, x := range a {
		l, h := 2, 256
		if i > 0 {
			l, h = len(s[0]), len(s[0])
		}
		s[i], e = v128Ints(x, l, h, -1000000, 1000000)
		if e != nil {
			return nil, e
		}
	}
	v := v128Zero(3)
	for i, p := range [][2]int{{0, 1}, {0, 2}, {1, 2}} {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		d := make([]int64, len(s[0]))
		for j := range d {
			d[j] = s[p[0]][j] - s[p[1]][j]
		}
		v[i] = v128Variance(d)
	}
	out := []*big.Rat{v128Div(v128Sub(v128Add(v[0], v[1]), v[2]), v128R(2)), v128Div(v128Sub(v128Add(v[0], v[2]), v[1]), v128R(2)), v128Div(v128Sub(v128Add(v[1], v[2]), v[0]), v128R(2))}
	return map[string]any{"pair_variances": v128Str(v), "noise_variances": v128Str(out), "nonnegative": out[0].Sign() >= 0 && out[1].Sign() >= 0 && out[2].Sign() >= 0}, nil
}
func v128Solve(c context.Context, A [][]*big.Rat, b []*big.Rat) ([]*big.Rat, bool, error) {
	n := len(b)
	m := make([][]*big.Rat, n)
	for i := range m {
		m[i] = make([]*big.Rat, n+1)
		for j := 0; j < n; j++ {
			m[i][j] = new(big.Rat).Set(A[i][j])
		}
		m[i][n] = new(big.Rat).Set(b[i])
	}
	for j := 0; j < n; j++ {
		if c.Err() != nil {
			return nil, false, al.Reject(al.Canceled)
		}
		k := j
		for k < n && m[k][j].Sign() == 0 {
			k++
		}
		if k == n {
			return nil, false, nil
		}
		m[k], m[j] = m[j], m[k]
		p := new(big.Rat).Set(m[j][j])
		for t := j; t <= n; t++ {
			m[j][t].Quo(m[j][t], p)
		}
		for i := 0; i < n; i++ {
			if i == j {
				continue
			}
			f := new(big.Rat).Set(m[i][j])
			for t := j; t <= n; t++ {
				m[i][t].Sub(m[i][t], v128Mul(f, m[j][t]))
			}
		}
	}
	o := make([]*big.Rat, n)
	for i := range o {
		o[i] = m[i][n]
	}
	return o, true, nil
}
func v128Noise(c context.Context, in al.Inputs) (any, error) {
	if e := v128Start(c, in, 2); e != nil {
		return nil, e
	}
	n, e := v128N(in["instruments"], 3, 8)
	if e != nil {
		return nil, e
	}
	a, e := v128A(in["pairs"], 1, 28)
	if e != nil {
		return nil, e
	}
	type pair struct {
		i, j int
		v    int64
	}
	ps := []pair{}
	seen := map[[2]int64]bool{}
	for _, x := range a {
		m, e := v128Row(x, "left", "right", "variance")
		if e != nil {
			return nil, e
		}
		i, e := v128N(m["left"], 0, n-1)
		if e != nil {
			return nil, e
		}
		j, e := v128N(m["right"], 0, n-1)
		if e != nil {
			return nil, e
		}
		v, e := v128N(m["variance"], 0, 1000000000)
		if e != nil {
			return nil, e
		}
		if i >= j || seen[[2]int64{i, j}] {
			return nil, al.Reject(al.Invalid)
		}
		seen[[2]int64{i, j}] = true
		ps = append(ps, pair{int(i), int(j), v})
	}
	// Identifiability requires the entire pair incidence matrix have full column rank.
	normal := func(ids []int) ([][]*big.Rat, []*big.Rat) {
		m := make([][]*big.Rat, len(ids))
		b := v128Zero(len(ids))
		for i := range m {
			m[i] = v128Zero(len(ids))
		}
		for _, p := range ps {
			for i, x := range ids {
				if x != p.i && x != p.j {
					continue
				}
				b[i].Add(b[i], v128R(p.v))
				for j, y := range ids {
					if y == p.i || y == p.j {
						m[i][j].Add(m[i][j], v128R(1))
					}
				}
			}
		}
		return m, b
	}
	all := make([]int, n)
	for i := range all {
		all[i] = i
	}
	A, b := normal(all)
	_, ok, e := v128Solve(c, A, b)
	if e != nil {
		return nil, e
	}
	if !ok {
		return map[string]any{"identifiable": false, "variances": nil, "residual_sse": nil}, nil
	}
	var best *big.Rat
	var witness []*big.Rat
	for mask := 0; mask < 1<<uint(n); mask++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		ids := []int{}
		for i := 0; i < int(n); i++ {
			if mask&(1<<uint(i)) != 0 {
				ids = append(ids, i)
			}
		}
		A, b := normal(ids)
		x, ok, e := v128Solve(c, A, b)
		if e != nil {
			return nil, e
		}
		if !ok {
			continue
		}
		w := v128Zero(int(n))
		valid := true
		for i, j := range ids {
			if x[i].Sign() < 0 {
				valid = false
			}
			w[j] = x[i]
		}
		if !valid {
			continue
		}
		s := v128R(0)
		for _, p := range ps {
			s.Add(s, v128Sq(v128Sub(v128Add(w[p.i], w[p.j]), v128R(p.v))))
		}
		if best == nil || s.Cmp(best) < 0 {
			best = s
			witness = w
		}
	}
	return map[string]any{"identifiable": true, "variances": v128Str(witness), "residual_sse": best.RatString()}, nil
}
func v128Det(c context.Context, A [][]*big.Rat) (*big.Rat, error) {
	n := len(A)
	a := make([][]*big.Rat, n)
	for i := range a {
		a[i] = make([]*big.Rat, n)
		for j := range a[i] {
			a[i][j] = new(big.Rat).Set(A[i][j])
		}
	}
	d := v128R(1)
	for j := 0; j < n; j++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k := j
		for k < n && a[k][j].Sign() == 0 {
			k++
		}
		if k == n {
			return v128R(0), nil
		}
		if k != j {
			a[k], a[j] = a[j], a[k]
			d.Neg(d)
		}
		p := new(big.Rat).Set(a[j][j])
		d.Mul(d, p)
		for i := j + 1; i < n; i++ {
			f := v128Div(a[i][j], p)
			for t := j + 1; t < n; t++ {
				a[i][t].Sub(a[i][t], v128Mul(f, a[j][t]))
			}
		}
	}
	return d, nil
}
func v128Pow(a *big.Rat, n int64) *big.Rat {
	return new(big.Rat).SetFrac(new(big.Int).Exp(a.Num(), big.NewInt(n), nil), new(big.Int).Exp(a.Denom(), big.NewInt(n), nil))
}
func v128Box(c context.Context, in al.Inputs) (any, error) {
	if e := v128Start(c, in, 1); e != nil {
		return nil, e
	}
	a, e := v128A(in["groups"], 2, 6)
	if e != nil {
		return nil, e
	}
	var pooled [][]*big.Rat
	dim, total := 0, int64(0)
	dets := []*big.Rat{}
	product := v128R(1)
	for _, g := range a {
		m, e := v128Matrix(g, 2, 32, dim)
		if e != nil {
			return nil, e
		}
		if dim == 0 {
			dim = len(m[0])
			pooled = make([][]*big.Rat, dim)
			for i := range pooled {
				pooled[i] = v128Zero(dim)
			}
		}
		df := int64(len(m) - 1)
		if df < int64(dim) {
			return nil, al.Reject(al.Invalid)
		}
		s := make([]int64, dim)
		for _, r := range m {
			for j, v := range r {
				s[j] += v
			}
		}
		cov := make([][]*big.Rat, dim)
		for i := range cov {
			cov[i] = v128Zero(dim)
			for j := range cov[i] {
				for _, r := range m {
					cov[i][j].Add(cov[i][j], v128Mul(v128R(r[i]), v128R(r[j])))
				}
				cov[i][j].Sub(cov[i][j], v128Div(v128Mul(v128R(s[i]), v128R(s[j])), v128R(int64(len(m)))))
				pooled[i][j].Add(pooled[i][j], cov[i][j])
				cov[i][j].Quo(cov[i][j], v128R(df))
			}
		}
		det, e := v128Det(c, cov)
		if e != nil {
			return nil, e
		}
		if det.Sign() <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		dets = append(dets, det)
		product.Mul(product, v128Pow(det, df))
		total += df
	}
	for i := range pooled {
		for j := range pooled[i] {
			pooled[i][j].Quo(pooled[i][j], v128R(total))
		}
	}
	p, e := v128Det(c, pooled)
	if e != nil {
		return nil, e
	}
	if p.Sign() <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	return map[string]any{"group_determinants": v128Str(dets), "pooled_determinant": p.RatString(), "determinant_power_ratio": v128Div(product, v128Pow(p, total)).RatString(), "degrees_of_freedom": total}, nil
}
func v128Delete(c context.Context, in al.Inputs) (any, error) {
	if e := v128Start(c, in, 4); e != nil {
		return nil, e
	}
	m, e := v128Matrix(in["matrix"], 2, 16, 0)
	if e != nil {
		return nil, e
	}
	y, e := v128Ints(in["response"], len(m), len(m), -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	p := len(m[0])
	qs, e := v128Matrix(in["queries"], 1, 16, p)
	if e != nil {
		return nil, e
	}
	k, e := v128N(in["delete_count"], 1, int64(len(m)-p))
	if e != nil {
		return nil, e
	}
	if new(big.Int).Binomial(int64(len(m)), k).Cmp(big.NewInt(4096)) > 0 {
		return nil, al.Reject(al.Limit)
	}
	type extent struct {
		lo, hi  *big.Rat
		li, hiI []any
	}
	ex := make([]extent, len(qs))
	count := 0
	for mask := 0; mask < 1<<uint(len(m)); mask++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		idx := []any{}
		for i := range m {
			if mask&(1<<uint(i)) != 0 {
				idx = append(idx, int64(i))
			}
		}
		if int64(len(idx)) != k {
			continue
		}
		A := make([][]*big.Rat, p)
		b := v128Zero(p)
		for i := range A {
			A[i] = v128Zero(p)
		}
		for i, r := range m {
			if mask&(1<<uint(i)) != 0 {
				continue
			}
			for j, x := range r {
				b[j].Add(b[j], v128Mul(v128R(x), v128R(y[i])))
				for l, z := range r {
					A[j][l].Add(A[j][l], v128Mul(v128R(x), v128R(z)))
				}
			}
		}
		beta, ok, e := v128Solve(c, A, b)
		if e != nil {
			return nil, e
		}
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		count++
		for i, q := range qs {
			v := v128R(0)
			for j, x := range q {
				v.Add(v, v128Mul(v128R(x), beta[j]))
			}
			d := &ex[i]
			if d.lo == nil || v.Cmp(d.lo) < 0 {
				d.lo = v
				d.li = idx
			}
			if d.hi == nil || v.Cmp(d.hi) > 0 {
				d.hi = v
				d.hiI = idx
			}
		}
	}
	rows := []any{}
	for _, d := range ex {
		rows = append(rows, map[string]any{"lower": d.lo.RatString(), "upper": d.hi.RatString(), "lower_deleted": d.li, "upper_deleted": d.hiI})
	}
	return map[string]any{"fits": int64(count), "rows": rows}, nil
}
func v128Affine(c context.Context, in al.Inputs) (any, error) {
	if e := v128Start(c, in, 3); e != nil {
		return nil, e
	}
	s, e := v128Ints(in["slope_bounds"], 2, 2, -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	b, e := v128Ints(in["intercept_bounds"], 2, 2, -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	if s[0] > s[1] || b[0] > b[1] {
		return nil, al.Reject(al.Invalid)
	}
	a, e := v128A(in["observations"], 1, 64)
	if e != nil {
		return nil, e
	}
	type constraint struct{ x, y, z int64 }
	cs := []constraint{{1, 0, s[1]}, {-1, 0, -s[0]}, {0, 1, b[1]}, {0, -1, -b[0]}}
	for _, v := range a {
		r, e := v128Row(v, "reference", "lower", "upper")
		if e != nil {
			return nil, e
		}
		x, e := v128N(r["reference"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		l, e := v128N(r["lower"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		u, e := v128N(r["upper"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		if l > u {
			return nil, al.Reject(al.Invalid)
		}
		cs = append(cs, constraint{x, 1, u}, constraint{-x, -1, -l})
	}
	type vertex struct{ s, b *big.Rat }
	vs := []vertex{}
	seen := map[string]bool{}
	for i, x := range cs {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, y := range cs[i+1:] {
			det := x.x*y.y - x.y*y.x
			if det == 0 {
				continue
			}
			p, q := v128Q(x.z*y.y-x.y*y.z, det), v128Q(x.x*y.z-x.z*y.x, det)
			valid := true
			for _, z := range cs {
				if v128Add(v128Mul(v128R(z.x), p), v128Mul(v128R(z.y), q)).Cmp(v128R(z.z)) > 0 {
					valid = false
					break
				}
			}
			key := p.RatString() + "," + q.RatString()
			if valid && !seen[key] {
				seen[key] = true
				vs = append(vs, vertex{p, q})
			}
		}
	}
	sort.Slice(vs, func(i, j int) bool {
		if q := vs[i].s.Cmp(vs[j].s); q != 0 {
			return q < 0
		}
		return vs[i].b.Cmp(vs[j].b) < 0
	})
	out := []any{}
	for _, v := range vs {
		out = append(out, map[string]any{"slope": v.s.RatString(), "intercept": v.b.RatString()})
	}
	return map[string]any{"feasible": len(vs) > 0, "vertices": out}, nil
}
func v128Latent(c context.Context, in al.Inputs) (any, error) {
	if e := v128Start(c, in, 3); e != nil {
		return nil, e
	}
	a, e := v128Ints(in["counts"], 8, 8, 0, 1000000)
	if e != nil {
		return nil, e
	}
	pn, e := v128N(in["prevalence_numerator"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	pd, e := v128N(in["prevalence_denominator"], 2, 1000000)
	if e != nil {
		return nil, e
	}
	if pn >= pd {
		return nil, al.Reject(al.Invalid)
	}
	tot := int64(0)
	for _, x := range a {
		tot += x
	}
	if tot == 0 {
		return nil, al.Reject(al.Invalid)
	}
	p := v128Q(pn, pd)
	np := v128Sub(v128R(1), p)
	mu := v128Zero(3)
	for i := range mu {
		n := int64(0)
		for j, x := range a {
			if j&(1<<uint(i)) != 0 {
				n += x
			}
		}
		mu[i] = v128Q(n, tot)
	}
	cov := v128Zero(3)
	for k, ij := range [][2]int{{0, 1}, {0, 2}, {1, 2}} {
		n := int64(0)
		for j, x := range a {
			if j&(1<<uint(ij[0])) != 0 && j&(1<<uint(ij[1])) != 0 {
				n += x
			}
		}
		cov[k] = v128Sub(v128Q(n, tot), v128Mul(mu[ij[0]], mu[ij[1]]))
	}
	out := []any{}
	for _, x := range cov {
		if x.Sign() == 0 {
			return map[string]any{"status": "degenerate_not_resolved", "witnesses": out}, nil
		}
	}
	z := v128Div(v128Mul(cov[0], cov[1]), v128Mul(v128Mul(p, np), cov[2]))
	if z.Sign() < 0 {
		return map[string]any{"status": "incompatible", "witnesses": out}, nil
	}
	nr, dr := new(big.Int).Sqrt(z.Num()), new(big.Int).Sqrt(z.Denom())
	if new(big.Int).Mul(new(big.Int).Set(nr), nr).Cmp(z.Num()) != 0 || new(big.Int).Mul(new(big.Int).Set(dr), dr).Cmp(z.Denom()) != 0 {
		return map[string]any{"status": "irrational_contrast_not_resolved", "witnesses": out}, nil
	}
	root := new(big.Rat).SetFrac(nr, dr)
	for _, sign := range []int64{-1, 1} {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x := v128Mul(root, v128R(sign))
		d := []*big.Rat{x, v128Div(cov[0], v128Mul(v128Mul(p, np), x)), v128Div(cov[1], v128Mul(v128Mul(p, np), x))}
		u, v := v128Zero(3), v128Zero(3)
		ok := true
		for j := range d {
			u[j] = v128Sub(mu[j], v128Mul(p, d[j]))
			v[j] = v128Add(mu[j], v128Mul(np, d[j]))
			if u[j].Sign() < 0 || u[j].Cmp(v128R(1)) > 0 || v[j].Sign() < 0 || v[j].Cmp(v128R(1)) > 0 {
				ok = false
			}
		}
		if !ok {
			continue
		}
		for j, count := range a {
			a, b := new(big.Rat).Set(np), new(big.Rat).Set(p)
			for i := 0; i < 3; i++ {
				if j&(1<<uint(i)) != 0 {
					a.Mul(a, u[i])
					b.Mul(b, v[i])
				} else {
					a.Mul(a, v128Sub(v128R(1), u[i]))
					b.Mul(b, v128Sub(v128R(1), v[i]))
				}
			}
			if v128Add(a, b).Cmp(v128Q(count, tot)) != 0 {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, map[string]any{"class0_positive": v128Str(u), "class1_positive": v128Str(v)})
		}
	}
	status := "incompatible"
	if len(out) > 0 {
		status = "compatible_rational_witness"
	}
	return map[string]any{"status": status, "witnesses": out}, nil
}
func v128Sim(c context.Context, in al.Inputs) (any, error) {
	if e := v128Start(c, in, 1); e != nil {
		return nil, e
	}
	a, e := v128A(in["rows"], 1, 256)
	if e != nil {
		return nil, e
	}
	w, sx, sy, sxx, syy, sxy := v128R(0), v128R(0), v128R(0), v128R(0), v128R(0), v128R(0)
	for _, v := range a {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, e := v128Row(v, "left", "right", "weight")
		if e != nil {
			return nil, e
		}
		x, e := v128N(r["left"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		y, e := v128N(r["right"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		z, e := v128N(r["weight"], 1, 1000000)
		if e != nil {
			return nil, e
		}
		t := v128R(z)
		w.Add(w, t)
		sx.Add(sx, v128Mul(t, v128R(x)))
		sy.Add(sy, v128Mul(t, v128R(y)))
		sxx.Add(sxx, v128Mul(t, v128Sq(v128R(x))))
		syy.Add(syy, v128Mul(t, v128Sq(v128R(y))))
		sxy.Add(sxy, v128Mul(t, v128Mul(v128R(x), v128R(y))))
	}
	mx, my := v128Div(sx, w), v128Div(sy, w)
	vx := v128Sub(v128Div(sxx, w), v128Sq(mx))
	vy := v128Sub(v128Div(syy, w), v128Sq(my))
	cv := v128Sub(v128Div(sxy, w), v128Mul(mx, my))
	ind := v128Add(vx, vy)
	paired := v128Sub(ind, v128Mul(v128R(2), cv))
	return map[string]any{"mean_difference": v128Sub(mx, my).RatString(), "paired_variance": paired.RatString(), "product_variance": ind.RatString(), "covariance": cv.RatString()}, nil
}
func v128CDF(c context.Context, in al.Inputs) (any, error) {
	if e := v128Start(c, in, 1); e != nil {
		return nil, e
	}
	a, e := v128A(in["strata"], 1, 32)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	allX, allY := []int64{}, []int64{}
	var worst *big.Rat
	calc := func(x, y []int64) (*big.Rat, int64, error) {
		sort.Slice(x, func(i, j int) bool { return x[i] < x[j] })
		sort.Slice(y, func(i, j int) bool { return y[i] < y[j] })
		z := append(append([]int64{}, x...), y...)
		sort.Slice(z, func(i, j int) bool { return z[i] < z[j] })
		best := v128R(-1)
		var witness int64
		for _, k := range z {
			if c.Err() != nil {
				return nil, 0, al.Reject(al.Canceled)
			}
			i := sort.Search(len(x), func(i int) bool { return x[i] > k })
			j := sort.Search(len(y), func(i int) bool { return y[i] > k })
			q := v128Sub(v128Q(int64(i), int64(len(x))), v128Q(int64(j), int64(len(y))))
			q.Abs(q)
			if q.Cmp(best) > 0 {
				best = q
				witness = k
			}
		}
		return best, witness, nil
	}
	for i, v := range a {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, e := v128Row(v, "observed", "simulated")
		if e != nil {
			return nil, e
		}
		x, e := v128Ints(r["observed"], 1, 128, -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		y, e := v128Ints(r["simulated"], 1, 128, -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		d, t, e := calc(x, y)
		if e != nil {
			return nil, e
		}
		rows = append(rows, map[string]any{"stratum": int64(i), "distance": d.RatString(), "threshold": t})
		if worst == nil || d.Cmp(worst) > 0 {
			worst = d
		}
		allX = append(allX, x...)
		allY = append(allY, y...)
	}
	if c.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	d, t, e := calc(allX, allY)
	if e != nil {
		return nil, e
	}
	return map[string]any{"strata": rows, "worst_distance": worst.RatString(), "pooled_distance": d.RatString(), "pooled_threshold": t}, nil
}
func v128Weight(c context.Context, in al.Inputs) (any, error) {
	if e := v128Start(c, in, 1); e != nil {
		return nil, e
	}
	a, e := v128A(in["rows"], 1, 256)
	if e != nil {
		return nil, e
	}
	type row struct {
		x, l, u int64
		idx     int
	}
	rs := []row{}
	for i, v := range a {
		m, e := v128Row(v, "value", "lower_weight", "upper_weight")
		if e != nil {
			return nil, e
		}
		x, e := v128N(m["value"], -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		l, e := v128N(m["lower_weight"], 0, 1000000)
		if e != nil {
			return nil, e
		}
		u, e := v128N(m["upper_weight"], 0, 1000000)
		if e != nil {
			return nil, e
		}
		if l > u {
			return nil, al.Reject(al.Invalid)
		}
		rs = append(rs, row{x, l, u, i})
	}
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].x < rs[j].x })
	var lo, hi *big.Rat
	var lw, hw []any
	for k := 0; k <= len(rs); k++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, reverse := range []bool{false, true} {
			weights := make([]any, len(rs))
			num := v128R(0)
			den := int64(0)
			for i, r := range rs {
				w := r.l
				if (i < k) != reverse {
					w = r.u
				}
				weights[r.idx] = w
				num.Add(num, v128Mul(v128R(w), v128R(r.x)))
				den += w
			}
			if den == 0 {
				continue
			}
			q := v128Div(num, v128R(den))
			if lo == nil || q.Cmp(lo) < 0 {
				lo = q
				lw = weights
			}
			if hi == nil || q.Cmp(hi) > 0 {
				hi = q
				hw = weights
			}
		}
	}
	if lo == nil {
		return map[string]any{"defined": false, "lower": nil, "upper": nil, "lower_weights": nil, "upper_weights": nil}, nil
	}
	return map[string]any{"defined": true, "lower": lo.RatString(), "upper": hi.RatString(), "lower_weights": lw, "upper_weights": hw}, nil
}

package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
)

func registerTimeSeriesWave68(r *al.Registry) error {
	align := al.Ports{"left": al.Array, "right": al.Array, "radius": al.Int}
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.banded_dynamic_time_warp_int", Version: "1.0.0", Inputs: align, Output: al.Object, Effect: al.Pure}, Apply: t68DTW},
		{Descriptor: al.Spec{Name: "metrics.banded_discrete_frechet_int", Version: "1.0.0", Inputs: align, Output: al.Object, Effect: al.Pure}, Apply: t68Frechet},
		{Descriptor: al.Spec{Name: "metrics.recurrence_quantification_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "tolerance": al.Int, "theiler": al.Int, "minimum_run": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: t68RQA},
		{Descriptor: al.Spec{Name: "metrics.overlapping_variance_ratio_profile_int", Version: "1.0.0", Inputs: al.Ports{"increments": al.Array, "lags": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: t68VR},
		{Descriptor: al.Spec{Name: "metrics.classical_additive_seasonal_decomposition_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "period": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: t68Season},
		{Descriptor: al.Spec{Name: "metrics.optimal_piecewise_constant_sse_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "segments": al.Int, "minimum_size": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: t68Segments},
		{Descriptor: al.Spec{Name: "metrics.conditional_autoregression_ols_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "order": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: t68AR},
		{Descriptor: al.Spec{Name: "math.audit_ar_strict_schur_stability_int", Version: "1.0.0", Inputs: al.Ports{"coefficients": al.Array, "denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: t68Schur},
		{Descriptor: al.Spec{Name: "metrics.scalar_kalman_rts_smoothing_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "transition": al.Object, "process_variance": al.Object, "observation_variance": al.Object, "initial_mean": al.Int, "initial_variance": al.Object}, Output: al.Records, Effect: al.Pure}, Apply: t68Kalman},
		{Descriptor: al.Spec{Name: "metrics.hodrick_prescott_decomposition_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "lambda": al.Object}, Output: al.Records, Effect: al.Pure}, Apply: t68HP},
		{Descriptor: al.Spec{Name: "metrics.detrended_fluctuation_squared_profile_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "scales": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: t68DFA},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func t68Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func t68R(n int64) *big.Rat         { return new(big.Rat).SetInt64(n) }
func t68I(n int64) *big.Int         { return big.NewInt(n) }
func t68Add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func t68Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func t68Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func t68Div(a, b *big.Rat) *big.Rat { return new(big.Rat).Quo(a, b) }
func t68Sq(a *big.Rat) *big.Rat     { return t68Mul(a, a) }
func t68Ints(ctx context.Context, v any, min, max int) ([]int64, error) {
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
func t68DTW(ctx context.Context, in al.Inputs) (any, error)     { return t68Align(ctx, in, false) }
func t68Frechet(ctx context.Context, in al.Inputs) (any, error) { return t68Align(ctx, in, true) }
func t68Align(ctx context.Context, in al.Inputs, frechet bool) (any, error) {
	x, e := t68Ints(ctx, in["left"], 1, 128)
	if e != nil {
		return nil, e
	}
	y, e := t68Ints(ctx, in["right"], 1, 128)
	if e != nil {
		return nil, e
	}
	r, ok := in["radius"].(int64)
	if !ok || r < 0 || r > 128 {
		return t68Err(al.Invalid)
	}
	type cell struct {
		cost *big.Int
		prev byte
	}
	dp := make([][]cell, len(x))
	for i := range dp {
		dp[i] = make([]cell, len(y))
	}
	for i, v := range x {
		for j, w := range y {
			if ctx.Err() != nil {
				return t68Err(al.Canceled)
			}
			if int64(i-j) > r || int64(j-i) > r {
				continue
			}
			d := new(big.Int).Sub(t68I(v), t68I(w))
			d.Mul(d, d)
			if i == 0 && j == 0 {
				dp[i][j] = cell{d, 0}
				continue
			}
			consider := func(a, b int, p byte) {
				if a < 0 || b < 0 || dp[a][b].cost == nil {
					return
				}
				c := dp[a][b].cost
				var z *big.Int
				if frechet {
					z = new(big.Int).Set(c)
					if d.Cmp(z) > 0 {
						z.Set(d)
					}
				} else {
					z = new(big.Int).Add(c, d)
				}
				if dp[i][j].cost == nil || z.Cmp(dp[i][j].cost) < 0 {
					dp[i][j] = cell{z, p}
				}
			}
			consider(i-1, j-1, 'd')
			consider(i-1, j, 'u')
			consider(i, j-1, 'l')
		}
	}
	i, j := len(x)-1, len(y)-1
	last := dp[i][j].cost
	if last == nil {
		return t68Err(al.Invalid)
	}
	path := []any{}
	for {
		path = append(path, al.Inputs{"left_ordinal": int64(i), "right_ordinal": int64(j)})
		if i == 0 && j == 0 {
			break
		}
		switch dp[i][j].prev {
		case 'd':
			i--
			j--
		case 'u':
			i--
		case 'l':
			j--
		}
	}
	for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
		path[i], path[j] = path[j], path[i]
	}
	return wave12Finish(ctx, al.Inputs{"cost_squared": last.String(), "path": path})
}
func t68RQA(ctx context.Context, in al.Inputs) (any, error) {
	x, e := t68Ints(ctx, in["samples"], 2, 256)
	if e != nil {
		return nil, e
	}
	tol, a := in["tolerance"].(int64)
	theiler, b := in["theiler"].(int64)
	minimum, c := in["minimum_run"].(int64)
	if !a || !b || !c || tol < 0 || theiler < 0 || theiler >= int64(len(x)-1) || minimum < 2 || minimum > int64(len(x)) {
		return t68Err(al.Invalid)
	}
	n := len(x)
	m := make([][]bool, n)
	var eligible, rc, diag, vert int64
	for i := range m {
		m[i] = make([]bool, n)
		for j := range m[i] {
			if ctx.Err() != nil {
				return t68Err(al.Canceled)
			}
			if int64(i-j) <= theiler && int64(j-i) <= theiler {
				continue
			}
			eligible++
			d := new(big.Int).Abs(new(big.Int).Sub(t68I(x[i]), t68I(x[j])))
			if d.Cmp(t68I(tol)) <= 0 {
				m[i][j] = true
				rc++
			}
		}
	}
	// Only count each maximal oriented run once, including its entire length.
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			if ctx.Err() != nil {
				return t68Err(al.Canceled)
			}
			if !m[i][j] {
				continue
			}
			if i == 0 || j == 0 || !m[i-1][j-1] {
				k := 0
				for i+k < n && j+k < n && m[i+k][j+k] {
					k++
				}
				if int64(k) >= minimum {
					diag += int64(k)
				}
			}
			if i == 0 || !m[i-1][j] {
				k := 0
				for i+k < n && m[i+k][j] {
					k++
				}
				if int64(k) >= minimum {
					vert += int64(k)
				}
			}
		}
	}
	var det, lam any
	if rc > 0 {
		det = big.NewRat(diag, rc).RatString()
		lam = big.NewRat(vert, rc).RatString()
	}
	return wave12Finish(ctx, al.Inputs{"eligible_cells": eligible, "recurrence_cells": rc, "diagonal_run_cells": diag, "vertical_run_cells": vert, "recurrence_rate": big.NewRat(rc, eligible).RatString(), "determinism": det, "laminarity": lam})
}
func t68VR(ctx context.Context, in al.Inputs) (any, error) {
	x, e := t68Ints(ctx, in["increments"], 3, 512)
	if e != nil {
		return nil, e
	}
	lags, e := t68Ints(ctx, in["lags"], 1, 32)
	if e != nil {
		return nil, e
	}
	n := int64(len(x))
	sum := new(big.Int)
	for _, v := range x {
		sum.Add(sum, t68I(v))
	}
	// Center and scale by sample length, preserving exact integrality.
	z := make([]*big.Int, len(x))
	base := new(big.Int)
	prefix := make([]*big.Int, len(x)+1)
	prefix[0] = new(big.Int)
	for i, v := range x {
		z[i] = new(big.Int).Sub(new(big.Int).Mul(t68I(n), t68I(v)), sum)
		base.Add(base, new(big.Int).Mul(z[i], z[i]))
		prefix[i+1] = new(big.Int).Add(prefix[i], z[i])
	}
	if base.Sign() == 0 {
		return t68Err(al.Invalid)
	}
	out := []any{}
	seen := map[int64]bool{}
	for _, k := range lags {
		if k < 2 || k >= n || seen[k] {
			return t68Err(al.Invalid)
		}
		seen[k] = true
		s := new(big.Int)
		for i := int64(0); i+k <= n; i++ {
			if ctx.Err() != nil {
				return t68Err(al.Canceled)
			}
			d := new(big.Int).Sub(prefix[i+k], prefix[i])
			s.Add(s, new(big.Int).Mul(d, d))
		}
		num := new(big.Int).Mul(s, t68I(n))
		den := new(big.Int).Mul(base, t68I(k*(n-k+1)))
		out = append(out, al.Inputs{"lag": k, "window_count": n - k + 1, "variance_ratio": new(big.Rat).SetFrac(num, den).RatString()})
	}
	return wave12Finish(ctx, out)
}
func t68Season(ctx context.Context, in al.Inputs) (any, error) {
	x, e := t68Ints(ctx, in["samples"], 6, 512)
	if e != nil {
		return nil, e
	}
	p, ok := in["period"].(int64)
	n := int64(len(x))
	if !ok || p < 2 || p > 64 || n%p != 0 || n < 3*p {
		return t68Err(al.Invalid)
	}
	trend := make([]*big.Rat, n)
	phase := make([]*big.Rat, p)
	cnt := make([]int64, p)
	for i := range phase {
		phase[i] = new(big.Rat)
	}
	h := p / 2
	for i := h; i < n-h; i++ {
		if ctx.Err() != nil {
			return t68Err(al.Canceled)
		}
		s := new(big.Rat)
		if p%2 == 1 {
			for j := i - h; j <= i+h; j++ {
				s.Add(s, t68R(x[j]))
			}
			s.Quo(s, t68R(p))
		} else {
			for j := i - h; j <= i+h; j++ {
				w := int64(2)
				if j == i-h || j == i+h {
					w = 1
				}
				s.Add(s, t68Mul(t68R(w), t68R(x[j])))
			}
			s.Quo(s, t68R(2*p))
		}
		trend[i] = s
		phase[i%p].Add(phase[i%p], t68Sub(t68R(x[i]), s))
		cnt[i%p]++
	}
	mean := new(big.Rat)
	for i, v := range phase {
		v.Quo(v, t68R(cnt[i]))
		mean.Add(mean, v)
	}
	mean.Quo(mean, t68R(p))
	for _, v := range phase {
		v.Sub(v, mean)
	}
	out := []any{}
	for i, v := range x {
		s := phase[int64(i)%p]
		var tr, rem any
		if trend[i] != nil {
			tr = trend[i].RatString()
			rem = t68Sub(t68Sub(t68R(v), trend[i]), s).RatString()
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "trend": tr, "seasonal": s.RatString(), "remainder": rem})
	}
	return wave12Finish(ctx, out)
}
func t68MeanSSE(sum, sq *big.Int, n int64) (*big.Rat, *big.Rat) {
	m := new(big.Rat).SetFrac(sum, t68I(n))
	v := new(big.Rat).Sub(new(big.Rat).SetInt(sq), new(big.Rat).SetFrac(new(big.Int).Mul(sum, sum), t68I(n)))
	return m, v
}
func t68Segments(ctx context.Context, in al.Inputs) (any, error) {
	x, e := t68Ints(ctx, in["samples"], 1, 128)
	if e != nil {
		return nil, e
	}
	k, a := in["segments"].(int64)
	min, b := in["minimum_size"].(int64)
	n := len(x)
	if !a || !b || k < 1 || k > 16 || min < 1 || min > int64(n) || k*min > int64(n) {
		return t68Err(al.Invalid)
	}
	sums, sqs := make([]*big.Int, n+1), make([]*big.Int, n+1)
	sums[0] = new(big.Int)
	sqs[0] = new(big.Int)
	for i, v := range x {
		sums[i+1] = new(big.Int).Add(sums[i], t68I(v))
		sqs[i+1] = new(big.Int).Add(sqs[i], new(big.Int).Mul(t68I(v), t68I(v)))
	}
	stat := func(i, j int) (*big.Rat, *big.Rat) {
		return t68MeanSSE(new(big.Int).Sub(sums[j], sums[i]), new(big.Int).Sub(sqs[j], sqs[i]), int64(j-i))
	}
	costs := make([][]*big.Rat, k+1)
	ends := make([][]int, k+1)
	for z := range costs {
		costs[z] = make([]*big.Rat, n+1)
		ends[z] = make([]int, n+1)
	}
	costs[0][n] = new(big.Rat)
	for z := 1; z <= int(k); z++ {
		for i := n - int(min); i >= 0; i-- {
			for j := i + int(min); j <= n; j++ {
				if ctx.Err() != nil {
					return t68Err(al.Canceled)
				}
				if costs[z-1][j] == nil {
					continue
				}
				_, s := stat(i, j)
				v := t68Add(s, costs[z-1][j])
				if costs[z][i] == nil || v.Cmp(costs[z][i]) < 0 {
					costs[z][i] = v
					ends[z][i] = j
				}
			}
		}
	}
	out := []any{}
	i := 0
	for z := int(k); z > 0; z-- {
		j := ends[z][i]
		m, s := stat(i, j)
		out = append(out, al.Inputs{"start": int64(i), "end": int64(j), "mean": m.RatString(), "sse": s.RatString()})
		i = j
	}
	return wave12Finish(ctx, al.Inputs{"total_sse": costs[k][0].RatString(), "segments": out})
}
func t68Solve(ctx context.Context, a [][]*big.Rat, b []*big.Rat) ([]*big.Rat, error) {
	n := len(b)
	for k := 0; k < n; k++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		pivot := k
		for pivot < n && a[pivot][k].Sign() == 0 {
			pivot++
		}
		if pivot == n {
			return nil, al.Reject(al.Invalid)
		}
		a[k], a[pivot] = a[pivot], a[k]
		b[k], b[pivot] = b[pivot], b[k]
		v := new(big.Rat).Set(a[k][k])
		for j := k; j < n; j++ {
			a[k][j].Quo(a[k][j], v)
		}
		b[k].Quo(b[k], v)
		for i := 0; i < n; i++ {
			if i == k {
				continue
			}
			v := new(big.Rat).Set(a[i][k])
			if v.Sign() == 0 {
				continue
			}
			for j := k; j < n; j++ {
				a[i][j].Sub(a[i][j], t68Mul(v, a[k][j]))
			}
			b[i].Sub(b[i], t68Mul(v, b[k]))
		}
	}
	return b, nil
}
func t68Matrix(n int) [][]*big.Rat {
	a := make([][]*big.Rat, n)
	for i := range a {
		a[i] = make([]*big.Rat, n)
		for j := range a[i] {
			a[i][j] = new(big.Rat)
		}
	}
	return a
}
func t68AR(ctx context.Context, in al.Inputs) (any, error) {
	x, e := t68Ints(ctx, in["samples"], 4, 256)
	if e != nil {
		return nil, e
	}
	p, ok := in["order"].(int64)
	if !ok || p < 1 || p > 8 || int64(len(x)) < 2*p+2 {
		return t68Err(al.Invalid)
	}
	dim := int(p) + 1
	g := t68Matrix(dim)
	b := make([]*big.Rat, dim)
	for i := range b {
		b[i] = new(big.Rat)
	}
	row := func(t int) []int64 {
		z := []int64{1}
		for i := 1; i < dim; i++ {
			z = append(z, x[t-i])
		}
		return z
	}
	for t := int(p); t < len(x); t++ {
		if ctx.Err() != nil {
			return t68Err(al.Canceled)
		}
		z := row(t)
		for i, v := range z {
			b[i].Add(b[i], t68Mul(t68R(v), t68R(x[t])))
			for j, w := range z {
				g[i][j].Add(g[i][j], t68Mul(t68R(v), t68R(w)))
			}
		}
	}
	beta, e := t68Solve(ctx, g, b)
	if e != nil {
		return nil, e
	}
	sse := new(big.Rat)
	for t := int(p); t < len(x); t++ {
		if ctx.Err() != nil {
			return t68Err(al.Canceled)
		}
		z := row(t)
		v := t68R(x[t])
		for i, w := range z {
			v.Sub(v, t68Mul(beta[i], t68R(w)))
		}
		sse.Add(sse, t68Sq(v))
	}
	co := []any{}
	for _, v := range beta {
		co = append(co, v.RatString())
	}
	return wave12Finish(ctx, al.Inputs{"coefficients_intercept_first": co, "residual_sse": sse.RatString(), "observation_count": int64(len(x)) - p})
}
func t68Schur(ctx context.Context, in al.Inputs) (any, error) {
	x, e := t68Ints(ctx, in["coefficients"], 1, 8)
	if e != nil {
		return nil, e
	}
	den, ok := in["denominator"].(int64)
	if !ok || den <= 0 {
		return t68Err(al.Invalid)
	}
	a := []*big.Int{t68I(den)}
	for _, v := range x {
		a = append(a, new(big.Int).Neg(t68I(v)))
	}
	for len(a) > 1 {
		if ctx.Err() != nil {
			return t68Err(al.Canceled)
		}
		n := len(a) - 1
		lead, last := a[0], a[n]
		if new(big.Int).Abs(new(big.Int).Set(last)).Cmp(new(big.Int).Abs(new(big.Int).Set(lead))) >= 0 {
			return wave12Finish(ctx, al.Inputs{"strictly_stable": false, "failing_degree": int64(n)})
		}
		z := make([]*big.Int, n)
		g := new(big.Int)
		for i := range z {
			z[i] = new(big.Int).Sub(new(big.Int).Mul(lead, a[i]), new(big.Int).Mul(last, a[n-i]))
			g.GCD(nil, nil, g, z[i])
		}
		for _, v := range z {
			v.Quo(v, g)
		}
		a = z
	}
	return wave12Finish(ctx, al.Inputs{"strictly_stable": true, "failing_degree": nil})
}
func t68Ratio(ctx context.Context, v any) (*big.Rat, error) {
	x, e := inferenceRow(ctx, v, "numerator", "denominator")
	if e != nil {
		return nil, e
	}
	if x[1] <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	return big.NewRat(x[0], x[1]), nil
}
func t68Kalman(ctx context.Context, in al.Inputs) (any, error) {
	x, e := t68Ints(ctx, in["samples"], 1, 32)
	if e != nil {
		return nil, e
	}
	a, e := t68Ratio(ctx, in["transition"])
	if e != nil {
		return nil, e
	}
	q, e := t68Ratio(ctx, in["process_variance"])
	if e != nil {
		return nil, e
	}
	r, e := t68Ratio(ctx, in["observation_variance"])
	if e != nil {
		return nil, e
	}
	p, e := t68Ratio(ctx, in["initial_variance"])
	if e != nil {
		return nil, e
	}
	m, ok := in["initial_mean"].(int64)
	if !ok || p.Sign() <= 0 || r.Sign() <= 0 || q.Sign() < 0 || a.Sign() == 0 && q.Sign() == 0 {
		return t68Err(al.Invalid)
	}
	n := len(x)
	pm, pv, fm, fv, sm, sv := make([]*big.Rat, n), make([]*big.Rat, n), make([]*big.Rat, n), make([]*big.Rat, n), make([]*big.Rat, n), make([]*big.Rat, n)
	pm[0] = t68R(m)
	pv[0] = p
	for i, v := range x {
		if ctx.Err() != nil {
			return t68Err(al.Canceled)
		}
		if i > 0 {
			pm[i] = t68Mul(a, fm[i-1])
			pv[i] = t68Add(t68Mul(t68Sq(a), fv[i-1]), q)
		}
		if pv[i].Sign() <= 0 {
			return t68Err(al.Invalid)
		}
		s := t68Add(pv[i], r)
		gain := t68Div(pv[i], s)
		fm[i] = t68Add(pm[i], t68Mul(gain, t68Sub(t68R(v), pm[i])))
		fv[i] = t68Div(t68Mul(pv[i], r), s)
	}
	sm[n-1], sv[n-1] = fm[n-1], fv[n-1]
	for i := n - 2; i >= 0; i-- {
		if ctx.Err() != nil {
			return t68Err(al.Canceled)
		}
		j := t68Div(t68Mul(fv[i], a), pv[i+1])
		sm[i] = t68Add(fm[i], t68Mul(j, t68Sub(sm[i+1], pm[i+1])))
		sv[i] = t68Add(fv[i], t68Mul(t68Sq(j), t68Sub(sv[i+1], pv[i+1])))
		if sv[i].Sign() < 0 {
			return t68Err(al.Invalid)
		}
	}
	out := []any{}
	for i := range x {
		out = append(out, al.Inputs{"ordinal": int64(i), "prior_mean": pm[i].RatString(), "prior_variance": pv[i].RatString(), "filtered_mean": fm[i].RatString(), "filtered_variance": fv[i].RatString(), "smoothed_mean": sm[i].RatString(), "smoothed_variance": sv[i].RatString()})
	}
	return wave12Finish(ctx, out)
}
func t68HP(ctx context.Context, in al.Inputs) (any, error) {
	x, e := t68Ints(ctx, in["samples"], 3, 32)
	if e != nil {
		return nil, e
	}
	lambda, e := t68Ratio(ctx, in["lambda"])
	if e != nil {
		return nil, e
	}
	if lambda.Sign() < 0 {
		return t68Err(al.Invalid)
	}
	n := len(x)
	g := t68Matrix(n)
	b := make([]*big.Rat, n)
	for i, v := range x {
		g[i][i] = t68R(1)
		b[i] = t68R(v)
	}
	d := []int64{1, -2, 1}
	for k := 0; k < n-2; k++ {
		for i, v := range d {
			for j, w := range d {
				g[k+i][k+j].Add(g[k+i][k+j], t68Mul(lambda, t68R(v*w)))
			}
		}
	}
	trend, e := t68Solve(ctx, g, b)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for i, v := range trend {
		out = append(out, al.Inputs{"ordinal": int64(i), "trend": v.RatString(), "cycle": t68Sub(t68R(x[i]), v).RatString()})
	}
	return wave12Finish(ctx, out)
}
func t68DFA(ctx context.Context, in al.Inputs) (any, error) {
	x, e := t68Ints(ctx, in["samples"], 6, 512)
	if e != nil {
		return nil, e
	}
	scales, e := t68Ints(ctx, in["scales"], 1, 32)
	if e != nil {
		return nil, e
	}
	n := int64(len(x))
	sum := new(big.Rat)
	for _, v := range x {
		sum.Add(sum, t68R(v))
	}
	mean := t68Div(sum, t68R(n))
	profile := make([]*big.Rat, n)
	cur := new(big.Rat)
	for i, v := range x {
		cur = t68Add(cur, t68Sub(t68R(v), mean))
		profile[i] = cur
	}
	out := []any{}
	seen := map[int64]bool{}
	for _, k := range scales {
		if k < 3 || k > n/2 || seen[k] {
			return t68Err(al.Invalid)
		}
		seen[k] = true
		blocks := n / k
		ss := new(big.Rat)
		jm := big.NewRat(k-1, 2)
		xss := new(big.Rat)
		for j := int64(0); j < k; j++ {
			xss.Add(xss, t68Sq(t68Sub(t68R(j), jm)))
		}
		for b := int64(0); b < blocks; b++ {
			if ctx.Err() != nil {
				return t68Err(al.Canceled)
			}
			z := profile[b*k : (b+1)*k]
			ym := new(big.Rat)
			for _, v := range z {
				ym.Add(ym, v)
			}
			ym.Quo(ym, t68R(k))
			xy := new(big.Rat)
			for j, v := range z {
				xy.Add(xy, t68Mul(t68Sub(t68R(int64(j)), jm), t68Sub(v, ym)))
			}
			slope := t68Div(xy, xss)
			for j, v := range z {
				res := t68Sub(t68Sub(v, ym), t68Mul(slope, t68Sub(t68R(int64(j)), jm)))
				ss.Add(ss, t68Sq(res))
			}
		}
		out = append(out, al.Inputs{"scale": k, "blocks": blocks, "covered": blocks * k, "fluctuation_squared": t68Div(ss, t68R(blocks*k)).RatString()})
	}
	return wave12Finish(ctx, out)
}

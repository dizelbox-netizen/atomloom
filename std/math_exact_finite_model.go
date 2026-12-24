package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerExactFiniteModel(r *al.Registry) error {
	for _, s := range []al.Func{
		{Descriptor: al.Spec{Name: "math.polynomial_irreducible_mod_prime_int", Version: "1.0.0", Inputs: al.Ports{"coefficients": al.Array, "prime": al.Int}, Output: al.Bool, Effect: al.Pure}, Apply: finite39Irreducible},
		{Descriptor: al.Spec{Name: "math.polynomial_inverse_mod_prime_int", Version: "1.0.0", Inputs: al.Ports{"coefficients": al.Array, "modulus": al.Array, "prime": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: finite39Inverse},
		{Descriptor: al.Spec{Name: "probability.hidden_markov_forward_backward_int", Version: "1.0.0", Inputs: al.Ports{"initial_weights": al.Array, "transition_weights": al.Array, "emission_weights": al.Array, "observations": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: finite39HMM},
		{Descriptor: al.Spec{Name: "probability.markov_strong_lumpability_int", Version: "1.0.0", Inputs: al.Ports{"transition_weights": al.Array, "groups": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: finite39Lump},
		{Descriptor: al.Spec{Name: "metrics.poisson_rate_conditional_exact_test_int", Version: "1.0.0", Inputs: al.Ports{"left_count": al.Int, "right_count": al.Int, "left_exposure": al.Int, "right_exposure": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: finite39Poisson},
		{Descriptor: al.Spec{Name: "metrics.cochran_armitage_trend_statistic_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: finite39Trend},
	} {
		if e := r.Register(s); e != nil {
			return e
		}
	}
	return nil
}
func finite39Mod(x, p int64) int64 {
	x %= p
	if x < 0 {
		x += p
	}
	return x
}
func finite39Pow(a, k, p int64) int64 {
	v := int64(1)
	for k > 0 {
		if k%2 == 1 {
			v = v * a % p
		}
		a = a * a % p
		k /= 2
	}
	return v
}
func finite39Prime(in al.Inputs) (int64, error) {
	p, ok := in["prime"].(int64)
	if !ok || p < 2 || p > 257 {
		return 0, al.Reject(al.Invalid)
	}
	for j := int64(2); j*j <= p; j++ {
		if p%j == 0 {
			return 0, al.Reject(al.Invalid)
		}
	}
	return p, nil
}
func finite39Trim(a []int64) []int64 {
	for len(a) > 0 && a[len(a)-1] == 0 {
		a = a[:len(a)-1]
	}
	return a
}
func finite39Poly(ctx context.Context, v any, p int64) ([]int64, error) {
	a, e := algebraInts(ctx, v, 13)
	if e != nil {
		return nil, e
	}
	for i, x := range a {
		a[i] = finite39Mod(x, p)
	}
	return finite39Trim(a), nil
}
func finite39Sub(a, b []int64, p int64) []int64 {
	out := make([]int64, max(len(a), len(b)))
	copy(out, a)
	for i, v := range b {
		out[i] = finite39Mod(out[i]-v, p)
	}
	return finite39Trim(out)
}
func finite39Mul(a, b []int64, p int64) []int64 {
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	out := make([]int64, len(a)+len(b)-1)
	for i, x := range a {
		for j, y := range b {
			out[i+j] = (out[i+j] + x*y) % p
		}
	}
	return finite39Trim(out)
}
func finite39Div(a, b []int64, p int64) ([]int64, []int64) {
	a = append([]int64{}, a...)
	if len(a) < len(b) {
		return nil, a
	}
	q := make([]int64, len(a)-len(b)+1)
	inv := finite39Pow(b[len(b)-1], p-2, p)
	for len(a) >= len(b) {
		k := len(a) - len(b)
		v := a[len(a)-1] * inv % p
		q[k] = v
		for j, x := range b {
			a[k+j] = finite39Mod(a[k+j]-v*x, p)
		}
		a = finite39Trim(a)
	}
	return finite39Trim(q), a
}
func finite39GCD(a, b []int64, p int64) []int64 {
	for len(b) > 0 {
		_, r := finite39Div(a, b, p)
		a, b = b, r
	}
	return a
}
func finite39ModPow(a []int64, k int64, f []int64, p int64) []int64 {
	r := []int64{1}
	for k > 0 {
		if k%2 == 1 {
			_, r = finite39Div(finite39Mul(r, a, p), f, p)
		}
		_, a = finite39Div(finite39Mul(a, a, p), f, p)
		k /= 2
	}
	return r
}
func finite39Irreducible(ctx context.Context, in al.Inputs) (any, error) {
	p, e := finite39Prime(in)
	if e != nil {
		return nil, e
	}
	f, e := finite39Poly(ctx, in["coefficients"], p)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 || len(f) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	_, x := finite39Div([]int64{0, 1}, f, p)
	a := append([]int64{}, x...)
	n := len(f) - 1
	for i := 1; i <= n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a = finite39ModPow(a, p, f, p)
		delta := finite39Sub(a, x, p)
		if i <= n/2 && len(finite39GCD(f, delta, p)) > 1 {
			return inferenceFinish(ctx, false)
		}
		if i == n && len(delta) != 0 {
			return inferenceFinish(ctx, false)
		}
	}
	return inferenceFinish(ctx, true)
}
func finite39Inverse(ctx context.Context, in al.Inputs) (any, error) {
	p, e := finite39Prime(in)
	if e != nil {
		return nil, e
	}
	f, e := finite39Poly(ctx, in["modulus"], p)
	if e != nil {
		return nil, e
	}
	a, e := finite39Poly(ctx, in["coefficients"], p)
	if e != nil {
		return nil, e
	}
	if len(in) != 3 || len(f) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	_, a = finite39Div(a, f, p)
	r, s := f, a
	u, v := []int64{}, []int64{1}
	for len(s) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		q, t := finite39Div(r, s, p)
		r, s = s, t
		u, v = v, finite39Sub(u, finite39Mul(q, v, p), p)
	}
	if len(r) != 1 {
		return inferenceFinish(ctx, al.Inputs{"invertible": false, "inverse": nil})
	}
	inv := finite39Pow(r[0], p-2, p)
	for i := range u {
		u[i] = u[i] * inv % p
	}
	_, u = finite39Div(u, f, p)
	out := []any{}
	for _, v := range u {
		out = append(out, v)
	}
	return inferenceFinish(ctx, al.Inputs{"invertible": true, "inverse": out})
}
func finite39HMM(ctx context.Context, in al.Inputs) (any, error) {
	initial, e := algebraInts(ctx, in["initial_weights"], 6)
	if e != nil {
		return nil, e
	}
	tr, e := algebraMatrix(ctx, in["transition_weights"], 6)
	if e != nil {
		return nil, e
	}
	em, e := algebraMatrix(ctx, in["emission_weights"], 8)
	if e != nil {
		return nil, e
	}
	obs, e := algebraInts(ctx, in["observations"], 16)
	if e != nil {
		return nil, e
	}
	n := len(initial)
	if len(in) != 4 || len(tr) != n || len(tr[0]) != n || len(em) != n {
		return nil, al.Reject(al.Invalid)
	}
	p, e := prob15Normalize(ctx, initial)
	if e != nil {
		return nil, e
	}
	t, g := make([][]*big.Rat, n), make([][]*big.Rat, n)
	for i := 0; i < n; i++ {
		t[i], e = prob15Normalize(ctx, tr[i])
		if e != nil {
			return nil, e
		}
		g[i], e = prob15Normalize(ctx, em[i])
		if e != nil {
			return nil, e
		}
	}
	for _, o := range obs {
		if o < 0 || o >= int64(len(g[0])) {
			return nil, al.Reject(al.Invalid)
		}
	}
	a, b := make([][]*big.Rat, len(obs)), make([][]*big.Rat, len(obs))
	a[0] = prob15Zeros(n)
	for i, v := range p {
		a[0][i].Mul(v, g[i][obs[0]])
	}
	for k, o := range obs[1:] {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a[k+1] = prob15Zeros(n)
		for j := 0; j < n; j++ {
			for i, v := range a[k] {
				a[k+1][j].Add(a[k+1][j], new(big.Rat).Mul(v, t[i][j]))
			}
			a[k+1][j].Mul(a[k+1][j], g[j][o])
		}
	}
	last := len(obs) - 1
	mass := new(big.Rat)
	b[last] = prob15Zeros(n)
	for i, v := range a[last] {
		mass.Add(mass, v)
		b[last][i].SetInt64(1)
	}
	for k := last - 1; k >= 0; k-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		b[k] = prob15Zeros(n)
		for i := 0; i < n; i++ {
			for j, v := range b[k+1] {
				b[k][i].Add(b[k][i], new(big.Rat).Mul(new(big.Rat).Mul(t[i][j], g[j][obs[k+1]]), v))
			}
		}
	}
	out := []any{}
	for k := range obs {
		var posterior any
		if mass.Sign() > 0 {
			row := []any{}
			for i, v := range a[k] {
				row = append(row, inferenceRat(new(big.Rat).Quo(new(big.Rat).Mul(v, b[k][i]), mass)))
			}
			posterior = row
		}
		out = append(out, al.Inputs{"step": int64(k), "posterior": posterior})
	}
	return inferenceFinish(ctx, al.Inputs{"defined": mass.Sign() > 0, "evidence_probability": inferenceRat(mass), "steps": out})
}
func finite39Lump(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["transition_weights"], 16)
	if e != nil {
		return nil, e
	}
	groups, e := algebraInts(ctx, in["groups"], 16)
	if e != nil {
		return nil, e
	}
	n := len(a)
	if len(in) != 2 || len(a[0]) != n || len(groups) != n {
		return nil, al.Reject(al.Invalid)
	}
	seen := map[int64]bool{}
	keys := []int64{}
	for _, v := range groups {
		if !seen[v] {
			seen[v] = true
			keys = append(keys, v)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	index := map[int64]int{}
	for i, v := range keys {
		index[v] = i
	}
	mass := make([][]*big.Rat, n)
	for i, r := range a {
		p, e := prob15Normalize(ctx, r)
		if e != nil {
			return nil, e
		}
		mass[i] = prob15Zeros(len(keys))
		for j, v := range p {
			mass[i][index[groups[j]]].Add(mass[i][index[groups[j]]], v)
		}
	}
	labels := []any{}
	for _, k := range keys {
		labels = append(labels, k)
	}
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := i + 1; j < n; j++ {
			if groups[i] != groups[j] {
				continue
			}
			for k, v := range mass[i] {
				if v.Cmp(mass[j][k]) != 0 {
					return inferenceFinish(ctx, al.Inputs{"lumpable": false, "groups": labels, "transition": nil, "witness": al.Inputs{"left_state": int64(i), "right_state": int64(j), "target_group": keys[k], "left_probability": inferenceRat(v), "right_probability": inferenceRat(mass[j][k])}})
				}
			}
		}
	}
	out := []any{}
	for _, key := range keys {
		for i, g := range groups {
			if g == key {
				row := []any{}
				for _, v := range mass[i] {
					row = append(row, inferenceRat(v))
				}
				out = append(out, row)
				break
			}
		}
	}
	return inferenceFinish(ctx, al.Inputs{"lumpable": true, "groups": labels, "transition": out, "witness": nil})
}
func finite39Poisson(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := in["left_count"].(int64)
	b, ok2 := in["right_count"].(int64)
	x, ok3 := in["left_exposure"].(int64)
	y, ok4 := in["right_exposure"].(int64)
	if len(in) != 4 || !ok || !ok2 || !ok3 || !ok4 || a < 0 || b < 0 || x <= 0 || y <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	if a > 128 || b > 128 || a+b > 128 {
		return nil, al.Reject(al.Limit)
	}
	n := a + b
	weights := make([]*big.Int, n+1)
	total := new(big.Int)
	for k := int64(0); k <= n; k++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		w := new(big.Int).Mul(new(big.Int).Binomial(n, k), new(big.Int).Exp(big.NewInt(x), big.NewInt(k), nil))
		w.Mul(w, new(big.Int).Exp(big.NewInt(y), big.NewInt(n-k), nil))
		weights[k] = w
		total.Add(total, w)
	}
	lo, hi, two := new(big.Int), new(big.Int), new(big.Int)
	for k, v := range weights {
		if int64(k) <= a {
			lo.Add(lo, v)
		}
		if int64(k) >= a {
			hi.Add(hi, v)
		}
		if v.Cmp(weights[a]) <= 0 {
			two.Add(two, v)
		}
	}
	return inferenceFinish(ctx, al.Inputs{"total_count": n, "observed_probability": inferenceRatio(weights[a], total), "lower_tail": inferenceRatio(lo, total), "upper_tail": inferenceRatio(hi, total), "two_sided_probability_ordering": inferenceRatio(two, total)})
}
func finite39Trend(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["rows"], 128)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(raw) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	n, s, sx, sxx, successX := new(big.Int), new(big.Int), new(big.Int), new(big.Int), new(big.Int)
	var previous int64
	for i, row := range raw {
		v, e := inferenceRow(ctx, row, "score", "successes", "total")
		if e != nil {
			return nil, e
		}
		if v[2] <= 0 || v[1] < 0 || v[1] > v[2] || i > 0 && v[0] <= previous {
			return nil, al.Reject(al.Invalid)
		}
		previous = v[0]
		x, k, t := big.NewInt(v[0]), big.NewInt(v[1]), big.NewInt(v[2])
		n.Add(n, t)
		s.Add(s, k)
		sx.Add(sx, new(big.Int).Mul(x, t))
		sxx.Add(sxx, new(big.Int).Mul(new(big.Int).Mul(x, x), t))
		successX.Add(successX, new(big.Int).Mul(x, k))
	}
	score := new(big.Rat).Sub(new(big.Rat).SetInt(successX), new(big.Rat).SetFrac(new(big.Int).Mul(s, sx), n))
	// Fixed success count uniform allocation: Var(sum sampled scores)=S(N−S)/(N²(N−1))*(N sum x²−(sum x)²).
	numerator := new(big.Int).Mul(new(big.Int).Mul(s, new(big.Int).Sub(n, s)), new(big.Int).Sub(new(big.Int).Mul(n, sxx), new(big.Int).Mul(sx, sx)))
	den := new(big.Int).Mul(new(big.Int).Mul(n, n), new(big.Int).Sub(n, big.NewInt(1)))
	variance := new(big.Rat).SetFrac(numerator, den)
	var stat any
	if variance.Sign() > 0 {
		stat = inferenceRat(new(big.Rat).Quo(new(big.Rat).Mul(score, score), variance))
	}
	return inferenceFinish(ctx, al.Inputs{"score": inferenceRat(score), "variance": inferenceRat(variance), "statistic_squared": stat})
}

package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
)

func registerExactCausalReliability(r *al.Registry) error {
	for _, s := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.augmented_inverse_probability_weighted_effect_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: causal43AIPW},
		{Descriptor: al.Spec{Name: "metrics.rosenbaum_matched_sign_sensitivity_int", Version: "1.0.0", Inputs: al.Ports{"differences": al.Array, "gamma_numerator": al.Int, "gamma_denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: causal43Rosenbaum},
		{Descriptor: al.Spec{Name: "metrics.capture_recapture_chapman_int", Version: "1.0.0", Inputs: al.Ports{"first": al.Int, "second": al.Int, "overlap": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: causal43Capture},
		{Descriptor: al.Spec{Name: "metrics.inverse_variance_meta_analysis_int", Version: "1.0.0", Inputs: al.Ports{"studies": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: causal43Meta},
		{Descriptor: al.Spec{Name: "probability.beta_posterior_interval_mass_int", Version: "1.0.0", Inputs: al.Ports{"alpha": al.Int, "beta": al.Int, "successes": al.Int, "failures": al.Int, "lower_numerator": al.Int, "lower_denominator": al.Int, "upper_numerator": al.Int, "upper_denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: causal43Beta},
		{Descriptor: al.Spec{Name: "probability.k_of_n_component_importance_int", Version: "1.0.0", Inputs: al.Ports{"components": al.Records, "required": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: causal43Importance},
	} {
		if e := r.Register(s); e != nil {
			return e
		}
	}
	return nil
}
func causal43R(v int64) *big.Rat { return new(big.Rat).SetInt64(v) }
func causal43AIPW(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["rows"], 64)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(raw) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	scores := make([]*big.Rat, len(raw))
	sum := new(big.Rat)
	var treatedCount int64
	for i, r := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := r.(al.Inputs)
		if !ok || len(row) != 6 {
			return nil, al.Reject(al.Invalid)
		}
		t, ok := row["treated"].(bool)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		m := al.Inputs{}
		for _, k := range []string{"outcome", "mu0", "mu1", "propensity_numerator", "propensity_denominator"} {
			m[k] = row[k]
		}
		v, e := inferenceRow(ctx, m, "outcome", "mu0", "mu1", "propensity_numerator", "propensity_denominator")
		if e != nil {
			return nil, e
		}
		if v[3] <= 0 || v[4] <= v[3] {
			return nil, al.Reject(al.Invalid)
		}
		y, m0, m1 := causal43R(v[0]), causal43R(v[1]), causal43R(v[2])
		p := big.NewRat(v[3], v[4])
		score := new(big.Rat).Sub(m1, m0)
		if t {
			treatedCount++
			score.Add(score, new(big.Rat).Quo(new(big.Rat).Sub(y, m1), p))
		} else {
			score.Sub(score, new(big.Rat).Quo(new(big.Rat).Sub(y, m0), new(big.Rat).Sub(big.NewRat(1, 1), p)))
		}
		scores[i] = score
		sum.Add(sum, score)
	}
	n := int64(len(raw))
	mean := new(big.Rat).Quo(sum, causal43R(n))
	ss := new(big.Rat)
	out := []any{}
	for _, v := range scores {
		d := new(big.Rat).Sub(v, mean)
		ss.Add(ss, new(big.Rat).Mul(d, d))
		out = append(out, inferenceRat(v))
	}
	return inferenceFinish(ctx, al.Inputs{"count": n, "treated_count": treatedCount, "effect": inferenceRat(mean), "score_mean_variance": inferenceRat(new(big.Rat).Quo(ss, causal43R(n*(n-1)))), "scores": out})
}
func causal43BinomialTail(ctx context.Context, n, k int64, p *big.Rat) (*big.Rat, error) {
	// Common denominator avoids repeatedly reducing high powers.
	a, b := p.Num(), p.Denom()
	c := new(big.Int).Sub(b, a)
	num := new(big.Int)
	for j := k; j <= n; j++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v := new(big.Int).Binomial(n, j)
		v.Mul(v, new(big.Int).Exp(a, big.NewInt(j), nil))
		v.Mul(v, new(big.Int).Exp(c, big.NewInt(n-j), nil))
		num.Add(num, v)
	}
	return new(big.Rat).SetFrac(num, new(big.Int).Exp(b, big.NewInt(n), nil)), nil
}
func causal43Rosenbaum(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraInts(ctx, in["differences"], 64)
	if e != nil {
		return nil, e
	}
	g, ok := in["gamma_numerator"].(int64)
	d, ok2 := in["gamma_denominator"].(int64)
	if len(in) != 3 || !ok || !ok2 || d <= 0 || g < d {
		return nil, al.Reject(al.Invalid)
	}
	var positive, negative, tied int64
	for _, v := range a {
		if v > 0 {
			positive++
		} else if v < 0 {
			negative++
		} else {
			tied++
		}
	}
	n := positive + negative
	den := new(big.Int).Add(big.NewInt(g), big.NewInt(d))
	lo := new(big.Rat).SetFrac(big.NewInt(d), den)
	hi := new(big.Rat).SetFrac(big.NewInt(g), den)
	lower, e := causal43BinomialTail(ctx, n, positive, lo)
	if e != nil {
		return nil, e
	}
	upper, e := causal43BinomialTail(ctx, n, positive, hi)
	if e != nil {
		return nil, e
	}
	return inferenceFinish(ctx, al.Inputs{"positive": positive, "negative": negative, "tied": tied, "lower_tail_probability_bound": inferenceRat(lower), "upper_tail_probability_bound": inferenceRat(upper)})
}
func causal43Capture(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := in["first"].(int64)
	b, ok2 := in["second"].(int64)
	m, ok3 := in["overlap"].(int64)
	if len(in) != 3 || !ok || !ok2 || !ok3 || a < 1 || b < 1 || m < 0 || m > a || m > b {
		return nil, al.Reject(al.Invalid)
	}
	x, y, z := big.NewInt(a), big.NewInt(b), big.NewInt(m)
	one := big.NewInt(1)
	ap, bp, mp := new(big.Int).Add(x, one), new(big.Int).Add(y, one), new(big.Int).Add(z, one)
	prod := new(big.Int).Mul(ap, bp)
	estimate := new(big.Rat).Sub(new(big.Rat).SetFrac(prod, mp), big.NewRat(1, 1))
	num := new(big.Int).Mul(prod, new(big.Int).Mul(new(big.Int).Sub(x, z), new(big.Int).Sub(y, z)))
	den := new(big.Int).Mul(new(big.Int).Mul(mp, mp), new(big.Int).Add(z, big.NewInt(2)))
	return inferenceFinish(ctx, al.Inputs{"observed_union": new(big.Int).Sub(new(big.Int).Add(x, y), z).String(), "estimate": inferenceRat(estimate), "variance_estimate": inferenceRatio(num, den)})
}
func causal43Meta(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["studies"], 32)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(raw) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	effects, variances, weights := make([]*big.Rat, len(raw)), make([]*big.Rat, len(raw)), make([]*big.Rat, len(raw))
	sum, weighted, squared := new(big.Rat), new(big.Rat), new(big.Rat)
	for i, row := range raw {
		v, e := inferenceRow(ctx, row, "effect_numerator", "effect_denominator", "variance_numerator", "variance_denominator")
		if e != nil {
			return nil, e
		}
		if v[1] <= 0 || v[2] <= 0 || v[3] <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		effects[i] = big.NewRat(v[0], v[1])
		variances[i] = big.NewRat(v[2], v[3])
		w := new(big.Rat).Inv(variances[i])
		weights[i] = w
		sum.Add(sum, w)
		weighted.Add(weighted, new(big.Rat).Mul(w, effects[i]))
		squared.Add(squared, new(big.Rat).Mul(w, w))
	}
	fixed := new(big.Rat).Quo(weighted, sum)
	Q := new(big.Rat)
	for i, v := range effects {
		d := new(big.Rat).Sub(v, fixed)
		Q.Add(Q, new(big.Rat).Mul(weights[i], new(big.Rat).Mul(d, d)))
	}
	df := int64(len(raw) - 1)
	tau := new(big.Rat)
	if Q.Cmp(causal43R(df)) > 0 {
		c := new(big.Rat).Sub(sum, new(big.Rat).Quo(squared, sum))
		tau.Quo(new(big.Rat).Sub(Q, causal43R(df)), c)
	}
	randomWeight, randomWeighted := new(big.Rat), new(big.Rat)
	for i, v := range effects {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		w := new(big.Rat).Inv(new(big.Rat).Add(variances[i], tau))
		randomWeight.Add(randomWeight, w)
		randomWeighted.Add(randomWeighted, new(big.Rat).Mul(w, v))
	}
	return inferenceFinish(ctx, al.Inputs{"studies": int64(len(raw)), "degrees_freedom": df, "fixed_effect": inferenceRat(fixed), "fixed_variance": inferenceRat(new(big.Rat).Inv(sum)), "heterogeneity_q": inferenceRat(Q), "tau_squared_dl": inferenceRat(tau), "random_effect": inferenceRat(new(big.Rat).Quo(randomWeighted, randomWeight)), "random_variance": inferenceRat(new(big.Rat).Inv(randomWeight))})
}
func causal43Beta(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	fields := []string{"alpha", "beta", "successes", "failures", "lower_numerator", "lower_denominator", "upper_numerator", "upper_denominator"}
	v := make([]int64, len(fields))
	if len(in) != len(fields) {
		return nil, al.Reject(al.Invalid)
	}
	for i, k := range fields {
		x, ok := in[k].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		v[i] = x
	}
	if v[0] < 1 || v[1] < 1 || v[2] < 0 || v[3] < 0 || v[4] < 0 || v[5] <= 0 || v[4] > v[5] || v[6] < 0 || v[7] <= 0 || v[6] > v[7] {
		return nil, al.Reject(al.Invalid)
	}
	for i := 0; i < 4; i++ {
		if v[i] > 128 {
			return nil, al.Reject(al.Limit)
		}
	}
	a, b := v[0]+v[2], v[1]+v[3]
	if a+b > 128 {
		return nil, al.Reject(al.Limit)
	}
	lo, hi := big.NewRat(v[4], v[5]), big.NewRat(v[6], v[7])
	if lo.Cmp(hi) > 0 {
		return nil, al.Reject(al.Invalid)
	}
	lower, e := causal43BinomialTail(ctx, a+b-1, a, lo)
	if e != nil {
		return nil, e
	}
	upper, e := causal43BinomialTail(ctx, a+b-1, a, hi)
	if e != nil {
		return nil, e
	}
	return inferenceFinish(ctx, al.Inputs{"posterior_alpha": a, "posterior_beta": b, "posterior_mean": inferenceRat(big.NewRat(a, a+b)), "interval_mass": inferenceRat(new(big.Rat).Sub(upper, lower))})
}
func causal43Importance(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["components"], 32)
	if e != nil {
		return nil, e
	}
	k, ok := in["required"].(int64)
	n := len(raw)
	if len(in) != 2 || !ok || k < 1 || k > int64(n) {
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
	reliability := new(big.Rat)
	for _, q := range all[k:] {
		reliability.Add(reliability, q)
	}
	out := []any{}
	for i := range p {
		a, e := distribution(i)
		if e != nil {
			return nil, e
		}
		out = append(out, al.Inputs{"component": int64(i), "pivotal_probability": inferenceRat(a[k-1])})
	}
	return inferenceFinish(ctx, al.Inputs{"required": k, "reliability": inferenceRat(reliability), "importance": out})
}

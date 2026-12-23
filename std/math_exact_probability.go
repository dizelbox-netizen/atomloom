package std

import (
	"context"
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactProbabilitySeries(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "probability.poisson_binomial_pmf_int", Version: "1.0.0", Inputs: al.Ports{"trials": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: prob15PoissonBinomial},
		{Descriptor: al.Spec{Name: "probability.hypergeometric_pmf_int", Version: "1.0.0", Inputs: al.Ports{"population": al.Int, "successes": al.Int, "draws": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: prob15Hypergeometric},
		{Descriptor: al.Spec{Name: "probability.markov_steps_int", Version: "1.0.0", Inputs: al.Ports{"initial_weights": al.Array, "transition_weights": al.Array, "steps": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: prob15MarkovSteps},
		{Descriptor: al.Spec{Name: "probability.markov_first_hit_cdf_int", Version: "1.0.0", Inputs: al.Ports{"initial_weights": al.Array, "transition_weights": al.Array, "steps": al.Int, "targets": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: prob15FirstHit},
		{Descriptor: al.Spec{Name: "metrics.rolling_beta_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "window": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: prob15RollingBeta},
		{Descriptor: al.Spec{Name: "metrics.drawdown_episodes_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: prob15Drawdowns},
	} {
		if err := r.Register(spec); err != nil {
			return err
		}
	}
	return nil
}
func prob15Zeros(n int) []*big.Rat {
	p := make([]*big.Rat, n)
	for i := range p {
		p[i] = new(big.Rat)
	}
	return p
}
func prob15PoissonBinomial(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["trials"], 64)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	probabilities := []*big.Rat{big.NewRat(1, 1)}
	for _, row := range rows {
		q, e := inferenceRow(ctx, row, "numerator", "denominator")
		if e != nil {
			return nil, e
		}
		if q[0] < 0 || q[1] <= 0 || q[0] > q[1] {
			return nil, al.Reject(al.Invalid)
		}
		yes, no := big.NewRat(q[0], q[1]), big.NewRat(q[1]-q[0], q[1])
		next := prob15Zeros(len(probabilities) + 1)
		for k, p := range probabilities {
			next[k].Add(next[k], new(big.Rat).Mul(p, no))
			next[k+1].Add(next[k+1], new(big.Rat).Mul(p, yes))
		}
		probabilities = next
	}
	result := make([]any, len(probabilities))
	for i, p := range probabilities {
		result[i] = al.Inputs{"successes": int64(i), "probability": inferenceRat(p)}
	}
	return inferenceFinish(ctx, result)
}
func prob15Hypergeometric(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	n, nok := in["population"].(int64)
	k, kok := in["successes"].(int64)
	d, dok := in["draws"].(int64)
	if len(in) != 3 || !nok || !kok || !dok || n < 0 || k < 0 || d < 0 || k > n || d > n {
		return nil, al.Reject(al.Invalid)
	}
	if n > 512 {
		return nil, al.Reject(al.Limit)
	}
	low, high := max(int64(0), d-(n-k)), min(k, d)
	denom := new(big.Int).Binomial(n, d)
	out := make([]any, 0, high-low+1)
	for x := low; x <= high; x++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		w := new(big.Int).Mul(new(big.Int).Binomial(k, x), new(big.Int).Binomial(n-k, d-x))
		out = append(out, al.Inputs{"successes": x, "probability": inferenceRatio(w, denom)})
	}
	return inferenceFinish(ctx, out)
}
func prob15Normalize(ctx context.Context, weights []int64) ([]*big.Rat, error) {
	sum := new(big.Int)
	for _, w := range weights {
		if w < 0 {
			return nil, al.Reject(al.Invalid)
		}
		sum.Add(sum, big.NewInt(w))
	}
	if sum.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	p := make([]*big.Rat, len(weights))
	for i, w := range weights {
		p[i] = new(big.Rat).SetFrac(big.NewInt(w), sum)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return p, nil
}
func prob15MarkovInputs(ctx context.Context, in al.Inputs) ([]*big.Rat, [][]*big.Rat, int, error) {
	initial, e := algebraInts(ctx, in["initial_weights"], 8)
	if e != nil {
		return nil, nil, 0, e
	}
	matrix, e := algebraMatrix(ctx, in["transition_weights"], 8)
	if e != nil {
		return nil, nil, 0, e
	}
	steps, ok := in["steps"].(int64)
	if !ok || steps < 0 || len(matrix) != len(initial) || len(matrix[0]) != len(initial) {
		return nil, nil, 0, al.Reject(al.Invalid)
	}
	if steps > 16 {
		return nil, nil, 0, al.Reject(al.Limit)
	}
	p, e := prob15Normalize(ctx, initial)
	if e != nil {
		return nil, nil, 0, e
	}
	transitions := make([][]*big.Rat, len(matrix))
	for i, row := range matrix {
		transitions[i], e = prob15Normalize(ctx, row)
		if e != nil {
			return nil, nil, 0, e
		}
	}
	return p, transitions, int(steps), nil
}

// One exact step, optionally omitting transitions into targets for survival mass.
func prob15Step(ctx context.Context, p []*big.Rat, m [][]*big.Rat, targets []bool) ([]*big.Rat, error) {
	next := prob15Zeros(len(p))
	for i, row := range m {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if p[i].Sign() == 0 {
			continue
		}
		for j, w := range row {
			if targets != nil && targets[j] {
				continue
			}
			next[j].Add(next[j], new(big.Rat).Mul(p[i], w))
		}
	}
	return next, nil
}
func prob15MarkovSteps(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	p, m, steps, e := prob15MarkovInputs(ctx, in)
	if e != nil {
		return nil, e
	}
	for i := 0; i < steps; i++ {
		p, e = prob15Step(ctx, p, m, nil)
		if e != nil {
			return nil, e
		}
	}
	out := make([]any, len(p))
	for i, v := range p {
		out[i] = al.Inputs{"state": int64(i), "probability": inferenceRat(v)}
	}
	return inferenceFinish(ctx, out)
}
func prob15FirstHit(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 4 {
		return nil, al.Reject(al.Invalid)
	}
	p, m, steps, e := prob15MarkovInputs(ctx, in)
	if e != nil {
		return nil, e
	}
	targetIndices, e := algebraInts(ctx, in["targets"], len(p))
	if e != nil {
		return nil, e
	}
	targets := make([]bool, len(p))
	for _, k := range targetIndices {
		if k < 0 || k >= int64(len(p)) {
			return nil, al.Reject(al.Invalid)
		}
		if targets[k] {
			return nil, al.Reject(al.Conflict)
		}
		targets[k] = true
		p[k].SetInt64(0)
	}
	out := make([]any, 0, steps+1)
	previous := new(big.Rat)
	for step := 0; step <= steps; step++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		survival := new(big.Rat)
		for _, v := range p {
			survival.Add(survival, v)
		}
		cdf := new(big.Rat).Sub(big.NewRat(1, 1), survival)
		first := new(big.Rat).Sub(cdf, previous)
		out = append(out, al.Inputs{"step": int64(step), "first_hit": inferenceRat(first), "cumulative_hit": inferenceRat(cdf)})
		previous = cdf
		if step < steps {
			p, e = prob15Step(ctx, p, m, targets)
			if e != nil {
				return nil, e
			}
		}
	}
	return inferenceFinish(ctx, out)
}

type prob15Pair struct{ x, y int64 }

func prob15RollingBeta(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["rows"], 1024)
	if e != nil {
		return nil, e
	}
	w, ok := in["window"].(int64)
	if len(in) != 2 || !ok || w < 2 || w > int64(len(rows)) {
		return nil, al.Reject(al.Invalid)
	}
	pairs := make([]prob15Pair, len(rows))
	for i, row := range rows {
		v, e := inferenceRow(ctx, row, "x", "y")
		if e != nil {
			return nil, e
		}
		pairs[i] = prob15Pair{v[0], v[1]}
	}
	sx, sy, sxx, sxy := new(big.Int), new(big.Int), new(big.Int), new(big.Int)
	update := func(p prob15Pair, sign int64) {
		x, y := big.NewInt(p.x), big.NewInt(p.y)
		s := big.NewInt(sign)
		sx.Add(sx, new(big.Int).Mul(x, s))
		sy.Add(sy, new(big.Int).Mul(y, s))
		sxx.Add(sxx, new(big.Int).Mul(new(big.Int).Mul(x, x), s))
		sxy.Add(sxy, new(big.Int).Mul(new(big.Int).Mul(x, y), s))
	}
	n := big.NewInt(w)
	out := make([]any, 0, len(rows)-int(w)+1)
	for i, p := range pairs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		update(p, 1)
		if i >= int(w) {
			update(pairs[i-int(w)], -1)
		}
		if i+1 < int(w) {
			continue
		}
		den := new(big.Int).Sub(new(big.Int).Mul(n, sxx), new(big.Int).Mul(sx, sx))
		row := al.Inputs{"start": int64(i+1) - w, "end": int64(i + 1), "beta": nil, "intercept": nil}
		if den.Sign() != 0 {
			num := new(big.Int).Sub(new(big.Int).Mul(n, sxy), new(big.Int).Mul(sx, sy))
			beta := new(big.Rat).SetFrac(num, den)
			intercept := new(big.Rat).Quo(new(big.Rat).Sub(new(big.Rat).SetInt(sy), new(big.Rat).Mul(beta, new(big.Rat).SetInt(sx))), new(big.Rat).SetInt(n))
			row["beta"], row["intercept"] = inferenceRat(beta), inferenceRat(intercept)
		}
		out = append(out, row)
	}
	return inferenceFinish(ctx, out)
}
func prob15Drawdowns(ctx context.Context, in al.Inputs) (any, error) {
	samples, e := algebraInts(ctx, in["samples"], 2048)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	peak, trough := 0, 0
	active := false
	out := []any{}
	emit := func(recovery any) {
		depth := new(big.Int).Sub(big.NewInt(samples[peak]), big.NewInt(samples[trough]))
		out = append(out, al.Inputs{"peak_ordinal": int64(peak), "trough_ordinal": int64(trough), "recovery_ordinal": recovery, "peak_value": samples[peak], "trough_value": samples[trough], "depth": depth.String()})
	}
	for i := 1; i < len(samples); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if samples[i] >= samples[peak] {
			if active {
				emit(int64(i))
				active = false
			}
			peak, trough = i, i
		} else if !active {
			active = true
			trough = i
		} else if samples[i] < samples[trough] {
			trough = i
		}
	}
	if active {
		emit(nil)
	}
	return inferenceFinish(ctx, out)
}

package std

import (
	"context"
	"math/big"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactProbabilityEventPlanning(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "probability.uniform_occupancy_pmf_int", Version: "1.0.0", Inputs: al.Ports{"boxes": al.Int, "draws": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: event28Occupancy},
		{Descriptor: al.Spec{Name: "probability.first_success_pmf_int", Version: "1.0.0", Inputs: al.Ports{"trials": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: event28FirstSuccess},
		{Descriptor: al.Spec{Name: "probability.independent_system_reliability_int", Version: "1.0.0", Inputs: al.Ports{"nodes": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: event28Reliability},
		{Descriptor: al.Spec{Name: "optimization.maximum_series_reliability_budget_int", Version: "1.0.0", Inputs: al.Ports{"groups": al.Records, "budget": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: event28Budget},
		{Descriptor: al.Spec{Name: "metrics.lagged_state_transition_matrix_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "state_count": al.Int, "lag": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: event28Transitions},
		{Descriptor: al.Spec{Name: "metrics.cross_event_lag_histogram_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array, "boundaries": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: event28Histogram},
	} {
		if err := r.Register(spec); err != nil {
			return err
		}
	}
	return nil
}
func event28Occupancy(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	b, bok := in["boxes"].(int64)
	d, dok := in["draws"].(int64)
	if len(in) != 2 || !bok || !dok || b < 1 || d < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if b > 128 || d > 128 {
		return nil, al.Reject(al.Limit)
	}
	k := min(b, d)
	p := make([]*big.Int, k+1)
	for i := range p {
		p[i] = new(big.Int)
	}
	p[0].SetInt64(1)
	// Number of ordered sequences over labeled boxes that occupy j boxes.
	for i := int64(0); i < d; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := make([]*big.Int, k+1)
		for j := range next {
			next[j] = new(big.Int)
		}
		for j := int64(0); j <= min(k, i); j++ {
			next[j].Add(next[j], new(big.Int).Mul(p[j], big.NewInt(j)))
			if j < k {
				next[j+1].Add(next[j+1], new(big.Int).Mul(p[j], big.NewInt(b-j)))
			}
		}
		p = next
	}
	denom := new(big.Int).Exp(big.NewInt(b), big.NewInt(d), nil)
	out := make([]any, len(p))
	for i, v := range p {
		out[i] = al.Inputs{"occupied": int64(i), "probability": inferenceRatio(v, denom)}
	}
	return inferenceFinish(ctx, out)
}
func event28Prob(n, d int64) (*big.Rat, error) {
	if n < 0 || d <= 0 || n > d {
		return nil, al.Reject(al.Invalid)
	}
	return big.NewRat(n, d), nil
}
func event28FirstSuccess(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["trials"], 128)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	survival := big.NewRat(1, 1)
	out := make([]any, len(rows))
	for i, row := range rows {
		v, e := inferenceRow(ctx, row, "numerator", "denominator")
		if e != nil {
			return nil, e
		}
		p, e := event28Prob(v[0], v[1])
		if e != nil {
			return nil, e
		}
		out[i] = al.Inputs{"ordinal": int64(i), "probability": inferenceRat(new(big.Rat).Mul(survival, p))}
		survival.Mul(survival, new(big.Rat).Sub(big.NewRat(1, 1), p))
	}
	return inferenceFinish(ctx, al.Inputs{"first_success": out, "no_success": inferenceRat(survival)})
}
func event28Gate(ctx context.Context, ps []*big.Rat, minimum int) (*big.Rat, error) {
	dp := []*big.Rat{big.NewRat(1, 1)}
	for _, p := range ps {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := make([]*big.Rat, len(dp)+1)
		for i := range next {
			next[i] = new(big.Rat)
		}
		fail := new(big.Rat).Sub(big.NewRat(1, 1), p)
		for i, v := range dp {
			next[i].Add(next[i], new(big.Rat).Mul(v, fail))
			next[i+1].Add(next[i+1], new(big.Rat).Mul(v, p))
		}
		dp = next
	}
	out := new(big.Rat)
	for _, v := range dp[minimum:] {
		out.Add(out, v)
	}
	return out, nil
}
func event28Reliability(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["nodes"], 64)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	parents := make([]int, len(rows))
	ps := make([]*big.Rat, len(rows))
	out := make([]any, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		kind, kok := row["kind"].(string)
		if !ok || !kok {
			return nil, al.Reject(al.Invalid)
		}
		switch kind {
		case "leaf":
			n, nok := row["numerator"].(int64)
			d, dok := row["denominator"].(int64)
			if len(row) != 3 || !nok || !dok {
				return nil, al.Reject(al.Invalid)
			}
			ps[i], e = event28Prob(n, d)
			if e != nil {
				return nil, e
			}
		case "k_of_n":
			m, mok := row["minimum"].(int64)
			if len(row) != 3 || !mok {
				return nil, al.Reject(al.Invalid)
			}
			children, e := algebraInts(ctx, row["children"], 16)
			if e != nil {
				return nil, e
			}
			if m < 1 || m > int64(len(children)) {
				return nil, al.Reject(al.Invalid)
			}
			probabilities := make([]*big.Rat, len(children))
			for j, k := range children {
				if k < 0 || k >= int64(i) {
					return nil, al.Reject(al.Invalid)
				}
				parents[k]++
				if parents[k] > 1 {
					return nil, al.Reject(al.Conflict)
				}
				probabilities[j] = ps[k]
			}
			ps[i], e = event28Gate(ctx, probabilities, int(m))
			if e != nil {
				return nil, e
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
		out[i] = al.Inputs{"ordinal": int64(i), "probability": inferenceRat(ps[i])}
	}
	for i, p := range parents {
		if i < len(parents)-1 && p != 1 || i == len(parents)-1 && p != 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	return inferenceFinish(ctx, al.Inputs{"probability": inferenceRat(ps[len(ps)-1]), "nodes": out})
}

type event28Option struct {
	cost int64
	p    *big.Rat
}

func event28Budget(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["groups"], 32)
	if e != nil {
		return nil, e
	}
	budget, ok := in["budget"].(int64)
	if len(in) != 2 || !ok || budget < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if budget > 256 {
		return nil, al.Reject(al.Limit)
	}
	groups := make([][]event28Option, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 1 {
			return nil, al.Reject(al.Invalid)
		}
		options, e := inferenceArray(ctx, row["options"], 8)
		if e != nil {
			return nil, e
		}
		groups[i] = make([]event28Option, len(options))
		for j, raw := range options {
			v, e := inferenceRow(ctx, raw, "cost", "numerator", "denominator")
			if e != nil {
				return nil, e
			}
			if v[0] < 0 {
				return nil, al.Reject(al.Invalid)
			}
			p, e := event28Prob(v[1], v[2])
			if e != nil {
				return nil, e
			}
			groups[i][j] = event28Option{v[0], p}
		}
	}
	dp := make([]*big.Rat, budget+1)
	for i := range dp {
		dp[i] = big.NewRat(1, 1)
	}
	choice, feasibleChoice := make([][]int, len(groups)), make([][]int, len(groups))
	for g := len(groups) - 1; g >= 0; g-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := make([]*big.Rat, budget+1)
		choice[g] = make([]int, budget+1)
		feasibleChoice[g] = make([]int, budget+1)
		for remaining := int64(0); remaining <= budget; remaining++ {
			first := true
			for j, o := range groups[g] {
				if o.cost > remaining || dp[remaining-o.cost] == nil {
					continue
				}
				if first {
					feasibleChoice[g][remaining] = j
					first = false
				}
				v := new(big.Rat).Mul(o.p, dp[remaining-o.cost])
				if next[remaining] == nil || v.Cmp(next[remaining]) > 0 {
					next[remaining] = v
					choice[g][remaining] = j
				}
			}
		}
		dp = next
	}
	if dp[budget] == nil {
		return inferenceFinish(ctx, al.Inputs{"feasible": false, "probability": nil, "cost": nil, "choices": []any{}})
	}
	remaining := budget
	out := make([]any, len(groups))
	zeroPrefix := false
	for i := range groups {
		j := choice[i][remaining]
		// If an earlier component already failed with certainty, every
		// feasible suffix ties at zero; choose lex-first feasible suffix.
		if zeroPrefix {
			j = feasibleChoice[i][remaining]
		}
		o := groups[i][j]
		if o.p.Sign() == 0 {
			zeroPrefix = true
		}
		remaining -= o.cost
		out[i] = int64(j)
	}
	return inferenceFinish(ctx, al.Inputs{"feasible": true, "probability": inferenceRat(dp[budget]), "cost": budget - remaining, "choices": out})
}
func event28Transitions(ctx context.Context, in al.Inputs) (any, error) {
	samples, e := algebraInts(ctx, in["samples"], 4096)
	if e != nil {
		return nil, e
	}
	n, nok := in["state_count"].(int64)
	lag, lok := in["lag"].(int64)
	if len(in) != 3 || !nok || !lok || n < 1 || lag < 1 || lag >= int64(len(samples)) {
		return nil, al.Reject(al.Invalid)
	}
	if n > 32 {
		return nil, al.Reject(al.Limit)
	}
	for _, v := range samples {
		if v < 0 || v >= n {
			return nil, al.Reject(al.Invalid)
		}
	}
	counts := make([][]int64, n)
	totals := make([]int64, n)
	for i := range counts {
		counts[i] = make([]int64, n)
	}
	for i := 0; i < len(samples)-int(lag); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a, b := samples[i], samples[i+int(lag)]
		counts[a][b]++
		totals[a]++
	}
	matrix, probs, rows := make([]any, n), make([]any, n), make([]any, n)
	for i := range counts {
		c, p := make([]any, n), make([]any, n)
		for j, v := range counts[i] {
			c[j] = v
			if totals[i] > 0 {
				p[j] = inferenceRat(big.NewRat(v, totals[i]))
			}
		}
		matrix[i], probs[i], rows[i] = c, p, totals[i]
	}
	return inferenceFinish(ctx, al.Inputs{"transition_count": int64(len(samples)) - lag, "counts": matrix, "source_counts": rows, "conditional_probabilities": probs})
}
func event28Histogram(ctx context.Context, in al.Inputs) (any, error) {
	left, e := algebraInts(ctx, in["left"], 4096)
	if e != nil {
		return nil, e
	}
	right, e := algebraInts(ctx, in["right"], 4096)
	if e != nil {
		return nil, e
	}
	boundaries, e := algebraInts(ctx, in["boundaries"], 32)
	if e != nil {
		return nil, e
	}
	if len(in) != 3 || len(boundaries) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	for i := 1; i < len(boundaries); i++ {
		if boundaries[i-1] >= boundaries[i] {
			return nil, al.Reject(al.Invalid)
		}
	}
	sort.Slice(right, func(i, j int) bool { return right[i] < right[j] })
	cumulative := make([]int64, len(boundaries))
	for _, a := range left {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for i, b := range boundaries {
			// count right-a < b via widened threshold a+b. Sorting is
			// numeric; duplicate timestamps retain ordinal multiplicity.
			threshold := new(big.Int).Add(big.NewInt(a), big.NewInt(b))
			if threshold.IsInt64() {
				v := threshold.Int64()
				cumulative[i] += int64(sort.Search(len(right), func(j int) bool { return right[j] >= v }))
			} else if threshold.Sign() > 0 {
				cumulative[i] += int64(len(right))
			}
		}
	}
	bins := make([]any, len(boundaries)-1)
	for i := range bins {
		bins[i] = al.Inputs{"lower": boundaries[i], "upper": boundaries[i+1], "count": cumulative[i+1] - cumulative[i]}
	}
	total := int64(len(left)) * int64(len(right))
	return inferenceFinish(ctx, al.Inputs{"pair_count": total, "underflow": cumulative[0], "overflow": total - cumulative[len(cumulative)-1], "bins": bins})
}

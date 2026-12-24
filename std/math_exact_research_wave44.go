package std

import (
	"context"
	"math/big"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactResearchWave44(r *al.Registry) error {
	for _, s := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.poisson_sampling_total_variance_int", Version: "1.0.0", Inputs: al.Ports{"sample": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: research44Poisson},
		{Descriptor: al.Spec{Name: "metrics.cox_null_breslow_score_information_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: research44Cox},
		{Descriptor: al.Spec{Name: "probability.dirichlet_posterior_moments_int", Version: "1.0.0", Inputs: al.Ports{"prior": al.Array, "counts": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: research44Dirichlet},
		{Descriptor: al.Spec{Name: "metrics.gini_split_impurity_int", Version: "1.0.0", Inputs: al.Ports{"cells": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: research44Gini},
		{Descriptor: al.Spec{Name: "metrics.survival_ipcw_brier_int", Version: "1.0.0", Inputs: al.Ports{"observations": al.Records, "horizon": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: research44Brier},
		{Descriptor: al.Spec{Name: "metrics.cluster_design_effect_unequal_int", Version: "1.0.0", Inputs: al.Ports{"sizes": al.Array, "rho_numerator": al.Int, "rho_denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: research44Cluster},
	} {
		if e := r.Register(s); e != nil {
			return e
		}
	}
	return nil
}
func research44R(x int64) *big.Rat { return new(big.Rat).SetInt64(x) }
func research44Probability(n, d int64, positive bool) (*big.Rat, error) {
	if d <= 0 || n < 0 || n > d || (positive && n == 0) {
		return nil, al.Reject(al.Invalid)
	}
	return big.NewRat(n, d), nil
}
func research44Poisson(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["sample"], 64)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	total, variance := new(big.Rat), new(big.Rat)
	for _, row := range rows {
		v, e := inferenceRow(ctx, row, "value", "p_numerator", "p_denominator")
		if e != nil {
			return nil, e
		}
		p, e := research44Probability(v[1], v[2], true)
		if e != nil {
			return nil, e
		}
		term := new(big.Rat).Quo(research44R(v[0]), p)
		total.Add(total, term)
		variance.Add(variance, new(big.Rat).Mul(inferenceSquare(term), new(big.Rat).Sub(research44R(1), p)))
	}
	return inferenceFinish(ctx, al.Inputs{"sample_count": int64(len(rows)), "total_estimate": inferenceRat(total), "variance_estimate": inferenceRat(variance)})
}
func research44Cox(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["rows"], 128)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	type row struct {
		t, x  int64
		event bool
	}
	rows := make([]row, 0, len(raw))
	failures := map[int64]int64{}
	for _, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, ok := v.(al.Inputs)
		if !ok || len(m) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		t, ok1 := m["time"].(int64)
		x, ok2 := m["covariate"].(int64)
		ev, ok3 := m["event"].(bool)
		if !ok1 || !ok2 || !ok3 || t < 0 {
			return nil, al.Reject(al.Invalid)
		}
		rows = append(rows, row{t, x, ev})
		if ev {
			failures[t]++
		}
	}
	times := make([]int64, 0, len(failures))
	for t := range failures {
		times = append(times, t)
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	score, info := new(big.Rat), new(big.Rat)
	var ne int64
	riskReports := []any{}
	for _, t := range times {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var n int64
		sx, sxx, ex := new(big.Rat), new(big.Rat), new(big.Rat)
		for _, r := range rows {
			if r.t >= t {
				n++
				x := research44R(r.x)
				sx.Add(sx, x)
				sxx.Add(sxx, inferenceSquare(x))
			}
			if r.t == t && r.event {
				ex.Add(ex, research44R(r.x))
			}
		}
		d := failures[t]
		ne += d
		mean := new(big.Rat).Quo(sx, research44R(n))
		variance := new(big.Rat).Sub(new(big.Rat).Quo(sxx, research44R(n)), inferenceSquare(mean))
		sc := new(big.Rat).Sub(ex, new(big.Rat).Mul(research44R(d), mean))
		inf := new(big.Rat).Mul(research44R(d), variance)
		score.Add(score, sc)
		info.Add(info, inf)
		riskReports = append(riskReports, al.Inputs{"time": t, "risk_count": n, "event_count": d, "score": inferenceRat(sc), "information": inferenceRat(inf)})
	}
	return inferenceFinish(ctx, al.Inputs{"event_count": ne, "score": inferenceRat(score), "information": inferenceRat(info), "event_times": riskReports})
}
func research44Dirichlet(ctx context.Context, in al.Inputs) (any, error) {
	prior, e := inferenceArray(ctx, in["prior"], 32)
	if e != nil {
		return nil, e
	}
	counts, e := inferenceArray(ctx, in["counts"], 32)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 || len(prior) != len(counts) || len(prior) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	a := make([]*big.Rat, len(prior))
	total := new(big.Rat)
	outA := []any{}
	for i, p := range prior {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, ok := p.(int64)
		k, ok2 := counts[i].(int64)
		if !ok || !ok2 || n <= 0 || k < 0 {
			return nil, al.Reject(al.Invalid)
		}
		a[i] = new(big.Rat).Add(research44R(n), research44R(k))
		total.Add(total, a[i])
		outA = append(outA, a[i].Num().String())
	}
	means, cov := []any{}, []any{}
	den := new(big.Rat).Mul(inferenceSquare(total), new(big.Rat).Add(total, research44R(1)))
	for i, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		means = append(means, inferenceRat(new(big.Rat).Quo(x, total)))
		row := []any{}
		for j, y := range a {
			num := new(big.Rat).Mul(x, y)
			if i == j {
				num.Sub(new(big.Rat).Mul(x, total), num)
			} else {
				num.Neg(num)
			}
			row = append(row, inferenceRat(new(big.Rat).Quo(num, den)))
		}
		cov = append(cov, row)
	}
	return inferenceFinish(ctx, al.Inputs{"posterior_parameters": outA, "posterior_total": total.Num().String(), "means": means, "covariance": cov})
}
func research44Gini(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["cells"], 128)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	groups := map[int64]map[int64]*big.Rat{}
	pooled := map[int64]*big.Rat{}
	for _, r := range raw {
		v, e := inferenceRow(ctx, r, "partition", "class", "count")
		if e != nil {
			return nil, e
		}
		if v[2] <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		if groups[v[0]] == nil {
			groups[v[0]] = map[int64]*big.Rat{}
		}
		if _, ok := groups[v[0]][v[1]]; ok {
			return nil, al.Reject(al.Invalid)
		}
		val := research44R(v[2])
		groups[v[0]][v[1]] = val
		if pooled[v[1]] == nil {
			pooled[v[1]] = new(big.Rat)
		}
		pooled[v[1]].Add(pooled[v[1]], val)
	}
	if len(groups) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	gini := func(m map[int64]*big.Rat) (*big.Rat, *big.Rat) {
		total, ss := new(big.Rat), new(big.Rat)
		for _, v := range m {
			total.Add(total, v)
			ss.Add(ss, inferenceSquare(v))
		}
		return total, new(big.Rat).Sub(research44R(1), new(big.Rat).Quo(ss, inferenceSquare(total)))
	}
	total, parent := gini(pooled)
	ids := make([]int64, 0, len(groups))
	for k := range groups {
		ids = append(ids, k)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	weighted := new(big.Rat)
	out := []any{}
	for _, id := range ids {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, g := gini(groups[id])
		weighted.Add(weighted, new(big.Rat).Mul(new(big.Rat).Quo(n, total), g))
		out = append(out, al.Inputs{"partition": id, "count": n.Num().String(), "gini": inferenceRat(g)})
	}
	return inferenceFinish(ctx, al.Inputs{"total_count": total.Num().String(), "parent_gini": inferenceRat(parent), "weighted_child_gini": inferenceRat(weighted), "gain": inferenceRat(new(big.Rat).Sub(parent, weighted)), "partitions": out})
}
func research44Brier(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["observations"], 64)
	if e != nil {
		return nil, e
	}
	h, ok := in["horizon"].(int64)
	if len(in) != 2 || !ok || h < 0 {
		return nil, al.Reject(al.Invalid)
	}
	sum, weights := new(big.Rat), new(big.Rat)
	var eligible int64
	for _, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, ok := v.(al.Inputs)
		if !ok || len(m) != 6 {
			return nil, al.Reject(al.Invalid)
		}
		ev, ok := m["event"].(bool)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		nums := al.Inputs{}
		for _, k := range []string{"time", "survival_numerator", "survival_denominator", "censor_numerator", "censor_denominator"} {
			nums[k] = m[k]
		}
		a, e := inferenceRow(ctx, nums, "time", "survival_numerator", "survival_denominator", "censor_numerator", "censor_denominator")
		if e != nil {
			return nil, e
		}
		if a[0] < 0 {
			return nil, al.Reject(al.Invalid)
		}
		s, e := research44Probability(a[1], a[2], false)
		if e != nil {
			return nil, e
		}
		g, e := research44Probability(a[3], a[4], true)
		if e != nil {
			return nil, e
		}
		if a[0] <= h && !ev {
			continue
		}
		eligible++
		if a[0] > h {
			s.Sub(research44R(1), s)
		}
		weight := new(big.Rat).Inv(g)
		weights.Add(weights, weight)
		sum.Add(sum, new(big.Rat).Mul(weight, inferenceSquare(s)))
	}
	n := int64(len(raw))
	return inferenceFinish(ctx, al.Inputs{"count": n, "eligible_count": eligible, "excluded_count": n - eligible, "weighted_sum": inferenceRat(sum), "weight_sum": inferenceRat(weights), "ipcw_brier": inferenceRat(new(big.Rat).Quo(sum, research44R(n)))})
}
func research44Cluster(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["sizes"], 128)
	if e != nil {
		return nil, e
	}
	n, ok := in["rho_numerator"].(int64)
	d, ok2 := in["rho_denominator"].(int64)
	if len(in) != 3 || !ok || !ok2 {
		return nil, al.Reject(al.Invalid)
	}
	rho, e := research44Probability(n, d, false)
	if e != nil {
		return nil, e
	}
	total, ss := new(big.Rat), new(big.Rat)
	for _, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, ok := v.(int64)
		if !ok || m <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		a := research44R(m)
		total.Add(total, a)
		ss.Add(ss, inferenceSquare(a))
	}
	ratio := new(big.Rat).Quo(ss, total)
	effect := new(big.Rat).Add(research44R(1), new(big.Rat).Mul(rho, new(big.Rat).Sub(ratio, research44R(1))))
	return inferenceFinish(ctx, al.Inputs{"cluster_count": int64(len(raw)), "individual_count": total.Num().String(), "size_weighted_cluster_mean": inferenceRat(ratio), "design_effect": inferenceRat(effect), "effective_sample_size": inferenceRat(new(big.Rat).Quo(total, effect))})
}

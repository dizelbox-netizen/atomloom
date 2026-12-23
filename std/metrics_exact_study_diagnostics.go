package std

import (
	"context"
	"math/big"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactStudyDiagnostics(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.difference_in_differences_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: study31DID},
		{Descriptor: al.Spec{Name: "metrics.standardized_mean_difference_squared_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: study31SMD},
		{Descriptor: al.Spec{Name: "metrics.inverse_probability_weighted_effect_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: study31IPW},
		{Descriptor: al.Spec{Name: "optimization.synthetic_control_grid_int", Version: "1.0.0", Inputs: al.Ports{"targets": al.Array, "donors": al.Array, "pre_count": al.Int, "grid_total": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: study31Synthetic},
		{Descriptor: al.Spec{Name: "metrics.regression_discontinuity_local_linear_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "threshold": al.Int, "bandwidth": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: study31RDD},
		{Descriptor: al.Spec{Name: "metrics.cluster_robust_mean_variance_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: study31Cluster},
	} {
		if err := r.Register(spec); err != nil {
			return err
		}
	}
	return nil
}

type study31MeanGroup struct {
	n   int64
	sum *big.Int
}

func study31DID(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["rows"], 1024)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	var counts [2][2]int64
	var sums [2][2]*big.Int
	for g := range sums {
		for p := range sums[g] {
			sums[g][p] = new(big.Int)
		}
	}
	for _, row := range rows {
		v, e := inferenceRow(ctx, row, "group", "post", "outcome")
		if e != nil {
			return nil, e
		}
		g, p, y := v[0], v[1], v[2]
		if g < 0 || g > 1 || p < 0 || p > 1 {
			return nil, al.Reject(al.Invalid)
		}
		counts[g][p]++
		sums[g][p].Add(sums[g][p], big.NewInt(y))
	}
	var means [2][2]*big.Rat
	cells := []any{}
	for g := 0; g < 2; g++ {
		for p := 0; p < 2; p++ {
			if counts[g][p] == 0 {
				return nil, al.Reject(al.Invalid)
			}
			means[g][p] = new(big.Rat).SetFrac(sums[g][p], big.NewInt(counts[g][p]))
			cells = append(cells, al.Inputs{"group": int64(g), "post": int64(p), "count": counts[g][p], "mean": inferenceRat(means[g][p])})
		}
	}
	control := new(big.Rat).Sub(means[0][1], means[0][0])
	treated := new(big.Rat).Sub(means[1][1], means[1][0])
	return inferenceFinish(ctx, al.Inputs{"control_change": inferenceRat(control), "treatment_change": inferenceRat(treated), "contrast": inferenceRat(new(big.Rat).Sub(treated, control)), "cells": cells})
}
func study31Moments(ctx context.Context, a []int64) (*big.Rat, *big.Rat, error) {
	s, q := new(big.Int), new(big.Int)
	n := big.NewInt(int64(len(a)))
	for _, v := range a {
		if ctx.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		x := big.NewInt(v)
		s.Add(s, x)
		q.Add(q, new(big.Int).Mul(x, x))
	}
	mean := new(big.Rat).SetFrac(s, n)
	variance := new(big.Rat).Sub(new(big.Rat).SetFrac(q, n), new(big.Rat).Mul(mean, mean))
	return mean, variance, nil
}
func study31SMD(ctx context.Context, in al.Inputs) (any, error) {
	l, e := algebraInts(ctx, in["left"], 1024)
	if e != nil {
		return nil, e
	}
	r, e := algebraInts(ctx, in["right"], 1024)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	lm, lv, e := study31Moments(ctx, l)
	if e != nil {
		return nil, e
	}
	rm, rv, e := study31Moments(ctx, r)
	if e != nil {
		return nil, e
	}
	difference := new(big.Rat).Sub(lm, rm)
	pooled := new(big.Rat).Quo(new(big.Rat).Add(lv, rv), big.NewRat(2, 1))
	var squared any
	if pooled.Sign() > 0 {
		squared = inferenceRat(new(big.Rat).Quo(new(big.Rat).Mul(difference, difference), pooled))
	}
	return inferenceFinish(ctx, al.Inputs{"left_mean": inferenceRat(lm), "right_mean": inferenceRat(rm), "left_variance": inferenceRat(lv), "right_variance": inferenceRat(rv), "pooled_variance": inferenceRat(pooled), "direction": int64(difference.Sign()), "smd_squared": squared})
}
func study31IPW(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["rows"], 128)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	counts := [2]int64{}
	weights := [2]*big.Rat{new(big.Rat), new(big.Rat)}
	squares := [2]*big.Rat{new(big.Rat), new(big.Rat)}
	weighted := [2]*big.Rat{new(big.Rat), new(big.Rat)}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		t, tok := row["treated"].(bool)
		y, yok := row["outcome"].(int64)
		n, nok := row["propensity_numerator"].(int64)
		d, dok := row["propensity_denominator"].(int64)
		if !ok || !tok || !yok || !nok || !dok || len(row) != 4 || n <= 0 || d <= n {
			return nil, al.Reject(al.Invalid)
		}
		g := 0
		den := d - n
		if t {
			g = 1
			den = n
		}
		w := big.NewRat(d, den)
		counts[g]++
		weights[g].Add(weights[g], w)
		squares[g].Add(squares[g], new(big.Rat).Mul(w, w))
		weighted[g].Add(weighted[g], new(big.Rat).Mul(w, new(big.Rat).SetInt64(y)))
	}
	if counts[0] == 0 || counts[1] == 0 {
		return nil, al.Reject(al.Invalid)
	}
	ht := new(big.Rat).Quo(new(big.Rat).Sub(weighted[1], weighted[0]), big.NewRat(int64(len(rows)), 1))
	means := [2]*big.Rat{}
	groups := make([]any, 2)
	for g := 0; g < 2; g++ {
		means[g] = new(big.Rat).Quo(weighted[g], weights[g])
		ess := new(big.Rat).Quo(new(big.Rat).Mul(weights[g], weights[g]), squares[g])
		groups[g] = al.Inputs{"treated": g == 1, "count": counts[g], "weight_sum": inferenceRat(weights[g]), "weighted_mean": inferenceRat(means[g]), "effective_sample_size": inferenceRat(ess)}
	}
	return inferenceFinish(ctx, al.Inputs{"horvitz_thompson": inferenceRat(ht), "hajek": inferenceRat(new(big.Rat).Sub(means[1], means[0])), "groups": groups})
}
func study31Synthetic(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraInts(ctx, in["targets"], 64)
	if e != nil {
		return nil, e
	}
	donors, e := algebraMatrix(ctx, in["donors"], 64)
	if e != nil {
		return nil, e
	}
	pre, pok := in["pre_count"].(int64)
	grid, gok := in["grid_total"].(int64)
	if len(in) != 4 || !pok || !gok || len(donors) != len(a) || pre < 1 || pre > int64(len(a)) || grid < 1 {
		return nil, al.Reject(al.Invalid)
	}
	k := len(donors[0])
	if k > 5 || grid > 12 {
		return nil, al.Reject(al.Limit)
	}
	weight := make([]int64, k)
	var best *big.Int
	var winner []int64
	predict := func(row []int64, weights []int64) *big.Int {
		p := new(big.Int)
		for j, v := range row {
			p.Add(p, new(big.Int).Mul(big.NewInt(v), big.NewInt(weights[j])))
		}
		return p
	}
	g := big.NewInt(grid)
	var visit func(int, int64) error
	visit = func(j int, remaining int64) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if j == k-1 {
			weight[j] = remaining
			cost := new(big.Int)
			for i := int64(0); i < pre; i++ {
				d := new(big.Int).Sub(new(big.Int).Mul(big.NewInt(a[i]), g), predict(donors[i], weight))
				cost.Add(cost, d.Mul(d, d))
			}
			if best == nil || cost.Cmp(best) < 0 {
				best = cost
				winner = append([]int64(nil), weight...)
			}
			return nil
		}
		for v := int64(0); v <= remaining; v++ {
			weight[j] = v
			if e := visit(j+1, remaining-v); e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(0, grid); e != nil {
		return nil, e
	}
	weights := make([]any, k)
	for i, v := range winner {
		weights[i] = v
	}
	out := make([]any, len(a))
	for i, y := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := new(big.Rat).SetFrac(predict(donors[i], winner), g)
		res := new(big.Rat).Sub(new(big.Rat).SetInt64(y), p)
		out[i] = al.Inputs{"ordinal": int64(i), "pre": int64(i) < pre, "prediction": inferenceRat(p), "residual": inferenceRat(res)}
	}
	mse := inferenceRatio(best, big.NewInt(pre*grid*grid))
	return inferenceFinish(ctx, al.Inputs{"weight_counts": weights, "grid_total": grid, "pre_mse": mse, "rows": out})
}

type study31Line struct {
	n                int64
	sx, sy, sxx, sxy *big.Int
}

func study31LineNew() *study31Line {
	return &study31Line{sx: new(big.Int), sy: new(big.Int), sxx: new(big.Int), sxy: new(big.Int)}
}
func (l *study31Line) add(x *big.Int, y int64) {
	l.n++
	b := big.NewInt(y)
	l.sx.Add(l.sx, x)
	l.sy.Add(l.sy, b)
	l.sxx.Add(l.sxx, new(big.Int).Mul(x, x))
	l.sxy.Add(l.sxy, new(big.Int).Mul(x, b))
}
func (l *study31Line) fit() (*big.Rat, *big.Rat) {
	if l.n < 2 {
		return nil, nil
	}
	n := big.NewInt(l.n)
	den := new(big.Int).Sub(new(big.Int).Mul(n, l.sxx), new(big.Int).Mul(l.sx, l.sx))
	if den.Sign() == 0 {
		return nil, nil
	}
	num := new(big.Int).Sub(new(big.Int).Mul(n, l.sxy), new(big.Int).Mul(l.sx, l.sy))
	beta := new(big.Rat).SetFrac(num, den)
	intercept := new(big.Rat).Quo(new(big.Rat).Sub(new(big.Rat).SetInt(l.sy), new(big.Rat).Mul(beta, new(big.Rat).SetInt(l.sx))), new(big.Rat).SetInt(n))
	return intercept, beta
}
func study31RDD(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["rows"], 1024)
	if e != nil {
		return nil, e
	}
	threshold, tok := in["threshold"].(int64)
	bandwidth, bok := in["bandwidth"].(int64)
	if len(in) != 3 || !tok || !bok || bandwidth <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	left, right := study31LineNew(), study31LineNew()
	t, b := big.NewInt(threshold), big.NewInt(bandwidth)
	for _, row := range rows {
		v, e := inferenceRow(ctx, row, "running", "outcome")
		if e != nil {
			return nil, e
		}
		x := new(big.Int).Sub(big.NewInt(v[0]), t)
		if new(big.Int).Abs(x).Cmp(b) > 0 {
			continue
		}
		if x.Sign() < 0 {
			left.add(x, v[1])
		} else {
			right.add(x, v[1])
		}
	}
	li, ls := left.fit()
	ri, rs := right.fit()
	defined := li != nil && ri != nil
	var l, r, jump any
	if li != nil {
		l = al.Inputs{"intercept": inferenceRat(li), "slope": inferenceRat(ls)}
	}
	if ri != nil {
		r = al.Inputs{"intercept": inferenceRat(ri), "slope": inferenceRat(rs)}
	}
	if defined {
		jump = inferenceRat(new(big.Rat).Sub(ri, li))
	}
	return inferenceFinish(ctx, al.Inputs{"defined": defined, "left_count": left.n, "right_count": right.n, "left": l, "right": r, "jump": jump})
}
func study31Cluster(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["rows"], 1024)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	groups := map[int64]*study31MeanGroup{}
	total := new(big.Int)
	for _, row := range rows {
		v, e := inferenceRow(ctx, row, "cluster", "outcome")
		if e != nil {
			return nil, e
		}
		g := groups[v[0]]
		if g == nil {
			g = &study31MeanGroup{sum: new(big.Int)}
			groups[v[0]] = g
		}
		g.n++
		g.sum.Add(g.sum, big.NewInt(v[1]))
		total.Add(total, big.NewInt(v[1]))
	}
	keys := make([]int64, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	n, g := int64(len(rows)), int64(len(keys))
	mean := new(big.Rat).SetFrac(total, big.NewInt(n))
	sum := new(big.Rat)
	out := []any{}
	for _, key := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		group := groups[key]
		res := new(big.Rat).Sub(new(big.Rat).SetInt(group.sum), new(big.Rat).Mul(mean, big.NewRat(group.n, 1)))
		sum.Add(sum, new(big.Rat).Mul(res, res))
		out = append(out, al.Inputs{"cluster": key, "count": group.n, "residual_sum": inferenceRat(res)})
	}
	var variance any
	if g > 1 {
		variance = inferenceRat(new(big.Rat).Mul(sum, big.NewRat(g, (g-1)*n*n)))
	}
	return inferenceFinish(ctx, al.Inputs{"mean": inferenceRat(mean), "cluster_count": g, "variance": variance, "clusters": out})
}

package std

import (
	"context"
	"math/big"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const researchExtendedCap = 4096

func registerResearchExtended(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.weighted_moments_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: extendedWeightedMoments},
		{Descriptor: al.Spec{Name: "metrics.trimmed_winsorized_mean_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "trim": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: extendedTrimmedMean},
		{Descriptor: al.Spec{Name: "metrics.gini_mean_difference_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: extendedGiniDifference},
		{Descriptor: al.Spec{Name: "metrics.contingency_association_int", Version: "1.0.0", Inputs: al.Ports{"cells": al.Records, "row_count": al.Int, "column_count": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: extendedContingency},
		{Descriptor: al.Spec{Name: "metrics.rolling_ordinal_slope_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "window": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: extendedRollingSlope},
		{Descriptor: al.Spec{Name: "metrics.mean_reciprocal_rank", Version: "1.0.0", Inputs: al.Ports{"ranks": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: extendedMRR},
		{Descriptor: al.Spec{Name: "metrics.restricted_mean_survival_int", Version: "1.0.0", Inputs: al.Ports{"observations": al.Records, "horizon": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: extendedRMST},
	} {
		if e := r.Register(spec); e != nil {
			return e
		}
	}
	return nil
}
func extendedRatio(n, d *big.Int) al.Inputs { return extendedRat(new(big.Rat).SetFrac(n, d)) }
func extendedRat(q *big.Rat) al.Inputs {
	return al.Inputs{"numerator": q.Num().String(), "denominator": q.Denom().String()}
}
func extendedArray(ctx context.Context, in al.Inputs, key string, cap int) ([]any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in[key].([]any)
	if !ok || len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > cap {
		return nil, al.Reject(al.Limit)
	}
	return rows, nil
}
func extendedIntArray(ctx context.Context, in al.Inputs, key string, cap int) ([]int64, error) {
	raw, e := extendedArray(ctx, in, key, cap)
	if e != nil {
		return nil, e
	}
	v := make([]int64, len(raw))
	for i, x := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, ok := x.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		v[i] = n
	}
	return v, nil
}
func extendedRow(ctx context.Context, raw any, keys ...string) ([]int64, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	obj, ok := raw.(al.Inputs)
	if !ok || len(obj) != len(keys) {
		return nil, al.Reject(al.Invalid)
	}
	v := make([]int64, len(keys))
	for i, key := range keys {
		n, ok := obj[key].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		v[i] = n
	}
	return v, nil
}
func extendedFinish(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func extendedWeightedMoments(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := extendedArray(ctx, in, "rows", researchExtendedCap)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	w, s, ss := new(big.Int), new(big.Int), new(big.Int)
	for _, row := range rows {
		v, e := extendedRow(ctx, row, "value", "weight")
		if e != nil {
			return nil, e
		}
		if v[1] <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		x, a := big.NewInt(v[0]), big.NewInt(v[1])
		w.Add(w, a)
		p := new(big.Int).Mul(x, a)
		s.Add(s, p)
		ss.Add(ss, p.Mul(p, x))
	}
	varNum := new(big.Int).Sub(new(big.Int).Mul(w, ss), new(big.Int).Mul(s, s))
	return extendedFinish(ctx, al.Inputs{"count": int64(len(rows)), "total_weight": w.String(), "mean": extendedRatio(s, w), "population_variance": extendedRatio(varNum, new(big.Int).Mul(w, w))})
}
func extendedTrimmedMean(ctx context.Context, in al.Inputs) (any, error) {
	x, e := extendedIntArray(ctx, in, "samples", researchExtendedCap)
	if e != nil {
		return nil, e
	}
	trim, ok := in["trim"].(int64)
	if len(in) != 2 || !ok || trim < 0 || trim > int64((len(x)-1)/2) {
		return nil, al.Reject(al.Invalid)
	}
	slices.Sort(x)
	lo, hi := int(trim), len(x)-int(trim)
	sum := new(big.Int)
	for _, v := range x[lo:hi] {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		sum.Add(sum, big.NewInt(v))
	}
	ends := new(big.Int).Add(big.NewInt(x[lo]), big.NewInt(x[hi-1]))
	winsor := new(big.Int).Add(sum, ends.Mul(ends, big.NewInt(trim)))
	return extendedFinish(ctx, al.Inputs{"count": int64(len(x)), "retained": int64(hi - lo), "trimmed_mean": extendedRatio(sum, big.NewInt(int64(hi-lo))), "winsorized_mean": extendedRatio(winsor, big.NewInt(int64(len(x))))})
}
func extendedGiniDifference(ctx context.Context, in al.Inputs) (any, error) {
	x, e := extendedIntArray(ctx, in, "samples", researchExtendedCap)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(x) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	slices.Sort(x)
	n := int64(len(x))
	sum := new(big.Int)
	// Each sorted x_i participates as upper in i pairs, lower in n-1-i.
	for i, v := range x {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		sum.Add(sum, new(big.Int).Mul(big.NewInt(v), big.NewInt(2*int64(i)-n+1)))
	}
	pairs := n * (n - 1) / 2
	return extendedFinish(ctx, al.Inputs{"count": n, "pairs": pairs, "mean_absolute_pair_difference": extendedRatio(sum, big.NewInt(pairs))})
}
func extendedContingency(ctx context.Context, in al.Inputs) (any, error) {
	cells, e := extendedArray(ctx, in, "cells", 256)
	if e != nil {
		return nil, e
	}
	nr, rok := in["row_count"].(int64)
	nc, cok := in["column_count"].(int64)
	if len(in) != 3 || !rok || !cok || nr < 2 || nr > 16 || nc < 2 || nc > 16 {
		return nil, al.Reject(al.Invalid)
	}
	matrix := make([][]*big.Int, nr)
	rs := make([]big.Int, nr)
	cs := make([]big.Int, nc)
	for i := range matrix {
		matrix[i] = make([]*big.Int, nc)
	}
	total := new(big.Int)
	for _, cell := range cells {
		v, e := extendedRow(ctx, cell, "row", "column", "count")
		if e != nil {
			return nil, e
		}
		r, c, n := v[0], v[1], v[2]
		if r < 0 || r >= nr || c < 0 || c >= nc || n < 0 || matrix[r][c] != nil {
			return nil, al.Reject(al.Invalid)
		}
		z := big.NewInt(n)
		matrix[r][c] = z
		rs[r].Add(&rs[r], z)
		cs[c].Add(&cs[c], z)
		total.Add(total, z)
	}
	for _, r := range rs {
		if r.Sign() <= 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	for _, c := range cs {
		if c.Sign() <= 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	chi := new(big.Rat)
	for r := int64(0); r < nr; r++ {
		for c := int64(0); c < nc; c++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			prod := new(big.Int).Mul(&rs[r], &cs[c])
			d := new(big.Int).Neg(prod)
			if obs := matrix[r][c]; obs != nil {
				d.Add(d, new(big.Int).Mul(obs, total))
			}
			chi.Add(chi, new(big.Rat).SetFrac(d.Mul(d, d), new(big.Int).Mul(total, prod)))
		}
	}
	k := min(nr, nc) - 1
	v2 := new(big.Rat).Quo(chi, new(big.Rat).SetInt(new(big.Int).Mul(total, big.NewInt(k))))
	return extendedFinish(ctx, al.Inputs{"total": total.String(), "degrees_of_freedom": (nr - 1) * (nc - 1), "pearson_chi_squared": extendedRat(chi), "cramers_v_squared": extendedRat(v2)})
}
func extendedRollingSlope(ctx context.Context, in al.Inputs) (any, error) {
	x, e := extendedIntArray(ctx, in, "samples", 2048)
	if e != nil {
		return nil, e
	}
	k, ok := in["window"].(int64)
	if len(in) != 2 || !ok || k < 2 || k > 512 || k > int64(len(x)) {
		return nil, al.Reject(al.Invalid)
	}
	sum, weighted := new(big.Int), new(big.Int)
	for i := int64(0); i < k; i++ {
		a := big.NewInt(x[i])
		sum.Add(sum, a)
		weighted.Add(weighted, a.Mul(a, big.NewInt(i)))
	}
	sx := k * (k - 1) / 2
	sxx := k * (k - 1) * (2*k - 1) / 6
	den := big.NewInt(k*sxx - sx*sx)
	out := make([]any, 0, len(x)-int(k)+1)
	for start := 0; start+int(k) <= len(x); start++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		num := new(big.Int).Sub(new(big.Int).Mul(big.NewInt(k), weighted), new(big.Int).Mul(big.NewInt(sx), sum))
		end := start + int(k)
		out = append(out, al.Inputs{"start": int64(start), "end": int64(end), "slope": extendedRatio(num, den)})
		if end == len(x) {
			break
		}
		sum.Sub(sum, big.NewInt(x[start]))
		weighted.Sub(weighted, sum)
		incoming := big.NewInt(x[end])
		sum.Add(sum, incoming)
		weighted.Add(weighted, incoming.Mul(incoming, big.NewInt(k-1)))
	}
	return extendedFinish(ctx, out)
}
func extendedMRR(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := extendedArray(ctx, in, "ranks", researchExtendedCap)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	sum := new(big.Rat)
	hits := int64(0)
	for _, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if v == nil {
			continue
		}
		n, ok := v.(int64)
		if !ok || n < 1 || n > 1024 {
			return nil, al.Reject(al.Invalid)
		}
		hits++
		sum.Add(sum, big.NewRat(1, n))
	}
	n := int64(len(raw))
	return extendedFinish(ctx, al.Inputs{"count": n, "hits": hits, "mean_reciprocal_rank": extendedRat(sum.Quo(sum, big.NewRat(n, 1)))})
}
func extendedRMST(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := extendedArray(ctx, in, "observations", kaplanMeierMaxRows)
	if e != nil {
		return nil, e
	}
	horizon, ok := in["horizon"].(int64)
	if len(in) != 2 || !ok || horizon < 0 {
		return nil, al.Reject(al.Invalid)
	}
	var maxTick int64
	for _, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		t, ok := r["tick"].(int64)
		if !ok || t < 0 {
			return nil, al.Reject(al.Invalid)
		}
		maxTick = max(maxTick, t)
	}
	if horizon > maxTick {
		return nil, al.Reject(al.Invalid)
	}
	curve, e := kaplanMeier(ctx, al.Inputs{"observations": raw})
	if e != nil {
		return nil, e
	}
	area, survival := new(big.Rat), big.NewRat(1, 1)
	prior := int64(0)
	for _, v := range curve.([]any) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		tick := r["tick"].(int64)
		edge := min(horizon, tick)
		area.Add(area, new(big.Rat).Mul(survival, big.NewRat(edge-prior, 1)))
		prior = edge
		if tick > horizon {
			break
		}
		value, ok := new(big.Rat).SetString(r["survival_num"].(string) + "/" + r["survival_den"].(string))
		if !ok {
			return nil, al.Reject(al.Failed)
		}
		survival = value
		if prior == horizon {
			break
		}
	}
	return extendedFinish(ctx, al.Inputs{"horizon": horizon, "count": int64(len(raw)), "restricted_mean": extendedRat(area)})
}

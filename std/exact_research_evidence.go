package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"slices"
)

func registerExactResearchEvidence(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		kind  al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"metrics.leave_one_group_weighted_mean_int", al.Ports{"groups": al.Records}, al.Object, researchLeaveGroup},
		{"metrics.decompose_replicate_sse_int", al.Ports{"groups": al.Records}, al.Object, researchSSE},
		{"metrics.missing_stratum_standardized_rate_bounds_int", al.Ports{"strata": al.Records}, al.Object, researchStrata},
		{"metrics.audit_sparse_contingency_margins_int", al.Ports{"cells": al.Records, "row_totals": al.Array, "column_totals": al.Array}, al.Object, researchMargins},
		{"metrics.paired_interval_median_bounds_int", al.Ports{"pairs": al.Records}, al.Object, researchMedianBounds},
		{"metrics.leave_one_source_consensus_int", al.Ports{"votes": al.Array}, al.Object, researchConsensus},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.ports, Output: op.kind, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v, e := op.fn(ctx, in)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			return v, e
		}}); e != nil {
			return e
		}
	}
	return nil
}
func researchI(n int64) *big.Int { return big.NewInt(n) }
func researchR(q *big.Rat) al.Inputs {
	return al.Inputs{"numerator": q.Num().String(), "denominator": q.Denom().String()}
}
func researchLeaveGroup(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["groups"].([]any)
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	if len(rows) == 0 {
		return bad()
	}
	type group struct {
		w       int64
		product *big.Int
	}
	g := []group{}
	w, sum := new(big.Int), new(big.Int)
	for _, v := range rows {
		r := v.(al.Inputs)
		value, a := r["value"].(int64)
		weight, b := r["weight"].(int64)
		if len(r) != 2 || !a || !b || weight < 0 {
			return bad()
		}
		p := new(big.Int).Mul(researchI(value), researchI(weight))
		w.Add(w, researchI(weight))
		sum.Add(sum, p)
		g = append(g, group{weight, p})
	}
	if w.Sign() == 0 {
		return bad()
	}
	baseline := new(big.Rat).SetFrac(sum, w)
	out := []any{}
	for i, v := range g {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		nw := new(big.Int).Sub(w, researchI(v.w))
		var mean, delta any
		if nw.Sign() != 0 {
			q := new(big.Rat).SetFrac(new(big.Int).Sub(sum, v.product), nw)
			mean = researchR(q)
			delta = researchR(new(big.Rat).Sub(q, baseline))
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "remainder_weight_decimal": nw.String(), "mean": mean, "minus_baseline": delta})
	}
	return al.Inputs{"baseline_mean": researchR(baseline), "deletions": out}, nil
}
func researchSSE(ctx context.Context, in al.Inputs) (any, error) {
	groups := in["groups"].([]any)
	if len(groups) > 64 {
		return nil, al.Reject(al.Limit)
	}
	if len(groups) == 0 {
		return bad()
	}
	within := new(big.Rat)
	sum, sq := new(big.Int), new(big.Int)
	var n int64
	for _, v := range groups {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		s, ok := r["samples"].([]any)
		if len(r) != 1 || !ok || len(s) == 0 {
			return bad()
		}
		if n+int64(len(s)) > 512 {
			return nil, al.Reject(al.Limit)
		}
		ns := int64(len(s))
		n += ns
		a, b := new(big.Int), new(big.Int)
		for _, v := range s {
			x, ok := v.(int64)
			if !ok {
				return bad()
			}
			a.Add(a, researchI(x))
			b.Add(b, new(big.Int).Mul(researchI(x), researchI(x)))
		}
		sum.Add(sum, a)
		sq.Add(sq, b)
		correction := new(big.Rat).SetFrac(new(big.Int).Mul(a, a), researchI(ns))
		within.Add(within, new(big.Rat).Sub(new(big.Rat).SetInt(b), correction))
	}
	total := new(big.Rat).Sub(new(big.Rat).SetInt(sq), new(big.Rat).SetFrac(new(big.Int).Mul(sum, sum), researchI(n)))
	between := new(big.Rat).Sub(total, within)
	return al.Inputs{"group_count": int64(len(groups)), "observations": n, "within_sse": researchR(within), "between_sse": researchR(between), "total_sse": researchR(total)}, nil
}
func researchStrata(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["strata"].([]any)
	if len(rows) > 64 {
		return nil, al.Reject(al.Limit)
	}
	if len(rows) == 0 {
		return bad()
	}
	all, missing := new(big.Int), new(big.Int)
	weighted := new(big.Rat)
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		w, a := r["target_weight"].(int64)
		t, b := r["total"]
		s, c := r["success"]
		if len(r) != 3 || !a || !b || !c || w < 0 {
			return bad()
		}
		all.Add(all, researchI(w))
		if t == nil && s == nil {
			missing.Add(missing, researchI(w))
			continue
		}
		n, nok := t.(int64)
		k, kok := s.(int64)
		if !nok || !kok || n <= 0 || k < 0 || k > n {
			return bad()
		}
		weighted.Add(weighted, new(big.Rat).Mul(big.NewRat(k, n), big.NewRat(w, 1)))
	}
	if all.Sign() == 0 {
		return bad()
	}
	max := new(big.Rat).Add(weighted, new(big.Rat).SetInt(missing))
	den := new(big.Rat).SetInt(all)
	return al.Inputs{"target_weight_decimal": all.String(), "missing_target_weight_decimal": missing.String(), "minimum_rate": researchR(new(big.Rat).Quo(weighted, den)), "maximum_rate": researchR(new(big.Rat).Quo(max, den))}, nil
}
func researchMargins(ctx context.Context, in al.Inputs) (any, error) {
	c, r, col := in["cells"].([]any), in["row_totals"].([]any), in["column_totals"].([]any)
	if len(c) > 512 || len(r) > 64 || len(col) > 64 {
		return nil, al.Reject(al.Limit)
	}
	if len(r) == 0 || len(col) == 0 {
		return bad()
	}
	zero := func(n int) []*big.Int {
		out := make([]*big.Int, n)
		for i := range out {
			out[i] = new(big.Int)
		}
		return out
	}
	ra, ca := zero(len(r)), zero(len(col))
	seen := map[[2]int64]bool{}
	for _, v := range c {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m := v.(al.Inputs)
		i, a := m["row"].(int64)
		j, b := m["column"].(int64)
		n, d := m["count"].(int64)
		key := [2]int64{i, j}
		if len(m) != 3 || !a || !b || !d || i < 0 || i >= int64(len(r)) || j < 0 || j >= int64(len(col)) || n < 0 || seen[key] {
			return bad()
		}
		seen[key] = true
		ra[i].Add(ra[i], researchI(n))
		ca[j].Add(ca[j], researchI(n))
	}
	margins := func(list []any, actual []*big.Int) ([]any, bool, bool) {
		out := []any{}
		match := true
		for i, v := range list {
			n, ok := v.(int64)
			if !ok || n < 0 {
				return nil, false, false
			}
			d := new(big.Int).Sub(actual[i], researchI(n))
			match = match && d.Sign() == 0
			out = append(out, al.Inputs{"ordinal": int64(i), "actual_decimal": actual[i].String(), "actual_minus_declared_decimal": d.String()})
		}
		return out, match, true
	}
	rr, rm, rok := margins(r, ra)
	cc, cm, cok := margins(col, ca)
	if !rok || !cok {
		return bad()
	}
	return al.Inputs{"rows": rr, "columns": cc, "matches": rm && cm}, nil
}
func researchMedianBounds(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["pairs"].([]any)
	if len(rows) > 512 {
		return nil, al.Reject(al.Limit)
	}
	if len(rows) == 0 {
		return bad()
	}
	low, high := []*big.Int{}, []*big.Int{}
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		a, aok := r["left_lower"].(int64)
		b, bok := r["left_upper"].(int64)
		c, cok := r["right_lower"].(int64)
		d, dok := r["right_upper"].(int64)
		if len(r) != 4 || !aok || !bok || !cok || !dok || b < a || d < c {
			return bad()
		}
		low = append(low, new(big.Int).Sub(researchI(c), researchI(b)))
		high = append(high, new(big.Int).Sub(researchI(d), researchI(a)))
	}
	middle := func(x []*big.Int) *big.Rat {
		slices.SortFunc(x, func(a, b *big.Int) int { return a.Cmp(b) })
		n := len(x)
		if n%2 == 1 {
			return new(big.Rat).SetInt(x[n/2])
		}
		return new(big.Rat).SetFrac(new(big.Int).Add(x[n/2-1], x[n/2]), researchI(2))
	}
	return al.Inputs{"minimum_median": researchR(middle(low)), "maximum_median": researchR(middle(high)), "pairs": int64(len(rows))}, nil
}
func researchConsensus(ctx context.Context, in al.Inputs) (any, error) {
	votes := in["votes"].([]any)
	if len(votes) > 256 {
		return nil, al.Reject(al.Limit)
	}
	counts := map[int64]int64{}
	for _, v := range votes {
		if v == nil {
			continue
		}
		n, ok := v.(int64)
		if !ok || n < 0 {
			return bad()
		}
		counts[n]++
	}
	pick := func() (any, bool) {
		var k, high int64
		tie := false
		for n, c := range counts {
			if c > high {
				k, high, tie = n, c, false
			} else if c == high && c > 0 {
				tie = true
			}
		}
		if high == 0 || tie {
			return nil, tie
		}
		return k, false
	}
	winner, tied := pick()
	out := []any{}
	for i, v := range votes {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if v != nil {
			counts[v.(int64)]--
		}
		w, t := pick()
		if v != nil {
			counts[v.(int64)]++
		}
		out = append(out, al.Inputs{"omitted_ordinal": int64(i), "winner": w, "tied": t, "changed": w != winner || t != tied})
	}
	return al.Inputs{"winner": winner, "tied": tied, "deletions": out}, nil
}

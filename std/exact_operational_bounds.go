package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"slices"
)

func registerExactOperationalBounds(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		kind  al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"metrics.audit_finite_queue_area_int", al.Ports{"windows": al.Records}, al.Records, operationalFiniteQueue},
		{"metrics.aligned_batch_padding_int", al.Ports{"batches": al.Records, "alignment": al.Int}, al.Records, operationalPadding},
		{"metrics.marginal_union_intersection_bounds_int", al.Ports{"marginal_basis_points": al.Array}, al.Object, operationalFrechet},
		{"metrics.interval_linear_objective_bounds_int", al.Ports{"terms": al.Records}, al.Object, operationalCorners},
		{"metrics.top_k_tie_exposure_bounds_int", al.Ports{"rows": al.Records, "k": al.Int}, al.Object, operationalTopK},
		{"metrics.two_period_crossover_contrasts_int", al.Ports{"rows": al.Records}, al.Object, operationalCrossover},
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
func opBoundI(n int64) *big.Int { return big.NewInt(n) }
func opBoundR(q *big.Rat) al.Inputs {
	return al.Inputs{"numerator": q.Num().String(), "denominator": q.Denom().String()}
}
func operationalFiniteQueue(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["windows"].([]any)
	if len(rows) > 512 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		dt, a := r["duration"].(int64)
		n, b := r["completed"].(int64)
		area, c := r["observed_area"].(int64)
		full, d := r["completed_full_sojourn"].(int64)
		pre, e := r["completed_before_window"].(int64)
		ends, f := r["unfinished_in_window"].(int64)
		if len(r) != 6 || !a || !b || !c || !d || !e || !f || dt <= 0 || n < 0 || area < 0 || full < 0 || pre < 0 || pre > full || ends < 0 || n == 0 && full != 0 {
			return bad()
		}
		expected := new(big.Int).Add(opBoundI(full-pre), opBoundI(ends))
		delta := new(big.Int).Sub(opBoundI(area), expected)
		var mean any
		if n > 0 {
			mean = opBoundR(big.NewRat(full, n))
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "ledger_area_decimal": expected.String(), "observed_minus_ledger_decimal": delta.String(),
			"matches": delta.Sign() == 0, "average_occupancy": opBoundR(big.NewRat(area, dt)), "completion_rate": opBoundR(big.NewRat(n, dt)), "completed_mean_sojourn": mean})
	}
	return out, nil
}
func operationalPadding(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["batches"].([]any)
	align := in["alignment"].(int64)
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	if align <= 0 {
		return bad()
	}
	out := []any{}
	size := 0
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		lengths, ok := r["lengths"].([]any)
		if len(r) != 1 || !ok || len(lengths) == 0 {
			return bad()
		}
		size += len(lengths)
		if size > 4096 {
			return nil, al.Reject(al.Limit)
		}
		var maxLen int64
		actual := new(big.Int)
		for _, raw := range lengths {
			n, ok := raw.(int64)
			if !ok || n < 0 {
				return bad()
			}
			if n > maxLen {
				maxLen = n
			}
			actual.Add(actual, opBoundI(n))
		}
		width := new(big.Int).Quo(new(big.Int).Add(opBoundI(maxLen), opBoundI(align-1)), opBoundI(align))
		width.Mul(width, opBoundI(align))
		allocated := new(big.Int).Mul(width, opBoundI(int64(len(lengths))))
		var utilization any
		if allocated.Sign() != 0 {
			utilization = opBoundR(new(big.Rat).SetFrac(actual, allocated))
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "padded_width_decimal": width.String(), "payload_slots_decimal": actual.String(), "allocated_slots_decimal": allocated.String(),
			"padding_slots_decimal": new(big.Int).Sub(allocated, actual).String(), "utilization": utilization})
	}
	return out, nil
}
func operationalFrechet(ctx context.Context, in al.Inputs) (any, error) {
	values := in["marginal_basis_points"].([]any)
	if len(values) > 512 {
		return nil, al.Reject(al.Limit)
	}
	if len(values) == 0 {
		return bad()
	}
	var sum, maxValue int64
	minValue := int64(10000)
	for _, raw := range values {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, ok := raw.(int64)
		if !ok || n < 0 || n > 10000 {
			return bad()
		}
		sum += n
		if n < minValue {
			minValue = n
		}
		if n > maxValue {
			maxValue = n
		}
	}
	return al.Inputs{"union_min_basis_points": maxValue, "union_max_basis_points": min(sum, 10000),
		"intersection_min_basis_points": max(0, sum-(int64(len(values))-1)*10000), "intersection_max_basis_points": minValue}, nil
}
func operationalCorners(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["terms"].([]any)
	if len(rows) > 512 {
		return nil, al.Reject(al.Limit)
	}
	lo, hi := new(big.Int), new(big.Int)
	lower, upper := []any{}, []any{}
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		c, a := r["coefficient"].(int64)
		l, b := r["lower"].(int64)
		h, d := r["upper"].(int64)
		if len(r) != 3 || !a || !b || !d || h < l {
			return bad()
		}
		x, y := l, h
		if c < 0 {
			x, y = h, l
		} else if c == 0 {
			y = l
		}
		lo.Add(lo, new(big.Int).Mul(opBoundI(c), opBoundI(x)))
		hi.Add(hi, new(big.Int).Mul(opBoundI(c), opBoundI(y)))
		lower = append(lower, x)
		upper = append(upper, y)
	}
	return al.Inputs{"minimum_decimal": lo.String(), "maximum_decimal": hi.String(), "minimizing_corner": lower, "maximizing_corner": upper}, nil
}
func operationalTopK(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	k := in["k"].(int64)
	if len(rows) > 512 {
		return nil, al.Reject(al.Limit)
	}
	if k < 0 || k > int64(len(rows)) {
		return bad()
	}
	type row struct {
		score  int64
		target bool
	}
	scores := []row{}
	for _, v := range rows {
		r := v.(al.Inputs)
		s, a := r["score"].(int64)
		t, b := r["target"].(bool)
		if len(r) != 2 || !a || !b {
			return bad()
		}
		scores = append(scores, row{s, t})
	}
	if k == 0 {
		return al.Inputs{"cutoff_score": nil, "strictly_above_target": int64(0), "boundary_size": int64(0), "boundary_target": int64(0), "boundary_slots": int64(0), "minimum_target": int64(0), "maximum_target": int64(0), "uniform_tie_expected_target": opBoundR(big.NewRat(0, 1))}, nil
	}
	slices.SortFunc(scores, func(a, b row) int {
		if a.score > b.score {
			return -1
		}
		if a.score < b.score {
			return 1
		}
		return 0
	})
	cutoff := scores[k-1].score
	var above, aboveTarget, boundary, target int64
	for _, v := range scores {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if v.score > cutoff {
			above++
			if v.target {
				aboveTarget++
			}
		} else if v.score == cutoff {
			boundary++
			if v.target {
				target++
			}
		}
	}
	slots := k - above
	return al.Inputs{"cutoff_score": cutoff, "strictly_above_target": aboveTarget, "boundary_size": boundary, "boundary_target": target, "boundary_slots": slots,
		"minimum_target": aboveTarget + max(0, slots-(boundary-target)), "maximum_target": aboveTarget + min(slots, target),
		"uniform_tie_expected_target": opBoundR(big.NewRat(aboveTarget*boundary+slots*target, boundary))}, nil
}
func operationalCrossover(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	if len(rows) > 512 {
		return nil, al.Reject(al.Limit)
	}
	ab, ba := new(big.Int), new(big.Int)
	var nab, nba int64
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		sequence, a := r["sequence"].(string)
		p1, b := r["period_1"].(int64)
		p2, c := r["period_2"].(int64)
		if len(r) != 3 || !a || !b || !c {
			return bad()
		}
		d := new(big.Int).Sub(opBoundI(p2), opBoundI(p1))
		switch sequence {
		case "AB":
			ab.Add(ab, d)
			nab++
		case "BA":
			ba.Add(ba, d)
			nba++
		default:
			return bad()
		}
	}
	if nab == 0 || nba == 0 {
		return bad()
	}
	a, b := new(big.Rat).SetFrac(ab, opBoundI(nab)), new(big.Rat).SetFrac(ba, opBoundI(nba))
	return al.Inputs{"ab_count": nab, "ba_count": nba, "ab_mean_change": opBoundR(a), "ba_mean_change": opBoundR(b),
		"b_minus_a":        opBoundR(new(big.Rat).Quo(new(big.Rat).Sub(a, b), big.NewRat(2, 1))),
		"period_2_minus_1": opBoundR(new(big.Rat).Quo(new(big.Rat).Add(a, b), big.NewRat(2, 1)))}, nil
}

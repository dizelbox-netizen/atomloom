package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"math/bits"
	"slices"
	"strconv"
)

func registerRobustOperationsEvidence(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		kind  al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"metrics.circular_transport_cost_int", al.Ports{"rows": al.Records, "period": al.Int}, al.Object, robustCircular},
		{"metrics.importance_weight_support_exact", al.Ports{"weights": al.Array}, al.Object, robustWeights},
		{"metrics.paired_binary_contrast_bounds", al.Ports{"pairs": al.Records}, al.Object, robustPaired},
		{"metrics.minimal_failure_witness_sets", al.Ports{"sets": al.Array}, al.Records, robustFailureSets},
		{"metrics.bounded_single_wrap_counter_delta", al.Ports{"width": al.Int, "rows": al.Records, "max_increment": al.String}, al.Records, robustWrap},
		{"metrics.audit_two_anchor_clock_residuals_int", al.Ports{"anchors": al.Records, "samples": al.Records}, al.Records, robustClock},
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
func robustOpsInt(n int64) *big.Int { return big.NewInt(n) }
func robustOpsRat(q *big.Rat) al.Inputs {
	return al.Inputs{"numerator": q.Num().String(), "denominator": q.Denom().String()}
}
func robustCircular(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	period := in["period"].(int64)
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	if period <= 0 || len(rows) == 0 {
		return bad()
	}
	type arc struct {
		position, length int64
		balance          *big.Int
	}
	arcs := []arc{}
	left, right, balance := new(big.Int), new(big.Int), new(big.Int)
	var last int64 = -1
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		p, a := r["position"].(int64)
		l, b := r["left"].(int64)
		rr, c := r["right"].(int64)
		if len(r) != 3 || !a || !b || !c || p <= last || p >= period || l < 0 || rr < 0 {
			return bad()
		}
		if len(arcs) > 0 {
			arcs[len(arcs)-1].length = p - last
		}
		left.Add(left, robustOpsInt(l))
		right.Add(right, robustOpsInt(rr))
		balance.Add(balance, new(big.Int).Sub(robustOpsInt(l), robustOpsInt(rr)))
		arcs = append(arcs, arc{position: p, balance: new(big.Int).Set(balance)})
		last = p
	}
	if left.Sign() == 0 || left.Cmp(right) != 0 {
		return bad()
	}
	arcs[len(arcs)-1].length = period - last + arcs[0].position
	slices.SortFunc(arcs, func(a, b arc) int { return a.balance.Cmp(b.balance) })
	var traversed int64
	median := new(big.Int)
	for _, a := range arcs {
		traversed += a.length
		if traversed >= period/2+period%2 {
			median = a.balance
			break
		}
	}
	cost := new(big.Int)
	for _, a := range arcs {
		d := new(big.Int).Sub(a.balance, median)
		d.Abs(d)
		d.Mul(d, robustOpsInt(a.length))
		cost.Add(cost, d)
	}
	return al.Inputs{"mass_decimal": left.String(), "transport_cost_decimal": cost.String(), "mean_distance": robustOpsRat(new(big.Rat).SetFrac(cost, left))}, nil
}
func robustWeights(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["weights"].([]any)
	if len(rows) > 512 {
		return nil, al.Reject(al.Limit)
	}
	if len(rows) == 0 {
		return bad()
	}
	sum, squares := new(big.Int), new(big.Int)
	var m, n int64
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		w, ok := v.(int64)
		if !ok || w < 0 {
			return bad()
		}
		if w > 0 {
			n++
		}
		if w > m {
			m = w
		}
		sum.Add(sum, robustOpsInt(w))
		squares.Add(squares, new(big.Int).Mul(robustOpsInt(w), robustOpsInt(w)))
	}
	var ess, share any
	if n > 0 {
		ess = robustOpsRat(new(big.Rat).SetFrac(new(big.Int).Mul(sum, sum), squares))
		share = robustOpsRat(new(big.Rat).SetFrac(robustOpsInt(m), sum))
	}
	return al.Inputs{"nonzero": n, "weight_total_decimal": sum.String(), "effective_size": ess, "largest_weight_share": share}, nil
}
func robustPaired(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["pairs"].([]any)
	if len(rows) > 512 {
		return nil, al.Reject(al.Limit)
	}
	if len(rows) == 0 {
		return bad()
	}
	var lo, hi, complete int64
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		left, l := r["left"]
		right, rr := r["right"]
		a, aok := left.(bool)
		b, bok := right.(bool)
		if len(r) != 2 || !l || !rr || left != nil && !aok || right != nil && !bok {
			return bad()
		}
		if aok && bok {
			complete++
		}
		if b {
			lo++
			hi++
		} else if right == nil {
			hi++
		}
		if a {
			lo--
			hi--
		} else if left == nil {
			lo--
		}
	}
	n := int64(len(rows))
	return al.Inputs{"pairs": n, "complete_pairs": complete, "minimum_difference": robustOpsRat(big.NewRat(lo, n)), "maximum_difference": robustOpsRat(big.NewRat(hi, n))}, nil
}
func robustFailureSets(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["sets"].([]any)
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	masks := []uint64{}
	for _, raw := range rows {
		row, ok := raw.([]any)
		if !ok || len(row) == 0 || len(row) > 64 {
			return bad()
		}
		var mask uint64
		for _, v := range row {
			n, ok := v.(int64)
			if !ok || n < 0 || n >= 64 {
				return bad()
			}
			bit := uint64(1) << n
			if mask&bit != 0 {
				return bad()
			}
			mask |= bit
		}
		masks = append(masks, mask)
	}
	out := []any{}
	for i, a := range masks {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		minimal := true
		for j, b := range masks {
			if (a != b && a&b == b) || (a == b && j < i) {
				minimal = false
				break
			}
		}
		if minimal {
			members := []any{}
			for m := a; m != 0; m &= m - 1 {
				members = append(members, int64(bits.TrailingZeros64(m)))
			}
			out = append(out, al.Inputs{"input_ordinal": int64(i), "members": members})
		}
	}
	return out, nil
}
func robustU64(v any) (uint64, bool) {
	s, ok := v.(string)
	if !ok || len(s) > 20 {
		return 0, false
	}
	n, e := strconv.ParseUint(s, 10, 64)
	return n, e == nil && strconv.FormatUint(n, 10) == s
}
func robustWrap(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	width := in["width"].(int64)
	bound, ok := robustU64(in["max_increment"])
	if len(rows) > 512 {
		return nil, al.Reject(al.Limit)
	}
	if width < 1 || width > 64 || !ok {
		return bad()
	}
	mask := ^uint64(0) >> (64 - width)
	if bound > mask {
		return bad()
	}
	out := []any{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		before, a := robustU64(r["before"])
		after, b := robustU64(r["after"])
		if len(r) != 2 || !a || !b || before > mask || after > mask {
			return bad()
		}
		delta := (after - before) & mask
		if delta > bound {
			return bad()
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "delta_decimal": strconv.FormatUint(delta, 10), "wrapped": after < before})
	}
	return out, nil
}
func robustClock(ctx context.Context, in al.Inputs) (any, error) {
	anchors, samples := in["anchors"].([]any), in["samples"].([]any)
	if len(samples) > 512 {
		return nil, al.Reject(al.Limit)
	}
	if len(anchors) != 2 {
		return bad()
	}
	read := func(v any) (int64, int64, bool) {
		r := v.(al.Inputs)
		a, ok := r["local"].(int64)
		b, yes := r["reference"].(int64)
		return a, b, len(r) == 2 && ok && yes
	}
	x0, y0, a := read(anchors[0])
	x1, y1, b := read(anchors[1])
	if !a || !b || x1 <= x0 || y1 <= y0 {
		return bad()
	}
	dx := new(big.Int).Sub(robustOpsInt(x1), robustOpsInt(x0))
	dy := new(big.Int).Sub(robustOpsInt(y1), robustOpsInt(y0))
	slope := new(big.Rat).SetFrac(dy, dx)
	out := []any{}
	for i, v := range samples {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x, y, ok := read(v)
		if !ok || x < x0 || x > x1 {
			return bad()
		}
		span := new(big.Rat).SetInt(new(big.Int).Sub(robustOpsInt(x), robustOpsInt(x0)))
		expected := new(big.Rat).Add(big.NewRat(y0, 1), new(big.Rat).Mul(span, slope))
		residual := new(big.Rat).Sub(big.NewRat(y, 1), expected)
		out = append(out, al.Inputs{"ordinal": int64(i), "expected_reference": robustOpsRat(expected), "observed_minus_expected": robustOpsRat(residual)})
	}
	return out, nil
}

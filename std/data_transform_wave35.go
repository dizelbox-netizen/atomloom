package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerDataTransformWave35(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.reconcile_numeric_bounds_by_key_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: reconcileNumericBoundsByKey},
		{Descriptor: al.Spec{Name: "records.classify_interval_thresholds_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "thresholds": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: classifyIntervalThresholds},
		{Descriptor: al.Spec{Name: "records.group_interval_rank_bounds_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: groupIntervalRankBounds},
		{Descriptor: al.Spec{Name: "records.group_interval_dominance_pairs_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: groupIntervalDominancePairs},
		{Descriptor: al.Spec{Name: "records.multiply_interval_bounds_int", Version: "1.0.0", Inputs: al.Ports{"pairs": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: multiplyIntervalBounds},
		{Descriptor: al.Spec{Name: "records.divide_interval_bounds_int", Version: "1.0.0", Inputs: al.Ports{"pairs": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: divideIntervalBounds},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave35Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}

type wave35Bound struct {
	key    string
	lo, hi int64
}

func wave35Read(ctx context.Context, v any) ([]wave35Bound, error) {
	rows, e := wave12Rows(v)
	if e != nil {
		return nil, e
	}
	out := make([]wave35Bound, 0, len(rows))
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := raw.(al.Inputs)
		key, e := wave12Text(row["key"])
		if e != nil {
			return nil, e
		}
		lo, ok := row["lower"].(int64)
		hi, ok2 := row["upper"].(int64)
		if len(row) != 3 || !ok || !ok2 || lo > hi {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, wave35Bound{key, lo, hi})
	}
	return out, nil
}
func reconcileNumericBoundsByKey(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave35Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave35Read(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	type group struct {
		count                int64
		lo, hi, minLo, maxHi int64
	}
	groups := map[string]group{}
	keys := make([]string, 0)
	for _, row := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		g, ok := groups[row.key]
		if !ok {
			keys = append(keys, row.key)
			g = group{0, row.lo, row.hi, row.lo, row.hi}
		}
		g.count++
		g.lo = max(g.lo, row.lo)
		g.hi = min(g.hi, row.hi)
		g.minLo = min(g.minLo, row.lo)
		g.maxHi = max(g.maxHi, row.hi)
		groups[row.key] = g
	}
	out := make([]any, 0, len(keys))
	for _, k := range keys {
		g := groups[k]
		var intersection any
		status := "conflict"
		if g.lo <= g.hi {
			intersection = al.Inputs{"lower": g.lo, "upper": g.hi}
			status = "consistent"
		}
		out = append(out, al.Inputs{"key": k, "count": g.count, "status": status, "intersection": intersection, "largest_lower": g.lo, "smallest_upper": g.hi, "envelope": al.Inputs{"lower": g.minLo, "upper": g.maxHi}})
	}
	return wave12Finish(ctx, out)
}
func classifyIntervalThresholds(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave35Start(ctx, in, 2); e != nil {
		return nil, e
	}
	rows, e := wave35Read(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	raw, ok := in["thresholds"].([]any)
	if !ok || len(raw) > 64 {
		return nil, al.Reject(al.Invalid)
	}
	edges := make([]int64, 0, len(raw))
	for _, v := range raw {
		x, ok := v.(int64)
		if !ok || len(edges) > 0 && x <= edges[len(edges)-1] {
			return nil, al.Reject(al.Invalid)
		}
		edges = append(edges, x)
	}
	out := make([]any, 0, len(rows))
	for i, r := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		first := sort.Search(len(edges), func(j int) bool { return edges[j] > r.lo })
		last := sort.Search(len(edges), func(j int) bool { return edges[j] > r.hi })
		out = append(out, al.Inputs{"ordinal": int64(i), "key": r.key, "first_bin": int64(first), "last_bin": int64(last), "definite": first == last})
	}
	return wave12Finish(ctx, out)
}
func wave35Rel(ctx context.Context, in al.Inputs, rank bool) (any, error) {
	if e := wave35Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave35Read(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	groups := map[string][]int{}
	for i, r := range rows {
		groups[r.key] = append(groups[r.key], i)
	}
	work := 0
	for _, is := range groups {
		work += len(is) * len(is)
		if work > 1048576 {
			return nil, al.Reject(al.Limit)
		}
	}
	out := make([]any, 0)
	for i, r := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		best, worst := int64(1), int64(1)
		for _, j := range groups[r.key] {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if j == i {
				continue
			}
			s := rows[j]
			if rank {
				if s.lo > r.hi {
					best++
				}
				if s.hi > r.lo {
					worst++
				}
				continue
			}
			if r.hi <= s.lo {
				continue
			}
			if len(out) >= 4096 {
				return nil, al.Reject(al.Limit)
			}
			out = append(out, al.Inputs{"key": r.key, "left_ordinal": int64(i), "right_ordinal": int64(j), "definite": r.lo > s.hi})
		}
		if rank {
			out = append(out, al.Inputs{"key": r.key, "ordinal": int64(i), "best_rank": best, "worst_rank": worst})
		}
	}
	return wave12Finish(ctx, out)
}
func groupIntervalRankBounds(ctx context.Context, in al.Inputs) (any, error) {
	return wave35Rel(ctx, in, true)
}
func groupIntervalDominancePairs(ctx context.Context, in al.Inputs) (any, error) {
	return wave35Rel(ctx, in, false)
}
func wave35Rat(v *big.Rat) al.Inputs {
	return al.Inputs{"numerator": v.Num().String(), "denominator": v.Denom().String()}
}
func wave35Arithmetic(ctx context.Context, in al.Inputs, divide bool) (any, error) {
	if e := wave35Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["pairs"])
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		a, ok := r["left_lower"].(int64)
		b, ok2 := r["left_upper"].(int64)
		c, ok3 := r["right_lower"].(int64)
		d, ok4 := r["right_upper"].(int64)
		if len(r) != 4 || !ok || !ok2 || !ok3 || !ok4 || a > b || c > d || divide && c <= 0 && d >= 0 {
			return nil, al.Reject(al.Invalid)
		}
		var lo, hi *big.Rat
		for _, x := range []int64{a, b} {
			for _, y := range []int64{c, d} {
				var v *big.Rat
				if divide {
					v = new(big.Rat).SetFrac(big.NewInt(x), big.NewInt(y))
				} else {
					v = new(big.Rat).SetInt(new(big.Int).Mul(big.NewInt(x), big.NewInt(y)))
				}
				if lo == nil || v.Cmp(lo) < 0 {
					lo = v
				}
				if hi == nil || v.Cmp(hi) > 0 {
					hi = v
				}
			}
		}
		var lower, upper any
		if divide {
			lower, upper = wave35Rat(lo), wave35Rat(hi)
		} else {
			lower, upper = lo.Num().String(), hi.Num().String()
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "lower": lower, "upper": upper})
	}
	return wave12Finish(ctx, out)
}
func multiplyIntervalBounds(ctx context.Context, in al.Inputs) (any, error) {
	return wave35Arithmetic(ctx, in, false)
}
func divideIntervalBounds(ctx context.Context, in al.Inputs) (any, error) {
	return wave35Arithmetic(ctx, in, true)
}

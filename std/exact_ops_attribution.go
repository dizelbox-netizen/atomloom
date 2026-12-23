package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
)

func registerExactOpsAttribution(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		kind  al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"metrics.replay_lru_cache", al.Ports{"accesses": al.Array, "capacity": al.Int}, al.Records, opsReplayLRU},
		{"metrics.offline_optimal_cache_misses", al.Ports{"accesses": al.Array, "capacity": al.Int}, al.Object, opsOfflineCache},
		{"metrics.replay_capacity_leases_int", al.Ports{"events": al.Records, "capacity": al.Int}, al.Records, opsLeaseReplay},
		{"metrics.decompose_rate_shift_share_int", al.Ports{"strata": al.Records}, al.Object, opsShiftShare},
		{"metrics.best_mean_split_sse_int", al.Ports{"samples": al.Array, "minimum_side": al.Int}, al.Object, opsBestSplit},
		{"metrics.bracket_equal_error_threshold_int", al.Ports{"points": al.Records, "positives": al.Int, "negatives": al.Int}, al.Object, opsEqualError},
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
func attrI(n int64) *big.Int { return big.NewInt(n) }
func attrRat(q *big.Rat) al.Inputs {
	return al.Inputs{"numerator": q.Num().String(), "denominator": q.Denom().String()}
}
func attrID(raw any) (string, bool) {
	s, ok := raw.(string)
	if !ok || len(s) == 0 || len(s) > 64 {
		return "", false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return "", false
		}
	}
	return s, true
}
func opsCacheInput(in al.Inputs) ([]string, int, error) {
	rows := in["accesses"].([]any)
	cap := in["capacity"].(int64)
	if len(rows) > 512 {
		return nil, 0, al.Reject(al.Limit)
	}
	if cap < 0 || cap > 128 {
		return nil, 0, al.Reject(al.Invalid)
	}
	keys := make([]string, 0, len(rows))
	for _, v := range rows {
		k, ok := attrID(v)
		if !ok {
			return nil, 0, al.Reject(al.Invalid)
		}
		keys = append(keys, k)
	}
	return keys, int(cap), nil
}
func opsReplayLRU(ctx context.Context, in al.Inputs) (any, error) {
	keys, cap, e := opsCacheInput(in)
	if e != nil {
		return nil, e
	}
	last := map[string]int{}
	out := []any{}
	for i, k := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		_, hit := last[k]
		var evicted any
		if cap > 0 {
			if !hit && len(last) == cap {
				old, at := "", i
				for name, seen := range last {
					if seen < at {
						old, at = name, seen
					}
				}
				delete(last, old)
				evicted = int64(at)
			}
			last[k] = i
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "hit": hit, "evicted_last_access_ordinal": evicted})
	}
	return out, nil
}
func opsOfflineCache(ctx context.Context, in al.Inputs) (any, error) {
	keys, cap, e := opsCacheInput(in)
	if e != nil {
		return nil, e
	}
	next := make([]int, len(keys))
	last := map[string]int{}
	for i := len(keys) - 1; i >= 0; i-- {
		n, ok := last[keys[i]]
		if !ok {
			n = len(keys)
		}
		next[i] = n
		last[keys[i]] = i
	}
	resident := map[string]int{}
	var misses int64
	for i, k := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if _, hit := resident[k]; !hit {
			misses++
			if cap == 0 {
				continue
			}
			if len(resident) == cap {
				old, far := "", -1
				for name, n := range resident {
					if n > far || n == far && name < old {
						old, far = name, n
					}
				}
				delete(resident, old)
			}
		}
		resident[k] = next[i]
	}
	return al.Inputs{"accesses": int64(len(keys)), "minimum_misses": misses}, nil
}
func opsLeaseReplay(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["events"].([]any)
	capacity := in["capacity"].(int64)
	if len(rows) > 512 {
		return nil, al.Reject(al.Limit)
	}
	if capacity < 0 {
		return bad()
	}
	active := map[string]int64{}
	seen := map[string]bool{}
	used := int64(0)
	out := []any{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		key, ok := attrID(r["id"])
		kind, k := r["kind"].(string)
		if !ok || !k {
			return bad()
		}
		switch kind {
		case "acquire":
			n, ok := r["units"].(int64)
			if len(r) != 3 || !ok || n <= 0 || seen[key] {
				return bad()
			}
			seen[key] = true
			admit := n <= capacity-used
			if admit {
				used += n
				active[key] = n
			}
			out = append(out, al.Inputs{"ordinal": int64(i), "status": map[bool]string{true: "admitted", false: "refused_capacity"}[admit], "used_units": used})
		case "release":
			n, ok := active[key]
			if len(r) != 2 || !ok {
				return bad()
			}
			used -= n
			delete(active, key)
			out = append(out, al.Inputs{"ordinal": int64(i), "status": "released", "used_units": used})
		default:
			return bad()
		}
	}
	return out, nil
}
func opsShiftShare(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["strata"].([]any)
	if len(rows) > 32 {
		return nil, al.Reject(al.Limit)
	}
	if len(rows) == 0 {
		return bad()
	}
	type stratum struct{ n0, k0, n1, k1 int64 }
	s := []stratum{}
	t0, t1, k0, k1 := new(big.Int), new(big.Int), new(big.Int), new(big.Int)
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		a, aok := r["before_total"].(int64)
		b, bok := r["before_success"].(int64)
		c, cok := r["after_total"].(int64)
		d, dok := r["after_success"].(int64)
		if len(r) != 4 || !aok || !bok || !cok || !dok || a <= 0 || c <= 0 || b < 0 || b > a || d < 0 || d > c {
			return bad()
		}
		s = append(s, stratum{a, b, c, d})
		t0.Add(t0, attrI(a))
		t1.Add(t1, attrI(c))
		k0.Add(k0, attrI(b))
		k1.Add(k1, attrI(d))
	}
	mix, within := new(big.Rat), new(big.Rat)
	for _, x := range s {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		w0, w1 := new(big.Rat).SetFrac(attrI(x.n0), t0), new(big.Rat).SetFrac(attrI(x.n1), t1)
		r0, r1 := big.NewRat(x.k0, x.n0), big.NewRat(x.k1, x.n1)
		mix.Add(mix, new(big.Rat).Mul(new(big.Rat).Sub(w1, w0), r0))
		within.Add(within, new(big.Rat).Mul(w1, new(big.Rat).Sub(r1, r0)))
	}
	b, a := new(big.Rat).SetFrac(k0, t0), new(big.Rat).SetFrac(k1, t1)
	return al.Inputs{"before": attrRat(b), "after": attrRat(a), "mix_shift": attrRat(mix), "within_shift": attrRat(within), "total_shift": attrRat(new(big.Rat).Sub(a, b))}, nil
}
func opsBestSplit(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["samples"].([]any)
	min := in["minimum_side"].(int64)
	if len(rows) > 512 {
		return nil, al.Reject(al.Limit)
	}
	if min < 1 || min > int64(len(rows))/2 {
		return bad()
	}
	p := []*big.Int{new(big.Int)}
	for _, v := range rows {
		n, ok := v.(int64)
		if !ok {
			return bad()
		}
		p = append(p, new(big.Int).Add(p[len(p)-1], attrI(n)))
	}
	best := new(big.Rat)
	var picked any
	size := int64(len(rows))
	for i := min; i <= size-min; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		left, right := p[i], new(big.Int).Sub(p[size], p[i])
		a := new(big.Int).Sub(new(big.Int).Mul(left, attrI(size-i)), new(big.Int).Mul(right, attrI(i)))
		gain := new(big.Rat).SetFrac(new(big.Int).Mul(a, a), attrI(size*i*(size-i)))
		if gain.Cmp(best) > 0 {
			best = gain
			picked = i
		}
	}
	return al.Inputs{"split": picked, "sse_gain": attrRat(best)}, nil
}
func opsEqualError(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["points"].([]any)
	p, n := in["positives"].(int64), in["negatives"].(int64)
	if len(rows) > 512 {
		return nil, al.Reject(al.Limit)
	}
	if p <= 0 || n <= 0 || len(rows) == 0 {
		return bad()
	}
	var previousThreshold, previousFP, previousFN int64
	var previousSign int
	var exact, bracket any
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		t, a := r["threshold"].(int64)
		fp, b := r["false_positive"].(int64)
		fn, c := r["false_negative"].(int64)
		if len(r) != 3 || !a || !b || !c || fp < 0 || fn < 0 || fp > n || fn > p || i > 0 && (t <= previousThreshold || fp > previousFP || fn < previousFN) {
			return bad()
		}
		sign := new(big.Int).Sub(new(big.Int).Mul(attrI(fp), attrI(p)), new(big.Int).Mul(attrI(fn), attrI(n))).Sign()
		if sign == 0 && exact == nil {
			exact = al.Inputs{"ordinal": int64(i), "threshold": t, "error_rate": attrRat(big.NewRat(fp, n))}
		}
		if i > 0 && previousSign > 0 && sign < 0 {
			bracket = al.Inputs{"lower_ordinal": int64(i - 1), "upper_ordinal": int64(i), "lower_threshold": previousThreshold, "upper_threshold": t}
		}
		previousThreshold, previousFP, previousFN, previousSign = t, fp, fn, sign
	}
	return al.Inputs{"exact": exact, "bracket": bracket, "points": int64(len(rows))}, nil
}

package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
)

func registerExactWorkPlanning(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		kind  al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.minimum_weighted_tardiness_int", al.Ports{"jobs": al.Records}, al.Object, workTardiness},
		{"optimization.preemptive_deadline_feasibility_int", al.Ports{"jobs": al.Records}, al.Object, workEDF},
		{"optimization.permutation_minimum_swaps_int", al.Ports{"order": al.Array}, al.Records, workSwaps},
		{"metrics.reference_reuse_distance_int", al.Ports{"references": al.Array}, al.Records, workReuse},
		{"optimization.capped_integer_max_min_shares_int", al.Ports{"demands": al.Array, "budget": al.Int}, al.Records, workShares},
		{"optimization.minimum_adjacent_merge_cost_int", al.Ports{"weights": al.Array}, al.Object, workMerges},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.ports, Output: op.kind, Effect: al.Pure},
			Apply: func(ctx context.Context, in al.Inputs) (any, error) {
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
func workTardiness(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["jobs"].([]any)
	if len(raw) > 14 {
		return nil, al.Reject(al.Limit)
	}
	type job struct{ duration, due, weight int64 }
	jobs := []job{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return bad()
		}
		p, a := r["duration"].(int64)
		d, b := r["due"].(int64)
		w, c := r["weight"].(int64)
		if !a || !b || !c || p <= 0 || d < 0 || w < 0 {
			return bad()
		}
		jobs = append(jobs, job{p, d, w})
	}
	n := 1 << len(jobs)
	elapsed := make([]big.Int, n)
	for mask := 1; mask < n; mask++ {
		for i, j := range jobs {
			if mask&(1<<i) != 0 {
				elapsed[mask].Add(&elapsed[mask^(1<<i)], big.NewInt(j.duration))
				break
			}
		}
	}
	cost := make([]big.Int, n)
	next := make([]int, n)
	for mask := n - 2; mask >= 0; mask-- {
		if mask%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		first := true
		for i, j := range jobs {
			if mask&(1<<i) != 0 {
				continue
			}
			child := mask | (1 << i)
			var term big.Int
			term.Sub(&elapsed[child], big.NewInt(j.due))
			if term.Sign() > 0 {
				term.Mul(&term, big.NewInt(j.weight))
			} else {
				term.SetInt64(0)
			}
			term.Add(&term, &cost[child])
			if first || term.Cmp(&cost[mask]) < 0 {
				cost[mask].Set(&term)
				next[mask] = i
				first = false
			}
		}
	}
	order := []any{}
	for mask := 0; mask < n-1; {
		i := next[mask]
		order = append(order, int64(i))
		mask |= 1 << i
	}
	return al.Inputs{"cost_decimal": cost[0].String(), "order": order}, nil
}
func workEDF(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["jobs"].([]any)
	if len(raw) > 128 {
		return nil, al.Reject(al.Limit)
	}
	type job struct{ release, deadline, left int64 }
	jobs := []job{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return bad()
		}
		s, a := r["release"].(int64)
		d, b := r["deadline"].(int64)
		p, c := r["duration"].(int64)
		if !a || !b || !c || s >= d || p <= 0 {
			return bad()
		}
		jobs = append(jobs, job{s, d, p})
	}
	parts := []any{}
	var t int64
	if len(jobs) > 0 {
		t = jobs[0].release
		for _, j := range jobs {
			if j.release < t {
				t = j.release
			}
		}
	}
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		best := -1
		var later int64
		hasLater := false
		for i, j := range jobs {
			if j.left == 0 {
				continue
			}
			if j.release > t {
				if !hasLater || j.release < later {
					later = j.release
					hasLater = true
				}
				continue
			}
			if best < 0 || j.deadline < jobs[best].deadline {
				best = i
			}
		}
		if best < 0 {
			if !hasLater {
				break
			}
			t = later
			continue
		}
		j := &jobs[best]
		if t >= j.deadline {
			return al.Inputs{"feasible": false, "segments": nil}, nil
		}
		end := j.deadline
		if hasLater && later < end {
			end = later
		}
		var span big.Int
		span.Sub(big.NewInt(end), big.NewInt(t))
		if span.Cmp(big.NewInt(j.left)) >= 0 {
			end = t + j.left
			j.left = 0
		} else {
			j.left -= span.Int64()
		}
		if len(parts) > 0 {
			last := parts[len(parts)-1].(al.Inputs)
			if last["job"] == int64(best) && last["end"] == t {
				last["end"] = end
			} else {
				parts = append(parts, al.Inputs{"job": int64(best), "start": t, "end": end})
			}
		} else {
			parts = append(parts, al.Inputs{"job": int64(best), "start": t, "end": end})
		}
		t = end
	}
	return al.Inputs{"feasible": true, "segments": parts}, nil
}
func workInts(raw []any, cap int, positive bool) ([]int64, error) {
	if len(raw) > cap {
		return nil, al.Reject(al.Limit)
	}
	out := make([]int64, len(raw))
	for i, v := range raw {
		n, ok := v.(int64)
		if !ok || positive && n <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = n
	}
	return out, nil
}
func workSwaps(ctx context.Context, in al.Inputs) (any, error) {
	a, e := workInts(in["order"].([]any), 1024, false)
	if e != nil {
		return nil, e
	}
	pos := make([]int, len(a))
	seen := make([]bool, len(a))
	for i, v := range a {
		if v < 0 || v >= int64(len(a)) || seen[v] {
			return bad()
		}
		seen[v] = true
		pos[v] = i
	}
	out := []any{}
	for i, v := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if v == int64(i) {
			continue
		}
		j := pos[i]
		a[i], a[j] = a[j], a[i]
		pos[v] = j
		pos[i] = i
		out = append(out, al.Inputs{"left": int64(i), "right": int64(j)})
	}
	return out, nil
}
func workReuse(ctx context.Context, in al.Inputs) (any, error) {
	a, e := workInts(in["references"].([]any), 2048, false)
	if e != nil {
		return nil, e
	}
	last := map[int64]int{}
	index := make([]int, len(a)+1)
	put := func(i, delta int) {
		for i++; i < len(index); i += i & -i {
			index[i] += delta
		}
	}
	prefix := func(i int) int {
		n := 0
		for i++; i > 0; i -= i & -i {
			n += index[i]
		}
		return n
	}
	out := []any{}
	for i, v := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var d any
		if j, yes := last[v]; yes {
			d = int64(prefix(i) - prefix(j))
			put(j, -1)
		}
		last[v] = i
		put(i, 1)
		out = append(out, al.Inputs{"ordinal": int64(i), "distance": d})
	}
	return out, nil
}
func workShares(ctx context.Context, in al.Inputs) (any, error) {
	a, e := workInts(in["demands"].([]any), 512, false)
	if e != nil {
		return nil, e
	}
	b := in["budget"].(int64)
	if b < 0 {
		return bad()
	}
	for _, v := range a {
		if v < 0 {
			return bad()
		}
	}
	affordable := func(level int64) bool {
		left := b
		for _, v := range a {
			q := min(v, level)
			if q > left {
				return false
			}
			left -= q
		}
		return true
	}
	lo, hi := int64(0), b
	for lo < hi {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		diff := hi - lo
		m := lo + diff/2 + diff%2
		if affordable(m) {
			lo = m
		} else {
			hi = m - 1
		}
	}
	shares := make([]int64, len(a))
	for i, v := range a {
		shares[i] = min(v, lo)
		b -= shares[i]
	}
	out := []any{}
	for i, v := range a {
		if b > 0 && shares[i] < v {
			shares[i]++
			b--
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "allocated": shares[i]})
	}
	return out, nil
}
func workMerges(ctx context.Context, in al.Inputs) (any, error) {
	a, e := workInts(in["weights"].([]any), 64, true)
	if e != nil {
		return nil, e
	}
	n := len(a)
	out := []any{}
	if n < 2 {
		return al.Inputs{"cost_decimal": "0", "merges": out}, nil
	}
	prefix := make([]big.Int, n+1)
	for i, v := range a {
		prefix[i+1].Add(&prefix[i], big.NewInt(v))
	}
	cost := make([][]big.Int, n)
	split := make([][]int, n)
	for i := range a {
		cost[i] = make([]big.Int, n+1)
		split[i] = make([]int, n+1)
	}
	for width := 2; width <= n; width++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for lo := 0; lo+width <= n; lo++ {
			hi := lo + width
			var total big.Int
			total.Sub(&prefix[hi], &prefix[lo])
			for mid := lo + 1; mid < hi; mid++ {
				var c big.Int
				c.Add(&cost[lo][mid], &cost[mid][hi])
				c.Add(&c, &total)
				if mid == lo+1 || c.Cmp(&cost[lo][hi]) < 0 {
					cost[lo][hi].Set(&c)
					split[lo][hi] = mid
				}
			}
		}
	}
	var emit func(int, int)
	emit = func(lo, hi int) {
		if hi-lo < 2 {
			return
		}
		mid := split[lo][hi]
		emit(lo, mid)
		emit(mid, hi)
		out = append(out, al.Inputs{"start": int64(lo), "split": int64(mid), "end": int64(hi)})
	}
	emit(0, n)
	return al.Inputs{"cost_decimal": cost[0][n].String(), "merges": out}, nil
}

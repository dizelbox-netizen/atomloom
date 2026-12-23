package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"slices"
	"sort"
)

func registerExactCombinatorics(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "math.subset_sum_count_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "target": al.Int}, Output: al.String, Effect: al.Pure}, Apply: combinatoricSubsetCount},
		{Descriptor: al.Spec{Name: "math.bounded_composition_count_int", Version: "1.0.0", Inputs: al.Ports{"capacities": al.Array, "target": al.Int}, Output: al.String, Effect: al.Pure}, Apply: combinatoricCompositionCount},
		{Descriptor: al.Spec{Name: "math.combination_rank_int", Version: "1.0.0", Inputs: al.Ports{"population": al.Int, "selected": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: combinatoricRank},
		{Descriptor: al.Spec{Name: "math.combination_unrank_int", Version: "1.0.0", Inputs: al.Ports{"population": al.Int, "choose": al.Int, "rank": al.String}, Output: al.Array, Effect: al.Pure}, Apply: combinatoricUnrank},
		{Descriptor: al.Spec{Name: "optimization.minimum_interval_stabbing_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: combinatoricStabbing},
		{Descriptor: al.Spec{Name: "optimization.minimum_cost_interval_cover_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "start": al.Int, "end": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: combinatoricIntervalCover},
	} {
		if e := r.Register(spec); e != nil {
			return e
		}
	}
	return nil
}
func combinatoricArray(ctx context.Context, raw any, cap int) ([]any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := raw.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func combinatoricInts(ctx context.Context, raw any, cap int) ([]int64, error) {
	a, e := combinatoricArray(ctx, raw, cap)
	if e != nil {
		return nil, e
	}
	x := make([]int64, len(a))
	for i, v := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, ok := v.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		x[i] = n
	}
	return x, nil
}
func combinatoricRow(ctx context.Context, raw any, keys ...string) ([]int64, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := raw.(al.Inputs)
	if !ok || len(a) != len(keys) {
		return nil, al.Reject(al.Invalid)
	}
	v := make([]int64, len(keys))
	for i, k := range keys {
		x, ok := a[k].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		v[i] = x
	}
	return v, nil
}
func combinatoricFinish(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func combinatoricTarget(in al.Inputs) (int, error) {
	n, ok := in["target"].(int64)
	if !ok || n < 0 {
		return 0, al.Reject(al.Invalid)
	}
	if n > 4096 {
		return 0, al.Reject(al.Limit)
	}
	return int(n), nil
}
func combinatoricSubsetCount(ctx context.Context, in al.Inputs) (any, error) {
	x, e := combinatoricInts(ctx, in["samples"], 256)
	if e != nil {
		return nil, e
	}
	t, e := combinatoricTarget(in)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	dp := make([]big.Int, t+1)
	dp[0].SetInt64(1)
	for _, v := range x {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if v < 0 {
			return nil, al.Reject(al.Invalid)
		}
		if v > int64(t) {
			continue
		}
		for j := t; j >= int(v); j-- {
			dp[j].Add(&dp[j], &dp[j-int(v)])
		}
	}
	return combinatoricFinish(ctx, dp[t].String())
}
func combinatoricCompositionCount(ctx context.Context, in al.Inputs) (any, error) {
	x, e := combinatoricInts(ctx, in["capacities"], 128)
	if e != nil {
		return nil, e
	}
	t, e := combinatoricTarget(in)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	dp := make([]big.Int, t+1)
	dp[0].SetInt64(1)
	for _, v := range x {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if v < 0 {
			return nil, al.Reject(al.Invalid)
		}
		w := int(min(v, int64(t)))
		next := make([]big.Int, t+1)
		sum := new(big.Int)
		for j := 0; j <= t; j++ {
			sum.Add(sum, &dp[j])
			if j > w {
				sum.Sub(sum, &dp[j-w-1])
			}
			next[j].Set(sum)
		}
		dp = next
	}
	return combinatoricFinish(ctx, dp[t].String())
}
func combinatoricPopulation(in al.Inputs) (int64, error) {
	n, ok := in["population"].(int64)
	if !ok || n < 0 {
		return 0, al.Reject(al.Invalid)
	}
	if n > 256 {
		return 0, al.Reject(al.Limit)
	}
	return n, nil
}
func combinatoricRank(ctx context.Context, in al.Inputs) (any, error) {
	x, e := combinatoricInts(ctx, in["selected"], 256)
	if e != nil {
		return nil, e
	}
	n, e := combinatoricPopulation(in)
	if e != nil {
		return nil, e
	}
	k := int64(len(x))
	if len(in) != 2 || k > n {
		return nil, al.Reject(al.Invalid)
	}
	rank := new(big.Int)
	prev := int64(-1)
	for i, v := range x {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if v <= prev || v >= n {
			return nil, al.Reject(al.Invalid)
		}
		for j := prev + 1; j < v; j++ {
			rank.Add(rank, new(big.Int).Binomial(n-j-1, k-int64(i)-1))
		}
		prev = v
	}
	return combinatoricFinish(ctx, al.Inputs{"rank": rank.String(), "total": new(big.Int).Binomial(n, k).String(), "choose": k})
}
func combinatoricUnrank(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	n, e := combinatoricPopulation(in)
	if e != nil {
		return nil, e
	}
	k, kok := in["choose"].(int64)
	raw, rok := in["rank"].(string)
	if len(in) != 3 || !kok || !rok || k < 0 || k > n || raw == "" {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 80 {
		return nil, al.Reject(al.Limit)
	}
	if len(raw) > 1 && raw[0] == '0' {
		return nil, al.Reject(al.Invalid)
	}
	for _, c := range raw {
		if c < '0' || c > '9' {
			return nil, al.Reject(al.Invalid)
		}
	}
	rank, ok := new(big.Int).SetString(raw, 10)
	if !ok || rank.Cmp(new(big.Int).Binomial(n, k)) >= 0 {
		return nil, al.Reject(al.Invalid)
	}
	out := []any{}
	next := int64(0)
	for i := int64(0); i < k; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		found := false
		for j := next; j <= n-(k-i); j++ {
			w := new(big.Int).Binomial(n-j-1, k-i-1)
			if rank.Cmp(w) < 0 {
				out = append(out, j)
				next = j + 1
				found = true
				break
			}
			rank.Sub(rank, w)
		}
		if !found {
			return nil, al.Reject(al.Failed)
		}
	}
	return combinatoricFinish(ctx, out)
}

type combinatoricInterval struct {
	start, end, cost int64
	ordinal          int
}

func combinatoricStabbing(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := combinatoricArray(ctx, in["rows"], 4096)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	a := make([]combinatoricInterval, len(raw))
	for i, r := range raw {
		v, e := combinatoricRow(ctx, r, "start", "end")
		if e != nil {
			return nil, e
		}
		if v[0] >= v[1] {
			return nil, al.Reject(al.Invalid)
		}
		a[i] = combinatoricInterval{start: v[0], end: v[1], ordinal: i}
	}
	sort.Slice(a, func(i, j int) bool {
		if a[i].end != a[j].end {
			return a[i].end < a[j].end
		}
		if a[i].start != a[j].start {
			return a[i].start < a[j].start
		}
		return a[i].ordinal < a[j].ordinal
	})
	points := []any{}
	var prior int64
	for _, r := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(points) == 0 || prior < r.start {
			prior = r.end - 1
			points = append(points, prior)
		}
	}
	return combinatoricFinish(ctx, al.Inputs{"count": int64(len(points)), "points": points})
}
func combinatoricIntervalCover(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := combinatoricArray(ctx, in["rows"], 512)
	if e != nil {
		return nil, e
	}
	start, sok := in["start"].(int64)
	end, eok := in["end"].(int64)
	if len(in) != 3 || !sok || !eok || start >= end {
		return nil, al.Reject(al.Invalid)
	}
	a := []combinatoricInterval{}
	ends := []int64{start, end}
	for i, r := range raw {
		v, e := combinatoricRow(ctx, r, "start", "end", "cost")
		if e != nil {
			return nil, e
		}
		if v[0] >= v[1] || v[2] < 0 {
			return nil, al.Reject(al.Invalid)
		}
		l, u := max(start, v[0]), min(end, v[1])
		if l < u {
			a = append(a, combinatoricInterval{l, u, v[2], i})
			ends = append(ends, u)
		}
	}
	slices.Sort(ends)
	ends = slices.Compact(ends)
	cost := make([]*big.Int, len(ends))
	prev, via := make([]int, len(ends)), make([]int, len(ends))
	cost[0] = new(big.Int)
	for i, p := range ends {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if cost[i] == nil {
			continue
		}
		for _, r := range a {
			if r.start > p || r.end <= p {
				continue
			}
			j := sort.Search(len(ends), func(j int) bool { return ends[j] >= r.end })
			v := new(big.Int).Add(cost[i], big.NewInt(r.cost))
			if cost[j] == nil || v.Cmp(cost[j]) < 0 {
				cost[j] = v
				prev[j] = i
				via[j] = r.ordinal
			}
		}
	}
	last := len(ends) - 1
	ord := []any{}
	var total any
	if cost[last] != nil {
		total = cost[last].String()
		for i := last; i > 0; i = prev[i] {
			ord = append(ord, int64(via[i]))
		}
		slices.Reverse(ord)
	}
	return combinatoricFinish(ctx, al.Inputs{"feasible": cost[last] != nil, "total_cost": total, "selected_ordinals": ord})
}

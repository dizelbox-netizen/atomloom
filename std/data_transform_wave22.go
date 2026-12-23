package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"math/big"
	"sort"
)

func registerDataTransformWave22(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.build_group_moment_states_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: buildGroupMomentStates},
		{Descriptor: al.Spec{Name: "records.merge_group_moment_states_int", Version: "1.0.0", Inputs: al.Ports{"states": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: mergeGroupMomentStates},
		{Descriptor: al.Spec{Name: "records.finalize_group_moment_states_int", Version: "1.0.0", Inputs: al.Ports{"states": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: finalizeGroupMomentStates},
		{Descriptor: al.Spec{Name: "records.merge_group_frequency_tables_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: mergeGroupFrequencyTables},
		{Descriptor: al.Spec{Name: "records.assign_cost_balanced_group_shards_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "shard_count": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: assignCostBalancedGroupShards},
		{Descriptor: al.Spec{Name: "records.plan_atomic_group_batches_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "capacity": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: planAtomicGroupBatches},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave22Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}

const wave22CountLimit int64 = 1000000000

type wave22Moment struct {
	k            string
	n, min, max  int64
	sum, squares *big.Int
}

func (s *wave22Moment) wire() al.Inputs {
	return al.Inputs{"key": s.k, "count": s.n, "sum": s.sum.String(), "sum_squares": s.squares.String(), "min": s.min, "max": s.max}
}
func wave22Square(x *big.Int) *big.Int { return new(big.Int).Mul(x, x) }
func wave22Decimal(v any) (*big.Int, bool) {
	s, ok := v.(string)
	if !ok || len(s) == 0 || len(s) > 50 {
		return nil, false
	}
	x, ok := new(big.Int).SetString(s, 10)
	return x, ok && x.String() == s
}
func wave22ParseMoment(raw any) (*wave22Moment, error) {
	r, ok := raw.(al.Inputs)
	if !ok || len(r) != 6 {
		return nil, al.Reject(al.Invalid)
	}
	k, e := wave12Text(r["key"])
	if e != nil {
		return nil, e
	}
	n, p := r["count"].(int64)
	lo, q := r["min"].(int64)
	hi, z := r["max"].(int64)
	s, a := wave22Decimal(r["sum"])
	sq, b := wave22Decimal(r["sum_squares"])
	if !p || !q || !z || !a || !b || n < 1 || n > wave22CountLimit || lo > hi || sq.Sign() < 0 || n == 1 && lo != hi {
		return nil, al.Reject(al.Invalid)
	}
	count := big.NewInt(n)
	low, high := big.NewInt(lo), big.NewInt(hi)
	if s.Cmp(new(big.Int).Mul(low, count)) < 0 || s.Cmp(new(big.Int).Mul(high, count)) > 0 || new(big.Int).Mul(sq, count).Cmp(wave22Square(s)) < 0 {
		return nil, al.Reject(al.Invalid)
	}
	// At least one instance of each declared distinct extremum must fit.
	lowerS, upperS := new(big.Int).Mul(low, count), new(big.Int).Mul(high, count)
	span := new(big.Int).Sub(high, low)
	if lo != hi {
		lowerS.Add(lowerS, span)
		upperS.Sub(upperS, span)
	}
	if s.Cmp(lowerS) < 0 || s.Cmp(upperS) > 0 {
		return nil, al.Reject(al.Invalid)
	}
	ls, hs := wave22Square(low), wave22Square(high)
	maxSq := ls
	if hs.Cmp(ls) > 0 {
		maxSq = hs
	}
	if sq.Cmp(new(big.Int).Mul(maxSq, count)) > 0 {
		return nil, al.Reject(al.Invalid)
	}
	if lo == hi && (s.Cmp(new(big.Int).Mul(low, count)) != 0 || sq.Cmp(new(big.Int).Mul(ls, count)) != 0) {
		return nil, al.Reject(al.Invalid)
	}
	if lo != hi && sq.Cmp(new(big.Int).Add(ls, hs)) < 0 {
		return nil, al.Reject(al.Invalid)
	}
	return &wave22Moment{k, n, lo, hi, s, sq}, nil
}
func buildGroupMomentStates(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave22Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	groups := map[string]*wave22Moment{}
	order := make([]string, 0)
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave12Text(r["key"])
		if e != nil {
			return nil, e
		}
		v, ok := r["value"].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		g := groups[k]
		if g == nil {
			g = &wave22Moment{k: k, min: v, max: v, sum: new(big.Int), squares: new(big.Int)}
			groups[k] = g
			order = append(order, k)
		}
		g.n++
		g.min = min(g.min, v)
		g.max = max(g.max, v)
		x := big.NewInt(v)
		g.sum.Add(g.sum, x)
		g.squares.Add(g.squares, wave22Square(x))
	}
	out := make([]any, 0, len(order))
	for _, k := range order {
		out = append(out, groups[k].wire())
	}
	return wave12Finish(ctx, out)
}
func mergeGroupMomentStates(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave22Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["states"])
	if e != nil {
		return nil, e
	}
	groups := map[string]*wave22Moment{}
	order := make([]string, 0)
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, e := wave22ParseMoment(raw)
		if e != nil {
			return nil, e
		}
		g := groups[s.k]
		if g == nil {
			groups[s.k] = s
			order = append(order, s.k)
			continue
		}
		if s.n > wave22CountLimit-g.n {
			return nil, al.Reject(al.Limit)
		}
		g.n += s.n
		g.min = min(g.min, s.min)
		g.max = max(g.max, s.max)
		g.sum.Add(g.sum, s.sum)
		g.squares.Add(g.squares, s.squares)
	}
	out := make([]any, 0, len(order))
	for _, k := range order {
		out = append(out, groups[k].wire())
	}
	return wave12Finish(ctx, out)
}
func finalizeGroupMomentStates(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave22Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["states"])
	if e != nil {
		return nil, e
	}
	seen := map[string]bool{}
	out := make([]any, 0, len(rows))
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, e := wave22ParseMoment(raw)
		if e != nil {
			return nil, e
		}
		if seen[s.k] {
			return nil, al.Reject(al.Conflict)
		}
		seen[s.k] = true
		n := big.NewInt(s.n)
		mean := new(big.Rat).SetFrac(s.sum, n)
		variance := new(big.Rat).SetFrac(new(big.Int).Sub(new(big.Int).Mul(s.squares, n), wave22Square(s.sum)), wave22Square(n))
		out = append(out, al.Inputs{"key": s.k, "count": s.n, "min": s.min, "max": s.max, "mean_numerator": mean.Num().String(), "mean_denominator": mean.Denom().String(), "variance_numerator": variance.Num().String(), "variance_denominator": variance.Denom().String()})
	}
	return wave12Finish(ctx, out)
}
func wave22Scalar(v any) (string, error) {
	switch v.(type) {
	case nil, bool, int64, string:
	default:
		return "", al.Reject(al.Invalid)
	}
	b, e := json.Marshal(v)
	if e != nil {
		return "", al.Reject(al.Invalid)
	}
	if len(b) > 4096 {
		return "", al.Reject(al.Limit)
	}
	return string(b), nil
}
func mergeGroupFrequencyTables(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave22Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	type key struct{ k, v string }
	index := map[key]int{}
	out := make([]any, 0)
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave12Text(r["key"])
		if e != nil {
			return nil, e
		}
		v, p := r["value"]
		n, q := r["count"].(int64)
		if !p || !q || n < 1 {
			return nil, al.Reject(al.Invalid)
		}
		wire, e := wave22Scalar(v)
		if e != nil {
			return nil, e
		}
		pair := key{k, wire}
		i, p := index[pair]
		if !p {
			index[pair] = len(out)
			out = append(out, al.Inputs{"key": k, "value": v, "count": n})
		} else {
			g := out[i].(al.Inputs)
			old := g["count"].(int64)
			if n > math.MaxInt64-old {
				return nil, al.Reject(al.Limit)
			}
			g["count"] = old + n
		}
	}
	return wave12Finish(ctx, out)
}

type wave22CostGroup struct {
	k     string
	cost  *big.Int
	ord   []any
	first int
}

func wave22Costs(ctx context.Context, raw any) ([]*wave22CostGroup, error) {
	rows, e := wave12Rows(raw)
	if e != nil {
		return nil, e
	}
	groups := map[string]*wave22CostGroup{}
	out := make([]*wave22CostGroup, 0)
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave12Text(r["key"])
		if e != nil {
			return nil, e
		}
		cost, ok := r["cost"].(int64)
		if !ok || cost < 0 {
			return nil, al.Reject(al.Invalid)
		}
		g := groups[k]
		if g == nil {
			g = &wave22CostGroup{k, new(big.Int), []any{}, i}
			groups[k] = g
			out = append(out, g)
		}
		g.cost.Add(g.cost, big.NewInt(cost))
		g.ord = append(g.ord, int64(i))
	}
	return out, nil
}
func assignCostBalancedGroupShards(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave22Start(ctx, in, 2); e != nil {
		return nil, e
	}
	groups, e := wave22Costs(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	n, ok := in["shard_count"].(int64)
	if !ok || n < 1 || n > 32 {
		return nil, al.Reject(al.Invalid)
	}
	sort.Slice(groups, func(i, j int) bool {
		c := groups[i].cost.Cmp(groups[j].cost)
		if c != 0 {
			return c > 0
		}
		return groups[i].first < groups[j].first
	})
	loads := make([]*big.Int, int(n))
	for i := range loads {
		loads[i] = new(big.Int)
	}
	out := make([]any, 0, len(groups))
	for _, g := range groups {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		shard := 0
		for i := 1; i < len(loads); i++ {
			if loads[i].Cmp(loads[shard]) < 0 {
				shard = i
			}
		}
		loads[shard].Add(loads[shard], g.cost)
		out = append(out, al.Inputs{"key": g.k, "shard": int64(shard), "cost": g.cost.String(), "load_after": loads[shard].String(), "ordinals": g.ord})
	}
	return wave12Finish(ctx, out)
}
func planAtomicGroupBatches(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave22Start(ctx, in, 2); e != nil {
		return nil, e
	}
	groups, e := wave22Costs(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	cap, ok := in["capacity"].(int64)
	if !ok || cap < 1 {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]any, 0)
	total := int64(0)
	keys, ord := make([]any, 0), make([]any, 0)
	add := func() {
		out = append(out, al.Inputs{"batch": int64(len(out)), "cost": total, "keys": keys, "ordinals": ord})
		total = 0
		keys, ord = make([]any, 0), make([]any, 0)
	}
	for _, g := range groups {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if !g.cost.IsInt64() || g.cost.Int64() > cap {
			return nil, al.Reject(al.Limit)
		}
		n := g.cost.Int64()
		if n > cap-total {
			add()
		}
		total += n
		keys = append(keys, g.k)
		ord = append(ord, g.ord...)
	}
	if len(keys) > 0 {
		add()
	}
	return wave12Finish(ctx, out)
}

package std

import (
	"context"
	"math/big"
	"math/bits"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactOperationalStructures(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.count_dag_complete_orders", al.Ports{"node_count": al.Int, "arcs": al.Records}, al.Object, osTopological},
		{"metrics.offline_penalty_optimal_cache_int", al.Ports{"penalties": al.Array, "requests": al.Array, "capacity": al.Int}, al.Object, osCache},
		{"optimization.maximum_signed_grid_rectangle_int", al.Ports{"grid": al.Array}, al.Object, osRectangle},
		{"metrics.nearest_rank_delete_one_sensitivity_int", al.Ports{"values": al.Array, "numerator": al.Int, "denominator": al.Int}, al.Object, osDeleteOne},
		{"optimization.minimum_dag_live_output_peak_int", al.Ports{"sizes": al.Array, "arcs": al.Records}, al.Object, osLive},
		{"metrics.count_weighted_quorum_pivotal_coalitions_int", al.Ports{"weights": al.Array, "threshold": al.Int}, al.Records, osPivotal},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.ports, Output: op.out, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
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

func osInts(raw []any, cap int, nonnegative bool) ([]int64, error) {
	if len(raw) > cap {
		return nil, al.Reject(al.Limit)
	}
	out := make([]int64, len(raw))
	for i, v := range raw {
		n, ok := v.(int64)
		if !ok || nonnegative && n < 0 {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = n
	}
	return out, nil
}

func osDAG(n int, arcs []any) ([]int, []int, error) {
	if len(arcs) > 192 {
		return nil, nil, al.Reject(al.Limit)
	}
	pred, succ := make([]int, n), make([]int, n)
	for _, v := range arcs {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, nil, al.Reject(al.Invalid)
		}
		a, x := r["from"].(int64)
		b, y := r["to"].(int64)
		if !x || !y || a < 0 || b < 0 || a >= int64(n) || b >= int64(n) || a == b || pred[b]&(1<<a) != 0 {
			return nil, nil, al.Reject(al.Invalid)
		}
		pred[b] |= 1 << a
		succ[a] |= 1 << b
	}
	done := 0
	for changed := true; changed; {
		changed = false
		for i, p := range pred {
			if done&(1<<i) == 0 && p&^done == 0 {
				done |= 1 << i
				changed = true
			}
		}
	}
	if done != (1<<n)-1 {
		return nil, nil, al.Reject(al.Invalid)
	}
	return pred, succ, nil
}

func osTopological(ctx context.Context, in al.Inputs) (any, error) {
	n64 := in["node_count"].(int64)
	if n64 > 16 {
		return nil, al.Reject(al.Limit)
	}
	if n64 < 0 {
		return bad()
	}
	n := int(n64)
	pred, _, e := osDAG(n, in["arcs"].([]any))
	if e != nil {
		return nil, e
	}
	end := (1 << n) - 1
	ways := make([]int64, end+1)
	ways[end] = 1
	for mask := end - 1; mask >= 0; mask-- {
		if mask%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j, p := range pred {
			if mask&(1<<j) == 0 && p&^mask == 0 {
				ways[mask] += ways[mask|(1<<j)]
			}
		}
	}
	out := []any{}
	for mask := 0; mask != end; {
		for j, p := range pred {
			if mask&(1<<j) == 0 && p&^mask == 0 && ways[mask|(1<<j)] > 0 {
				out = append(out, int64(j))
				mask |= 1 << j
				break
			}
		}
	}
	return al.Inputs{"orders": ways[0], "lex_first": out}, nil
}

func osCache(ctx context.Context, in al.Inputs) (any, error) {
	pen, e := osInts(in["penalties"].([]any), 10, true)
	if e != nil {
		return nil, e
	}
	req, e := osInts(in["requests"].([]any), 64, true)
	if e != nil {
		return nil, e
	}
	cap := in["capacity"].(int64)
	if cap < 0 || cap > int64(len(pen)) {
		return bad()
	}
	for _, v := range req {
		if v >= int64(len(pen)) {
			return bad()
		}
	}
	type cacheState struct {
		cost  big.Int
		evict int
	}
	if cap == 0 {
		var total big.Int
		log := []any{}
		for i, v := range req {
			total.Add(&total, big.NewInt(pen[v]))
			log = append(log, al.Inputs{"ordinal": int64(i), "hit": false, "evicted": nil})
		}
		return al.Inputs{"penalty_decimal": total.String(), "events": log}, nil
	}
	layers := make([]map[int]*cacheState, len(req))
	zero := &cacheState{}
	var solve func(int, int) *cacheState
	solve = func(i, mask int) *cacheState {
		if i == len(req) || ctx.Err() != nil {
			return zero
		}
		if layers[i] == nil {
			layers[i] = map[int]*cacheState{}
		}
		if s := layers[i][mask]; s != nil {
			return s
		}
		v := req[i]
		bit := 1 << v
		out := &cacheState{evict: -1}
		if mask&bit != 0 {
			out.cost.Set(&solve(i+1, mask).cost)
		} else {
			if int64(bits.OnesCount(uint(mask))) < cap {
				out.cost.Set(&solve(i+1, mask|bit).cost)
			} else {
				for j := range pen {
					if mask&(1<<j) == 0 {
						continue
					}
					z := &solve(i+1, (mask&^(1<<j))|bit).cost
					if out.evict < 0 || z.Cmp(&out.cost) < 0 {
						out.evict = j
						out.cost.Set(z)
					}
				}
			}
			out.cost.Add(&out.cost, big.NewInt(pen[v]))
		}
		layers[i][mask] = out
		return out
	}
	answer := solve(0, 0)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	out := []any{}
	mask := 0
	for i, v := range req {
		s := layers[i][mask]
		bit := 1 << v
		hit := mask&bit != 0
		var victim any
		if s.evict >= 0 {
			victim = int64(s.evict)
			mask &^= 1 << s.evict
		}
		mask |= bit
		out = append(out, al.Inputs{"ordinal": int64(i), "hit": hit, "evicted": victim})
	}
	return al.Inputs{"penalty_decimal": answer.cost.String(), "events": out}, nil
}

func osRectangle(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["grid"].([]any)
	if len(raw) > 24 {
		return nil, al.Reject(al.Limit)
	}
	grid := [][]int64{}
	width := -1
	for _, v := range raw {
		a, ok := v.([]any)
		if !ok || width >= 0 && len(a) != width {
			return bad()
		}
		row, e := osInts(a, 24, false)
		if e != nil {
			return nil, e
		}
		width = len(row)
		grid = append(grid, row)
	}
	if len(grid) == 0 || width == 0 {
		return al.Inputs{"sum_decimal": nil, "rectangle": nil}, nil
	}
	var best big.Int
	found := false
	var rect [4]int64
	for top := range grid {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		vertical := make([]big.Int, width)
		for bottom := top; bottom < len(grid); bottom++ {
			for j, n := range grid[bottom] {
				vertical[j].Add(&vertical[j], big.NewInt(n))
			}
			for left := 0; left < width; left++ {
				var total big.Int
				for right := left; right < width; right++ {
					total.Add(&total, &vertical[right])
					r := [4]int64{int64(top), int64(left), int64(bottom + 1), int64(right + 1)}
					if !found || total.Cmp(&best) > 0 || total.Cmp(&best) == 0 && slices.Compare(r[:], rect[:]) < 0 {
						found = true
						best.Set(&total)
						rect = r
					}
				}
			}
		}
	}
	return al.Inputs{"sum_decimal": best.String(), "rectangle": al.Inputs{"top": rect[0], "left": rect[1], "bottom": rect[2], "right": rect[3]}}, nil
}

func osDeleteOne(ctx context.Context, in al.Inputs) (any, error) {
	v, e := osInts(in["values"].([]any), 1024, false)
	if e != nil {
		return nil, e
	}
	p, q := in["numerator"].(int64), in["denominator"].(int64)
	if len(v) < 2 || p < 1 || p > q || q > 1_000_000 {
		return bad()
	}
	type observation struct {
		tick    int64
		ordinal int
	}
	ordered := []observation{}
	for i, n := range v {
		ordered = append(ordered, observation{n, i})
	}
	slices.SortFunc(ordered, func(a, b observation) int {
		if a.tick < b.tick {
			return -1
		}
		if a.tick > b.tick {
			return 1
		}
		return a.ordinal - b.ordinal
	})
	n := int64(len(v))
	full := (p*n+q-1)/q - 1
	remain := (p*(n-1)+q-1)/q - 1
	out := make([]any, len(v))
	for i, o := range ordered {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		j := remain
		if int64(i) <= remain {
			j++
		}
		out[o.ordinal] = al.Inputs{"removed_ordinal": int64(o.ordinal), "estimate": ordered[j].tick}
	}
	return al.Inputs{"estimate": ordered[full].tick, "after_removal": out}, nil
}

func osLive(ctx context.Context, in al.Inputs) (any, error) {
	sizes, e := osInts(in["sizes"].([]any), 14, true)
	if e != nil {
		return nil, e
	}
	n := len(sizes)
	pred, succ, e := osDAG(n, in["arcs"].([]any))
	if e != nil {
		return nil, e
	}
	end := (1 << n) - 1
	peaks := make([]big.Int, end+1)
	for mask := end - 1; mask >= 0; mask-- {
		if mask%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var before big.Int
		for i, t := range succ {
			if mask&(1<<i) != 0 && t&^mask != 0 {
				before.Add(&before, big.NewInt(sizes[i]))
			}
		}
		chosen := false
		for i, p := range pred {
			if mask&(1<<i) != 0 || p&^mask != 0 {
				continue
			}
			var peak big.Int
			peak.Add(&before, big.NewInt(sizes[i]))
			after := &peaks[mask|(1<<i)]
			if after.Cmp(&peak) > 0 {
				peak.Set(after)
			}
			if !chosen || peak.Cmp(&peaks[mask]) < 0 {
				chosen = true
				peaks[mask].Set(&peak)
			}
		}
	}
	out := []any{}
	for mask := 0; mask != end; {
		var before big.Int
		for i, t := range succ {
			if mask&(1<<i) != 0 && t&^mask != 0 {
				before.Add(&before, big.NewInt(sizes[i]))
			}
		}
		for i, p := range pred {
			if mask&(1<<i) != 0 || p&^mask != 0 {
				continue
			}
			child := mask | (1 << i)
			var peak big.Int
			peak.Add(&before, big.NewInt(sizes[i]))
			if peak.Cmp(&peaks[0]) <= 0 && peaks[child].Cmp(&peaks[0]) <= 0 {
				out = append(out, int64(i))
				mask = child
				break
			}
		}
	}
	return al.Inputs{"minimum_peak_decimal": peaks[0].String(), "order": out}, nil
}

func osPivotal(ctx context.Context, in al.Inputs) (any, error) {
	weights, e := osInts(in["weights"].([]any), 18, true)
	if e != nil {
		return nil, e
	}
	threshold := in["threshold"].(int64)
	if threshold <= 0 {
		return bad()
	}
	n := 1 << len(weights)
	sum := make([]int64, n)
	counts := make([]int64, len(weights))
	for mask := 0; mask < n; mask++ {
		if mask%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if mask > 0 {
			i := bits.TrailingZeros(uint(mask))
			previous := sum[mask^(1<<i)]
			sum[mask] = previous + min(threshold-previous, weights[i])
		}
		if sum[mask] == threshold {
			continue
		}
		for i, w := range weights {
			if mask&(1<<i) == 0 && w >= threshold-sum[mask] {
				counts[i]++
			}
		}
	}
	out := []any{}
	for i, c := range counts {
		out = append(out, al.Inputs{"ordinal": int64(i), "pivotal_coalitions": c, "other_coalitions": int64(n / 2)})
	}
	return out, nil
}

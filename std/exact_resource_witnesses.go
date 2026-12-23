package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"math/bits"
)

func registerExactResourceWitnesses(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		kind  al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.minimum_cost_multicover_int", al.Ports{"requirements": al.Array, "sets": al.Records}, al.Object, witnessMulticover},
		{"optimization.stable_ordinal_preferences", al.Ports{"left": al.Array, "right": al.Array}, al.Records, witnessStable},
		{"optimization.minimum_refuel_stops_int", al.Ports{"target": al.Int, "initial": al.Int, "stations": al.Records}, al.Object, witnessRefuel},
		{"metrics.nested_trace_exclusive_ticks_int", al.Ports{"events": al.Records}, al.Records, witnessTrace},
		{"optimization.bottleneck_perfect_assignment_int", al.Ports{"matrix": al.Array}, al.Object, witnessBottleneck},
		{"optimization.maximum_fixed_cardinality_tree_pruning_int", al.Ports{"nodes": al.Records, "count": al.Int}, al.Object, witnessPrune},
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

func witnessMask(mask, n int) []any {
	out := []any{}
	for i := 0; i < n; i++ {
		if mask&(1<<i) != 0 {
			out = append(out, int64(i))
		}
	}
	return out
}
func witnessMulticover(ctx context.Context, in al.Inputs) (any, error) {
	raw, rows := in["requirements"].([]any), in["sets"].([]any)
	if len(raw) > 16 || len(rows) > 16 {
		return nil, al.Reject(al.Limit)
	}
	req := make([]int, len(raw))
	for i, v := range raw {
		n, ok := v.(int64)
		if !ok || n < 0 || n > 16 {
			return bad()
		}
		req[i] = int(n)
	}
	type candidate struct {
		cost    int64
		targets []int
	}
	sets := []candidate{}
	for _, v := range rows {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		cost, a := r["cost"].(int64)
		ids, b := r["targets"].([]any)
		if !a || !b || cost < 0 || len(ids) > len(req) {
			return bad()
		}
		seen := map[int64]bool{}
		c := candidate{cost: cost}
		for _, x := range ids {
			i, ok := x.(int64)
			if !ok || i < 0 || i >= int64(len(req)) || seen[i] {
				return bad()
			}
			seen[i] = true
			c.targets = append(c.targets, int(i))
		}
		sets = append(sets, c)
	}
	best := -1
	var minimum big.Int
	for mask := 0; mask < 1<<len(sets); mask++ {
		if mask%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var counts [16]int
		var total big.Int
		for i, c := range sets {
			if mask&(1<<i) != 0 {
				total.Add(&total, big.NewInt(c.cost))
				for _, t := range c.targets {
					counts[t]++
				}
			}
		}
		valid := true
		for i, n := range req {
			if counts[i] < n {
				valid = false
				break
			}
		}
		if valid && (best < 0 || total.Cmp(&minimum) < 0 || total.Cmp(&minimum) == 0 && bits.OnesCount(uint(mask)) < bits.OnesCount(uint(best))) {
			best = mask
			minimum.Set(&total)
		}
	}
	if best < 0 {
		return al.Inputs{"feasible": false, "cost_decimal": nil, "selected": nil}, nil
	}
	return al.Inputs{"feasible": true, "cost_decimal": minimum.String(), "selected": witnessMask(best, len(sets))}, nil
}
func witnessPrefs(raw []any, n int) ([][]int, error) {
	out := make([][]int, len(raw))
	for i, v := range raw {
		row, ok := v.([]any)
		if !ok || len(row) > n {
			return nil, al.Reject(al.Invalid)
		}
		seen := map[int64]bool{}
		for _, v := range row {
			j, ok := v.(int64)
			if !ok || j < 0 || j >= int64(n) || seen[j] {
				return nil, al.Reject(al.Invalid)
			}
			seen[j] = true
			out[i] = append(out[i], int(j))
		}
	}
	return out, nil
}
func witnessStable(ctx context.Context, in al.Inputs) (any, error) {
	a, b := in["left"].([]any), in["right"].([]any)
	if len(a) > 64 || len(b) > 64 {
		return nil, al.Reject(al.Limit)
	}
	left, e := witnessPrefs(a, len(b))
	if e != nil {
		return nil, e
	}
	right, e := witnessPrefs(b, len(a))
	if e != nil {
		return nil, e
	}
	rank := make([]map[int]int, len(right))
	for j, p := range right {
		rank[j] = map[int]int{}
		for i, k := range p {
			rank[j][k] = i
		}
	}
	held := make([]int, len(right))
	for i := range held {
		held[i] = -1
	}
	mate := make([]int, len(left))
	next := make([]int, len(left))
	queue := []int{}
	for i := range left {
		mate[i] = -1
		queue = append(queue, i)
	}
	for len(queue) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		i := queue[0]
		queue = queue[1:]
		for next[i] < len(left[i]) {
			j := left[i][next[i]]
			next[i]++
			r, ok := rank[j][i]
			if !ok {
				continue
			}
			old := held[j]
			if old < 0 || r < rank[j][old] {
				held[j] = i
				mate[i] = j
				if old >= 0 {
					mate[old] = -1
					queue = append(queue, old)
				}
				break
			}
		}
	}
	out := []any{}
	for i, j := range mate {
		var p any
		if j >= 0 {
			p = int64(j)
		}
		out = append(out, al.Inputs{"left": int64(i), "right": p})
	}
	return out, nil
}
func witnessRefuel(ctx context.Context, in al.Inputs) (any, error) {
	target, reach := in["target"].(int64), in["initial"].(int64)
	rows := in["stations"].([]any)
	if len(rows) > 128 {
		return nil, al.Reject(al.Limit)
	}
	if target < 0 || reach < 0 {
		return bad()
	}
	type station struct{ tick, fuel int64 }
	ss := []station{}
	last := int64(-1)
	for _, v := range rows {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		tick, a := r["tick"].(int64)
		fuel, b := r["fuel"].(int64)
		if !a || !b || tick < 0 || tick >= target || tick <= last || fuel <= 0 {
			return bad()
		}
		last = tick
		ss = append(ss, station{tick, fuel})
	}
	chosen := make([]bool, len(ss))
	for reach < target {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		best := -1
		for i, s := range ss {
			if s.tick > reach {
				break
			}
			if !chosen[i] && (best < 0 || s.fuel > ss[best].fuel) {
				best = i
			}
		}
		if best < 0 {
			return al.Inputs{"reachable": false, "selected": nil}, nil
		}
		chosen[best] = true
		reach += min(target-reach, ss[best].fuel)
	}
	out := []any{}
	for i, yes := range chosen {
		if yes {
			out = append(out, int64(i))
		}
	}
	return al.Inputs{"reachable": true, "selected": out}, nil
}
func witnessTrace(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["events"].([]any)
	if len(raw) > 2048 {
		return nil, al.Reject(al.Limit)
	}
	type span struct {
		start     int64
		end       int64
		exclusive big.Int
	}
	spans := []span{}
	stack := []int{}
	var previous int64
	for i, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		tick, a := r["tick"].(int64)
		kind, b := r["kind"].(string)
		if !a || !b || i > 0 && tick < previous {
			return bad()
		}
		if len(stack) > 0 {
			s := &spans[stack[len(stack)-1]]
			var dt big.Int
			dt.Sub(big.NewInt(tick), big.NewInt(previous))
			s.exclusive.Add(&s.exclusive, &dt)
		}
		switch kind {
		case "enter":
			stack = append(stack, len(spans))
			spans = append(spans, span{start: tick})
		case "exit":
			if len(stack) == 0 {
				return bad()
			}
			spans[stack[len(stack)-1]].end = tick
			stack = stack[:len(stack)-1]
		default:
			return bad()
		}
		previous = tick
	}
	if len(stack) > 0 {
		return bad()
	}
	out := []any{}
	for i, s := range spans {
		var inclusive big.Int
		inclusive.Sub(big.NewInt(s.end), big.NewInt(s.start))
		out = append(out, al.Inputs{"ordinal": int64(i), "inclusive_decimal": inclusive.String(), "exclusive_decimal": s.exclusive.String()})
	}
	return out, nil
}
func witnessBottleneck(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["matrix"].([]any)
	if len(raw) > 8 {
		return nil, al.Reject(al.Limit)
	}
	if len(raw) == 0 {
		return al.Inputs{"feasible": true, "maximum": nil, "assignment": []any{}}, nil
	}
	type edge struct {
		available bool
		cost      int64
	}
	rows := [][]edge{}
	for _, v := range raw {
		row, ok := v.([]any)
		if !ok || len(row) != len(raw) {
			return bad()
		}
		items := []edge{}
		for _, v := range row {
			if v == nil {
				items = append(items, edge{})
				continue
			}
			n, ok := v.(int64)
			if !ok {
				return bad()
			}
			items = append(items, edge{true, n})
		}
		rows = append(rows, items)
	}
	perm := make([]int, len(rows))
	var best []any
	var bound int64
	var search func(int, int, int64)
	search = func(i, used int, cost int64) {
		if ctx.Err() != nil {
			return
		}
		if i == len(rows) {
			if best == nil || cost < bound {
				bound = cost
				best = make([]any, len(perm))
				for j, k := range perm {
					best[j] = int64(k)
				}
			}
			return
		}
		for j, e := range rows[i] {
			if used&(1<<j) != 0 || !e.available {
				continue
			}
			m := e.cost
			if i > 0 {
				m = max(m, cost)
			}
			if best != nil && m >= bound {
				continue
			}
			perm[i] = j
			search(i+1, used|(1<<j), m)
		}
	}
	search(0, 0, 0)
	if best == nil {
		return al.Inputs{"feasible": false, "maximum": nil, "assignment": nil}, nil
	}
	return al.Inputs{"feasible": true, "maximum": bound, "assignment": best}, nil
}
func witnessPrune(ctx context.Context, in al.Inputs) (any, error) {
	raw, k := in["nodes"].([]any), in["count"].(int64)
	if len(raw) > 16 {
		return nil, al.Reject(al.Limit)
	}
	if k < 0 || k > int64(len(raw)) {
		return bad()
	}
	type node struct {
		parent int
		weight int64
	}
	nodes := []node{}
	for i, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		parent, a := r["parent"].(int64)
		weight, b := r["weight"].(int64)
		if !a || !b || i == 0 && parent != -1 || i > 0 && (parent < 0 || parent >= int64(i)) {
			return bad()
		}
		nodes = append(nodes, node{int(parent), weight})
	}
	best := -1
	var optimum big.Int
	for mask := 0; mask < 1<<len(nodes); mask++ {
		if mask%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if bits.OnesCount(uint(mask)) != int(k) {
			continue
		}
		valid := true
		var total big.Int
		for i, n := range nodes {
			if mask&(1<<i) == 0 {
				continue
			}
			if n.parent >= 0 && mask&(1<<n.parent) == 0 {
				valid = false
				break
			}
			total.Add(&total, big.NewInt(n.weight))
		}
		if valid && (best < 0 || total.Cmp(&optimum) > 0) {
			best = mask
			optimum.Set(&total)
		}
	}
	if best < 0 {
		return bad()
	}
	return al.Inputs{"weight_decimal": optimum.String(), "selected": witnessMask(best, len(nodes))}, nil
}

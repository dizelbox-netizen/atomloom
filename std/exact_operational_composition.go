package std

import (
	"context"
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactOperationalComposition(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.minimum_node_cost_terminal_connector_int", al.Ports{"weights": al.Array, "edges": al.Records, "terminals": al.Array}, al.Object, ocConnector},
		{"optimization.minimum_peak_prefix_partition_imbalance_int", al.Ports{"weights": al.Array}, al.Object, ocPartition},
		{"metrics.audit_observed_precedence_gaps_int", al.Ports{"nodes": al.Records, "arcs": al.Records}, al.Records, ocPrecedence},
		{"metrics.discrete_hausdorff_witness_int", al.Ports{"first": al.Array, "second": al.Array}, al.Object, ocHausdorff},
		{"optimization.maximum_weight_noncrossing_matching_int", al.Ports{"node_count": al.Int, "edges": al.Records}, al.Object, ocMatching},
		{"sequence.longest_well_nested_event_block_int", al.Ports{"events": al.Records}, al.Object, ocNested},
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

func ocInts(raw []any, cap int) ([]int64, error) {
	if len(raw) > cap {
		return nil, al.Reject(al.Limit)
	}
	out := []int64{}
	for _, v := range raw {
		n, ok := v.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, n)
	}
	return out, nil
}
func ocConnector(ctx context.Context, in al.Inputs) (any, error) {
	w, e := ocInts(in["weights"].([]any), 16)
	if e != nil {
		return nil, e
	}
	n := len(w)
	for _, v := range w {
		if v < 0 {
			return bad()
		}
	}
	t, e := ocInts(in["terminals"].([]any), 16)
	if e != nil {
		return nil, e
	}
	if len(t) == 0 {
		return bad()
	}
	mandatory := 0
	for _, v := range t {
		if v < 0 || v >= int64(n) || mandatory&(1<<v) != 0 {
			return bad()
		}
		mandatory |= 1 << v
	}
	adj := make([]int, n)
	raw := in["edges"].([]any)
	if len(raw) > 120 {
		return nil, al.Reject(al.Limit)
	}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		a, x := r["left"].(int64)
		b, y := r["right"].(int64)
		if !x || !y || a < 0 || b < 0 || a >= int64(n) || b >= int64(n) || a == b || adj[a]&(1<<b) != 0 {
			return bad()
		}
		adj[a] |= 1 << b
		adj[b] |= 1 << a
	}
	best := -1
	var cost big.Int
	for mask := mandatory; mask < 1<<n; mask++ {
		if mask%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if mask&mandatory != mandatory {
			continue
		}
		var value big.Int
		for i, v := range w {
			if mask&(1<<i) != 0 {
				value.Add(&value, big.NewInt(v))
			}
		}
		if best >= 0 && value.Cmp(&cost) >= 0 {
			continue
		}
		seen := 1 << t[0]
		for changed := true; changed; {
			changed = false
			for i, a := range adj {
				if seen&(1<<i) == 0 {
					continue
				}
				m := seen | a&mask
				if m != seen {
					seen = m
					changed = true
				}
			}
		}
		if seen == mask {
			best = mask
			cost.Set(&value)
		}
	}
	if best < 0 {
		return al.Inputs{"feasible": false, "weight_decimal": nil, "selected": nil}, nil
	}
	out := []any{}
	for i := range w {
		if best&(1<<i) != 0 {
			out = append(out, int64(i))
		}
	}
	return al.Inputs{"feasible": true, "weight_decimal": cost.String(), "selected": out}, nil
}

func ocPartition(ctx context.Context, in al.Inputs) (any, error) {
	w, e := ocInts(in["weights"].([]any), 16)
	if e != nil {
		return nil, e
	}
	for _, v := range w {
		if v < 0 {
			return bad()
		}
	}
	var optimum big.Int
	best := -1
	for mask := 0; mask < 1<<len(w); mask++ {
		if mask%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var balance, peak, absolute big.Int
		for i, v := range w {
			b := big.NewInt(v)
			if mask&(1<<(len(w)-1-i)) == 0 {
				balance.Add(&balance, b)
			} else {
				balance.Sub(&balance, b)
			}
			absolute.Abs(&balance)
			if absolute.Cmp(&peak) > 0 {
				peak.Set(&absolute)
			}
		}
		if best < 0 || peak.Cmp(&optimum) < 0 {
			best = mask
			optimum.Set(&peak)
		}
	}
	out := []any{}
	var balance big.Int
	for i, v := range w {
		b := best&(1<<(len(w)-1-i)) != 0
		if b {
			balance.Sub(&balance, big.NewInt(v))
		} else {
			balance.Add(&balance, big.NewInt(v))
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "group": int64(0), "balance_decimal": balance.String()})
		if b {
			out[len(out)-1].(al.Inputs)["group"] = int64(1)
		}
	}
	return al.Inputs{"peak_decimal": optimum.String(), "rows": out}, nil
}

func ocPrecedence(ctx context.Context, in al.Inputs) (any, error) {
	raw, arcs := in["nodes"].([]any), in["arcs"].([]any)
	if len(raw) > 128 || len(arcs) > 512 {
		return nil, al.Reject(al.Limit)
	}
	type interval struct{ start, end int64 }
	nodes := []interval{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		a, x := r["start"].(int64)
		b, y := r["end"].(int64)
		if !x || !y || a > b {
			return bad()
		}
		nodes = append(nodes, interval{a, b})
	}
	n := len(nodes)
	indegree := make([]int, n)
	succ := make([][]int, n)
	seen := map[[2]int64]bool{}
	edges := [][2]int{}
	for _, v := range arcs {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		a, x := r["from"].(int64)
		b, y := r["to"].(int64)
		if !x || !y || a < 0 || b < 0 || a >= int64(n) || b >= int64(n) || a == b || seen[[2]int64{a, b}] {
			return bad()
		}
		seen[[2]int64{a, b}] = true
		indegree[b]++
		succ[a] = append(succ[a], int(b))
		edges = append(edges, [2]int{int(a), int(b)})
	}
	queue := []int{}
	for i, d := range indegree {
		if d == 0 {
			queue = append(queue, i)
		}
	}
	visited := 0
	for len(queue) > 0 {
		i := queue[0]
		queue = queue[1:]
		visited++
		for _, j := range succ[i] {
			indegree[j]--
			if indegree[j] == 0 {
				queue = append(queue, j)
			}
		}
	}
	if visited != n {
		return bad()
	}
	out := []any{}
	for i, e := range edges {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var gap big.Int
		gap.Sub(big.NewInt(nodes[e[1]].start), big.NewInt(nodes[e[0]].end))
		out = append(out, al.Inputs{"arc_ordinal": int64(i), "gap_decimal": gap.String(), "violated": gap.Sign() < 0})
	}
	return out, nil
}

func ocHausdorff(ctx context.Context, in al.Inputs) (any, error) {
	a, e := ocInts(in["first"].([]any), 512)
	if e != nil {
		return nil, e
	}
	b, e := ocInts(in["second"].([]any), 512)
	if e != nil {
		return nil, e
	}
	dir := func(a, b []int64) any {
		if len(a) == 0 || len(b) == 0 {
			return nil
		}
		var best big.Int
		first, second := 0, 0
		for i, v := range a {
			if ctx.Err() != nil {
				return nil
			}
			var near big.Int
			pick := 0
			for j, w := range b {
				var distance big.Int
				distance.Sub(big.NewInt(v), big.NewInt(w))
				distance.Abs(&distance)
				if j == 0 || distance.Cmp(&near) < 0 {
					near.Set(&distance)
					pick = j
				}
			}
			if i == 0 || near.Cmp(&best) > 0 {
				best.Set(&near)
				first, second = i, pick
			}
		}
		return al.Inputs{"distance_decimal": best.String(), "from_ordinal": int64(first), "nearest_ordinal": int64(second)}
	}
	return al.Inputs{"first_to_second": dir(a, b), "second_to_first": dir(b, a)}, nil
}

func ocMatching(ctx context.Context, in al.Inputs) (any, error) {
	n64 := in["node_count"].(int64)
	raw := in["edges"].([]any)
	if n64 > 64 || len(raw) > 2016 {
		return nil, al.Reject(al.Limit)
	}
	if n64 < 0 {
		return bad()
	}
	n := int(n64)
	weights := make([][]*big.Int, n)
	for i := range weights {
		weights[i] = make([]*big.Int, n)
	}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return bad()
		}
		a, x := r["left"].(int64)
		b, y := r["right"].(int64)
		w, z := r["weight"].(int64)
		if !x || !y || !z || a < 0 || b < 0 || a >= n64 || b >= n64 || a == b {
			return bad()
		}
		i, j := min(a, b), max(a, b)
		if weights[i][j] != nil {
			return bad()
		}
		weights[i][j] = big.NewInt(w)
	}
	cost := make([][]big.Int, n+1)
	choice := make([][]int, n+1)
	for i := range cost {
		cost[i] = make([]big.Int, n+1)
		choice[i] = make([]int, n+1)
	}
	for size := 1; size <= n; size++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for i := 0; i+size <= n; i++ {
			j := i + size
			cost[i][j].Set(&cost[i+1][j])
			choice[i][j] = -1
			for k := i + 1; k < j; k++ {
				if weights[i][k] == nil {
					continue
				}
				var z big.Int
				z.Add(&cost[i+1][k], &cost[k+1][j])
				z.Add(&z, weights[i][k])
				if z.Cmp(&cost[i][j]) > 0 {
					cost[i][j].Set(&z)
					choice[i][j] = k
				}
			}
		}
	}
	out := []any{}
	var emit func(int, int)
	emit = func(i, j int) {
		if i >= j {
			return
		}
		k := choice[i][j]
		if k < 0 {
			emit(i+1, j)
			return
		}
		out = append(out, al.Inputs{"left": int64(i), "right": int64(k)})
		emit(i+1, k)
		emit(k+1, j)
	}
	emit(0, n)
	return al.Inputs{"weight_decimal": cost[0][n].String(), "pairs": out}, nil
}

func ocNested(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["events"].([]any)
	if len(raw) > 2048 {
		return nil, al.Reject(al.Limit)
	}
	type event struct {
		open bool
		tag  int64
	}
	events := []event{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		k, x := r["kind"].(string)
		t, y := r["tag"].(int64)
		if !x || !y || k != "open" && k != "close" {
			return bad()
		}
		events = append(events, event{k == "open", t})
	}
	stack, length := []int{}, make([]int, len(events))
	best, start := 0, 0
	for i, e := range events {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if e.open {
			stack = append(stack, i)
			continue
		}
		if len(stack) == 0 || events[stack[len(stack)-1]].tag != e.tag {
			stack = stack[:0]
			continue
		}
		j := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		length[i] = i - j + 1
		if j > 0 {
			length[i] += length[j-1]
		}
		s := i - length[i] + 1
		if length[i] > best || length[i] == best && s < start {
			best, start = length[i], s
		}
	}
	var span any
	if best > 0 {
		span = al.Inputs{"start": int64(start), "end": int64(start + best)}
	}
	return al.Inputs{"length": int64(best), "span": span}, nil
}

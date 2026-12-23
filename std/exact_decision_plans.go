package std

import (
	"context"
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactDecisionPlans(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.minimum_matrix_chain_scalar_work_int", al.Ports{"dimensions": al.Array}, al.Object, dpMatrixChain},
		{"optimization.directed_capacity_bottleneck_route_int", al.Ports{"node_count": al.Int, "arcs": al.Records, "source": al.Int, "target": al.Int}, al.Object, dpWidest},
		{"optimization.minimum_rooted_arborescence_int", al.Ports{"node_count": al.Int, "arcs": al.Records, "root": al.Int}, al.Object, dpArbor},
		{"metrics.uncertain_time_precedence_int", al.Ports{"windows": al.Records}, al.Records, dpPrecedence},
		{"optimization.minimum_kemeny_disagreements_int", al.Ports{"candidate_count": al.Int, "ballots": al.Array}, al.Object, dpKemeny},
		{"optimization.minimum_directional_changeover_order_int", al.Ports{"costs": al.Array}, al.Object, dpChangeover},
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

func dpMatrixChain(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["dimensions"].([]any)
	if len(raw) > 49 {
		return nil, al.Reject(al.Limit)
	}
	if len(raw) < 2 {
		return bad()
	}
	d := make([]int64, len(raw))
	for i, v := range raw {
		n, ok := v.(int64)
		if !ok || n <= 0 {
			return bad()
		}
		d[i] = n
	}
	n := len(d) - 1
	cost := make([][]big.Int, n)
	cut := make([][]int, n)
	for i := range cost {
		cost[i] = make([]big.Int, n+1)
		cut[i] = make([]int, n+1)
	}
	for span := 2; span <= n; span++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for i := 0; i+span <= n; i++ {
			j := i + span
			for k := i + 1; k < j; k++ {
				var v, t big.Int
				v.Mul(big.NewInt(d[i]), big.NewInt(d[k]))
				v.Mul(&v, big.NewInt(d[j]))
				t.Add(&cost[i][k], &cost[k][j])
				v.Add(&v, &t)
				if k == i+1 || v.Cmp(&cost[i][j]) < 0 {
					cost[i][j].Set(&v)
					cut[i][j] = k
				}
			}
		}
	}
	steps := []any{}
	var emit func(int, int)
	emit = func(i, j int) {
		if j-i < 2 {
			return
		}
		k := cut[i][j]
		emit(i, k)
		emit(k, j)
		steps = append(steps, al.Inputs{"first": int64(i), "split": int64(k), "end": int64(j)})
	}
	emit(0, n)
	return al.Inputs{"scalar_work_decimal": cost[0][n].String(), "products": steps}, nil
}

type dpArc struct {
	from, to int
	value    int64
}

func dpArcs(in al.Inputs, maxNodes, maxArcs int, field string, positive bool) (int, []dpArc, error) {
	n := in["node_count"].(int64)
	raw := in["arcs"].([]any)
	if n > int64(maxNodes) || len(raw) > maxArcs {
		return 0, nil, al.Reject(al.Limit)
	}
	if n < 1 {
		return 0, nil, al.Reject(al.Invalid)
	}
	arcs := []dpArc{}
	seen := map[[2]int64]bool{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return 0, nil, al.Reject(al.Invalid)
		}
		a, x := r["from"].(int64)
		b, y := r["to"].(int64)
		c, z := r[field].(int64)
		key := [2]int64{a, b}
		if !x || !y || !z || a < 0 || b < 0 || a >= n || b >= n || a == b || positive && c <= 0 || seen[key] {
			return 0, nil, al.Reject(al.Invalid)
		}
		seen[key] = true
		arcs = append(arcs, dpArc{int(a), int(b), c})
	}
	return int(n), arcs, nil
}
func dpWidest(ctx context.Context, in al.Inputs) (any, error) {
	n, arcs, e := dpArcs(in, 64, 512, "capacity", true)
	if e != nil {
		return nil, e
	}
	a, b := in["source"].(int64), in["target"].(int64)
	if a < 0 || b < 0 || a >= int64(n) || b >= int64(n) {
		return bad()
	}
	if a == b {
		return al.Inputs{"reachable": true, "bottleneck": nil, "nodes": []any{a}}, nil
	}
	source, target := int(a), int(b)
	capacity := make([][]int64, n)
	for i := range capacity {
		capacity[i] = make([]int64, n)
	}
	for _, arc := range arcs {
		capacity[arc.from][arc.to] = arc.value
	}
	wide := make([]int64, n)
	wide[source] = int64(1<<63 - 1)
	for p := 1; p < n; p++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, arc := range arcs {
			wide[arc.to] = max(wide[arc.to], min(wide[arc.from], arc.value))
		}
	}
	bound := wide[target]
	if bound == 0 {
		return al.Inputs{"reachable": false, "bottleneck": nil, "nodes": nil}, nil
	}
	prev := make([]int, n)
	for i := range prev {
		prev[i] = -1
	}
	prev[source] = source
	queue := []int{source}
	for len(queue) > 0 && prev[target] < 0 {
		i := queue[0]
		queue = queue[1:]
		for j, c := range capacity[i] {
			if prev[j] < 0 && c >= bound {
				prev[j] = i
				queue = append(queue, j)
			}
		}
	}
	rev := []int{}
	for i := target; ; i = prev[i] {
		rev = append(rev, i)
		if i == source {
			break
		}
	}
	out := []any{}
	for i := len(rev) - 1; i >= 0; i-- {
		out = append(out, int64(rev[i]))
	}
	return al.Inputs{"reachable": true, "bottleneck": bound, "nodes": out}, nil
}

func dpArbor(ctx context.Context, in al.Inputs) (any, error) {
	n, arcs, e := dpArcs(in, 7, 24, "cost", false)
	if e != nil {
		return nil, e
	}
	r := in["root"].(int64)
	if r < 0 || r >= int64(n) {
		return bad()
	}
	root := int(r)
	incoming := make([][]int, n)
	for i, arc := range arcs {
		incoming[arc.to] = append(incoming[arc.to], i)
	}
	pick := make([]int, n)
	var minimum big.Int
	var best []any
	var search func(int, *big.Int)
	search = func(i int, cost *big.Int) {
		if ctx.Err() != nil {
			return
		}
		if i == n {
			for each := 0; each < n; each++ {
				v := each
				for hops := 0; v != root && hops < n; hops++ {
					v = arcs[pick[v]].from
				}
				if v != root {
					return
				}
			}
			if best == nil || cost.Cmp(&minimum) < 0 {
				minimum.Set(cost)
				best = []any{}
				for v, j := range pick {
					if v != root {
						best = append(best, int64(j))
					}
				}
			}
			return
		}
		if i == root {
			search(i+1, cost)
			return
		}
		for _, j := range incoming[i] {
			pick[i] = j
			var total big.Int
			total.Add(cost, big.NewInt(arcs[j].value))
			search(i+1, &total)
		}
	}
	search(0, new(big.Int))
	if best == nil {
		return al.Inputs{"feasible": false, "cost_decimal": nil, "arc_ordinals": nil}, nil
	}
	return al.Inputs{"feasible": true, "cost_decimal": minimum.String(), "arc_ordinals": best}, nil
}
func dpPrecedence(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["windows"].([]any)
	if len(raw) > 64 {
		return nil, al.Reject(al.Limit)
	}
	type window struct{ lo, hi int64 }
	w := []window{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		lo, a := r["earliest"].(int64)
		hi, b := r["latest"].(int64)
		if !a || !b || lo > hi {
			return bad()
		}
		w = append(w, window{lo, hi})
	}
	out := []any{}
	for i, a := range w {
		for j := i + 1; j < len(w); j++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			b := w[j]
			out = append(out, al.Inputs{"left": int64(i), "right": int64(j), "left_before_possible": a.lo < b.hi, "right_before_possible": b.lo < a.hi, "same_tick_possible": max(a.lo, b.lo) <= min(a.hi, b.hi)})
		}
	}
	return out, nil
}

func dpKemeny(ctx context.Context, in al.Inputs) (any, error) {
	n64 := in["candidate_count"].(int64)
	raw := in["ballots"].([]any)
	if n64 > 8 || len(raw) > 64 {
		return nil, al.Reject(al.Limit)
	}
	if n64 < 0 {
		return bad()
	}
	n := int(n64)
	penalty := make([][]int64, n)
	for i := range penalty {
		penalty[i] = make([]int64, n)
	}
	for _, v := range raw {
		row, ok := v.([]any)
		if !ok || len(row) != n {
			return bad()
		}
		seen := map[int64]bool{}
		r := []int64{}
		for _, x := range row {
			n, ok := x.(int64)
			if !ok || n < 0 || n >= n64 || seen[n] {
				return bad()
			}
			seen[n] = true
			r = append(r, n)
		}
		for i, a := range r {
			for _, b := range r[i+1:] {
				penalty[b][a]++
			}
		}
	}
	bestCost := int64(-1)
	best := []any{}
	path := make([]int, n)
	var solve func(int, int, int64)
	solve = func(i, used int, cost int64) {
		if ctx.Err() != nil {
			return
		}
		if i == n {
			if bestCost < 0 || cost < bestCost {
				bestCost = cost
				best = make([]any, n)
				for j, v := range path {
					best[j] = int64(v)
				}
			}
			return
		}
		for j := 0; j < n; j++ {
			if used&(1<<j) != 0 {
				continue
			}
			score := cost
			for _, a := range path[:i] {
				score += penalty[a][j]
			}
			if bestCost >= 0 && score >= bestCost {
				continue
			}
			path[i] = j
			solve(i+1, used|(1<<j), score)
		}
	}
	solve(0, 0, 0)
	return al.Inputs{"disagreements": bestCost, "order": best}, nil
}

func dpChangeover(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["costs"].([]any)
	if len(raw) > 11 {
		return nil, al.Reject(al.Limit)
	}
	n := len(raw)
	type edge struct {
		available bool
		cost      int64
	}
	costs := [][]edge{}
	for i, v := range raw {
		row, ok := v.([]any)
		if !ok || len(row) != n {
			return bad()
		}
		line := []edge{}
		for j, v := range row {
			if v == nil {
				line = append(line, edge{})
				continue
			}
			c, ok := v.(int64)
			if !ok || c < 0 || i == j {
				return bad()
			}
			line = append(line, edge{true, c})
		}
		costs = append(costs, line)
	}
	if n == 0 {
		return al.Inputs{"feasible": true, "cost_decimal": "0", "order": []any{}}, nil
	}
	type key struct{ mask, last int }
	type state struct {
		feasible bool
		cost     big.Int
		next     int
	}
	memo := map[key]state{}
	full := (1 << n) - 1
	var solve func(int, int) state
	solve = func(mask, last int) state {
		if ctx.Err() != nil {
			return state{}
		}
		if mask == full {
			return state{feasible: true, next: -1}
		}
		id := key{mask, last}
		if s, ok := memo[id]; ok {
			return s
		}
		var best state
		for j := 0; j < n; j++ {
			if mask&(1<<j) != 0 {
				continue
			}
			e := edge{true, 0}
			if last >= 0 {
				e = costs[last][j]
			}
			if !e.available {
				continue
			}
			z := solve(mask|(1<<j), j)
			if !z.feasible {
				continue
			}
			var score big.Int
			score.Add(&z.cost, big.NewInt(e.cost))
			if !best.feasible || score.Cmp(&best.cost) < 0 {
				best.feasible = true
				best.next = j
				best.cost.Set(&score)
			}
		}
		memo[id] = best
		return best
	}
	best := solve(0, -1)
	if !best.feasible {
		return al.Inputs{"feasible": false, "cost_decimal": nil, "order": nil}, nil
	}
	out := []any{}
	for mask, last := 0, -1; mask != full; {
		j := memo[key{mask, last}].next
		out = append(out, int64(j))
		mask |= 1 << j
		last = j
	}
	return al.Inputs{"feasible": true, "cost_decimal": best.cost.String(), "order": out}, nil
}

package std

import (
	"context"
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactOperationalWave48(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.minimum_unsplittable_commodity_route_cost_int", al.Ports{"node_count": al.Int, "arcs": al.Records, "commodities": al.Records}, w48Commodity},
		{"optimization.minimum_cost_resource_interval_assignment_int", al.Ports{"resource_count": al.Int, "requests": al.Array}, w48Intervals},
		{"optimization.minimum_cost_two_edge_connected_augmentation_int", al.Ports{"node_count": al.Int, "base_edges": al.Records, "candidate_edges": al.Records}, w48Augment},
		{"optimization.minimum_cost_capacity_tree_partition_int", al.Ports{"parents": al.Array, "demands": al.Array, "cut_costs": al.Array, "capacity": al.Int}, w48Tree},
	} {
		if err := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.ports, Output: al.Object, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v, e := op.fn(ctx, in)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			return v, e
		}}); err != nil {
			return err
		}
	}
	return nil
}

func w48Invalid() (any, error) { return nil, al.Reject(al.Invalid) }
func w48Limit() (any, error)   { return nil, al.Reject(al.Limit) }
func w48Array(v []int) []any {
	r := make([]any, len(v))
	for i, x := range v {
		r[i] = int64(x)
	}
	return r
}
func w48I64Array(v []int64) []any {
	r := make([]any, len(v))
	for i, x := range v {
		r[i] = x
	}
	return r
}
func w48Lex(a, b []int) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) < len(b)
}
func w48Same(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i, x := range a {
		if x != b[i] {
			return false
		}
	}
	return true
}
func w48PathLex(a, b [][]int) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		if !w48Same(a[i], b[i]) {
			return w48Lex(a[i], b[i])
		}
	}
	return len(a) < len(b)
}
func w48CopyPaths(p [][]int) [][]int {
	out := make([][]int, len(p))
	for i, v := range p {
		out[i] = append([]int{}, v...)
	}
	return out
}
func w48Records(v []any, fields ...string) ([]al.Inputs, error) {
	out := make([]al.Inputs, len(v))
	for i, raw := range v {
		m, ok := raw.(al.Inputs)
		if !ok || len(m) != len(fields) {
			return nil, al.Reject(al.Invalid)
		}
		for _, k := range fields {
			if _, ok := m[k]; !ok {
				return nil, al.Reject(al.Invalid)
			}
		}
		out[i] = m
	}
	return out, nil
}

type w48Arc struct{ capacity, unitCost int64 }
type w48Demand struct {
	source, target int
	quantity       int64
}
type w48Path struct {
	nodes, arcs []int
	cost        *big.Int
}

func w48Commodity(ctx context.Context, in al.Inputs) (any, error) {
	n64 := in["node_count"].(int64)
	rawArcs := in["arcs"].([]any)
	rawDemands := in["commodities"].([]any)
	if n64 > 5 || len(rawArcs) > 20 || len(rawDemands) > 4 {
		return w48Limit()
	}
	if n64 < 1 {
		return w48Invalid()
	}
	n := int(n64)
	arcRows, e := w48Records(rawArcs, "from", "to", "capacity", "unit_cost")
	if e != nil {
		return nil, e
	}
	demandRows, e := w48Records(rawDemands, "source", "target", "demand")
	if e != nil {
		return nil, e
	}
	idx := make([][]int, n)
	for i := range idx {
		idx[i] = make([]int, n)
		for j := range idx[i] {
			idx[i][j] = -1
		}
	}
	arcs := make([]w48Arc, len(arcRows))
	for i, row := range arcRows {
		a, aa := row["from"].(int64)
		b, bb := row["to"].(int64)
		cap, cc := row["capacity"].(int64)
		cost, dd := row["unit_cost"].(int64)
		if !aa || !bb || !cc || !dd || a < 0 || a >= n64 || b < 0 || b >= n64 || a == b || cap < 0 || cost < 0 || idx[a][b] >= 0 {
			return w48Invalid()
		}
		idx[a][b] = i
		arcs[i] = w48Arc{cap, cost}
	}
	demands := make([]w48Demand, len(demandRows))
	for i, row := range demandRows {
		a, aa := row["source"].(int64)
		b, bb := row["target"].(int64)
		q, cc := row["demand"].(int64)
		if !aa || !bb || !cc || a < 0 || a >= n64 || b < 0 || b >= n64 || a == b || q <= 0 {
			return w48Invalid()
		}
		demands[i] = w48Demand{int(a), int(b), q}
	}
	infeasible := func() (any, error) {
		return al.Inputs{"feasible": false, "cost": nil, "paths": []any{}, "arc_loads": []any{}}, nil
	}
	// Enumerate all individually admissible simple paths in ascending vertex order.
	choices := make([][]w48Path, len(demands))
	for i, d := range demands {
		visited := make([]bool, n)
		visited[d.source] = true
		path := []int{d.source}
		edges := []int{}
		var walk func(int, *big.Int) error
		walk = func(v int, c *big.Int) error {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			if v == d.target {
				choices[i] = append(choices[i], w48Path{append([]int{}, path...), append([]int{}, edges...), new(big.Int).Mul(c, big.NewInt(d.quantity))})
				return nil
			}
			for j := 0; j < n; j++ {
				a := idx[v][j]
				if visited[j] || a < 0 || arcs[a].capacity < d.quantity {
					continue
				}
				visited[j] = true
				path = append(path, j)
				edges = append(edges, a)
				if err := walk(j, new(big.Int).Add(c, big.NewInt(arcs[a].unitCost))); err != nil {
					return err
				}
				visited[j] = false
				path = path[:len(path)-1]
				edges = edges[:len(edges)-1]
			}
			return nil
		}
		if err := walk(d.source, new(big.Int)); err != nil {
			return nil, err
		}
		if len(choices[i]) == 0 {
			return infeasible()
		}
	}
	residual := make([]int64, len(arcs))
	for i, a := range arcs {
		residual[i] = a.capacity
	}
	selected := make([][]int, len(demands))
	var best *big.Int
	var bestPaths [][]int
	var bestLoads []int64
	var assign func(int, *big.Int) error
	assign = func(i int, c *big.Int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if best != nil && c.Cmp(best) > 0 {
			return nil
		}
		if i == len(demands) {
			if best == nil || c.Cmp(best) < 0 || (c.Cmp(best) == 0 && w48PathLex(selected, bestPaths)) {
				best = new(big.Int).Set(c)
				bestPaths = w48CopyPaths(selected)
				bestLoads = make([]int64, len(arcs))
				for j, a := range arcs {
					bestLoads[j] = a.capacity - residual[j]
				}
			}
			return nil
		}
		q := demands[i].quantity
		for _, p := range choices[i] {
			ok := true
			for _, a := range p.arcs {
				if residual[a] < q {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
			for _, a := range p.arcs {
				residual[a] -= q
			}
			selected[i] = p.nodes
			if err := assign(i+1, new(big.Int).Add(c, p.cost)); err != nil {
				return err
			}
			for _, a := range p.arcs {
				residual[a] += q
			}
		}
		return nil
	}
	if err := assign(0, new(big.Int)); err != nil {
		return nil, err
	}
	if best == nil {
		return infeasible()
	}
	paths := make([]any, len(bestPaths))
	for i, p := range bestPaths {
		paths[i] = w48Array(p)
	}
	return al.Inputs{"feasible": true, "cost": best.String(), "paths": paths, "arc_loads": w48I64Array(bestLoads)}, nil
}

type w48Interval struct {
	resource         int
	start, end, cost int64
}

func w48Intervals(ctx context.Context, in al.Inputs) (any, error) {
	count := in["resource_count"].(int64)
	raw := in["requests"].([]any)
	if count > 12 || len(raw) > 7 {
		return w48Limit()
	}
	if count < 0 {
		return w48Invalid()
	}
	requests := make([][]w48Interval, len(raw))
	for i, r := range raw {
		v, ok := r.([]any)
		if !ok {
			return w48Invalid()
		}
		if len(v) > 6 {
			return w48Limit()
		}
		items, e := w48Records(v, "resource", "start", "end", "cost")
		if e != nil {
			return nil, e
		}
		requests[i] = make([]w48Interval, len(items))
		for j, item := range items {
			resource, aa := item["resource"].(int64)
			start, bb := item["start"].(int64)
			end, cc := item["end"].(int64)
			cost, dd := item["cost"].(int64)
			if !aa || !bb || !cc || !dd || resource < 0 || resource >= count || start >= end {
				return w48Invalid()
			}
			requests[i][j] = w48Interval{int(resource), start, end, cost}
		}
	}
	var best *big.Int
	var witness []int
	selected := make([]int, len(requests))
	var dfs func(int, *big.Int) error
	dfs = func(i int, cost *big.Int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if i == len(requests) {
			if best == nil || cost.Cmp(best) < 0 || (cost.Cmp(best) == 0 && w48Lex(selected, witness)) {
				best = new(big.Int).Set(cost)
				witness = append([]int{}, selected...)
			}
			return nil
		}
		for j, x := range requests[i] {
			compatible := true
			for k := 0; k < i; k++ {
				y := requests[k][selected[k]]
				if x.resource == y.resource && x.start < y.end && y.start < x.end {
					compatible = false
					break
				}
			}
			if !compatible {
				continue
			}
			selected[i] = j
			if err := dfs(i+1, new(big.Int).Add(cost, big.NewInt(x.cost))); err != nil {
				return err
			}
		}
		return nil
	}
	if err := dfs(0, new(big.Int)); err != nil {
		return nil, err
	}
	if best == nil {
		return al.Inputs{"feasible": false, "cost": nil, "choices": []any{}}, nil
	}
	return al.Inputs{"feasible": true, "cost": best.String(), "choices": w48Array(witness)}, nil
}

type w48Edge struct {
	left, right int
	cost        int64
}

func w48Augment(ctx context.Context, in al.Inputs) (any, error) {
	n64 := in["node_count"].(int64)
	rawBase := in["base_edges"].([]any)
	rawCand := in["candidate_edges"].([]any)
	if n64 > 12 || len(rawBase) > 66 || len(rawCand) > 15 {
		return w48Limit()
	}
	if n64 < 1 {
		return w48Invalid()
	}
	n := int(n64)
	baseRows, e := w48Records(rawBase, "left", "right")
	if e != nil {
		return nil, e
	}
	candRows, e := w48Records(rawCand, "left", "right", "cost")
	if e != nil {
		return nil, e
	}
	seen := make([][]bool, n)
	for i := range seen {
		seen[i] = make([]bool, n)
	}
	read := func(rows []al.Inputs, weighted bool) ([]w48Edge, error) {
		out := make([]w48Edge, len(rows))
		for i, row := range rows {
			a, aa := row["left"].(int64)
			b, bb := row["right"].(int64)
			if !aa || !bb || a < 0 || a >= n64 || b < 0 || b >= n64 || a == b || seen[a][b] {
				return nil, al.Reject(al.Invalid)
			}
			seen[a][b] = true
			seen[b][a] = true
			var cost int64
			if weighted {
				var ok bool
				cost, ok = row["cost"].(int64)
				if !ok || cost < 0 {
					return nil, al.Reject(al.Invalid)
				}
			}
			out[i] = w48Edge{int(a), int(b), cost}
		}
		return out, nil
	}
	base, e := read(baseRows, false)
	if e != nil {
		return nil, e
	}
	cand, e := read(candRows, true)
	if e != nil {
		return nil, e
	}
	var best *big.Int
	var witness []int
	for mask := 0; mask < 1<<len(cand); mask++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		chosen := []int{}
		cost := new(big.Int)
		for i, x := range cand {
			if mask&(1<<i) != 0 {
				chosen = append(chosen, i)
				cost.Add(cost, big.NewInt(x.cost))
			}
		}
		if best != nil && cost.Cmp(best) > 0 {
			continue
		}
		adj := make([][]int, n)
		link := func(x w48Edge) {
			adj[x.left] = append(adj[x.left], x.right)
			adj[x.right] = append(adj[x.right], x.left)
		}
		for _, x := range base {
			link(x)
		}
		for _, i := range chosen {
			link(cand[i])
		}
		// A connected simple undirected graph is single-edge-failure resilient iff it has no bridge.
		timer := 0
		tin := make([]int, n)
		low := make([]int, n)
		bridge := false
		var visit func(int, int) error
		visit = func(v, parent int) error {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			timer++
			tin[v] = timer
			low[v] = timer
			for _, u := range adj[v] {
				if u == parent {
					continue
				}
				if tin[u] == 0 {
					if err := visit(u, v); err != nil {
						return err
					}
					if low[u] > tin[v] {
						bridge = true
					}
					if low[u] < low[v] {
						low[v] = low[u]
					}
				} else if tin[u] < low[v] {
					low[v] = tin[u]
				}
			}
			return nil
		}
		if err := visit(0, -1); err != nil {
			return nil, err
		}
		if timer != n || bridge {
			continue
		}
		if best == nil || cost.Cmp(best) < 0 || (cost.Cmp(best) == 0 && w48Lex(chosen, witness)) {
			best = cost
			witness = append([]int{}, chosen...)
		}
	}
	if best == nil {
		return al.Inputs{"feasible": false, "cost": nil, "selected": []any{}}, nil
	}
	return al.Inputs{"feasible": true, "cost": best.String(), "selected": w48Array(witness)}, nil
}

func w48Tree(ctx context.Context, in al.Inputs) (any, error) {
	rawParents := in["parents"].([]any)
	rawDemands := in["demands"].([]any)
	rawCosts := in["cut_costs"].([]any)
	capacity := in["capacity"].(int64)
	n := len(rawParents)
	if n > 17 || len(rawDemands) > 17 || len(rawCosts) > 17 {
		return w48Limit()
	}
	if n == 0 || len(rawDemands) != n || len(rawCosts) != n || capacity < 0 {
		return w48Invalid()
	}
	parents := make([]int, n)
	demands := make([]int64, n)
	costs := make([]int64, n)
	for i, v := range rawParents {
		p, pp := v.(int64)
		d, dd := rawDemands[i].(int64)
		c, cc := rawCosts[i].(int64)
		if !pp || !dd || !cc || d < 0 || c < 0 {
			return w48Invalid()
		}
		if i == 0 {
			if p != -1 || c != 0 {
				return w48Invalid()
			}
		} else if p < 0 || p >= int64(n) || p == int64(i) {
			return w48Invalid()
		}
		parents[i] = int(p)
		demands[i] = d
		costs[i] = c
	}
	// Every node must reach root zero without encountering a cycle.
	for i := 1; i < n; i++ {
		j := i
		for hops := 0; j != 0; hops++ {
			if hops >= n {
				return w48Invalid()
			}
			j = parents[j]
		}
	}
	infeasible := func() (any, error) {
		return al.Inputs{"feasible": false, "cost": nil, "cut_children": []any{}, "component_for_node": []any{}, "loads": []any{}}, nil
	}
	for _, d := range demands {
		if d > capacity {
			return infeasible()
		}
	}
	var best *big.Int
	var cuts, component []int
	var loads []any
	// A cut bit i-1 refers to the parent edge of node i.
	for mask := 0; mask < 1<<(n-1); mask++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		chosen := []int{}
		c := new(big.Int)
		for i := 1; i < n; i++ {
			if mask&(1<<(i-1)) != 0 {
				chosen = append(chosen, i)
				c.Add(c, big.NewInt(costs[i]))
			}
		}
		if best != nil && c.Cmp(best) > 0 {
			continue
		}
		// Identify each component by walking uncut parent links, then canonicalize
		// each component's representative to the least original node ordinal.
		root := make([]int, n)
		canonical := make([]int, n)
		for i := range canonical {
			canonical[i] = n
		}
		for i := 0; i < n; i++ {
			j := i
			for j != 0 && mask&(1<<(j-1)) == 0 {
				j = parents[j]
			}
			root[i] = j
			if i < canonical[j] {
				canonical[j] = i
			}
		}
		current := make([]int64, n)
		ok := true
		byNode := make([]int, n)
		for i, d := range demands {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			k := canonical[root[i]]
			byNode[i] = k
			if d > capacity-current[k] {
				ok = false
				break
			}
			current[k] += d
		}
		if !ok {
			continue
		}
		if best == nil || c.Cmp(best) < 0 || (c.Cmp(best) == 0 && w48Lex(chosen, cuts)) {
			best = c
			cuts = append([]int{}, chosen...)
			component = byNode
			loads = []any{}
			for j, k := range byNode {
				if j == k {
					loads = append(loads, al.Inputs{"component": int64(j), "load": current[j]})
				}
			}
		}
	}
	if best == nil {
		return infeasible()
	}
	return al.Inputs{"feasible": true, "cost": best.String(), "cut_children": w48Array(cuts), "component_for_node": w48Array(component), "loads": loads}, nil
}

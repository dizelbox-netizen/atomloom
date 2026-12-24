package std

import (
	"context"
	"math/big"
	"math/bits"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactCoordinationModels(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.minimum_synchronized_two_token_grid_steps", al.Ports{"grid": al.Array, "start_a": al.Array, "start_b": al.Array, "goal_a": al.Array, "goal_b": al.Array}, al.Object, cmGrid},
		{"optimization.minimum_precedence_weighted_completion_int", al.Ports{"jobs": al.Records, "arcs": al.Records}, al.Object, cmCompletion},
		{"records.audit_conflict_serializability_int", al.Ports{"observations": al.Records}, al.Object, cmSerial},
		{"optimization.audit_banker_safe_completion_int", al.Ports{"available": al.Array, "claims": al.Records}, al.Object, cmBanker},
		{"optimization.minimum_binary_tree_leaf_order_cost_int", al.Ports{"nodes": al.Records, "costs": al.Array}, al.Object, cmLeaf},
		{"optimization.minimum_undirected_closed_edge_coverage_int", al.Ports{"node_count": al.Int, "edges": al.Records}, al.Object, cmCoverage},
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
func cmInts(raw []any, cap int) ([]int64, error) {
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

func cmGrid(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["grid"].([]any)
	if len(raw) > 8 {
		return nil, al.Reject(al.Limit)
	}
	if len(raw) == 0 {
		return bad()
	}
	grid := [][]bool{}
	width := 0
	for _, v := range raw {
		r, ok := v.([]any)
		if !ok || len(r) == 0 || width > 0 && len(r) != width {
			return bad()
		}
		if len(r) > 8 {
			return nil, al.Reject(al.Limit)
		}
		width = len(r)
		row := []bool{}
		for _, v := range r {
			b, ok := v.(bool)
			if !ok {
				return bad()
			}
			row = append(row, b)
		}
		grid = append(grid, row)
	}
	coord := func(key string) (int, bool) {
		r := in[key].([]any)
		if len(r) != 2 {
			return 0, false
		}
		y, a := r[0].(int64)
		x, b := r[1].(int64)
		if !a || !b || y < 0 || y >= int64(len(grid)) || x < 0 || x >= int64(width) || !grid[y][x] {
			return 0, false
		}
		return int(y)*width + int(x), true
	}
	a, x := coord("start_a")
	b, y := coord("start_b")
	c, z := coord("goal_a")
	d, w := coord("goal_b")
	if !x || !y || !z || !w || a == b || c == d {
		return bad()
	}
	n := len(grid) * width
	start, goal := a*n+b, c*n+d
	moves := make([][]int, n)
	for i := 0; i < n; i++ {
		y, x := i/width, i%width
		if !grid[y][x] {
			continue
		}
		for _, m := range [5][2]int{{0, 0}, {-1, 0}, {0, -1}, {0, 1}, {1, 0}} {
			u, v := y+m[0], x+m[1]
			if u >= 0 && u < len(grid) && v >= 0 && v < width && grid[u][v] {
				moves[i] = append(moves[i], u*width+v)
			}
		}
	}
	prev := make([]int, n*n)
	for i := range prev {
		prev[i] = -1
	}
	prev[start] = start
	queue := []int{start}
	for len(queue) > 0 && prev[goal] < 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		i := queue[0]
		queue = queue[1:]
		a, b := i/n, i%n
		for _, p := range moves[a] {
			for _, q := range moves[b] {
				if p == q || p == b && q == a {
					continue
				}
				j := p*n + q
				if prev[j] < 0 {
					prev[j] = i
					queue = append(queue, j)
				}
			}
		}
	}
	if prev[goal] < 0 {
		return al.Inputs{"reachable": false, "steps": nil, "positions": nil}, nil
	}
	rev := []int{}
	for i := goal; ; i = prev[i] {
		rev = append(rev, i)
		if i == start {
			break
		}
	}
	out := []any{}
	for i := len(rev) - 1; i >= 0; i-- {
		a, b := rev[i]/n, rev[i]%n
		out = append(out, al.Inputs{"a": []any{int64(a / width), int64(a % width)}, "b": []any{int64(b / width), int64(b % width)}})
	}
	return al.Inputs{"reachable": true, "steps": int64(len(rev) - 1), "positions": out}, nil
}

func cmCompletion(ctx context.Context, in al.Inputs) (any, error) {
	raw, arcs := in["jobs"].([]any), in["arcs"].([]any)
	if len(raw) > 16 || len(arcs) > 120 {
		return nil, al.Reject(al.Limit)
	}
	type job struct{ duration, weight int64 }
	jobs := []job{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		d, x := r["duration"].(int64)
		w, y := r["weight"].(int64)
		if !x || !y || d <= 0 || w < 0 {
			return bad()
		}
		jobs = append(jobs, job{d, w})
	}
	n := len(jobs)
	pred := make([]int, n)
	for _, v := range arcs {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		a, x := r["from"].(int64)
		b, y := r["to"].(int64)
		if !x || !y || a < 0 || b < 0 || a >= int64(n) || b >= int64(n) || a == b || pred[b]&(1<<a) != 0 {
			return bad()
		}
		pred[b] |= 1 << a
	}
	full := (1 << n) - 1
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
	if done != full {
		return bad()
	}
	elapsed := make([]big.Int, full+1)
	for mask := 1; mask <= full; mask++ {
		i := bits.TrailingZeros(uint(mask))
		elapsed[mask].Add(&elapsed[mask&^(1<<i)], big.NewInt(jobs[i].duration))
	}
	cost := make([]big.Int, full+1)
	next := make([]int, full+1)
	for mask := full - 1; mask >= 0; mask-- {
		if mask%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		found := false
		for i, p := range pred {
			if mask&(1<<i) != 0 || p&^mask != 0 {
				continue
			}
			child := mask | (1 << i)
			var c big.Int
			c.Mul(&elapsed[child], big.NewInt(jobs[i].weight))
			c.Add(&c, &cost[child])
			if !found || c.Cmp(&cost[mask]) < 0 {
				found = true
				cost[mask].Set(&c)
				next[mask] = i
			}
		}
	}
	out := []any{}
	for mask := 0; mask != full; {
		i := next[mask]
		out = append(out, int64(i))
		mask |= 1 << i
	}
	return al.Inputs{"cost_decimal": cost[0].String(), "order": out}, nil
}

func cmSerial(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["observations"].([]any)
	if len(raw) > 512 {
		return nil, al.Reject(al.Limit)
	}
	type obs struct {
		tx, key int64
		write   bool
	}
	events := []obs{}
	ids := map[int64]int{}
	order := []int64{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return bad()
		}
		a, x := r["transaction"].(int64)
		b, y := r["key"].(int64)
		k, z := r["kind"].(string)
		if !x || !y || !z || k != "read" && k != "write" {
			return bad()
		}
		if _, ok := ids[a]; !ok {
			if len(order) == 64 {
				return nil, al.Reject(al.Limit)
			}
			ids[a] = len(order)
			order = append(order, a)
		}
		events = append(events, obs{a, b, k == "write"})
	}
	n := len(order)
	counts := make([][]int64, n)
	indegree := make([]int, n)
	for i := range counts {
		counts[i] = make([]int64, n)
	}
	for i, a := range events {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, b := range events[i+1:] {
			if a.tx != b.tx && a.key == b.key && (a.write || b.write) {
				p, q := ids[a.tx], ids[b.tx]
				if counts[p][q] == 0 {
					indegree[q]++
				}
				counts[p][q]++
			}
		}
	}
	arcs := []any{}
	for i, r := range counts {
		for j, c := range r {
			if c > 0 {
				arcs = append(arcs, al.Inputs{"from": order[i], "to": order[j], "conflicts": c})
			}
		}
	}
	used := make([]bool, n)
	out := []any{}
	for len(out) < n {
		i := -1
		for j, d := range indegree {
			if !used[j] && d == 0 {
				i = j
				break
			}
		}
		if i < 0 {
			return al.Inputs{"serializable": false, "arcs": arcs, "order": nil}, nil
		}
		used[i] = true
		out = append(out, order[i])
		for j, c := range counts[i] {
			if c > 0 {
				indegree[j]--
			}
		}
	}
	return al.Inputs{"serializable": true, "arcs": arcs, "order": out}, nil
}

func cmBanker(ctx context.Context, in al.Inputs) (any, error) {
	initial, e := cmInts(in["available"].([]any), 8)
	if e != nil {
		return nil, e
	}
	if len(initial) == 0 {
		return bad()
	}
	work := make([]big.Int, len(initial))
	for i, v := range initial {
		if v < 0 {
			return bad()
		}
		work[i].SetInt64(v)
	}
	raw := in["claims"].([]any)
	if len(raw) > 64 {
		return nil, al.Reject(al.Limit)
	}
	type job struct{ held, need []int64 }
	jobs := []job{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		a, x := r["allocated"].([]any)
		m, y := r["maximum"].([]any)
		if !x || !y || len(a) != len(initial) || len(m) != len(initial) {
			return bad()
		}
		held, e := cmInts(a, 8)
		if e != nil {
			return nil, e
		}
		maximum, e := cmInts(m, 8)
		if e != nil {
			return nil, e
		}
		need := []int64{}
		for i, v := range held {
			if v < 0 || maximum[i] < v {
				return bad()
			}
			need = append(need, maximum[i]-v)
		}
		jobs = append(jobs, job{held, need})
	}
	out := []any{}
	done := make([]bool, len(jobs))
	for len(out) < len(jobs) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		pick := -1
		for i, j := range jobs {
			if done[i] {
				continue
			}
			valid := true
			for k, n := range j.need {
				if work[k].Cmp(big.NewInt(n)) < 0 {
					valid = false
					break
				}
			}
			if valid {
				pick = i
				break
			}
		}
		if pick < 0 {
			break
		}
		done[pick] = true
		out = append(out, int64(pick))
		for i, v := range jobs[pick].held {
			work[i].Add(&work[i], big.NewInt(v))
		}
	}
	blocked := []any{}
	for i, j := range jobs {
		if done[i] {
			continue
		}
		d := []any{}
		for k, n := range j.need {
			var gap big.Int
			gap.Sub(big.NewInt(n), &work[k])
			if gap.Sign() < 0 {
				gap.SetInt64(0)
			}
			d = append(d, gap.String())
		}
		blocked = append(blocked, al.Inputs{"ordinal": int64(i), "deficits_decimal": d})
	}
	available := []any{}
	for i := range work {
		available = append(available, work[i].String())
	}
	return al.Inputs{"safe": len(blocked) == 0, "completion_order": out, "blocked": blocked, "work_decimal": available}, nil
}

type cmCost struct {
	valid  bool
	weight int64
}

func cmLeaf(ctx context.Context, in al.Inputs) (any, error) {
	raw, tr := in["nodes"].([]any), in["costs"].([]any)
	if len(raw) > 23 || len(tr) > 12 {
		return nil, al.Reject(al.Limit)
	}
	n, k := len(raw), len(tr)
	cost := [][]cmCost{}
	for _, v := range tr {
		r, ok := v.([]any)
		if !ok || len(r) != k {
			return bad()
		}
		row := []cmCost{}
		for _, v := range r {
			if v == nil {
				row = append(row, cmCost{})
				continue
			}
			w, ok := v.(int64)
			if !ok {
				return bad()
			}
			row = append(row, cmCost{true, w})
		}
		cost = append(cost, row)
	}
	if n == 0 {
		if k != 0 {
			return bad()
		}
		return al.Inputs{"feasible": true, "cost_decimal": "0", "order": []any{}}, nil
	}
	child := make([][]int, n)
	labels := make([]int, n)
	used := make([]bool, k)
	for i, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		p, x := r["parent"].(int64)
		l, y := r["leaf"].(int64)
		if !x || !y || i == 0 && p != -1 || i > 0 && (p < 0 || p >= int64(i)) || l < -1 || l >= int64(k) {
			return bad()
		}
		labels[i] = int(l)
		if i > 0 {
			child[p] = append(child[p], i)
		}
		if l >= 0 {
			if used[l] {
				return bad()
			}
			used[l] = true
		}
	}
	for _, b := range used {
		if !b {
			return bad()
		}
	}
	for i, l := range labels {
		if l < 0 && len(child[i]) != 2 || l >= 0 && len(child[i]) != 0 {
			return bad()
		}
	}
	type key struct{ first, last int }
	type state struct {
		cost big.Int
		path []int
	}
	dp := make([]map[key]*state, n)
	for i := n - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		dp[i] = map[key]*state{}
		l := labels[i]
		if l >= 0 {
			dp[i][key{l, l}] = &state{path: []int{l}}
			continue
		}
		for _, pair := range [2][2]int{{child[i][0], child[i][1]}, {child[i][1], child[i][0]}} {
			for a, u := range dp[pair[0]] {
				for b, v := range dp[pair[1]] {
					edge := cost[a.last][b.first]
					if !edge.valid {
						continue
					}
					var z big.Int
					z.Add(&u.cost, &v.cost)
					z.Add(&z, big.NewInt(edge.weight))
					path := append(slices.Clone(u.path), v.path...)
					p := key{a.first, b.last}
					best := dp[i][p]
					if best == nil || z.Cmp(&best.cost) < 0 || z.Cmp(&best.cost) == 0 && slices.Compare(path, best.path) < 0 {
						next := &state{path: path}
						next.cost.Set(&z)
						dp[i][p] = next
					}
				}
			}
		}
	}
	var best *state
	for _, s := range dp[0] {
		if best == nil || s.cost.Cmp(&best.cost) < 0 || s.cost.Cmp(&best.cost) == 0 && slices.Compare(s.path, best.path) < 0 {
			best = s
		}
	}
	if best == nil {
		return al.Inputs{"feasible": false, "cost_decimal": nil, "order": nil}, nil
	}
	out := []any{}
	for _, i := range best.path {
		out = append(out, int64(i))
	}
	return al.Inputs{"feasible": true, "cost_decimal": best.cost.String(), "order": out}, nil
}

func cmCoverage(ctx context.Context, in al.Inputs) (any, error) {
	n64 := in["node_count"].(int64)
	raw := in["edges"].([]any)
	if n64 > 12 || len(raw) > 66 {
		return nil, al.Reject(al.Limit)
	}
	if n64 < 0 {
		return bad()
	}
	n := int(n64)
	type edge struct {
		a, b int
		cost int64
	}
	edges := []edge{}
	adj := make([][]int, n)
	seen := map[[2]int64]bool{}
	dist := make([][]*big.Int, n)
	for i := range dist {
		dist[i] = make([]*big.Int, n)
		dist[i][i] = new(big.Int)
	}
	var base big.Int
	for i, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return bad()
		}
		a, x := r["left"].(int64)
		b, y := r["right"].(int64)
		w, z := r["weight"].(int64)
		if !x || !y || !z || a < 0 || b < 0 || a >= n64 || b >= n64 || a == b || w < 0 {
			return bad()
		}
		k := [2]int64{min(a, b), max(a, b)}
		if seen[k] {
			return bad()
		}
		seen[k] = true
		edges = append(edges, edge{int(a), int(b), w})
		adj[a] = append(adj[a], i)
		adj[b] = append(adj[b], i)
		dist[a][b] = big.NewInt(w)
		dist[b][a] = big.NewInt(w)
		base.Add(&base, big.NewInt(w))
	}
	for k := 0; k < n; k++ {
		for i := 0; i < n; i++ {
			for j := 0; j < n; j++ {
				if dist[i][k] == nil || dist[k][j] == nil {
					continue
				}
				v := new(big.Int).Add(dist[i][k], dist[k][j])
				if dist[i][j] == nil || v.Cmp(dist[i][j]) < 0 {
					dist[i][j] = v
				}
			}
		}
	}
	root := -1
	odd := []int{}
	for i, a := range adj {
		if len(a) == 0 {
			continue
		}
		if root < 0 {
			root = i
		} else if dist[root][i] == nil {
			return al.Inputs{"feasible": false, "cost_decimal": nil, "extra_decimal": nil, "augmentations": nil}, nil
		}
		if len(a)%2 != 0 {
			odd = append(odd, i)
		}
	}
	type state struct {
		cost    big.Int
		partner int
	}
	dp := map[int]*state{0: {}}
	var solve func(int) *state
	solve = func(mask int) *state {
		if ctx.Err() != nil {
			return &state{}
		}
		if s := dp[mask]; s != nil {
			return s
		}
		i := bits.TrailingZeros(uint(mask))
		remaining := mask &^ (1 << i)
		best := &state{partner: -1}
		for j := i + 1; j < len(odd); j++ {
			if remaining&(1<<j) == 0 {
				continue
			}
			sub := solve(remaining &^ (1 << j))
			var c big.Int
			c.Add(&sub.cost, dist[odd[i]][odd[j]])
			if best.partner < 0 || c.Cmp(&best.cost) < 0 {
				best.partner = j
				best.cost.Set(&c)
			}
		}
		dp[mask] = best
		return best
	}
	mask := (1 << len(odd)) - 1
	best := solve(mask)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	out := []any{}
	for mask != 0 {
		i := bits.TrailingZeros(uint(mask))
		j := dp[mask].partner
		a, b := odd[i], odd[j]
		prev := make([]int, n)
		via := make([]int, n)
		for i := range prev {
			prev[i] = -1
		}
		prev[a] = a
		queue := []int{a}
		for len(queue) > 0 && prev[b] < 0 {
			u := queue[0]
			queue = queue[1:]
			for _, q := range adj[u] {
				e := edges[q]
				v := e.a
				if v == u {
					v = e.b
				}
				if prev[v] >= 0 {
					continue
				}
				var z big.Int
				z.Add(big.NewInt(e.cost), dist[v][b])
				if z.Cmp(dist[u][b]) == 0 {
					prev[v] = u
					via[v] = q
					queue = append(queue, v)
				}
			}
		}
		rev := []int{}
		for v := b; v != a; v = prev[v] {
			rev = append(rev, via[v])
		}
		path := []any{}
		for j := len(rev) - 1; j >= 0; j-- {
			path = append(path, int64(rev[j]))
		}
		out = append(out, al.Inputs{"left": int64(a), "right": int64(b), "distance_decimal": dist[a][b].String(), "edge_ordinals": path})
		mask &^= (1 << i) | (1 << j)
	}
	var total big.Int
	total.Add(&base, &best.cost)
	return al.Inputs{"feasible": true, "cost_decimal": total.String(), "extra_decimal": best.cost.String(), "augmentations": out}, nil
}

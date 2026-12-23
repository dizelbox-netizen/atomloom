package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"slices"
)

func registerExactOperationalFeasibility(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		kind  al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.maximum_true_grid_rectangle", al.Ports{"grid": al.Array}, al.Object, operationalTrueRectangle},
		{"optimization.minimum_dag_path_cover", al.Ports{"node_count": al.Int, "edges": al.Records}, al.Object, operationalPathCover},
		{"optimization.first_fit_two_resource_bins_int", al.Ports{"items": al.Records, "capacity_a": al.Int, "capacity_b": al.Int}, al.Records, operationalResourceBins},
		{"optimization.maximum_interval_slot_matching_int", al.Ports{"requests": al.Records, "slots": al.Records}, al.Object, operationalSlotMatching},
		{"optimization.solve_difference_constraints_int", al.Ports{"variable_count": al.Int, "constraints": al.Records}, al.Object, operationalDifferenceConstraints},
		{"metrics.audit_replica_failure_scenarios_int", al.Ports{"node_count": al.Int, "required": al.Array, "placements": al.Records, "scenarios": al.Array}, al.Records, operationalReplicaScenarios},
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
func operationalTrueRectangle(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["grid"].([]any)
	if len(raw) > 64 {
		return nil, al.Reject(al.Limit)
	}
	grid := [][]bool{}
	columns := -1
	for _, v := range raw {
		row, ok := v.([]any)
		if !ok || columns >= 0 && len(row) != columns {
			return bad()
		}
		if len(row) > 64 {
			return nil, al.Reject(al.Limit)
		}
		columns = len(row)
		values := []bool{}
		for _, x := range row {
			b, ok := x.(bool)
			if !ok {
				return bad()
			}
			values = append(values, b)
		}
		grid = append(grid, values)
	}
	best := 0
	winner := [4]int{}
	for top := range grid {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		good := make([]bool, columns)
		for j := range good {
			good[j] = true
		}
		for bottom := top; bottom < len(grid); bottom++ {
			for j := range good {
				good[j] = good[j] && grid[bottom][j]
			}
			for left := 0; left < columns; {
				if !good[left] {
					left++
					continue
				}
				right := left + 1
				for right < columns && good[right] {
					right++
				}
				area := (bottom - top + 1) * (right - left)
				candidate := [4]int{top, left, bottom + 1, right}
				if area > best || area == best && slices.Compare(candidate[:], winner[:]) < 0 {
					best = area
					winner = candidate
				}
				left = right
			}
		}
	}
	var rect any
	if best > 0 {
		rect = al.Inputs{"top": int64(winner[0]), "left": int64(winner[1]), "bottom": int64(winner[2]), "right": int64(winner[3])}
	}
	return al.Inputs{"area": int64(best), "rectangle": rect}, nil
}
func operationalPathCover(ctx context.Context, in al.Inputs) (any, error) {
	n := in["node_count"].(int64)
	raw := in["edges"].([]any)
	if n > 64 || len(raw) > 512 {
		return nil, al.Reject(al.Limit)
	}
	if n < 0 {
		return bad()
	}
	adj := make([][]int, n)
	degree := make([]int, n)
	seen := map[[2]int64]bool{}
	for _, v := range raw {
		r := v.(al.Inputs)
		a, ok := r["from"].(int64)
		b, yes := r["to"].(int64)
		key := [2]int64{a, b}
		if len(r) != 2 || !ok || !yes || a < 0 || b < 0 || a >= n || b >= n || a == b || seen[key] {
			return bad()
		}
		seen[key] = true
		adj[a] = append(adj[a], int(b))
		degree[b]++
	}
	queue := []int{}
	for i, d := range degree {
		if d == 0 {
			queue = append(queue, i)
		}
		slices.Sort(adj[i])
	}
	for i := 0; i < len(queue); i++ {
		for _, v := range adj[queue[i]] {
			degree[v]--
			if degree[v] == 0 {
				queue = append(queue, v)
			}
		}
	}
	if len(queue) != int(n) {
		return bad()
	}
	parent := make([]int, n)
	next := make([]int, n)
	for i := range parent {
		parent[i] = -1
		next[i] = -1
	}
	var augment func(int, []bool) bool
	augment = func(u int, visited []bool) bool {
		for _, v := range adj[u] {
			if visited[v] {
				continue
			}
			visited[v] = true
			if parent[v] == -1 || augment(parent[v], visited) {
				parent[v] = u
				return true
			}
		}
		return false
	}
	for i := range adj {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		augment(i, make([]bool, n))
	}
	for v, u := range parent {
		if u >= 0 {
			next[u] = v
		}
	}
	paths := []any{}
	for i, p := range parent {
		if p < 0 {
			path := []any{}
			for u := i; u >= 0; u = next[u] {
				path = append(path, int64(u))
			}
			paths = append(paths, path)
		}
	}
	return al.Inputs{"path_count": int64(len(paths)), "paths": paths}, nil
}
func operationalResourceBins(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["items"].([]any)
	a, b := in["capacity_a"].(int64), in["capacity_b"].(int64)
	if len(rows) > 512 {
		return nil, al.Reject(al.Limit)
	}
	if a <= 0 || b <= 0 {
		return bad()
	}
	type bin struct {
		usedA, usedB int64
		members      []any
	}
	bins := []bin{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		x, ok := r["a"].(int64)
		y, yes := r["b"].(int64)
		if len(r) != 2 || !ok || !yes || x < 0 || y < 0 || x > a || y > b {
			return bad()
		}
		dest := -1
		for j, z := range bins {
			if x <= a-z.usedA && y <= b-z.usedB {
				dest = j
				break
			}
		}
		if dest < 0 {
			dest = len(bins)
			bins = append(bins, bin{members: []any{}})
		}
		j := &bins[dest]
		j.usedA += x
		j.usedB += y
		j.members = append(j.members, int64(i))
	}
	out := []any{}
	for i, z := range bins {
		out = append(out, al.Inputs{"bin_ordinal": int64(i), "item_ordinals": z.members, "used_a": z.usedA, "used_b": z.usedB})
	}
	return out, nil
}
func operationalSlotMatching(ctx context.Context, in al.Inputs) (any, error) {
	raw, slots := in["requests"].([]any), in["slots"].([]any)
	if len(raw) > 256 || len(slots) > 256 {
		return nil, al.Reject(al.Limit)
	}
	type req struct {
		earliest, latest int64
		assigned         bool
	}
	reqs := []req{}
	for _, v := range raw {
		r := v.(al.Inputs)
		a, aok := r["earliest"].(int64)
		b, bok := r["latest"].(int64)
		if len(r) != 2 || !aok || !bok || a > b {
			return bad()
		}
		reqs = append(reqs, req{earliest: a, latest: b})
	}
	out := []any{}
	var previous int64
	for i, v := range slots {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		tick, a := r["tick"].(int64)
		capacity, b := r["capacity"].(int64)
		if len(r) != 2 || !a || !b || capacity <= 0 || i > 0 && tick <= previous {
			return bad()
		}
		previous = tick
		for j := int64(0); j < min(capacity, int64(len(reqs))); j++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			chosen := -1
			for k, q := range reqs {
				if !q.assigned && q.earliest <= tick && tick <= q.latest && (chosen < 0 || q.latest < reqs[chosen].latest) {
					chosen = k
				}
			}
			if chosen < 0 {
				break
			}
			reqs[chosen].assigned = true
			out = append(out, al.Inputs{"request_ordinal": int64(chosen), "slot_ordinal": int64(i), "tick": tick})
		}
	}
	missing := []any{}
	for i, q := range reqs {
		if !q.assigned {
			missing = append(missing, int64(i))
		}
	}
	return al.Inputs{"matched": out, "unmatched_ordinals": missing}, nil
}
func operationalDifferenceConstraints(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["constraints"].([]any)
	n := in["variable_count"].(int64)
	if n > 64 || len(raw) > 512 {
		return nil, al.Reject(al.Limit)
	}
	if n < 0 {
		return bad()
	}
	type edge struct {
		from, to int64
		bound    *big.Int
	}
	edges := []edge{}
	for _, v := range raw {
		r := v.(al.Inputs)
		a, aok := r["from"].(int64)
		b, bok := r["to"].(int64)
		w, wok := r["bound"].(int64)
		if len(r) != 3 || !aok || !bok || !wok || a < 0 || a >= n || b < 0 || b >= n {
			return bad()
		}
		edges = append(edges, edge{a, b, big.NewInt(w)})
	}
	d := make([]*big.Int, n)
	for i := range d {
		d[i] = new(big.Int)
	}
	for i := int64(0); i < n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		changed := false
		for _, e := range edges {
			candidate := new(big.Int).Add(d[e.from], e.bound)
			if candidate.Cmp(d[e.to]) < 0 {
				d[e.to] = candidate
				changed = true
			}
		}
		if !changed {
			break
		}
		if i == n-1 {
			return al.Inputs{"feasible": false, "potentials_decimal": nil}, nil
		}
	}
	out := []any{}
	for _, q := range d {
		out = append(out, new(big.Int).Sub(q, d[0]).String())
	}
	return al.Inputs{"feasible": true, "potentials_decimal": out}, nil
}
func operationalReplicaScenarios(ctx context.Context, in al.Inputs) (any, error) {
	n := in["node_count"].(int64)
	requirements, placements, scenarios := in["required"].([]any), in["placements"].([]any), in["scenarios"].([]any)
	if n > 64 || len(requirements) > 64 || len(placements) > 512 || len(scenarios) > 128 {
		return nil, al.Reject(al.Limit)
	}
	if n < 0 {
		return bad()
	}
	required := []int64{}
	for _, v := range requirements {
		x, ok := v.(int64)
		if !ok || x <= 0 {
			return bad()
		}
		required = append(required, x)
	}
	type place struct {
		node, service int64
		units         *big.Int
	}
	p := []place{}
	seen := map[[2]int64]bool{}
	for _, v := range placements {
		r := v.(al.Inputs)
		node, a := r["node"].(int64)
		service, b := r["service"].(int64)
		units, c := r["units"].(int64)
		key := [2]int64{node, service}
		if len(r) != 3 || !a || !b || !c || node < 0 || node >= n || service < 0 || service >= int64(len(required)) || units <= 0 || seen[key] {
			return bad()
		}
		seen[key] = true
		p = append(p, place{node, service, big.NewInt(units)})
	}
	out := []any{}
	for i, v := range scenarios {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		failed, ok := v.([]any)
		if !ok || int64(len(failed)) > n {
			return bad()
		}
		var mask uint64
		for _, raw := range failed {
			x, ok := raw.(int64)
			if !ok || x < 0 || x >= n || mask&(uint64(1)<<x) != 0 {
				return bad()
			}
			mask |= uint64(1) << x
		}
		counts := make([]*big.Int, len(required))
		for j := range counts {
			counts[j] = new(big.Int)
		}
		for _, r := range p {
			if mask&(uint64(1)<<r.node) == 0 {
				counts[r.service].Add(counts[r.service], r.units)
			}
		}
		deficits := []any{}
		for j, min := range required {
			d := new(big.Int).Sub(big.NewInt(min), counts[j])
			if d.Sign() > 0 {
				deficits = append(deficits, al.Inputs{"service_ordinal": int64(j), "missing_units_decimal": d.String()})
			}
		}
		out = append(out, al.Inputs{"scenario_ordinal": int64(i), "covered": len(deficits) == 0, "deficits": deficits})
	}
	return out, nil
}

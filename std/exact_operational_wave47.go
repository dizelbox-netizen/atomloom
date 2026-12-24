package std

import (
	"context"
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactOperationalWave47(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.minimum_quadratic_facility_assignment_int", al.Ports{"flows": al.Array, "distances": al.Array}, w47Facility},
		{"optimization.minimum_cost_battery_dispatch_int", al.Ports{"demand": al.Array, "prices": al.Array, "capacity": al.Int, "initial": al.Int, "terminal": al.Int, "max_change": al.Int}, w47Battery},
		{"optimization.minimum_capacity_incompatible_batches_int", al.Ports{"weights": al.Array, "capacity": al.Int, "incompatibilities": al.Records}, w47Batches},
		{"optimization.minimum_mean_directed_cycle_int", al.Ports{"node_count": al.Int, "edges": al.Records}, w47Cycle},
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

func w47Invalid() (any, error) { return nil, al.Reject(al.Invalid) }
func w47Limit() (any, error)   { return nil, al.Reject(al.Limit) }
func w47Ints(raw []any, nonnegative bool) ([]int64, error) {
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
func w47Matrix(raw []any, n int) ([][]int64, error) {
	if len(raw) != n {
		return nil, al.Reject(al.Invalid)
	}
	m := make([][]int64, n)
	for i, r := range raw {
		a, ok := r.([]any)
		if !ok || len(a) != n {
			return nil, al.Reject(al.Invalid)
		}
		v, e := w47Ints(a, true)
		if e != nil {
			return nil, e
		}
		m[i] = v
	}
	return m, nil
}
func w47Array(v []int) []any {
	r := make([]any, len(v))
	for i, x := range v {
		r[i] = int64(x)
	}
	return r
}
func w47Lex(a, b []int) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) < len(b)
}

func w47Facility(ctx context.Context, in al.Inputs) (any, error) {
	f := in["flows"].([]any)
	d := in["distances"].([]any)
	n := len(f)
	if n > 8 || len(d) > 8 {
		return w47Limit()
	}
	flows, e := w47Matrix(f, n)
	if e != nil {
		return nil, e
	}
	dist, e := w47Matrix(d, n)
	if e != nil {
		return nil, e
	}
	p := make([]int, n)
	used := make([]bool, n)
	var best *big.Int
	var assignment []int
	var dfs func(int) error
	dfs = func(i int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if i == n {
			c := new(big.Int)
			for a := 0; a < n; a++ {
				for b := 0; b < n; b++ {
					t := new(big.Int).Mul(big.NewInt(flows[a][b]), big.NewInt(dist[p[a]][p[b]]))
					c.Add(c, t)
				}
			}
			if best == nil || c.Cmp(best) < 0 {
				best = c
				assignment = append([]int{}, p...)
			}
			return nil
		}
		for j := 0; j < n; j++ {
			if used[j] {
				continue
			}
			used[j] = true
			p[i] = j
			if e := dfs(i + 1); e != nil {
				return e
			}
			used[j] = false
		}
		return nil
	}
	if e := dfs(0); e != nil {
		return nil, e
	}
	return al.Inputs{"cost": best.String(), "locations": w47Array(assignment)}, nil
}

type w47BatteryEntry struct {
	cost      *big.Int
	states    []int
	purchased []string
}

func w47Battery(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["demand"].([]any)
	pr := in["prices"].([]any)
	capacity := in["capacity"].(int64)
	initial := in["initial"].(int64)
	terminal := in["terminal"].(int64)
	rate := in["max_change"].(int64)
	if len(raw) > 12 || len(pr) > 12 || capacity > 12 || rate > 12 {
		return w47Limit()
	}
	if len(raw) != len(pr) || capacity < 0 || rate < 0 || initial < 0 || initial > capacity || terminal < 0 || terminal > capacity {
		return w47Invalid()
	}
	demand, e := w47Ints(raw, true)
	if e != nil {
		return nil, e
	}
	prices, e := w47Ints(pr, false)
	if e != nil {
		return nil, e
	}
	dp := make([]*w47BatteryEntry, int(capacity)+1)
	dp[int(initial)] = &w47BatteryEntry{cost: new(big.Int), states: []int{int(initial)}, purchased: []string{}}
	for t, q := range demand {
		next := make([]*w47BatteryEntry, len(dp))
		for i, p := range dp {
			if p == nil {
				continue
			}
			for j := range next {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				delta := int64(j - i)
				if delta > rate || delta < -rate {
					continue
				}
				buy := new(big.Int).Add(big.NewInt(q), big.NewInt(delta))
				if buy.Sign() < 0 {
					continue
				}
				c := new(big.Int).Add(p.cost, new(big.Int).Mul(buy, big.NewInt(prices[t])))
				states := append(append([]int{}, p.states...), j)
				if next[j] == nil || c.Cmp(next[j].cost) < 0 || (c.Cmp(next[j].cost) == 0 && w47Lex(states, next[j].states)) {
					next[j] = &w47BatteryEntry{cost: c, states: states, purchased: append(append([]string{}, p.purchased...), buy.String())}
				}
			}
		}
		dp = next
	}
	p := dp[int(terminal)]
	if p == nil {
		return al.Inputs{"feasible": false, "cost": nil, "states": []any{}, "purchased": []any{}}, nil
	}
	bought := make([]any, len(p.purchased))
	for i, v := range p.purchased {
		bought[i] = v
	}
	return al.Inputs{"feasible": true, "cost": p.cost.String(), "states": w47Array(p.states), "purchased": bought}, nil
}

func w47Batches(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["weights"].([]any)
	records := in["incompatibilities"].([]any)
	cap := in["capacity"].(int64)
	n := len(raw)
	if n > 10 || len(records) > 45 {
		return w47Limit()
	}
	if cap <= 0 {
		return w47Invalid()
	}
	weights, e := w47Ints(raw, true)
	if e != nil {
		return nil, e
	}
	incompatible := make([][]bool, n)
	for i := range incompatible {
		incompatible[i] = make([]bool, n)
	}
	for _, r := range records {
		m, ok := r.(al.Inputs)
		if !ok || len(m) != 2 {
			return w47Invalid()
		}
		a, x := m["left"].(int64)
		b, y := m["right"].(int64)
		if !x || !y || a < 0 || a >= int64(n) || b < 0 || b >= int64(n) || a == b || incompatible[a][b] {
			return w47Invalid()
		}
		incompatible[a][b] = true
		incompatible[b][a] = true
	}
	feasible := true
	for _, w := range weights {
		if w == 0 {
			return w47Invalid()
		}
		if w > cap {
			feasible = false
		}
	}
	if !feasible {
		return al.Inputs{"feasible": false, "batch_count": nil, "assignment": []any{}}, nil
	}
	p := make([]int, n)
	loads := make([]int64, n)
	best := n + 1
	var assignment []int
	var dfs func(int, int) error
	dfs = func(i, k int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if k > best {
			return nil
		}
		if i == n {
			if k < best || (k == best && w47Lex(p, assignment)) {
				best = k
				assignment = append([]int{}, p...)
			}
			return nil
		}
		for j := 0; j <= k && j < n; j++ {
			if weights[i] > cap-loads[j] {
				continue
			}
			ok := true
			for z := 0; z < i; z++ {
				if p[z] == j && incompatible[i][z] {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
			p[i] = j
			loads[j] += weights[i]
			kk := k
			if j == k {
				kk++
			}
			if e := dfs(i+1, kk); e != nil {
				return e
			}
			loads[j] -= weights[i]
		}
		return nil
	}
	if e := dfs(0, 0); e != nil {
		return nil, e
	}
	return al.Inputs{"feasible": true, "batch_count": int64(best), "assignment": w47Array(assignment)}, nil
}

func w47Cycle(ctx context.Context, in al.Inputs) (any, error) {
	count := in["node_count"].(int64)
	records := in["edges"].([]any)
	if count > 8 || len(records) > 64 {
		return w47Limit()
	}
	if count < 0 {
		return w47Invalid()
	}
	n := int(count)
	m := make([][]*big.Int, n)
	for i := range m {
		m[i] = make([]*big.Int, n)
	}
	for _, r := range records {
		x, ok := r.(al.Inputs)
		if !ok || len(x) != 3 {
			return w47Invalid()
		}
		a, aa := x["from"].(int64)
		b, bb := x["to"].(int64)
		c, cc := x["cost"].(int64)
		if !aa || !bb || !cc || a < 0 || a >= count || b < 0 || b >= count || m[a][b] != nil {
			return w47Invalid()
		}
		m[a][b] = big.NewInt(c)
	}
	var best *big.Rat
	var cycle []int
	var total *big.Int
	visited := make([]bool, n)
	path := make([]int, 0, n)
	var dfs func(int, int, *big.Int) error
	dfs = func(start, last int, cost *big.Int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if edge := m[last][start]; edge != nil {
			c := new(big.Int).Add(cost, edge)
			mean := new(big.Rat).SetFrac(c, big.NewInt(int64(len(path))))
			if best == nil || mean.Cmp(best) < 0 || (mean.Cmp(best) == 0 && w47Lex(path, cycle)) {
				best = mean
				cycle = append([]int{}, path...)
				total = c
			}
		}
		for j := start + 1; j < n; j++ {
			if visited[j] || m[last][j] == nil {
				continue
			}
			visited[j] = true
			path = append(path, j)
			if e := dfs(start, j, new(big.Int).Add(cost, m[last][j])); e != nil {
				return e
			}
			path = path[:len(path)-1]
			visited[j] = false
		}
		return nil
	}
	for i := 0; i < n; i++ {
		visited[i] = true
		path = append(path, i)
		if e := dfs(i, i, new(big.Int)); e != nil {
			return nil, e
		}
		path = path[:0]
		visited[i] = false
	}
	if best == nil {
		return al.Inputs{"feasible": false, "mean": nil, "total": nil, "cycle": []any{}}, nil
	}
	return al.Inputs{"feasible": true, "mean": al.Inputs{"numerator": best.Num().String(), "denominator": best.Denom().String()}, "total": total.String(), "cycle": w47Array(cycle)}, nil
}

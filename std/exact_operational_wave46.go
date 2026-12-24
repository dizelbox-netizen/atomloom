package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
)

func registerExactOperationalWave46(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.minimum_cost_worker_shift_roster_int", al.Ports{"costs": al.Array, "max_shifts": al.Array}, w46Roster},
		{"optimization.minimum_job_shop_makespan_int", al.Ports{"jobs": al.Array, "machine_count": al.Int}, w46Shop},
		{"optimization.minimum_capacitated_vehicle_routes_int", al.Ports{"costs": al.Array, "demands": al.Array, "capacity": al.Int, "vehicle_count": al.Int}, w46Routes},
		{"optimization.minimum_resource_constrained_project_makespan_int", al.Ports{"tasks": al.Records, "capacity": al.Int, "horizon": al.Int}, w46Project},
		{"optimization.minimum_capacitated_facility_location_int", al.Ports{"costs": al.Array, "demands": al.Array, "capacities": al.Array, "opening_costs": al.Array}, w46Facility},
		{"optimization.maximum_dependency_reliable_project_selection_int", al.Ports{"projects": al.Records, "budget": al.Int, "minimum_reliability_per_million": al.Int}, w46Selection},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.ports, Output: al.Object, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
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
func w46Ints(v []any, nonneg bool) ([]int64, error) {
	a := make([]int64, len(v))
	for i, x := range v {
		z, ok := x.(int64)
		if !ok || (nonneg && z < 0) {
			return nil, al.Reject(al.Invalid)
		}
		a[i] = z
	}
	return a, nil
}
func w46NullableMatrix(raw []any, cols int) ([][]*big.Int, error) {
	m := make([][]*big.Int, len(raw))
	for i, v := range raw {
		r, ok := v.([]any)
		if !ok || len(r) != cols {
			return nil, al.Reject(al.Invalid)
		}
		m[i] = make([]*big.Int, cols)
		for j, x := range r {
			if x == nil {
				continue
			}
			z, ok := x.(int64)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			m[i][j] = big.NewInt(z)
		}
	}
	return m, nil
}
func w46Roster(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["costs"].([]any)
	limits := in["max_shifts"].([]any)
	if len(raw) > 7 || len(limits) > 6 {
		return w44Limit()
	}
	cap, e := w46Ints(limits, true)
	if e != nil {
		return nil, e
	}
	m, e := w46NullableMatrix(raw, len(cap))
	if e != nil {
		return nil, e
	}
	n := len(m)
	p := make([]int, n)
	var best *big.Int
	order := []int{}
	var rec func(int, *big.Int) error
	rec = func(i int, c *big.Int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if i == n {
			if best == nil || c.Cmp(best) < 0 {
				best = new(big.Int).Set(c)
				order = append([]int{}, p...)
			}
			return nil
		}
		for j, v := range m[i] {
			if v == nil || cap[j] == 0 || (i > 0 && p[i-1] == j) {
				continue
			}
			cap[j]--
			p[i] = j
			if e := rec(i+1, new(big.Int).Add(c, v)); e != nil {
				return e
			}
			cap[j]++
		}
		return nil
	}
	if e := rec(0, new(big.Int)); e != nil {
		return nil, e
	}
	if best == nil {
		return al.Inputs{"feasible": false, "cost": nil, "workers": []any{}}, nil
	}
	return al.Inputs{"feasible": true, "cost": best.String(), "workers": w44Array(order)}, nil
}
func w46Shop(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["jobs"].([]any)
	mc := in["machine_count"].(int64)
	if len(raw) > 8 || mc > 8 {
		return w44Limit()
	}
	if mc < 1 {
		return w44Invalid()
	}
	type task struct {
		m int
		d int64
	}
	jobs := [][]task{}
	total := 0
	for _, v := range raw {
		r, ok := v.([]any)
		if !ok {
			return w44Invalid()
		}
		if len(r) > 8 {
			return w44Limit()
		}
		j := []task{}
		for _, x := range r {
			q, ok := x.(al.Inputs)
			if !ok || len(q) != 2 {
				return w44Invalid()
			}
			m, a := q["machine"].(int64)
			d, b := q["duration"].(int64)
			if !a || !b || m < 0 || m >= mc || d <= 0 {
				return w44Invalid()
			}
			j = append(j, task{int(m), d})
			total++
		}
		jobs = append(jobs, j)
	}
	if total > 8 {
		return w44Limit()
	}
	idx := make([]int, len(jobs))
	jt := make([]*big.Int, len(jobs))
	mt := make([]*big.Int, int(mc))
	for i := range jt {
		jt[i] = new(big.Int)
	}
	for i := range mt {
		mt[i] = new(big.Int)
	}
	path := make([]int, total)
	bestOrder := []int{}
	var best *big.Int
	var rec func(int) error
	rec = func(k int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if k == total {
			v := new(big.Int)
			for _, z := range jt {
				if z.Cmp(v) > 0 {
					v.Set(z)
				}
			}
			if best == nil || v.Cmp(best) < 0 {
				best = v
				bestOrder = append([]int{}, path...)
			}
			return nil
		}
		for j, t := range jobs {
			if idx[j] >= len(t) {
				continue
			}
			q := t[idx[j]]
			a, b := jt[j], mt[q.m]
			start := a
			if b.Cmp(a) > 0 {
				start = b
			}
			end := new(big.Int).Add(start, big.NewInt(q.d))
			jt[j] = end
			mt[q.m] = end
			path[k] = j
			idx[j]++
			if e := rec(k + 1); e != nil {
				return e
			}
			idx[j]--
			jt[j] = a
			mt[q.m] = b
		}
		return nil
	}
	if e := rec(0); e != nil {
		return nil, e
	}
	return al.Inputs{"makespan": best.String(), "job_dispatch": w44Array(bestOrder)}, nil
}
func w46Routes(ctx context.Context, in al.Inputs) (any, error) {
	ds := in["demands"].([]any)
	raw := in["costs"].([]any)
	cap := in["capacity"].(int64)
	vc := in["vehicle_count"].(int64)
	n := len(ds)
	if n > 7 || len(raw) > 8 || vc > 7 {
		return w44Limit()
	}
	if cap < 0 || vc < 0 {
		return w44Invalid()
	}
	d, e := w46Ints(ds, true)
	if e != nil {
		return nil, e
	}
	m, e := w45Matrix(raw, n+1)
	if e != nil {
		return nil, e
	}
	for _, row := range m {
		for _, v := range row {
			if v < 0 {
				return w44Invalid()
			}
		}
	}
	var best *big.Int
	order := []int{}
	cuts := 0
	e = w44Perm(ctx, n, func(p []int) {
		if n == 0 {
			best = new(big.Int)
			return
		}
		for mask := 0; mask < 1<<(n-1); mask++ {
			if ctx.Err() != nil {
				return
			}
			s := new(big.Int)
			left := cap
			prev := 0
			vehicles := 1
			ok := true
			for i, j := range p {
				if d[j] > left {
					ok = false
					break
				}
				left -= d[j]
				s.Add(s, big.NewInt(m[prev][j+1]))
				prev = j + 1
				if i == n-1 || mask&(1<<i) != 0 {
					s.Add(s, big.NewInt(m[prev][0]))
					prev = 0
					left = cap
					if i < n-1 {
						vehicles++
					}
				}
			}
			if ok && int64(vehicles) <= vc && (best == nil || s.Cmp(best) < 0) {
				best = s
				order = append([]int{}, p...)
				cuts = mask
			}
		}
	})
	if e != nil {
		return nil, e
	}
	routes := []any{}
	if best == nil {
		return al.Inputs{"feasible": false, "cost": nil, "routes": routes}, nil
	}
	a := []any{}
	for i, j := range order {
		a = append(a, int64(j))
		if i == n-1 || cuts&(1<<i) != 0 {
			routes = append(routes, a)
			a = []any{}
		}
	}
	return al.Inputs{"feasible": true, "cost": best.String(), "routes": routes}, nil
}
func w46Project(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["tasks"].([]any)
	cap := in["capacity"].(int64)
	h := in["horizon"].(int64)
	n := len(raw)
	if n > 5 || h > 10 {
		return w44Limit()
	}
	if cap < 0 || h < 0 {
		return w44Invalid()
	}
	type task struct {
		d      int
		demand int64
		pre    []int
	}
	ts := []task{}
	for i, v := range raw {
		q, ok := v.(al.Inputs)
		if !ok || len(q) != 3 {
			return w44Invalid()
		}
		d, x := q["duration"].(int64)
		a, y := q["demand"].(int64)
		p, z := q["predecessors"].([]any)
		if !x || !y || !z || d <= 0 || a < 0 {
			return w44Invalid()
		}
		if d > 10 {
			return w44Limit()
		}
		if len(p) > 5 {
			return w44Limit()
		}
		t := task{int(d), a, []int{}}
		seen := map[int64]bool{}
		for _, v := range p {
			j, ok := v.(int64)
			if !ok || j < 0 || j >= int64(n) || j == int64(i) || seen[j] {
				return w44Invalid()
			}
			seen[j] = true
			t.pre = append(t.pre, int(j))
		}
		ts = append(ts, t)
	}
	starts := make([]int, n)
	use := make([]int64, int(h))
	best := int(h) + 1
	order := []int{}
	var rec func(int, int) error
	rec = func(i, span int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if i == n {
			for j, t := range ts {
				for _, p := range t.pre {
					if starts[p]+ts[p].d > starts[j] {
						return nil
					}
				}
			}
			if span < best {
				best = span
				order = append([]int{}, starts...)
			}
			return nil
		}
		t := ts[i]
		for s := 0; s+t.d <= int(h); s++ {
			ok := true
			for k := s; k < s+t.d; k++ {
				if t.demand > cap-use[k] {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
			for k := s; k < s+t.d; k++ {
				use[k] += t.demand
			}
			starts[i] = s
			next := span
			if s+t.d > next {
				next = s + t.d
			}
			if next < best {
				if e := rec(i+1, next); e != nil {
					return e
				}
			}
			for k := s; k < s+t.d; k++ {
				use[k] -= t.demand
			}
		}
		return nil
	}
	if e := rec(0, 0); e != nil {
		return nil, e
	}
	if best > int(h) {
		return al.Inputs{"feasible": false, "makespan": nil, "starts": []any{}}, nil
	}
	return al.Inputs{"feasible": true, "makespan": int64(best), "starts": w44Array(order)}, nil
}
func w46Facility(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["costs"].([]any)
	ds := in["demands"].([]any)
	cs := in["capacities"].([]any)
	os := in["opening_costs"].([]any)
	n := len(ds)
	k := len(cs)
	if n > 7 || k > 5 || len(raw) > 7 || len(os) > 5 {
		return w44Limit()
	}
	if len(raw) != n || len(os) != k {
		return w44Invalid()
	}
	d, e := w46Ints(ds, true)
	if e != nil {
		return nil, e
	}
	cap, e := w46Ints(cs, true)
	if e != nil {
		return nil, e
	}
	opening, e := w46Ints(os, true)
	if e != nil {
		return nil, e
	}
	m, e := w46NullableMatrix(raw, k)
	if e != nil {
		return nil, e
	}
	p := make([]int, n)
	order := []int{}
	var best *big.Int
	used := make([]int, k)
	var rec func(int, *big.Int) error
	rec = func(i int, c *big.Int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if i == n {
			if best == nil || c.Cmp(best) < 0 {
				best = new(big.Int).Set(c)
				order = append([]int{}, p...)
			}
			return nil
		}
		for j, v := range m[i] {
			if v == nil || d[i] > cap[j] {
				continue
			}
			next := new(big.Int).Add(c, v)
			if used[j] == 0 {
				next.Add(next, big.NewInt(opening[j]))
			}
			used[j]++
			cap[j] -= d[i]
			p[i] = j
			if e := rec(i+1, next); e != nil {
				return e
			}
			used[j]--
			cap[j] += d[i]
		}
		return nil
	}
	if e := rec(0, new(big.Int)); e != nil {
		return nil, e
	}
	if best == nil {
		return al.Inputs{"feasible": false, "cost": nil, "facilities": []any{}}, nil
	}
	return al.Inputs{"feasible": true, "cost": best.String(), "facilities": w44Array(order)}, nil
}
func w46Selection(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["projects"].([]any)
	budget := in["budget"].(int64)
	min := in["minimum_reliability_per_million"].(int64)
	n := len(raw)
	if n > 16 {
		return w44Limit()
	}
	if budget < 0 || min < 0 || min > 1000000 {
		return w44Invalid()
	}
	type project struct {
		cost, reward, prob int64
		pre                int
	}
	ps := []project{}
	for i, v := range raw {
		q, ok := v.(al.Inputs)
		if !ok || len(q) != 4 {
			return w44Invalid()
		}
		c, a := q["cost"].(int64)
		w, b := q["reward"].(int64)
		p, z := q["reliability_per_million"].(int64)
		pre, x := q["prerequisites"].([]any)
		if !a || !b || !z || !x || c < 0 || p < 0 || p > 1000000 {
			return w44Invalid()
		}
		if len(pre) > 16 {
			return w44Limit()
		}
		mask := 0
		for _, v := range pre {
			j, ok := v.(int64)
			if !ok || j < 0 || j >= int64(n) || j == int64(i) || mask&(1<<j) != 0 {
				return w44Invalid()
			}
			mask |= 1 << j
		}
		ps = append(ps, project{c, w, p, mask})
	}
	// Prerequisites denote a directed acyclic dependency graph.
	done := 0
	for j := 0; j < n; j++ {
		found := -1
		for i, p := range ps {
			if done&(1<<i) == 0 && p.pre&done == p.pre {
				found = i
				break
			}
		}
		if found < 0 {
			return w44Invalid()
		}
		done |= 1 << found
	}
	best := new(big.Int)
	chosen := 0
	million := big.NewInt(1000000)
	for mask := 1; mask < 1<<n; mask++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		left := budget
		reward := new(big.Int)
		num, den := big.NewInt(1), big.NewInt(1)
		ok := true
		for i, p := range ps {
			if mask&(1<<i) == 0 {
				continue
			}
			if p.pre&mask != p.pre || p.cost > left {
				ok = false
				break
			}
			left -= p.cost
			reward.Add(reward, big.NewInt(p.reward))
			num.Mul(num, big.NewInt(p.prob))
			den.Mul(den, million)
		}
		if ok && new(big.Int).Mul(num, million).Cmp(new(big.Int).Mul(den, big.NewInt(min))) >= 0 && reward.Cmp(best) > 0 {
			best = reward
			chosen = mask
		}
	}
	return al.Inputs{"reward": best.String(), "indices": w45Indices(chosen, n)}, nil
}

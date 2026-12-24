package std

import (
	"context"
	"math/big"
	"math/bits"
	"slices"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerPlanningWave57(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.minimum_unrelated_machine_makespan_int", al.Ports{"durations": al.Array}, w57Unrelated},
		{"optimization.minimum_release_weighted_completion_int", al.Ports{"jobs": al.Records, "start_tick": al.Int}, w57Release},
		{"optimization.minimum_no_wait_flow_shop_makespan_int", al.Ports{"jobs": al.Records}, w57NoWait},
		{"optimization.minimum_parallel_batch_completion_int", al.Ports{"jobs": al.Records, "capacity": al.Int}, w57Batch},
		{"optimization.minimum_project_mode_cost_int", al.Ports{"tasks": al.Records, "arcs": al.Records, "deadline": al.Int}, w57Project},
		{"optimization.schedule_calendar_preemptive_deadlines_int", al.Ports{"jobs": al.Records, "availability": al.Records}, w57Calendar},
		{"optimization.minimum_periodic_service_gap_int", al.Ports{"ticks": al.Array, "period": al.Int, "k": al.Int}, w57Periodic},
		{"optimization.minimum_worker_continuity_switches_int", al.Ports{"availability": al.Array, "demand": al.Array}, w57Continuity},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v, e := a.fn(ctx, in)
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
func w57N(n int64) *big.Int         { return big.NewInt(n) }
func w57Add(a, b *big.Int) *big.Int { return new(big.Int).Add(a, b) }
func w57Array(v any, max int, nonempty bool) ([]any, error) {
	x, ok := v.([]any)
	if !ok || nonempty && len(x) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(x) > max {
		return nil, al.Reject(al.Limit)
	}
	return x, nil
}
func w57Field(m al.Inputs, k string) (int64, bool) { v, ok := m[k].(int64); return v, ok }
func w57Ints(xs []int) []any {
	r := make([]any, len(xs))
	for i, v := range xs {
		r[i] = int64(v)
	}
	return r
}
func w57Strings(xs []*big.Int) []any {
	r := make([]any, len(xs))
	for i, v := range xs {
		r[i] = v.String()
	}
	return r
}
func w57Infeasible() al.Inputs { return al.Inputs{"feasible": false} }
func w57Permute(ctx context.Context, n int, visit func([]int)) error {
	order := make([]int, n)
	var walk func(int, int) error
	walk = func(p, mask int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if p == n {
			visit(order)
			return nil
		}
		for i := 0; i < n; i++ {
			if mask&(1<<i) == 0 {
				order[p] = i
				if e := walk(p+1, mask|1<<i); e != nil {
					return e
				}
			}
		}
		return nil
	}
	return walk(0, 0)
}
func w57Unrelated(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := w57Array(in["durations"], 10, true)
	if e != nil {
		return nil, e
	}
	var ds [][]int64
	m := 0
	for i, v := range rows {
		row, e := w57Array(v, 4, true)
		if e != nil {
			return nil, e
		}
		if i == 0 {
			m = len(row)
		} else if len(row) != m {
			return nil, al.Reject(al.Invalid)
		}
		rr := make([]int64, m)
		for j, x := range row {
			if x == nil {
				continue
			}
			n, ok := x.(int64)
			if !ok || n <= 0 {
				return nil, al.Reject(al.Invalid)
			}
			rr[j] = n
		}
		ds = append(ds, rr)
	}
	loads := make([]*big.Int, m)
	for i := range loads {
		loads[i] = new(big.Int)
	}
	path := make([]int, len(rows))
	var best *big.Int
	var choice []int
	var bestLoads []*big.Int
	var dfs func(int) error
	dfs = func(i int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		peak := new(big.Int)
		for _, l := range loads {
			if l.Cmp(peak) > 0 {
				peak.Set(l)
			}
		}
		if best != nil && peak.Cmp(best) >= 0 {
			return nil
		} // lexicographic DFS; any tie is later
		if i == len(ds) {
			best = peak
			choice = slices.Clone(path)
			bestLoads = make([]*big.Int, m)
			for j, l := range loads {
				bestLoads[j] = new(big.Int).Set(l)
			}
			return nil
		}
		for j, d := range ds[i] {
			if d == 0 {
				continue
			}
			path[i] = j
			loads[j].Add(loads[j], w57N(d))
			if e := dfs(i + 1); e != nil {
				return e
			}
			loads[j].Sub(loads[j], w57N(d))
		}
		return nil
	}
	if e := dfs(0); e != nil {
		return nil, e
	}
	if best == nil {
		return w57Infeasible(), nil
	}
	return al.Inputs{"feasible": true, "makespan": best.String(), "assignment": w57Ints(choice), "loads": w57Strings(bestLoads)}, nil
}

type w57Job struct{ release, duration, weight int64 }

func w57Release(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := w57Array(in["jobs"], 8, true)
	if e != nil {
		return nil, e
	}
	start, ok := in["start_tick"].(int64)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	jobs := []w57Job{}
	for _, v := range raw {
		m, ok := v.(al.Inputs)
		if !ok || len(m) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		r, a := w57Field(m, "release")
		d, b := w57Field(m, "duration")
		w, c := w57Field(m, "weight")
		if !a || !b || !c || d <= 0 || w <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		jobs = append(jobs, w57Job{r, d, w})
	}
	var best *big.Int
	var chosen []int
	var witness []any
	e = w57Permute(ctx, len(jobs), func(order []int) {
		t := w57N(start)
		total := new(big.Int)
		schedule := []any{}
		for _, i := range order {
			j := jobs[i]
			if t.Cmp(w57N(j.release)) < 0 {
				t = w57N(j.release)
			}
			begin := t
			t = w57Add(t, w57N(j.duration))
			total.Add(total, new(big.Int).Mul(new(big.Int).Sub(t, w57N(start)), w57N(j.weight)))
			schedule = append(schedule, al.Inputs{"job": int64(i), "start": begin.String(), "end": t.String()})
		}
		if best == nil || total.Cmp(best) < 0 {
			best = total
			chosen = slices.Clone(order)
			witness = schedule
		}
	})
	if e != nil {
		return nil, e
	}
	return al.Inputs{"objective": best.String(), "order": w57Ints(chosen), "schedule": witness}, nil
}
func w57NoWait(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := w57Array(in["jobs"], 8, true)
	if e != nil {
		return nil, e
	}
	type pair struct{ a, b int64 }
	jobs := []pair{}
	for _, v := range raw {
		m, ok := v.(al.Inputs)
		if !ok || len(m) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		a, x := w57Field(m, "first")
		b, y := w57Field(m, "second")
		if !x || !y || a <= 0 || b <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		jobs = append(jobs, pair{a, b})
	}
	var best *big.Int
	var chosen []int
	var witness []any
	e = w57Permute(ctx, len(jobs), func(order []int) {
		start := new(big.Int)
		var end1, end2 *big.Int
		schedule := []any{}
		for _, i := range order {
			j := jobs[i]
			if end1 != nil {
				start = new(big.Int).Set(end1)
				afterSecond := new(big.Int).Sub(end2, w57N(j.a))
				if afterSecond.Cmp(start) > 0 {
					start = afterSecond
				}
			}
			end1 = w57Add(start, w57N(j.a))
			end2 = w57Add(end1, w57N(j.b))
			schedule = append(schedule, al.Inputs{"job": int64(i), "first_start": start.String(), "second_start": end1.String(), "end": end2.String()})
		}
		if best == nil || end2.Cmp(best) < 0 {
			best = end2
			chosen = slices.Clone(order)
			witness = schedule
		}
	})
	if e != nil {
		return nil, e
	}
	return al.Inputs{"makespan": best.String(), "order": w57Ints(chosen), "schedule": witness}, nil
}
func w57Batch(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := w57Array(in["jobs"], 12, true)
	if e != nil {
		return nil, e
	}
	cap, ok := in["capacity"].(int64)
	if !ok || cap <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	type job struct{ s, d, w int64 }
	jobs := []job{}
	for _, v := range raw {
		m, ok := v.(al.Inputs)
		if !ok || len(m) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		s, a := w57Field(m, "size")
		d, b := w57Field(m, "duration")
		w, c := w57Field(m, "weight")
		if !a || !b || !c || s <= 0 || d <= 0 || w <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		jobs = append(jobs, job{s, d, w})
	}
	n := 1 << len(jobs)
	weights := make([]*big.Int, n)
	sizes := make([]*big.Int, n)
	dur := make([]int64, n)
	valid := make([]bool, n)
	weights[0] = new(big.Int)
	sizes[0] = new(big.Int)
	for m := 1; m < n; m++ {
		i := bits.TrailingZeros(uint(m))
		p := m & (m - 1)
		j := jobs[i]
		weights[m] = w57Add(weights[p], w57N(j.w))
		sizes[m] = w57Add(sizes[p], w57N(j.s))
		dur[m] = max(dur[p], j.d)
		valid[m] = sizes[m].Cmp(w57N(cap)) <= 0
	}
	dp := make([]*big.Int, n)
	choice := make([]int, n)
	dp[0] = new(big.Int)
	for m := 1; m < n; m++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for sub := m; sub > 0; sub = (sub - 1) & m {
			if !valid[sub] || dp[m^sub] == nil {
				continue
			}
			value := w57Add(new(big.Int).Mul(w57N(dur[sub]), weights[m]), dp[m^sub])
			if dp[m] == nil || value.Cmp(dp[m]) < 0 || value.Cmp(dp[m]) == 0 && sub < choice[m] {
				dp[m] = value
				choice[m] = sub
			}
		}
	}
	if dp[n-1] == nil {
		return w57Infeasible(), nil
	}
	t := new(big.Int)
	batches := []any{}
	for m := n - 1; m > 0; {
		sub := choice[m]
		members := []int{}
		for i := range jobs {
			if sub&(1<<i) != 0 {
				members = append(members, i)
			}
		}
		end := w57Add(t, w57N(dur[sub]))
		batches = append(batches, al.Inputs{"jobs": w57Ints(members), "start": t.String(), "end": end.String()})
		t = end
		m ^= sub
	}
	return al.Inputs{"feasible": true, "objective": dp[n-1].String(), "batches": batches}, nil
}
func w57Project(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := w57Array(in["tasks"], 10, true)
	if e != nil {
		return nil, e
	}
	deadline, ok := in["deadline"].(int64)
	if !ok || deadline < 0 {
		return nil, al.Reject(al.Invalid)
	}
	type mode struct{ d, c int64 }
	tasks := [][]mode{}
	product := 1
	for _, v := range raw {
		m, ok := v.(al.Inputs)
		if !ok || len(m) != 1 {
			return nil, al.Reject(al.Invalid)
		}
		modes, e := w57Array(m["modes"], 4, true)
		if e != nil {
			return nil, e
		}
		product *= len(modes)
		if product > 65536 {
			return nil, al.Reject(al.Limit)
		}
		row := []mode{}
		for _, v := range modes {
			a, ok := v.(al.Inputs)
			if !ok || len(a) != 2 {
				return nil, al.Reject(al.Invalid)
			}
			d, x := w57Field(a, "duration")
			c, y := w57Field(a, "cost")
			if !x || !y || d <= 0 || c < 0 {
				return nil, al.Reject(al.Invalid)
			}
			row = append(row, mode{d, c})
		}
		tasks = append(tasks, row)
	}
	arcs, e := w57Array(in["arcs"], 45, false)
	if e != nil {
		return nil, e
	}
	n := len(tasks)
	pred := make([]int, n)
	for _, v := range arcs {
		m, ok := v.(al.Inputs)
		if !ok || len(m) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		a, x := w57Field(m, "from")
		b, y := w57Field(m, "to")
		if !x || !y || a < 0 || a >= int64(n) || b < 0 || b >= int64(n) || a == b || pred[b]&(1<<a) != 0 {
			return nil, al.Reject(al.Invalid)
		}
		pred[b] |= 1 << a
	}
	topo := []int{}
	done := 0
	for len(topo) < n {
		found := false
		for i := 0; i < n; i++ {
			if done&(1<<i) == 0 && pred[i]&^done == 0 {
				topo = append(topo, i)
				done |= 1 << i
				found = true
				break
			}
		}
		if !found {
			return nil, al.Reject(al.Invalid)
		}
	}
	path := make([]int, n)
	var best, span *big.Int
	var chosen []int
	var witness []any
	var dfs func(int, *big.Int) error
	dfs = func(i int, cost *big.Int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if best != nil && cost.Cmp(best) >= 0 {
			return nil
		}
		if i < n {
			for j, m := range tasks[i] {
				path[i] = j
				if e := dfs(i+1, w57Add(cost, w57N(m.c))); e != nil {
					return e
				}
			}
			return nil
		}
		ends := make([]*big.Int, n)
		starts := make([]*big.Int, n)
		peak := new(big.Int)
		for _, t := range topo {
			start := new(big.Int)
			for j := 0; j < n; j++ {
				if pred[t]&(1<<j) != 0 && ends[j].Cmp(start) > 0 {
					start.Set(ends[j])
				}
			}
			starts[t] = start
			ends[t] = w57Add(start, w57N(tasks[t][path[t]].d))
			if ends[t].Cmp(peak) > 0 {
				peak.Set(ends[t])
			}
		}
		if peak.Cmp(w57N(deadline)) > 0 {
			return nil
		}
		best = new(big.Int).Set(cost)
		span = peak
		chosen = slices.Clone(path)
		witness = []any{}
		for i := range tasks {
			witness = append(witness, al.Inputs{"task": int64(i), "mode": int64(path[i]), "start": starts[i].String(), "end": ends[i].String()})
		}
		return nil
	}
	if e := dfs(0, new(big.Int)); e != nil {
		return nil, e
	}
	if best == nil {
		return w57Infeasible(), nil
	}
	return al.Inputs{"feasible": true, "cost": best.String(), "makespan": span.String(), "modes": w57Ints(chosen), "schedule": witness}, nil
}
func w57Calendar(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := w57Array(in["jobs"], 128, false)
	if e != nil {
		return nil, e
	}
	availability, e := w57Array(in["availability"], 128, false)
	if e != nil {
		return nil, e
	}
	type job struct{ release, deadline, remaining int64 }
	jobs := []job{}
	for _, v := range raw {
		m, ok := v.(al.Inputs)
		if !ok || len(m) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		r, a := w57Field(m, "release")
		d, b := w57Field(m, "deadline")
		p, c := w57Field(m, "duration")
		if !a || !b || !c || d <= r || p <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		jobs = append(jobs, job{r, d, p})
	}
	type interval struct{ start, end int64 }
	cal := []interval{}
	for _, v := range availability {
		m, ok := v.(al.Inputs)
		if !ok || len(m) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		a, x := w57Field(m, "start")
		b, y := w57Field(m, "end")
		if !x || !y || a >= b {
			return nil, al.Reject(al.Invalid)
		}
		cal = append(cal, interval{a, b})
	}
	sort.Slice(cal, func(i, j int) bool { return cal[i].start < cal[j].start })
	for i := 1; i < len(cal); i++ {
		if cal[i].start < cal[i-1].end {
			return nil, al.Reject(al.Invalid)
		}
	}
	missed := func(i int) any { return al.Inputs{"feasible": false, "missed_job": int64(i), "segments": []any{}} }
	segments := []any{}
	for _, iv := range cal {
		t := iv.start
		for t < iv.end {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			best := -1
			expired := -1
			next := iv.end
			for i, j := range jobs {
				if j.remaining == 0 {
					continue
				}
				if j.deadline <= t {
					if expired < 0 || j.deadline < jobs[expired].deadline {
						expired = i
					}
					continue
				}
				if j.release <= t {
					if best < 0 || j.deadline < jobs[best].deadline {
						best = i
					}
				} else if j.release < next {
					next = j.release
				}
			}
			if expired >= 0 {
				return missed(expired), nil
			}
			if best < 0 {
				t = next
				continue
			}
			j := &jobs[best]
			end := min(next, j.deadline)
			finish := w57Add(w57N(t), w57N(j.remaining))
			if finish.Cmp(w57N(end)) < 0 {
				end = finish.Int64()
			}
			delta := new(big.Int).Sub(w57N(end), w57N(t))
			j.remaining -= delta.Int64()
			segments = append(segments, al.Inputs{"job": int64(best), "start": t, "end": end})
			t = end
		}
	}
	best := -1
	for i, j := range jobs {
		if j.remaining > 0 && (best < 0 || j.deadline < jobs[best].deadline) {
			best = i
		}
	}
	if best >= 0 {
		return missed(best), nil
	}
	return al.Inputs{"feasible": true, "missed_job": nil, "segments": segments}, nil
}
func w57Periodic(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := w57Array(in["ticks"], 18, true)
	if e != nil {
		return nil, e
	}
	period, a := in["period"].(int64)
	k, b := in["k"].(int64)
	if !a || !b || period <= 0 || k < 1 || k > int64(len(raw)) {
		return nil, al.Reject(al.Invalid)
	}
	ticks := []int64{}
	seen := map[int64]bool{}
	for _, v := range raw {
		t, ok := v.(int64)
		if !ok || t < 0 || t >= period || seen[t] {
			return nil, al.Reject(al.Invalid)
		}
		seen[t] = true
		ticks = append(ticks, t)
	}
	slices.Sort(ticks)
	best := int64(0)
	var chosen []int64
	path := []int64{}
	var dfs func(int) error
	dfs = func(i int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if len(path) == int(k) {
			peak := period - (path[len(path)-1] - path[0])
			for j := 1; j < len(path); j++ {
				peak = max(peak, path[j]-path[j-1])
			}
			if chosen == nil || peak < best {
				chosen = slices.Clone(path)
				best = peak
			}
			return nil
		}
		for j := i; j <= len(ticks)-(int(k)-len(path)); j++ {
			path = append(path, ticks[j])
			if e := dfs(j + 1); e != nil {
				return e
			}
			path = path[:len(path)-1]
		}
		return nil
	}
	if e := dfs(0); e != nil {
		return nil, e
	}
	out := []any{}
	for _, v := range chosen {
		out = append(out, v)
	}
	return al.Inputs{"max_gap": best, "selected": out}, nil
}
func w57Continuity(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := w57Array(in["availability"], 16, true)
	if e != nil {
		return nil, e
	}
	demand, e := w57Array(in["demand"], 16, true)
	if e != nil {
		return nil, e
	}
	if len(raw) != len(demand) {
		return nil, al.Reject(al.Invalid)
	}
	type layer struct{ mask, demand int }
	layers := []layer{}
	n := 0
	for i, v := range raw {
		row, e := w57Array(v, 10, true)
		if e != nil {
			return nil, e
		}
		if i == 0 {
			n = len(row)
		} else if len(row) != n {
			return nil, al.Reject(al.Invalid)
		}
		d, ok := demand[i].(int64)
		if !ok || d < 0 || d > int64(n) {
			return nil, al.Reject(al.Invalid)
		}
		mask := 0
		for j, x := range row {
			b, ok := x.(bool)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if b {
				mask |= 1 << j
			}
		}
		layers = append(layers, layer{mask, int(d)})
	}
	type state struct {
		cost int
		path []int
	}
	dp := map[int]state{0: {0, []int{}}}
	work := 0
	for _, l := range layers {
		next := map[int]state{}
		for m := 0; m < 1<<n; m++ {
			if m&^l.mask != 0 || bits.OnesCount(uint(m)) != l.demand {
				continue
			}
			for prev, s := range dp {
				work++
				if work > 2000000 {
					return nil, al.Reject(al.Limit)
				}
				if work%256 == 0 && ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				cost := s.cost + bits.OnesCount(uint(prev^m))
				old, ok := next[m]
				if !ok || cost < old.cost || cost == old.cost && slices.Compare(s.path, old.path[:len(s.path)]) < 0 {
					next[m] = state{cost, append(slices.Clone(s.path), m)}
				}
			}
		}
		if len(next) == 0 {
			return w57Infeasible(), nil
		}
		dp = next
	}
	best := -1
	var path []int
	for mask, s := range dp {
		cost := s.cost + bits.OnesCount(uint(mask))
		if best < 0 || cost < best || cost == best && slices.Compare(s.path, path) < 0 {
			best = cost
			path = s.path
		}
	}
	slots := []any{}
	for _, m := range path {
		members := []int{}
		for j := 0; j < n; j++ {
			if m&(1<<j) != 0 {
				members = append(members, j)
			}
		}
		slots = append(slots, w57Ints(members))
	}
	return al.Inputs{"feasible": true, "switches": int64(best), "assignments": slots}, nil
}

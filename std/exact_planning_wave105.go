package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"math/bits"
	"sort"
	"strconv"
	"strings"
)

func registerPlanningWave105(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "optimization.enumerate_resource_calendar_start_support_int", Version: "1.0.0", Inputs: al.Ports{"tasks": al.Records, "capacity": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: p105Support},
		{Descriptor: al.Spec{Name: "optimization.minimum_resource_calendar_overtime_cost_int", Version: "1.0.0", Inputs: al.Ports{"tasks": al.Records, "base": al.Array, "extra": al.Array, "rates": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: p105Overtime},
		{Descriptor: al.Spec{Name: "optimization.minimum_weighted_earliness_tardiness_calendar_int", Version: "1.0.0", Inputs: al.Ports{"jobs": al.Records, "horizon": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: p105EarlyLate},
		{Descriptor: al.Spec{Name: "optimization.minimum_open_shop_makespan_int", Version: "1.0.0", Inputs: al.Ports{"durations": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: p105Open},
		{Descriptor: al.Spec{Name: "optimization.minimum_blocking_flow_shop_permutation_makespan_int", Version: "1.0.0", Inputs: al.Ports{"durations": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: p105Blocking},
		{Descriptor: al.Spec{Name: "optimization.minimum_job_sequence_scenario_regret_int", Version: "1.0.0", Inputs: al.Ports{"durations": al.Array, "weights": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: p105Regret},
		{Descriptor: al.Spec{Name: "optimization.minimum_family_batch_changeover_completion_int", Version: "1.0.0", Inputs: al.Ports{"jobs": al.Records, "capacity": al.Int, "initial_setup": al.Array, "setup": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: p105Batch},
		{Descriptor: al.Spec{Name: "optimization.find_periodic_phase_collision_free_int", Version: "1.0.0", Inputs: al.Ports{"tasks": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: p105Periodic},
		{Descriptor: al.Spec{Name: "optimization.minimum_replanning_start_deviation_int", Version: "1.0.0", Inputs: al.Ports{"tasks": al.Records, "capacity": al.Array, "baseline": al.Array, "weights": al.Array, "frozen": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: p105Replan},
		{Descriptor: al.Spec{Name: "optimization.find_deletion_minimal_calendar_task_conflict_int", Version: "1.0.0", Inputs: al.Ports{"tasks": al.Records, "capacity": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: p105Conflict},
		{Descriptor: al.Spec{Name: "optimization.minimum_preemptive_slot_restart_cost_int", Version: "1.0.0", Inputs: al.Ports{"jobs": al.Records, "slot_costs": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: p105Restart},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}

const p105Cap = 250000
const p105Amount int64 = 1000000

func p105Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func p105Int(v any, lo, hi int64) (int, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return int(x), nil
}
func p105Arr(v any, lo, hi int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func p105Nums(ctx context.Context, v any, lo, hi int, min, max int64) ([]int64, error) {
	a, e := r80Ints(ctx, v, lo, hi)
	if e != nil {
		return nil, e
	}
	for _, x := range a {
		if x < min {
			return nil, al.Reject(al.Invalid)
		}
		if x > max {
			return nil, al.Reject(al.Limit)
		}
	}
	return a, nil
}
func p105Matrix(ctx context.Context, v any, rlo, rhi, clo, chi int, min, max int64) ([][]int64, error) {
	raw, e := p105Arr(v, rlo, rhi)
	if e != nil {
		return nil, e
	}
	o := make([][]int64, len(raw))
	for i, r := range raw {
		if i > 0 {
			clo, chi = len(o[0]), len(o[0])
		}
		o[i], e = p105Nums(ctx, r, clo, chi, min, max)
		if e != nil {
			return nil, e
		}
	}
	return o, nil
}
func p105Lex(a, b []int) bool {
	if b == nil {
		return true
	}
	for i, x := range a {
		if x != b[i] {
			return x < b[i]
		}
	}
	return false
}
func p105Copy(a []int) []int { return append([]int{}, a...) }
func p105Tick(ctx context.Context, b *int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	*b++
	if *b > p105Cap {
		return al.Reject(al.Limit)
	}
	return nil
}

type p105Task struct {
	d, lo, hi int
	need      []int64
	pred      []int
}
type p105Plan struct {
	tasks []p105Task
	cap   [][]int64
	h, r  int
}

func p105ParsePlan(ctx context.Context, t, c any) (p105Plan, error) {
	var p p105Plan
	var e error
	p.cap, e = p105Matrix(ctx, c, 1, 3, 1, 16, 0, p105Amount)
	if e != nil {
		return p, e
	}
	p.r, p.h = len(p.cap), len(p.cap[0])
	raw, e := p105Arr(t, 1, 7)
	if e != nil {
		return p, e
	}
	p.tasks = make([]p105Task, len(raw))
	n := len(raw)
	for i, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 5 {
			return p, al.Reject(al.Invalid)
		}
		d, e := p105Int(r["duration"], 1, int64(p.h))
		if e != nil {
			return p, e
		}
		lo, e := p105Int(r["earliest"], 0, int64(p.h-d))
		if e != nil {
			return p, e
		}
		hi, e := p105Int(r["latest"], int64(lo), int64(p.h-d))
		if e != nil {
			return p, e
		}
		need, e := p105Nums(ctx, r["demands"], p.r, p.r, 0, p105Amount)
		if e != nil {
			return p, e
		}
		pr, e := r80Ints(ctx, r["predecessors"], 0, n-1)
		if e != nil {
			return p, e
		}
		seen := map[int64]bool{}
		pred := []int{}
		for _, x := range pr {
			if x < 0 || x >= int64(n) || x == int64(i) || seen[x] {
				return p, al.Reject(al.Invalid)
			}
			seen[x] = true
			pred = append(pred, int(x))
		}
		p.tasks[i] = p105Task{d, lo, hi, need, pred}
	}
	// Require precedence graph acyclic even if no feasible schedule exists.
	done := map[int]bool{}
	for range p.tasks {
		found := -1
		for i, t := range p.tasks {
			if done[i] {
				continue
			}
			ok := true
			for _, j := range t.pred {
				if !done[j] {
					ok = false
				}
			}
			if ok {
				found = i
				break
			}
		}
		if found < 0 {
			return p, al.Reject(al.Invalid)
		}
		done[found] = true
	}
	return p, nil
}

// Enumerates finite task start vectors in ordinal/start lex order. Callback can stop early.
func p105Enumerate(ctx context.Context, p p105Plan, mask int, forced []int, budget *int, visit func([]int, [][]int64) bool) (bool, error) {
	n := len(p.tasks)
	starts := make([]int, n)
	for i := range starts {
		starts[i] = -1
	}
	load := make([][]int64, p.r)
	for r := range load {
		load[r] = make([]int64, p.h)
	}
	found := false
	var dfs func(int) (bool, error)
	dfs = func(i int) (bool, error) {
		if e := p105Tick(ctx, budget); e != nil {
			return false, e
		}
		if i == n {
			found = true
			return visit(starts, load), nil
		}
		if mask&(1<<i) == 0 {
			return dfs(i + 1)
		}
		t := p.tasks[i]
		for s := t.lo; s <= t.hi; s++ {
			if forced != nil && forced[i] >= 0 && forced[i] != s {
				continue
			}
			ok := true
			for _, j := range t.pred {
				if starts[j] >= 0 && starts[j]+p.tasks[j].d > s {
					ok = false
				}
			}
			// Future-index predecessor constraints are tested once both endpoints are assigned.
			for j := 0; j < i; j++ {
				if starts[j] < 0 {
					continue
				}
				for _, a := range p.tasks[j].pred {
					if a == i && s+t.d > starts[j] {
						ok = false
					}
				}
			}
			for r := 0; r < p.r && ok; r++ {
				for q := s; q < s+t.d; q++ {
					if load[r][q]+t.need[r] > p.cap[r][q] {
						ok = false
						break
					}
				}
			}
			if !ok {
				continue
			}
			starts[i] = s
			for r := 0; r < p.r; r++ {
				for q := s; q < s+t.d; q++ {
					load[r][q] += t.need[r]
				}
			}
			stop, e := dfs(i + 1)
			for r := 0; r < p.r; r++ {
				for q := s; q < s+t.d; q++ {
					load[r][q] -= t.need[r]
				}
			}
			starts[i] = -1
			if e != nil || stop {
				return stop, e
			}
		}
		return false, nil
	}
	_, e := dfs(0)
	return found, e
}
func p105Support(ctx context.Context, in al.Inputs) (any, error) {
	if e := p105Start(ctx, in, 2); e != nil {
		return nil, e
	}
	p, e := p105ParsePlan(ctx, in["tasks"], in["capacity"])
	if e != nil {
		return nil, e
	}
	count := int64(0)
	var witness []int
	support := make([][]bool, len(p.tasks))
	for i := range support {
		support[i] = make([]bool, p.h)
	}
	budget := 0
	_, e = p105Enumerate(ctx, p, (1<<len(p.tasks))-1, nil, &budget, func(s []int, _ [][]int64) bool {
		count++
		if witness == nil {
			witness = p105Copy(s)
		}
		for i, x := range s {
			support[i][x] = true
		}
		return false
	})
	if e != nil {
		return nil, e
	}
	rows := []any{}
	for _, a := range support {
		z := []any{}
		for j, ok := range a {
			if ok {
				z = append(z, int64(j))
			}
		}
		rows = append(rows, z)
	}
	return wave12Finish(ctx, al.Inputs{"feasible": count > 0, "schedule_count": count, "supports": rows, "witness": witness})
}
func p105Overtime(ctx context.Context, in al.Inputs) (any, error) {
	if e := p105Start(ctx, in, 4); e != nil {
		return nil, e
	}
	p, e := p105ParsePlan(ctx, in["tasks"], in["base"])
	if e != nil {
		return nil, e
	}
	ex, e := p105Matrix(ctx, in["extra"], p.r, p.r, p.h, p.h, 0, p105Amount)
	if e != nil {
		return nil, e
	}
	rates, e := p105Matrix(ctx, in["rates"], p.r, p.r, p.h, p.h, 0, p105Amount)
	if e != nil {
		return nil, e
	}
	base := p.cap
	p.cap = make([][]int64, p.r)
	for r := range p.cap {
		p.cap[r] = make([]int64, p.h)
		for q := range p.cap[r] {
			p.cap[r][q] = base[r][q] + ex[r][q]
		}
	}
	budget := 0
	var best []int
	var cost int64
	var extra [][]int64
	_, e = p105Enumerate(ctx, p, (1<<len(p.tasks))-1, nil, &budget, func(s []int, l [][]int64) bool {
		total := int64(0)
		z := make([][]int64, p.r)
		for r := range z {
			z[r] = make([]int64, p.h)
			for q := range z[r] {
				v := l[r][q] - base[r][q]
				if v > 0 {
					z[r][q] = v
					total += v * rates[r][q]
				}
			}
		}
		if best == nil || total < cost {
			cost = total
			best = p105Copy(s)
			extra = z
		}
		return false
	})
	if e != nil {
		return nil, e
	}
	var v any
	if best != nil {
		v = cost
	}
	return wave12Finish(ctx, al.Inputs{"feasible": best != nil, "cost": v, "starts": best, "overtime": extra})
}
func p105Replan(ctx context.Context, in al.Inputs) (any, error) {
	if e := p105Start(ctx, in, 5); e != nil {
		return nil, e
	}
	p, e := p105ParsePlan(ctx, in["tasks"], in["capacity"])
	if e != nil {
		return nil, e
	}
	n := len(p.tasks)
	b, e := p105Nums(ctx, in["baseline"], n, n, 0, int64(p.h-1))
	if e != nil {
		return nil, e
	}
	w, e := p105Nums(ctx, in["weights"], n, n, 0, p105Amount)
	if e != nil {
		return nil, e
	}
	raw, e := p105Arr(in["frozen"], n, n)
	if e != nil {
		return nil, e
	}
	forced := make([]int, n)
	for i, v := range raw {
		z, ok := v.(bool)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		forced[i] = -1
		if b[i]+int64(p.tasks[i].d) > int64(p.h) {
			return nil, al.Reject(al.Invalid)
		}
		if z {
			forced[i] = int(b[i])
		}
	}
	budget := 0
	var best []int
	var cost int64
	_, e = p105Enumerate(ctx, p, (1<<n)-1, forced, &budget, func(s []int, _ [][]int64) bool {
		v := int64(0)
		for i, x := range s {
			d := int64(x) - b[i]
			if d < 0 {
				d = -d
			}
			v += d * w[i]
		}
		if best == nil || v < cost {
			best = p105Copy(s)
			cost = v
		}
		return false
	})
	if e != nil {
		return nil, e
	}
	var v any
	if best != nil {
		v = cost
	}
	return wave12Finish(ctx, al.Inputs{"feasible": best != nil, "cost": v, "starts": best})
}
func p105Conflict(ctx context.Context, in al.Inputs) (any, error) {
	if e := p105Start(ctx, in, 2); e != nil {
		return nil, e
	}
	p, e := p105ParsePlan(ctx, in["tasks"], in["capacity"])
	if e != nil {
		return nil, e
	}
	budget := 0
	check := func(mask int) (bool, error) {
		return p105Enumerate(ctx, p, mask, nil, &budget, func(_ []int, _ [][]int64) bool { return true })
	}
	mask := (1 << len(p.tasks)) - 1
	ok, e := check(mask)
	if e != nil {
		return nil, e
	}
	if ok {
		return wave12Finish(ctx, al.Inputs{"feasible": true, "conflict": []any{}})
	}
	for i := range p.tasks {
		m := mask &^ (1 << i)
		ok, e = check(m)
		if e != nil {
			return nil, e
		}
		if !ok {
			mask = m
		}
	}
	out := []any{}
	for i := range p.tasks {
		if mask&(1<<i) != 0 {
			out = append(out, int64(i))
		}
	}
	return wave12Finish(ctx, al.Inputs{"feasible": false, "conflict": out})
}
func p105EarlyLate(ctx context.Context, in al.Inputs) (any, error) {
	if e := p105Start(ctx, in, 2); e != nil {
		return nil, e
	}
	h, e := p105Int(in["horizon"], 1, 24)
	if e != nil {
		return nil, e
	}
	raw, e := p105Arr(in["jobs"], 1, 7)
	if e != nil {
		return nil, e
	}
	type job struct {
		d, release, due int
		early, late     int64
	}
	jobs := []job{}
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 5 {
			return nil, al.Reject(al.Invalid)
		}
		d, e := p105Int(r["duration"], 1, int64(h))
		if e != nil {
			return nil, e
		}
		a, e := p105Int(r["release"], 0, int64(h))
		if e != nil {
			return nil, e
		}
		due, e := p105Int(r["due"], 0, int64(h))
		if e != nil {
			return nil, e
		}
		x, e := p105Int(r["early_cost"], 0, p105Amount)
		if e != nil {
			return nil, e
		}
		y, e := p105Int(r["late_cost"], 0, p105Amount)
		if e != nil {
			return nil, e
		}
		jobs = append(jobs, job{d, a, due, int64(x), int64(y)})
	}
	n := len(jobs)
	starts := make([]int, n)
	var best []int
	var cost int64
	budget := 0
	var dfs func(int, int, int64) error
	dfs = func(mask, t int, c int64) error {
		if e := p105Tick(ctx, &budget); e != nil {
			return e
		}
		if best != nil && c > cost {
			return nil
		}
		if mask == (1<<n)-1 {
			if best == nil || c < cost || c == cost && p105Lex(starts, best) {
				best = p105Copy(starts)
				cost = c
			}
			return nil
		}
		for i, j := range jobs {
			if mask&(1<<i) != 0 {
				continue
			}
			s := t
			if j.release > s {
				s = j.release
			}
			for ; s+j.d <= h; s++ {
				end := s + j.d
				v := int64(0)
				if end < j.due {
					v = int64(j.due-end) * j.early
				} else {
					v = int64(end-j.due) * j.late
				}
				starts[i] = s
				if e := dfs(mask|1<<i, end, c+v); e != nil {
					return e
				}
			}
		}
		return nil
	}
	if e = dfs(0, 0, 0); e != nil {
		return nil, e
	}
	var v any
	if best != nil {
		v = cost
	}
	return wave12Finish(ctx, al.Inputs{"feasible": best != nil, "cost": v, "starts": best})
}
func p105Perm(n int, visit func([]int) error) error {
	a := make([]int, n)
	var dfs func(int, int) error
	dfs = func(i, used int) error {
		if i == n {
			return visit(a)
		}
		for j := 0; j < n; j++ {
			if used&(1<<j) == 0 {
				a[i] = j
				if e := dfs(i+1, used|1<<j); e != nil {
					return e
				}
			}
		}
		return nil
	}
	return dfs(0, 0)
}
func p105Open(ctx context.Context, in al.Inputs) (any, error) {
	if e := p105Start(ctx, in, 1); e != nil {
		return nil, e
	}
	d, e := p105Matrix(ctx, in["durations"], 1, 3, 1, 3, 1, 100)
	if e != nil {
		return nil, e
	}
	n, m := len(d), len(d[0])
	N := n * m
	adj := make([][]bool, N)
	for i := range adj {
		adj[i] = make([]bool, N)
	}
	var best []int
	span := 0
	budget := 0
	// Enumerate orders on each machine, then on each job. Earliest starts for each acyclic precedence orientation.
	var dfs func(int) error
	dfs = func(g int) error {
		if e := p105Tick(ctx, &budget); e != nil {
			return e
		}
		if g == m+n {
			ind := make([]int, N)
			dist := make([]int, N)
			for i := range adj {
				for j, v := range adj[i] {
					if v {
						ind[j]++
					}
				}
			}
			used := make([]bool, N)
			finish := 0
			for range N {
				u := -1
				for i, x := range ind {
					if x == 0 && !used[i] {
						u = i
						break
					}
				}
				if u < 0 {
					return nil
				}
				used[u] = true
				end := dist[u] + int(d[u/m][u%m])
				if end > finish {
					finish = end
				}
				for v, x := range adj[u] {
					if x {
						ind[v]--
						if end > dist[v] {
							dist[v] = end
						}
					}
				}
			}
			if best == nil || finish < span || finish == span && p105Lex(dist, best) {
				span = finish
				best = p105Copy(dist)
			}
			return nil
		}
		length := n
		if g >= m {
			length = m
		}
		return p105Perm(length, func(order []int) error {
			ids := make([]int, length)
			for i, v := range order {
				if g < m {
					ids[i] = v*m + g
				} else {
					ids[i] = (g-m)*m + v
				}
			}
			for i := 1; i < len(ids); i++ {
				adj[ids[i-1]][ids[i]] = true
			}
			e := dfs(g + 1)
			for i := 1; i < len(ids); i++ {
				adj[ids[i-1]][ids[i]] = false
			}
			return e
		})
	}
	if e = dfs(0); e != nil {
		return nil, e
	}
	rows := make([][]int, n)
	for i := range rows {
		rows[i] = p105Copy(best[i*m : (i+1)*m])
	}
	return wave12Finish(ctx, al.Inputs{"makespan": int64(span), "starts": rows})
}
func p105Blocking(ctx context.Context, in al.Inputs) (any, error) {
	if e := p105Start(ctx, in, 1); e != nil {
		return nil, e
	}
	d, e := p105Matrix(ctx, in["durations"], 1, 8, 2, 4, 1, 1000)
	if e != nil {
		return nil, e
	}
	n, m := len(d), len(d[0])
	var best []int
	var starts, depart [][]int
	span := 0
	budget := 0
	e = p105Perm(n, func(order []int) error {
		if e := p105Tick(ctx, &budget); e != nil {
			return e
		}
		prev := make([]int, m)
		s, z := make([][]int, n), make([][]int, n)
		for _, j := range order {
			s[j] = make([]int, m)
			z[j] = make([]int, m)
			s[j][0] = prev[0]
			for k := 0; k < m; k++ {
				end := s[j][k] + int(d[j][k])
				if k+1 < m && prev[k+1] > end {
					end = prev[k+1]
				}
				z[j][k] = end
				if k+1 < m {
					s[j][k+1] = end
				}
			}
			prev = z[j]
		}
		fin := prev[m-1]
		if best == nil || fin < span {
			span = fin
			best = p105Copy(order)
			starts = s
			depart = z
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"makespan": int64(span), "order": best, "starts": starts, "departures": depart})
}
func p105Regret(ctx context.Context, in al.Inputs) (any, error) {
	if e := p105Start(ctx, in, 2); e != nil {
		return nil, e
	}
	d, e := p105Matrix(ctx, in["durations"], 1, 6, 1, 8, 1, 1000)
	if e != nil {
		return nil, e
	}
	w, e := p105Nums(ctx, in["weights"], len(d[0]), len(d[0]), 0, p105Amount)
	if e != nil {
		return nil, e
	}
	n := len(w)
	opt := make([]int64, len(d))
	for i := range opt {
		opt[i] = math.MaxInt64
	}
	costs := func(o []int) []int64 {
		z := make([]int64, len(d))
		for i, p := range d {
			t := int64(0)
			for _, j := range o {
				t += p[j]
				z[i] += t * w[j]
			}
		}
		return z
	}
	budget := 0
	e = p105Perm(n, func(o []int) error {
		if e := p105Tick(ctx, &budget); e != nil {
			return e
		}
		for i, v := range costs(o) {
			if v < opt[i] {
				opt[i] = v
			}
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	var best []int
	var regrets []int64
	worst := int64(0)
	e = p105Perm(n, func(o []int) error {
		if e := p105Tick(ctx, &budget); e != nil {
			return e
		}
		z := costs(o)
		v := int64(0)
		for i := range z {
			z[i] -= opt[i]
			if z[i] > v {
				v = z[i]
			}
		}
		if best == nil || v < worst {
			best = p105Copy(o)
			worst = v
			regrets = z
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"order": best, "scenario_optima": opt, "regrets": regrets, "worst_regret": worst})
}
func p105Batch(ctx context.Context, in al.Inputs) (any, error) {
	if e := p105Start(ctx, in, 4); e != nil {
		return nil, e
	}
	raw, e := p105Arr(in["jobs"], 1, 10)
	if e != nil {
		return nil, e
	}
	n := len(raw)
	cap, e := p105Int(in["capacity"], 1, int64(n))
	if e != nil {
		return nil, e
	}
	initial, e := p105Nums(ctx, in["initial_setup"], 1, 5, 0, 1000)
	if e != nil {
		return nil, e
	}
	F := len(initial)
	setup, e := p105Matrix(ctx, in["setup"], F, F, F, F, 0, 1000)
	if e != nil {
		return nil, e
	}
	family, dur := make([]int, n), make([]int, n)
	for i, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		family[i], e = p105Int(r["family"], 0, int64(F-1))
		if e != nil {
			return nil, e
		}
		dur[i], e = p105Int(r["duration"], 1, 1000)
		if e != nil {
			return nil, e
		}
	}
	type key struct{ mask, last int }
	type result struct {
		cost  int64
		batch int
	}
	memo := map[key]result{}
	budget := 0
	all := (1 << n) - 1
	var dfs func(int, int) (result, error)
	dfs = func(mask, last int) (result, error) {
		if mask == all {
			return result{}, nil
		}
		k := key{mask, last}
		if v, ok := memo[k]; ok {
			return v, nil
		}
		if e := p105Tick(ctx, &budget); e != nil {
			return result{}, e
		}
		best := result{math.MaxInt64, 0}
		for b := 1; b <= all; b++ {
			if b&mask != 0 || bits.OnesCount(uint(b)) > cap {
				continue
			}
			f := -1
			d := 0
			ok := true
			for j := 0; j < n; j++ {
				if b&(1<<j) != 0 {
					if f < 0 {
						f = family[j]
					} else if family[j] != f {
						ok = false
						break
					}
					if dur[j] > d {
						d = dur[j]
					}
				}
			}
			if !ok {
				continue
			}
			charge := initial[f]
			if last >= 0 {
				charge = setup[last][f]
			}
			x, e := dfs(mask|b, f)
			if e != nil {
				return result{}, e
			}
			v := charge + int64(d) + x.cost
			if v < best.cost {
				best = result{v, b}
			}
		}
		memo[k] = best
		return best, nil
	}
	opt, e := dfs(0, -1)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	mask, last, t := 0, -1, int64(0)
	for mask != all {
		x := memo[key{mask, last}]
		b := x.batch
		ids := []any{}
		f, d := -1, 0
		for j := 0; j < n; j++ {
			if b&(1<<j) != 0 {
				ids = append(ids, int64(j))
				f = family[j]
				if dur[j] > d {
					d = dur[j]
				}
			}
		}
		c := initial[f]
		if last >= 0 {
			c = setup[last][f]
		}
		start := t + c
		end := start + int64(d)
		rows = append(rows, al.Inputs{"jobs": ids, "family": int64(f), "setup_start": t, "start": start, "end": end})
		t = end
		mask |= b
		last = f
	}
	return wave12Finish(ctx, al.Inputs{"makespan": opt.cost, "batches": rows})
}
func p105GCD(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}
func p105Periodic(ctx context.Context, in al.Inputs) (any, error) {
	if e := p105Start(ctx, in, 1); e != nil {
		return nil, e
	}
	raw, e := p105Arr(in["tasks"], 1, 7)
	if e != nil {
		return nil, e
	}
	type task struct {
		period, d int
		ph        []int64
	}
	tasks := []task{}
	H := 1
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		p, e := p105Int(r["period"], 1, 24)
		if e != nil {
			return nil, e
		}
		d, e := p105Int(r["duration"], 1, int64(p))
		if e != nil {
			return nil, e
		}
		ph, e := p105Nums(ctx, r["phases"], 1, p, 0, int64(p-1))
		if e != nil {
			return nil, e
		}
		sort.Slice(ph, func(i, j int) bool { return ph[i] < ph[j] })
		for i := 1; i < len(ph); i++ {
			if ph[i] == ph[i-1] {
				return nil, al.Reject(al.Invalid)
			}
		}
		H = H / p105GCD(H, p) * p
		if H > 240 {
			return nil, al.Reject(al.Limit)
		}
		tasks = append(tasks, task{p, d, ph})
	}
	busy := make([]bool, H)
	chosen := make([]int, len(tasks))
	var best []int
	count := int64(0)
	budget := 0
	var dfs func(int) error
	dfs = func(i int) error {
		if e := p105Tick(ctx, &budget); e != nil {
			return e
		}
		if i == len(tasks) {
			count++
			if best == nil {
				best = p105Copy(chosen)
			}
			return nil
		}
		x := tasks[i]
		for _, pv := range x.ph {
			ph := int(pv)
			slots := []int{}
			ok := true
			for t := 0; t < H; t++ {
				if (t-ph+x.period)%x.period < x.d {
					if busy[t] {
						ok = false
						break
					}
					slots = append(slots, t)
				}
			}
			if !ok {
				continue
			}
			for _, t := range slots {
				busy[t] = true
			}
			chosen[i] = ph
			if e := dfs(i + 1); e != nil {
				return e
			}
			for _, t := range slots {
				busy[t] = false
			}
		}
		return nil
	}
	if e = dfs(0); e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"feasible": count > 0, "assignment_count": count, "hyperperiod": int64(H), "phases": best})
}
func p105Restart(ctx context.Context, in al.Inputs) (any, error) {
	if e := p105Start(ctx, in, 2); e != nil {
		return nil, e
	}
	slots, e := p105Nums(ctx, in["slot_costs"], 1, 16, 0, p105Amount)
	if e != nil {
		return nil, e
	}
	h := len(slots)
	raw, e := p105Arr(in["jobs"], 1, 5)
	if e != nil {
		return nil, e
	}
	type job struct {
		release, deadline, work int
		fee                     int64
	}
	jobs := []job{}
	remaining := []int{}
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		a, e := p105Int(r["release"], 0, int64(h))
		if e != nil {
			return nil, e
		}
		b, e := p105Int(r["deadline"], int64(a), int64(h))
		if e != nil {
			return nil, e
		}
		w, e := p105Int(r["work"], 1, int64(h))
		if e != nil {
			return nil, e
		}
		fee, e := p105Int(r["activation_cost"], 0, p105Amount)
		if e != nil {
			return nil, e
		}
		jobs = append(jobs, job{a, b, w, int64(fee)})
		remaining = append(remaining, w)
	}
	type result struct {
		cost   int64
		action int
	}
	memo := map[string]result{}
	budget := 0
	key := func(t, last int) string {
		var b strings.Builder
		b.WriteString(strconv.Itoa(t))
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(last))
		for _, x := range remaining {
			b.WriteByte(':')
			b.WriteString(strconv.Itoa(x))
		}
		return b.String()
	}
	var dfs func(int, int) (result, error)
	dfs = func(t, last int) (result, error) {
		k := key(t, last)
		if x, ok := memo[k]; ok {
			return x, nil
		}
		if e := p105Tick(ctx, &budget); e != nil {
			return result{}, e
		}
		need := 0
		for i, w := range remaining {
			need += w
			if w > 0 && (t >= jobs[i].deadline || w > jobs[i].deadline-t) {
				return result{math.MaxInt64, -1}, nil
			}
		}
		if need > h-t {
			return result{math.MaxInt64, -1}, nil
		}
		if t == h {
			return result{0, -1}, nil
		}
		best := result{math.MaxInt64, -1}
		for a := -1; a < len(jobs); a++ {
			c := int64(0)
			if a >= 0 {
				j := jobs[a]
				if remaining[a] == 0 || t < j.release || t >= j.deadline {
					continue
				}
				remaining[a]--
				c = slots[t]
				if a != last {
					c += j.fee
				}
			}
			x, e := dfs(t+1, a)
			if a >= 0 {
				remaining[a]++
			}
			if e != nil {
				return result{}, e
			}
			if x.cost != math.MaxInt64 && x.cost+c < best.cost {
				best = result{x.cost + c, a}
			}
		}
		memo[k] = best
		return best, nil
	}
	opt, e := dfs(0, -1)
	if e != nil {
		return nil, e
	}
	if opt.cost == math.MaxInt64 {
		return wave12Finish(ctx, al.Inputs{"feasible": false, "cost": nil, "timeline": nil, "segments": nil})
	}
	timeline := []any{}
	seg := make([]int, len(jobs))
	last := -1
	for t := 0; t < h; t++ {
		x := memo[key(t, last)]
		a := x.action
		timeline = append(timeline, int64(a))
		if a >= 0 {
			remaining[a]--
			if a != last {
				seg[a]++
			}
		}
		last = a
	}
	return wave12Finish(ctx, al.Inputs{"feasible": true, "cost": opt.cost, "timeline": timeline, "segments": seg})
}

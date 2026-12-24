package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"math/bits"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

func registerWorkflowWave118(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"workflow.minimum_dag_trace_edit_alignment_int", al.Ports{"labels": al.Array, "arcs": al.Records, "observed": al.Array, "extra_cost": al.Int, "missing_cost": al.Int, "substitute_cost": al.Int}, w118Align},
		{"workflow.enumerate_constrained_branch_presence_int", al.Ports{"costs": al.Array, "requirements": al.Records, "choices": al.Records, "required": al.Array}, w118Branches},
		{"workflow.reverse_compensation_closure_int", al.Ports{"node_count": al.Int, "arcs": al.Records, "completed": al.Array, "compensatable": al.Array}, w118Comp},
		{"workflow.audit_recorded_retry_lifecycle_int", al.Ports{"attempts": al.Records, "backoff": al.Records, "earliest": al.Int, "deadline": al.Int}, w118Retry},
		{"workflow.audit_idempotency_attempt_evidence", al.Ports{"attempts": al.Records}, w118Idem},
		{"workflow.minimum_checkpoint_replay_closure_int", al.Ports{"costs": al.Array, "arcs": al.Records, "nonrepeatable": al.Array, "checkpoints": al.Records, "targets": al.Array}, w118Checkpoint},
		{"workflow.audit_recorded_quorum_join_int", al.Ports{"branches": al.Array, "quorum": al.Int, "events": al.Records}, w118Join},
		{"workflow.structured_virtual_workflow_bounds_int", al.Ports{"expression": al.Object}, w118Bounds},
		{"workflow.explore_ordered_resource_acquisition_int", al.Ports{"capacity": al.Array, "requests": al.Array}, w118Acquire},
		{"workflow.compare_dependency_projected_traces", al.Ports{"alphabet": al.Array, "dependent": al.Records, "left": al.Array, "right": al.Array}, w118Trace},
		{"workflow.finite_independent_outcome_work_distribution_int", al.Ports{"expression": al.Object, "scale": al.Int}, w118Distribution},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func w118Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func w118Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func w118N(v any, lo, hi int64) (int, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return int(x), nil
}
func w118Label(v any) (string, error) {
	s, ok := v.(string)
	if !ok || s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, 0) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 128 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func w118Arr(v any, lo, hi int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func w118Vec(v any, lo, hi, min, max int) ([]int, error) {
	a, e := w118Arr(v, lo, hi)
	if e != nil {
		return nil, e
	}
	o := []int{}
	for _, x := range a {
		n, e := w118N(x, int64(min), int64(max))
		if e != nil {
			return nil, e
		}
		o = append(o, n)
	}
	return o, nil
}
func w118Names(v any, lo, hi int, unique bool) ([]string, error) {
	a, e := w118Arr(v, lo, hi)
	if e != nil {
		return nil, e
	}
	o := []string{}
	seen := map[string]bool{}
	for _, x := range a {
		s, e := w118Label(x)
		if e != nil {
			return nil, e
		}
		if unique && seen[s] {
			return nil, al.Reject(al.Invalid)
		}
		seen[s] = true
		o = append(o, s)
	}
	return o, nil
}
func w118Keys[T any](m map[string]T) []string {
	o := make([]string, 0, len(m))
	for k := range m {
		o = append(o, k)
	}
	sort.Strings(o)
	return o
}
func w118Mask(v any, n int) (int, error) {
	a, e := w118Vec(v, 0, n, 0, n-1)
	if e != nil {
		return 0, e
	}
	m := 0
	for _, i := range a {
		if m&(1<<i) != 0 {
			return 0, al.Reject(al.Invalid)
		}
		m |= 1 << i
	}
	return m, nil
}
func w118Ids(m, n int) []int {
	o := []int{}
	for i := 0; i < n; i++ {
		if m&(1<<i) != 0 {
			o = append(o, i)
		}
	}
	return o
}
func w118DAG(v any, n int) ([]int, []int, error) {
	a, e := w118Arr(v, 0, 128)
	if e != nil {
		return nil, nil, e
	}
	pre, succ := make([]int, n), make([]int, n)
	for _, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 2 {
			return nil, nil, al.Reject(al.Invalid)
		}
		u, e := w118N(m["from"], 0, int64(n-1))
		if e != nil {
			return nil, nil, e
		}
		z, e := w118N(m["to"], 0, int64(n-1))
		if e != nil {
			return nil, nil, e
		}
		if u == z || pre[z]&(1<<u) != 0 {
			return nil, nil, al.Reject(al.Invalid)
		}
		pre[z] |= 1 << u
		succ[u] |= 1 << z
	}
	if !w118Acyclic(pre) {
		return nil, nil, al.Reject(al.Invalid)
	}
	return pre, succ, nil
}
func w118Acyclic(pre []int) bool {
	m := 0
	for {
		old := m
		for i, p := range pre {
			if p&^m == 0 {
				m |= 1 << i
			}
		}
		if m == old {
			break
		}
	}
	return m == (1<<len(pre))-1
}
func w118Align(ctx context.Context, in al.Inputs) (any, error) {
	if e := w118Start(ctx, in, 6); e != nil {
		return nil, e
	}
	l, e := w118Names(in["labels"], 1, 12, false)
	if e != nil {
		return nil, e
	}
	o, e := w118Names(in["observed"], 0, 64, false)
	if e != nil {
		return nil, e
	}
	pre, _, e := w118DAG(in["arcs"], len(l))
	if e != nil {
		return nil, e
	}
	extra, e := w118N(in["extra_cost"], 0, 1000000)
	if e != nil {
		return nil, e
	}
	miss, e := w118N(in["missing_cost"], 0, 1000000)
	if e != nil {
		return nil, e
	}
	sub, e := w118N(in["substitute_cost"], 0, 1000000)
	if e != nil {
		return nil, e
	}
	full := (1 << len(l)) - 1
	type cell struct {
		cost int
		kind string
		node int
	}
	dp := make([][]cell, full+1)
	for i := range dp {
		dp[i] = make([]cell, len(o)+1)
	}
	for m := full; m >= 0; m-- {
		if ctx.Err() != nil {
			return w118Err(al.Canceled)
		}
		for i := len(o); i >= 0; i-- {
			if m == full && i == len(o) {
				continue
			}
			best := cell{cost: -1}
			take := func(c int, k string, n int) {
				if best.cost < 0 || c < best.cost {
					best = cell{c, k, n}
				}
			}
			if i < len(o) {
				for j, x := range l {
					if m&(1<<j) == 0 && pre[j]&^m == 0 {
						k := "match"
						cost := 0
						if x != o[i] {
							k = "substitute"
							cost = sub
						}
						take(cost+dp[m|1<<j][i+1].cost, k, j)
					}
				}
			}
			for j := range l {
				if m&(1<<j) == 0 && pre[j]&^m == 0 {
					take(miss+dp[m|1<<j][i].cost, "missing", j)
				}
			}
			if i < len(o) {
				take(extra+dp[m][i+1].cost, "extra", -1)
			}
			dp[m][i] = best
		}
	}
	m, i := 0, 0
	rows := []any{}
	for m != full || i < len(o) {
		v := dp[m][i]
		var node, obs any
		if v.node >= 0 {
			node = v.node
			m |= 1 << v.node
		}
		if v.kind != "missing" {
			obs = i
			i++
		}
		rows = append(rows, al.Inputs{"kind": v.kind, "node": node, "observed": obs})
	}
	return wave12Finish(ctx, al.Inputs{"cost": dp[0][0].cost, "alignment": rows})
}
func w118Branches(ctx context.Context, in al.Inputs) (any, error) {
	if e := w118Start(ctx, in, 4); e != nil {
		return nil, e
	}
	cost, e := w118Vec(in["costs"], 1, 16, 0, 1000000)
	if e != nil {
		return nil, e
	}
	n := len(cost)
	req, e := w118Mask(in["required"], n)
	if e != nil {
		return nil, e
	}
	a, e := w118Arr(in["requirements"], 0, 64)
	if e != nil {
		return nil, e
	}
	type requirement struct{ node, altern int }
	rs := []requirement{}
	pre := make([]int, n)
	for _, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 2 {
			return w118Err(al.Invalid)
		}
		i, e := w118N(m["node"], 0, int64(n-1))
		if e != nil {
			return nil, e
		}
		v, e := w118Mask(m["alternatives"], n)
		if e != nil {
			return nil, e
		}
		if v == 0 || v&(1<<i) != 0 {
			return w118Err(al.Invalid)
		}
		pre[i] |= v
		rs = append(rs, requirement{i, v})
	}
	if !w118Acyclic(pre) {
		return w118Err(al.Invalid)
	}
	b, e := w118Arr(in["choices"], 0, 32)
	if e != nil {
		return nil, e
	}
	type choice struct{ mask, lo, hi int }
	cs := []choice{}
	for _, x := range b {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 3 {
			return w118Err(al.Invalid)
		}
		v, e := w118Mask(m["members"], n)
		if e != nil {
			return nil, e
		}
		l, e := w118N(m["minimum"], 0, int64(bits.OnesCount(uint(v))))
		if e != nil {
			return nil, e
		}
		h, e := w118N(m["maximum"], 0, int64(bits.OnesCount(uint(v))))
		if e != nil {
			return nil, e
		}
		if l > h {
			return w118Err(al.Invalid)
		}
		cs = append(cs, choice{v, l, h})
	}
	count, min, max := 0, -1, -1
	minm, maxm := 0, 0
	always, ever := (1<<n)-1, 0
	for m := 0; m < 1<<n; m++ {
		if ctx.Err() != nil {
			return w118Err(al.Canceled)
		}
		if m&req != req {
			continue
		}
		ok := true
		for _, r := range rs {
			if m&(1<<r.node) != 0 && m&r.altern == 0 {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		for _, c := range cs {
			k := bits.OnesCount(uint(m & c.mask))
			if k < c.lo || k > c.hi {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		count++
		always &= m
		ever |= m
		s := 0
		for i, v := range cost {
			if m&(1<<i) != 0 {
				s += v
			}
		}
		if min < 0 || s < min {
			min, minm = s, m
		}
		if max < 0 || s > max {
			max, maxm = s, m
		}
	}
	var lo, hi, low, high any
	if count > 0 {
		lo, hi = min, max
		low, high = w118Ids(minm, n), w118Ids(maxm, n)
	} else {
		always = 0
	}
	return wave12Finish(ctx, al.Inputs{"feasible_count": count, "minimum_cost": lo, "maximum_cost": hi, "minimum_witness": low, "maximum_witness": high, "required_in_all": w118Ids(always, n), "possible_in_any": w118Ids(ever, n)})
}
func w118Comp(ctx context.Context, in al.Inputs) (any, error) {
	if e := w118Start(ctx, in, 4); e != nil {
		return nil, e
	}
	n, e := w118N(in["node_count"], 1, 24)
	if e != nil {
		return nil, e
	}
	pre, succ, e := w118DAG(in["arcs"], n)
	if e != nil {
		return nil, e
	}
	c, e := w118Mask(in["completed"], n)
	if e != nil {
		return nil, e
	}
	ok, e := w118Mask(in["compensatable"], n)
	if e != nil {
		return nil, e
	}
	for i, p := range pre {
		if c&(1<<i) != 0 && p&^c != 0 {
			return w118Err(al.Invalid)
		}
	}
	left := c
	order := []int{}
	for {
		if ctx.Err() != nil {
			return w118Err(al.Canceled)
		}
		j := -1
		for i := 0; i < n; i++ {
			if left&ok&(1<<i) != 0 && succ[i]&left == 0 {
				j = i
				break
			}
		}
		if j < 0 {
			break
		}
		left &^= 1 << j
		order = append(order, j)
	}
	return wave12Finish(ctx, al.Inputs{"compensation_order": order, "residual": w118Ids(left, n), "unavailable": w118Ids(c&^ok, n)})
}
func w118Retry(ctx context.Context, in al.Inputs) (any, error) {
	if e := w118Start(ctx, in, 4); e != nil {
		return nil, e
	}
	earliest, e := w118N(in["earliest"], -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	deadline, e := w118N(in["deadline"], -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	if earliest > deadline {
		return w118Err(al.Invalid)
	}
	a, e := w118Arr(in["attempts"], 0, 64)
	if e != nil {
		return nil, e
	}
	b, e := w118Arr(in["backoff"], 0, 63)
	if e != nil {
		return nil, e
	}
	windows := [][2]int{}
	for _, x := range b {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 2 {
			return w118Err(al.Invalid)
		}
		l, e := w118N(m["minimum"], 0, 1000000)
		if e != nil {
			return nil, e
		}
		h, e := w118N(m["maximum"], 0, 1000000)
		if e != nil {
			return nil, e
		}
		if l > h {
			return w118Err(al.Invalid)
		}
		windows = append(windows, [2]int{l, h})
	}
	rows := []any{}
	terminal := false
	previous := 0
	for i, x := range a {
		if ctx.Err() != nil {
			return w118Err(al.Canceled)
		}
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 3 {
			return w118Err(al.Invalid)
		}
		s, e := w118N(m["start"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		z, e := w118N(m["end"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		if s > z {
			return w118Err(al.Invalid)
		}
		out, ok := m["outcome"].(string)
		if !ok || out != "fail" && out != "success" && out != "cancel" {
			return w118Err(al.Invalid)
		}
		issues := []string{}
		var delay any
		if s < earliest {
			issues = append(issues, "before_earliest")
		}
		if z > deadline {
			issues = append(issues, "after_deadline")
		}
		if terminal {
			issues = append(issues, "after_terminal")
		}
		if i > 0 {
			d := s - previous
			delay = d
			if d < 0 {
				issues = append(issues, "overlap")
			}
			if i-1 >= len(windows) {
				issues = append(issues, "retry_not_declared")
			} else if d < windows[i-1][0] || d > windows[i-1][1] {
				issues = append(issues, "backoff_window")
			}
		}
		previous = z
		if out != "fail" {
			terminal = true
		}
		rows = append(rows, al.Inputs{"ordinal": i, "delay": delay, "issues": issues})
	}
	return wave12Finish(ctx, al.Inputs{"attempts": rows, "terminal_observed": terminal})
}
func w118Idem(ctx context.Context, in al.Inputs) (any, error) {
	if e := w118Start(ctx, in, 1); e != nil {
		return nil, e
	}
	a, e := w118Arr(in["attempts"], 0, 128)
	if e != nil {
		return nil, e
	}
	type rec struct{ request, result, effect string }
	g := map[string][]rec{}
	seen := map[string]bool{}
	for _, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 5 {
			return w118Err(al.Invalid)
		}
		key, e := w118Label(m["key"])
		if e != nil {
			return nil, e
		}
		id, e := w118Label(m["attempt"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return w118Err(al.Invalid)
		}
		seen[id] = true
		r, e := w118Label(m["request"])
		if e != nil {
			return nil, e
		}
		v, f := "", ""
		if x, ok := m["result"]; !ok || x != nil {
			v, e = w118Label(x)
			if e != nil {
				return nil, e
			}
		}
		if x, ok := m["effect"]; !ok || x != nil {
			f, e = w118Label(x)
			if e != nil {
				return nil, e
			}
		}
		g[key] = append(g[key], rec{r, v, f})
	}
	rows := []any{}
	for _, k := range w118Keys(g) {
		if ctx.Err() != nil {
			return w118Err(al.Canceled)
		}
		req, res, eff := map[string]bool{}, map[string]bool{}, map[string]bool{}
		unknownR, unknownE := 0, 0
		for _, v := range g[k] {
			req[v.request] = true
			if v.result == "" {
				unknownR++
			} else {
				res[v.result] = true
			}
			if v.effect == "" {
				unknownE++
			} else {
				eff[v.effect] = true
			}
		}
		rows = append(rows, al.Inputs{"key": k, "attempts": len(g[k]), "request_labels": w118Keys(req), "result_labels": w118Keys(res), "effect_labels": w118Keys(eff), "request_conflict": len(req) > 1, "result_conflict": len(res) > 1, "multiple_effect_ids": len(eff) > 1, "unknown_results": unknownR, "unknown_effects": unknownE})
	}
	return wave12Finish(ctx, al.Inputs{"keys": rows})
}
func w118Checkpoint(ctx context.Context, in al.Inputs) (any, error) {
	if e := w118Start(ctx, in, 5); e != nil {
		return nil, e
	}
	cost, e := w118Vec(in["costs"], 1, 24, 0, 1000000)
	if e != nil {
		return nil, e
	}
	n := len(cost)
	pre, _, e := w118DAG(in["arcs"], n)
	if e != nil {
		return nil, e
	}
	nr, e := w118Mask(in["nonrepeatable"], n)
	if e != nil {
		return nil, e
	}
	target, e := w118Mask(in["targets"], n)
	if e != nil {
		return nil, e
	}
	a, e := w118Arr(in["checkpoints"], 1, 64)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	seen := map[string]bool{}
	var best any
	bestCost := -1
	for _, x := range a {
		if ctx.Err() != nil {
			return w118Err(al.Canceled)
		}
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 2 {
			return w118Err(al.Invalid)
		}
		id, e := w118Label(m["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return w118Err(al.Invalid)
		}
		seen[id] = true
		avail, e := w118Mask(m["available"], n)
		if e != nil {
			return nil, e
		}
		need := target &^ avail
		for {
			old := need
			for i, p := range pre {
				if need&(1<<i) != 0 {
					need |= p &^ avail
				}
			}
			if old == need {
				break
			}
		}
		blocked := need & nr
		var v any
		if blocked == 0 {
			s := 0
			for i, z := range cost {
				if need&(1<<i) != 0 {
					s += z
				}
			}
			v = s
			if bestCost < 0 || s < bestCost {
				bestCost, best = s, id
			}
		}
		rows = append(rows, al.Inputs{"id": id, "replay": w118Ids(need, n), "blocked": w118Ids(blocked, n), "cost": v})
	}
	var c any
	if bestCost >= 0 {
		c = bestCost
	}
	return wave12Finish(ctx, al.Inputs{"candidates": rows, "selected": best, "cost": c})
}
func w118Join(ctx context.Context, in al.Inputs) (any, error) {
	if e := w118Start(ctx, in, 3); e != nil {
		return nil, e
	}
	b, e := w118Names(in["branches"], 1, 64, true)
	if e != nil {
		return nil, e
	}
	q, e := w118N(in["quorum"], 1, int64(len(b)))
	if e != nil {
		return nil, e
	}
	a, e := w118Arr(in["events"], 0, 256)
	if e != nil {
		return nil, e
	}
	state := map[string]string{}
	for _, s := range b {
		state[s] = "pending"
	}
	rows := []any{}
	status := func() (int, int, string) {
		done, pending := 0, 0
		for _, v := range state {
			if v == "complete" {
				done++
			}
			if v == "pending" {
				pending++
			}
		}
		s := "waiting"
		if done >= q {
			s = "ready"
		} else if done+pending < q {
			s = "impossible"
		}
		return done, pending, s
	}
	for i, x := range a {
		if ctx.Err() != nil {
			return w118Err(al.Canceled)
		}
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 2 {
			return w118Err(al.Invalid)
		}
		k, ok := m["kind"].(string)
		if !ok {
			return w118Err(al.Invalid)
		}
		event := "recorded"
		if k == "join" {
			if _, ok := m["branch"]; !ok || m["branch"] != nil {
				return w118Err(al.Invalid)
			}
			_, _, s := status()
			event = s
			if s == "waiting" {
				event = "premature"
			}
		} else {
			if k != "complete" && k != "fail" && k != "cancel" {
				return w118Err(al.Invalid)
			}
			b, e := w118Label(m["branch"])
			if e != nil {
				return nil, e
			}
			s, ok := state[b]
			if !ok {
				return w118Err(al.Invalid)
			}
			if s != "pending" {
				event = "duplicate_terminal"
			} else {
				state[b] = k
			}
		}
		d, p, s := status()
		rows = append(rows, al.Inputs{"ordinal": i, "event_status": event, "completed": d, "pending": p, "join_status": s})
	}
	_, _, s := status()
	return wave12Finish(ctx, al.Inputs{"events": rows, "final_status": s})
}

type w118Bound struct{ minWork, maxWork, minWall, maxWall, minCount, maxCount *big.Int }

func w118Big(n int) *big.Int { return big.NewInt(int64(n)) }
func w118Zero() w118Bound {
	return w118Bound{w118Big(0), w118Big(0), w118Big(0), w118Big(0), w118Big(0), w118Big(0)}
}
func w118Min(a, b *big.Int) *big.Int {
	if a.Cmp(b) <= 0 {
		return new(big.Int).Set(a)
	}
	return new(big.Int).Set(b)
}
func w118Max(a, b *big.Int) *big.Int {
	if a.Cmp(b) >= 0 {
		return new(big.Int).Set(a)
	}
	return new(big.Int).Set(b)
}
func w118ReadBounds(ctx context.Context, v any, depth int, n *int) (w118Bound, error) {
	z := w118Zero()
	if ctx.Err() != nil {
		return z, al.Reject(al.Canceled)
	}
	*n++
	if *n > 128 || depth > 16 {
		return z, al.Reject(al.Limit)
	}
	m, ok := v.(al.Inputs)
	if !ok {
		return z, al.Reject(al.Invalid)
	}
	k, ok := m["kind"].(string)
	if !ok {
		return z, al.Reject(al.Invalid)
	}
	switch k {
	case "task":
		if len(m) != 3 {
			return z, al.Reject(al.Invalid)
		}
		w, e := w118N(m["work"], 0, 1000000)
		if e != nil {
			return z, e
		}
		d, e := w118N(m["duration"], 0, 1000000)
		if e != nil {
			return z, e
		}
		return w118Bound{w118Big(w), w118Big(w), w118Big(d), w118Big(d), w118Big(1), w118Big(1)}, nil
	case "repeat":
		if len(m) != 4 {
			return z, al.Reject(al.Invalid)
		}
		l, e := w118N(m["minimum"], 0, 8)
		if e != nil {
			return z, e
		}
		h, e := w118N(m["maximum"], 0, 8)
		if e != nil {
			return z, e
		}
		if l > h {
			return z, al.Reject(al.Invalid)
		}
		x, e := w118ReadBounds(ctx, m["body"], depth+1, n)
		if e != nil {
			return z, e
		}
		return w118Bound{new(big.Int).Mul(x.minWork, w118Big(l)), new(big.Int).Mul(x.maxWork, w118Big(h)), new(big.Int).Mul(x.minWall, w118Big(l)), new(big.Int).Mul(x.maxWall, w118Big(h)), new(big.Int).Mul(x.minCount, w118Big(l)), new(big.Int).Mul(x.maxCount, w118Big(h))}, nil
	case "sequence", "parallel", "choice":
		if len(m) != 2 {
			return z, al.Reject(al.Invalid)
		}
		a, e := w118Arr(m["children"], 1, 16)
		if e != nil {
			return z, e
		}
		for i, v := range a {
			x, e := w118ReadBounds(ctx, v, depth+1, n)
			if e != nil {
				return z, e
			}
			if k == "choice" {
				if i == 0 {
					z = x
				} else {
					z = w118Bound{w118Min(z.minWork, x.minWork), w118Max(z.maxWork, x.maxWork), w118Min(z.minWall, x.minWall), w118Max(z.maxWall, x.maxWall), w118Min(z.minCount, x.minCount), w118Max(z.maxCount, x.maxCount)}
				}
			} else {
				z.minWork.Add(z.minWork, x.minWork)
				z.maxWork.Add(z.maxWork, x.maxWork)
				z.minCount.Add(z.minCount, x.minCount)
				z.maxCount.Add(z.maxCount, x.maxCount)
				if k == "parallel" {
					z.minWall = w118Max(z.minWall, x.minWall)
					z.maxWall = w118Max(z.maxWall, x.maxWall)
				} else {
					z.minWall.Add(z.minWall, x.minWall)
					z.maxWall.Add(z.maxWall, x.maxWall)
				}
			}
		}
		return z, nil
	default:
		return z, al.Reject(al.Invalid)
	}
}
func w118Bounds(ctx context.Context, in al.Inputs) (any, error) {
	if e := w118Start(ctx, in, 1); e != nil {
		return nil, e
	}
	n := 0
	v, e := w118ReadBounds(ctx, in["expression"], 0, &n)
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"minimum_work": v.minWork.String(), "maximum_work": v.maxWork.String(), "minimum_wall": v.minWall.String(), "maximum_wall": v.maxWall.String(), "minimum_tasks": v.minCount.String(), "maximum_tasks": v.maxCount.String()})
}
func w118Acquire(ctx context.Context, in al.Inputs) (any, error) {
	if e := w118Start(ctx, in, 2); e != nil {
		return nil, e
	}
	cap, e := w118Vec(in["capacity"], 1, 8, 0, 8)
	if e != nil {
		return nil, e
	}
	a, e := w118Arr(in["requests"], 1, 8)
	if e != nil {
		return nil, e
	}
	req := [][]int{}
	for _, x := range a {
		v, e := w118Vec(x, 0, 8, 0, len(cap)-1)
		if e != nil {
			return nil, e
		}
		req = append(req, v)
	}
	key := func(v []int) string {
		var b strings.Builder
		for _, x := range v {
			b.WriteString(strconv.Itoa(x))
			b.WriteByte(',')
		}
		return b.String()
	}
	type record struct {
		state  []int
		parent string
		task   int
		kind   string
	}
	start := make([]int, len(req))
	k := key(start)
	seen := map[string]record{k: {start, "", -1, ""}}
	q := []string{k}
	dead, terminal := 0, 0
	var witness any
	var path any
	for i := 0; i < len(q); i++ {
		if ctx.Err() != nil {
			return w118Err(al.Canceled)
		}
		v := seen[q[i]].state
		used := make([]int, len(cap))
		done := true
		for j, z := range v {
			if z <= len(req[j]) {
				done = false
				for _, r := range req[j][:z] {
					used[r]++
				}
			}
		}
		if done {
			terminal++
			continue
		}
		move := false
		for j, z := range v {
			if z > len(req[j]) {
				continue
			}
			kind := "finish"
			if z < len(req[j]) {
				r := req[j][z]
				if used[r] >= cap[r] {
					continue
				}
				kind = "acquire"
			}
			move = true
			next := append([]int{}, v...)
			next[j]++
			id := key(next)
			if _, ok := seen[id]; !ok {
				if len(seen) >= 8192 {
					return w118Err(al.Limit)
				}
				seen[id] = record{next, q[i], j, kind}
				q = append(q, id)
			}
		}
		if !move {
			dead++
			if witness == nil {
				witness = v
				steps := []any{}
				for z := q[i]; seen[z].parent != ""; z = seen[z].parent {
					x := seen[z]
					steps = append(steps, al.Inputs{"task": x.task, "kind": x.kind})
				}
				for a, b := 0, len(steps)-1; a < b; a, b = a+1, b-1 {
					steps[a], steps[b] = steps[b], steps[a]
				}
				path = steps
			}
		}
	}
	return wave12Finish(ctx, al.Inputs{"reachable_states": len(seen), "terminal_states": terminal, "deadlock_states": dead, "first_deadlock": witness, "witness": path})
}
func w118Trace(ctx context.Context, in al.Inputs) (any, error) {
	if e := w118Start(ctx, in, 4); e != nil {
		return nil, e
	}
	a, e := w118Names(in["alphabet"], 1, 16, true)
	if e != nil {
		return nil, e
	}
	set := map[string]bool{}
	for _, x := range a {
		set[x] = true
	}
	sort.Strings(a)
	b, e := w118Arr(in["dependent"], 0, 128)
	if e != nil {
		return nil, e
	}
	dep := map[[2]string]bool{}
	for _, x := range b {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 2 {
			return w118Err(al.Invalid)
		}
		l, e := w118Label(m["left"])
		if e != nil {
			return nil, e
		}
		r, e := w118Label(m["right"])
		if e != nil {
			return nil, e
		}
		if !set[l] || !set[r] || l == r {
			return w118Err(al.Invalid)
		}
		if l > r {
			l, r = r, l
		}
		k := [2]string{l, r}
		if dep[k] {
			return w118Err(al.Invalid)
		}
		dep[k] = true
	}
	l, e := w118Names(in["left"], 0, 128, false)
	if e != nil {
		return nil, e
	}
	r, e := w118Names(in["right"], 0, 128, false)
	if e != nil {
		return nil, e
	}
	for _, v := range append(append([]string{}, l...), r...) {
		if !set[v] {
			return w118Err(al.Invalid)
		}
	}
	projection := func(v []string, x, y string) []string {
		o := []string{}
		for _, z := range v {
			if z == x || z == y {
				o = append(o, z)
			}
		}
		return o
	}
	equal := func(a, b []string) bool {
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
	bad := []any{}
	for i, x := range a {
		if ctx.Err() != nil {
			return w118Err(al.Canceled)
		}
		for _, y := range a[i:] {
			if x != y && !dep[[2]string{x, y}] {
				continue
			}
			p, q := projection(l, x, y), projection(r, x, y)
			if !equal(p, q) {
				bad = append(bad, al.Inputs{"left_label": x, "right_label": y, "left_projection": p, "right_projection": q})
			}
		}
	}
	return wave12Finish(ctx, al.Inputs{"equivalent": len(bad) == 0, "mismatches": bad})
}

type w118Outcome struct {
	success bool
	work    int
}
type w118Dist map[w118Outcome]*big.Rat

func w118Mass(m w118Dist, k w118Outcome, p *big.Rat) {
	if p.Sign() == 0 {
		return
	}
	if m[k] == nil {
		m[k] = new(big.Rat)
	}
	m[k].Add(m[k], p)
}
func w118Compose(ctx context.Context, a, b w118Dist, continueSuccess bool) (w118Dist, error) {
	out := w118Dist{}
	for x, p := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if x.success != continueSuccess {
			w118Mass(out, x, p)
			if len(out) > 512 {
				return nil, al.Reject(al.Limit)
			}
			continue
		}
		for y, q := range b {
			if x.work+y.work > 10000 {
				return nil, al.Reject(al.Limit)
			}
			w118Mass(out, w118Outcome{y.success, x.work + y.work}, new(big.Rat).Mul(p, q))
			if len(out) > 512 {
				return nil, al.Reject(al.Limit)
			}
		}
	}
	return out, nil
}
func w118DistRead(ctx context.Context, v any, scale, depth int, n *int) (w118Dist, int, error) {
	if ctx.Err() != nil {
		return nil, 0, al.Reject(al.Canceled)
	}
	*n++
	if *n > 64 || depth > 12 {
		return nil, 0, al.Reject(al.Limit)
	}
	m, ok := v.(al.Inputs)
	if !ok {
		return nil, 0, al.Reject(al.Invalid)
	}
	k, ok := m["kind"].(string)
	if !ok {
		return nil, 0, al.Reject(al.Invalid)
	}
	switch k {
	case "task":
		if len(m) != 3 {
			return nil, 0, al.Reject(al.Invalid)
		}
		p, e := w118N(m["success"], 0, int64(scale))
		if e != nil {
			return nil, 0, e
		}
		w, e := w118N(m["work"], 0, 10000)
		if e != nil {
			return nil, 0, e
		}
		out := w118Dist{}
		w118Mass(out, w118Outcome{true, w}, new(big.Rat).SetFrac64(int64(p), int64(scale)))
		w118Mass(out, w118Outcome{false, w}, new(big.Rat).SetFrac64(int64(scale-p), int64(scale)))
		return out, 1, nil
	case "retry":
		if len(m) != 3 {
			return nil, 0, al.Reject(al.Invalid)
		}
		k, e := w118N(m["attempts"], 1, 8)
		if e != nil {
			return nil, 0, e
		}
		b, count, e := w118DistRead(ctx, m["body"], scale, depth+1, n)
		if e != nil {
			return nil, 0, e
		}
		if count*k > 64 {
			return nil, 0, al.Reject(al.Limit)
		}
		a := w118Dist{{false, 0}: new(big.Rat).SetInt64(1)}
		for i := 0; i < k; i++ {
			a, e = w118Compose(ctx, a, b, false)
			if e != nil {
				return nil, 0, e
			}
		}
		return a, count * k, nil
	case "sequence", "fallback":
		if len(m) != 2 {
			return nil, 0, al.Reject(al.Invalid)
		}
		xs, e := w118Arr(m["children"], 1, 8)
		if e != nil {
			return nil, 0, e
		}
		cont := k == "sequence"
		a := w118Dist{{cont, 0}: new(big.Rat).SetInt64(1)}
		count := 0
		for _, x := range xs {
			b, c, e := w118DistRead(ctx, x, scale, depth+1, n)
			if e != nil {
				return nil, 0, e
			}
			count += c
			if count > 64 {
				return nil, 0, al.Reject(al.Limit)
			}
			a, e = w118Compose(ctx, a, b, cont)
			if e != nil {
				return nil, 0, e
			}
		}
		return a, count, nil
	default:
		return nil, 0, al.Reject(al.Invalid)
	}
}
func w118Distribution(ctx context.Context, in al.Inputs) (any, error) {
	if e := w118Start(ctx, in, 2); e != nil {
		return nil, e
	}
	s, e := w118N(in["scale"], 1, 1000)
	if e != nil {
		return nil, e
	}
	n := 0
	a, _, e := w118DistRead(ctx, in["expression"], s, 0, &n)
	if e != nil {
		return nil, e
	}
	keys := []w118Outcome{}
	for k := range a {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		return keys[i].work < keys[j].work || keys[i].work == keys[j].work && !keys[i].success && keys[j].success
	})
	rows := []any{}
	p, w := new(big.Rat), new(big.Rat)
	for _, k := range keys {
		v := a[k]
		if k.success {
			p.Add(p, v)
		}
		w.Add(w, new(big.Rat).Mul(new(big.Rat).SetInt64(int64(k.work)), v))
		rows = append(rows, al.Inputs{"success": k.success, "work": k.work, "mass": v.RatString()})
	}
	return wave12Finish(ctx, al.Inputs{"outcomes": rows, "success_probability": p.RatString(), "expected_work": w.RatString()})
}

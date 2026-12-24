package std

import (
	"container/heap"
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerProcessWave138(r *al.Registry) error {
	for _, v := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"process.discover_saved_weighted_directly_follows_profile_int", al.Ports{"alphabet": al.Int, "traces": al.Records}, p138Direct},
		{"process.discover_finite_alpha_candidate_place_pairs_int", al.Ports{"alphabet": al.Int, "traces": al.Records}, p138Alpha},
		{"process.replay_declared_petri_token_deficits_int", al.Ports{"model": al.Object, "transitions": al.Array}, p138Replay},
		{"process.minimum_cost_bounded_petri_trace_alignment_int", al.Ports{"model": al.Object, "observed": al.Array, "log_cost": al.Int, "model_costs": al.Array, "state_limit": al.Int}, p138Align},
		{"process.audit_bounded_workflow_net_soundness_evidence_int", al.Ports{"model": al.Object, "state_limit": al.Int}, p138Sound},
		{"process.audit_saved_petri_escaping_enabled_transition_evidence_int", al.Ports{"model": al.Object, "traces": al.Records}, p138Escape},
		{"process.enumerate_finite_trace_shuffle_factorizations_int", al.Ports{"alphabet": al.Int, "traces": al.Array}, p138Shuffle},
		{"process.minimum_cost_global_activity_hide_for_dfa_conformance_int", al.Ports{"dfa": al.Object, "traces": al.Array, "costs": al.Array}, p138Hide},
		{"process.count_dfa_accepted_event_partial_order_linearizations_int", al.Ports{"dfa": al.Object, "events": al.Records}, p138Orders},
		{"process.audit_reachable_petri_transition_independence_diamonds_int", al.Ports{"model": al.Object, "state_limit": al.Int}, p138Diamond},
		{"process.finite_weighted_petri_observation_completion_mass_int", al.Ports{"model": al.Object, "observed": al.Array, "state_limit": al.Int}, p138Mass},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: v.name, Version: "1.0.0", Inputs: v.ports, Output: al.Object, Effect: al.Pure}, Apply: v.fn}); e != nil {
			return e
		}
	}
	return nil
}
func p138Start(c context.Context, in al.Inputs, n int) error {
	if c.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func p138N(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func p138A(v any, lo, hi int) ([]any, error) {
	x, ok := v.([]any)
	if !ok || len(x) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(x) > hi {
		return nil, al.Reject(al.Limit)
	}
	return x, nil
}
func p138Row(v any, ks ...string) (al.Inputs, error) {
	x, ok := v.(al.Inputs)
	if !ok || len(x) != len(ks) {
		return nil, al.Reject(al.Invalid)
	}
	for _, k := range ks {
		if _, ok := x[k]; !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return x, nil
}
func p138Ints(v any, lo, hi int, min, max int64) ([]int64, error) {
	a, e := p138A(v, lo, hi)
	if e != nil {
		return nil, e
	}
	q := make([]int64, len(a))
	for i, x := range a {
		q[i], e = p138N(x, min, max)
		if e != nil {
			return nil, e
		}
	}
	return q, nil
}
func p138Wire(a []int64) []any {
	o := make([]any, len(a))
	for i, x := range a {
		o[i] = x
	}
	return o
}
func p138Mat(a [][]int64) []any {
	o := make([]any, len(a))
	for i, x := range a {
		o[i] = p138Wire(x)
	}
	return o
}
func p138Key(a []int64) string {
	b := make([]byte, len(a))
	for i, x := range a {
		b[i] = byte(x)
	}
	return string(b)
} // only bounded marking, activity, transition IDs <=255
func p138IDs(s string) []any {
	o := make([]any, len(s))
	for i := range s {
		o[i] = int64(s[i])
	}
	return o
}
func p138Subset(m, n int) []any {
	o := []any{}
	for i := 0; i < n; i++ {
		if m&(1<<uint(i)) != 0 {
			o = append(o, int64(i))
		}
	}
	return o
}

type p138Trace struct {
	a     []int64
	count int64
}

func p138ReadTraces(v any, max int64, limit int) ([]p138Trace, error) {
	a, e := p138A(v, 1, 128)
	if e != nil {
		return nil, e
	}
	o := []p138Trace{}
	for _, x := range a {
		r, e := p138Row(x, "activities", "count")
		if e != nil {
			return nil, e
		}
		v, e := p138Ints(r["activities"], 0, limit, 0, max)
		if e != nil {
			return nil, e
		}
		co, e := p138N(r["count"], 1, 1000000)
		if e != nil {
			return nil, e
		}
		o = append(o, p138Trace{v, co})
	}
	return o, nil
}

type p138Profile struct {
	total, empty           int64
	starts, ends, activity []int64
	edges                  [][]int64
}

func p138ProfileFor(c context.Context, n int, ts []p138Trace) (p138Profile, error) {
	p := p138Profile{starts: make([]int64, n), ends: make([]int64, n), activity: make([]int64, n), edges: make([][]int64, n)}
	for i := range p.edges {
		p.edges[i] = make([]int64, n)
	}
	for _, t := range ts {
		if c.Err() != nil {
			return p, al.Reject(al.Canceled)
		}
		p.total += t.count
		if len(t.a) == 0 {
			p.empty += t.count
			continue
		}
		p.starts[t.a[0]] += t.count
		p.ends[t.a[len(t.a)-1]] += t.count
		for i, x := range t.a {
			p.activity[x] += t.count
			if i > 0 {
				p.edges[t.a[i-1]][x] += t.count
			}
		}
	}
	return p, nil
}
func p138Direct(c context.Context, in al.Inputs) (any, error) {
	if e := p138Start(c, in, 2); e != nil {
		return nil, e
	}
	n, e := p138N(in["alphabet"], 1, 12)
	if e != nil {
		return nil, e
	}
	ts, e := p138ReadTraces(in["traces"], n-1, 64)
	if e != nil {
		return nil, e
	}
	p, e := p138ProfileFor(c, int(n), ts)
	if e != nil {
		return nil, e
	}
	return map[string]any{"total_traces": p.total, "empty_traces": p.empty, "starts": p138Wire(p.starts), "ends": p138Wire(p.ends), "activity_counts": p138Wire(p.activity), "directly_follows": p138Mat(p.edges)}, nil
}
func p138Alpha(c context.Context, in al.Inputs) (any, error) {
	if e := p138Start(c, in, 2); e != nil {
		return nil, e
	}
	n0, e := p138N(in["alphabet"], 1, 8)
	if e != nil {
		return nil, e
	}
	n := int(n0)
	ts, e := p138ReadTraces(in["traces"], n0-1, 64)
	if e != nil {
		return nil, e
	}
	p, e := p138ProfileFor(c, n, ts)
	if e != nil {
		return nil, e
	}
	starts, ends := []any{}, []any{}
	for i, v := range p.activity {
		if p.edges[i][i] != 0 || v == 0 {
			return nil, al.Reject(al.Invalid)
		}
		if p.starts[i] > 0 {
			starts = append(starts, int64(i))
		}
		if p.ends[i] > 0 {
			ends = append(ends, int64(i))
		}
	}
	type pair struct{ a, b int }
	valid := []pair{}
	limit := 1 << uint(n)
	independent := func(m int) bool {
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				if m&(1<<uint(i)) != 0 && m&(1<<uint(j)) != 0 && (p.edges[i][j] > 0 || p.edges[j][i] > 0) {
					return false
				}
			}
		}
		return true
	}
	for a := 1; a < limit; a++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if !independent(a) {
			continue
		}
		for b := 1; b < limit; b++ {
			if a&b != 0 || !independent(b) {
				continue
			}
			ok := true
			for i := 0; i < n; i++ {
				for j := 0; j < n; j++ {
					if a&(1<<uint(i)) != 0 && b&(1<<uint(j)) != 0 && (p.edges[i][j] == 0 || p.edges[j][i] > 0) {
						ok = false
					}
				}
			}
			if ok {
				valid = append(valid, pair{a, b})
			}
		}
	}
	places := []any{}
	for _, x := range valid {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		maximal := true
		for _, y := range valid {
			if x != y && x.a&y.a == x.a && x.b&y.b == x.b {
				maximal = false
				break
			}
		}
		if maximal {
			places = append(places, map[string]any{"input": p138Subset(x.a, n), "output": p138Subset(x.b, n)})
		}
	}
	return map[string]any{"starts": starts, "ends": ends, "candidate_places": places, "empty_traces": p.empty}, nil
}

type p138Transition struct {
	label            int64
	consume, produce []int64
	weight           int64
}
type p138Net struct {
	cap, initial, final []int64
	ts                  []p138Transition
}

func p138Model(v any) (p138Net, error) {
	var m p138Net
	r, e := p138Row(v, "capacity", "initial", "final", "transitions")
	if e != nil {
		return m, e
	}
	m.cap, e = p138Ints(r["capacity"], 1, 8, 0, 12)
	if e != nil {
		return m, e
	}
	n := len(m.cap)
	m.initial, e = p138Ints(r["initial"], n, n, 0, 12)
	if e != nil {
		return m, e
	}
	m.final, e = p138Ints(r["final"], n, n, 0, 12)
	if e != nil {
		return m, e
	}
	for i, v := range m.cap {
		if m.initial[i] > v || m.final[i] > v {
			return m, al.Reject(al.Invalid)
		}
	}
	a, e := p138A(r["transitions"], 1, 16)
	if e != nil {
		return m, e
	}
	for _, x := range a {
		z, e := p138Row(x, "label", "consume", "produce", "weight")
		if e != nil {
			return m, e
		}
		label := int64(-1)
		if z["label"] != nil {
			label, e = p138N(z["label"], 0, 1000000)
			if e != nil {
				return m, e
			}
		}
		co, e := p138Ints(z["consume"], n, n, 0, 12)
		if e != nil {
			return m, e
		}
		pr, e := p138Ints(z["produce"], n, n, 0, 12)
		if e != nil {
			return m, e
		}
		w, e := p138N(z["weight"], 1, 1000000)
		if e != nil {
			return m, e
		}
		m.ts = append(m.ts, p138Transition{label, co, pr, w})
	}
	return m, nil
}
func p138Enabled(x []int64, t p138Transition) bool {
	for i, v := range x {
		if v < t.consume[i] {
			return false
		}
	}
	return true
}
func p138Fire(x []int64, t p138Transition) []int64 {
	o := make([]int64, len(x))
	for i, v := range x {
		o[i] = v - t.consume[i] + t.produce[i]
	}
	return o
}
func p138Inside(x, cap []int64) bool {
	for i, v := range x {
		if v < 0 || v > cap[i] {
			return false
		}
	}
	return true
}
func p138Same(x, y []int64) bool {
	for i, v := range x {
		if v != y[i] {
			return false
		}
	}
	return true
}
func p138Unknown(reason string, w any) map[string]any {
	return map[string]any{"status": "unknown", "reason": reason, "witness": w}
}

type p138Graph struct {
	nodes [][]int64
	edges [][]int
	final int
}

func p138Explore(c context.Context, m p138Net, limit int) (p138Graph, map[string]any, error) {
	g := p138Graph{nodes: [][]int64{m.initial}, final: -1}
	ids := map[string]int{p138Key(m.initial): 0}
	if p138Same(m.initial, m.final) {
		g.final = 0
	}
	for i := 0; i < len(g.nodes); i++ {
		if c.Err() != nil {
			return g, nil, al.Reject(al.Canceled)
		}
		x := g.nodes[i]
		row := make([]int, len(m.ts))
		for j, t := range m.ts {
			row[j] = -1
			if !p138Enabled(x, t) {
				continue
			}
			y := p138Fire(x, t)
			if !p138Inside(y, m.cap) {
				return g, p138Unknown("marking_capacity_escape", map[string]any{"marking": p138Wire(x), "transition": int64(j), "next_marking": p138Wire(y)}), nil
			}
			k := p138Key(y)
			id, ok := ids[k]
			if !ok {
				if len(g.nodes) >= limit {
					return g, p138Unknown("state_limit", map[string]any{"marking": p138Wire(x), "transition": int64(j), "next_marking": p138Wire(y)}), nil
				}
				id = len(g.nodes)
				ids[k] = id
				g.nodes = append(g.nodes, y)
				if p138Same(y, m.final) {
					g.final = id
				}
			}
			row[j] = id
		}
		g.edges = append(g.edges, row)
	}
	return g, nil, nil
}
func p138GraphInput(c context.Context, in al.Inputs, limitMax int64) (p138Net, p138Graph, map[string]any, error) {
	m, e := p138Model(in["model"])
	if e != nil {
		return m, p138Graph{}, nil, e
	}
	l, e := p138N(in["state_limit"], 1, limitMax)
	if e != nil {
		return m, p138Graph{}, nil, e
	}
	g, u, e := p138Explore(c, m, int(l))
	return m, g, u, e
}
func p138Replay(c context.Context, in al.Inputs) (any, error) {
	if e := p138Start(c, in, 2); e != nil {
		return nil, e
	}
	m, e := p138Model(in["model"])
	if e != nil {
		return nil, e
	}
	seq, e := p138Ints(in["transitions"], 0, 64, 0, int64(len(m.ts)-1))
	if e != nil {
		return nil, e
	}
	x := append([]int64{}, m.initial...)
	missing, consumed, produced := make([]int64, len(x)), make([]int64, len(x)), make([]int64, len(x))
	rows := []any{}
	for i, j := range seq {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		t := m.ts[j]
		need := make([]int64, len(x))
		for k, v := range t.consume {
			if x[k] < v {
				need[k] = v - x[k]
				x[k] = v
				missing[k] += need[k]
			}
			consumed[k] += v
			produced[k] += t.produce[k]
		}
		if !p138Inside(x, m.cap) {
			return p138Unknown("injected_marking_capacity_escape", map[string]any{"step": int64(i), "marking": p138Wire(x)}), nil
		}
		x = p138Fire(x, t)
		if !p138Inside(x, m.cap) {
			return p138Unknown("marking_capacity_escape", map[string]any{"step": int64(i), "marking": p138Wire(x)}), nil
		}
		rows = append(rows, map[string]any{"transition": j, "injected": p138Wire(need), "after": p138Wire(x)})
	}
	extra, deficit := make([]int64, len(x)), make([]int64, len(x))
	ok := p138Same(x, m.final)
	for i, v := range x {
		if v > m.final[i] {
			extra[i] = v - m.final[i]
		} else {
			deficit[i] = m.final[i] - v
		}
		ok = ok && missing[i] == 0
	}
	return map[string]any{"status": "complete", "steps": rows, "injected": p138Wire(missing), "consumed": p138Wire(consumed), "produced": p138Wire(produced), "ending": p138Wire(x), "final_extra": p138Wire(extra), "final_deficit": p138Wire(deficit), "exact_replay": ok}, nil
}

type p138Dist struct {
	valid bool
	cost  int64
	path  string
}
type p138HeapItem struct {
	state int
	cost  int64
	path  string
}
type p138Heap []p138HeapItem

func (h p138Heap) Len() int { return len(h) }
func (h p138Heap) Less(i, j int) bool {
	a, b := h[i], h[j]
	if a.cost != b.cost {
		return a.cost < b.cost
	}
	if len(a.path) != len(b.path) {
		return len(a.path) < len(b.path)
	}
	if a.path != b.path {
		return a.path < b.path
	}
	return a.state < b.state
}
func (h p138Heap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *p138Heap) Push(v any)   { *h = append(*h, v.(p138HeapItem)) }
func (h *p138Heap) Pop() any     { a := *h; v := a[len(a)-1]; *h = a[:len(a)-1]; return v }
func p138Better(old p138Dist, co int64, path string) bool {
	return !old.valid || co < old.cost || co == old.cost && (len(path) < len(old.path) || len(path) == len(old.path) && path < old.path)
}
func p138Align(c context.Context, in al.Inputs) (any, error) {
	if e := p138Start(c, in, 5); e != nil {
		return nil, e
	}
	m, e := p138Model(in["model"])
	if e != nil {
		return nil, e
	}
	obs, e := p138Ints(in["observed"], 0, 16, 0, 1000000)
	if e != nil {
		return nil, e
	}
	logCost, e := p138N(in["log_cost"], 0, 1000000)
	if e != nil {
		return nil, e
	}
	cost, e := p138Ints(in["model_costs"], len(m.ts), len(m.ts), 0, 1000000)
	if e != nil {
		return nil, e
	}
	l, e := p138N(in["state_limit"], 1, 256)
	if e != nil {
		return nil, e
	}
	g, u, e := p138Explore(c, m, int(l))
	if e != nil {
		return nil, e
	}
	if u != nil {
		return u, nil
	}
	n := len(g.nodes)
	N := n * (len(obs) + 1)
	dist := make([]p138Dist, N)
	dist[0] = p138Dist{true, 0, ""}
	h := &p138Heap{{0, 0, ""}}
	heap.Init(h)
	work, bytes := 0, 0
	target := -1
	if g.final >= 0 {
		target = len(obs)*n + g.final
	}
	T := len(m.ts)
	for h.Len() > 0 {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x := heap.Pop(h).(p138HeapItem)
		d := dist[x.state]
		if !d.valid || d.cost != x.cost || d.path != x.path {
			continue
		}
		pos, node := x.state/n, x.state%n
		if x.state == target {
			rows := []any{}
			p, j := 0, 0
			for _, move := range []byte(x.path) {
				switch {
				case move == 0:
					rows = append(rows, map[string]any{"kind": "log", "label": obs[p], "transition": nil})
					p++
				case int(move) <= T:
					k := int(move) - 1
					rows = append(rows, map[string]any{"kind": "sync", "label": obs[p], "transition": int64(k)})
					p++
					j = g.edges[j][k]
				default:
					k := int(move) - T - 1
					var label any
					if m.ts[k].label >= 0 {
						label = m.ts[k].label
					}
					rows = append(rows, map[string]any{"kind": "model", "label": label, "transition": int64(k)})
					j = g.edges[j][k]
				}
			}
			return map[string]any{"status": "complete", "found": true, "cost": x.cost, "moves": rows}, nil
		}
		add := func(to int, co int64, move byte) bool {
			work++
			path := x.path + string([]byte{move})
			if p138Better(dist[to], x.cost+co, path) {
				bytes += len(path)
				if bytes > 16<<20 {
					return false
				}
				dist[to] = p138Dist{true, x.cost + co, path}
				heap.Push(h, p138HeapItem{to, x.cost + co, path})
			}
			return work <= 200000
		}
		if pos < len(obs) && !add((pos+1)*n+node, logCost, 0) {
			return p138Unknown("alignment_work_limit", map[string]any{"position": int64(pos), "marking": p138Wire(g.nodes[node])}), nil
		}
		for k, to := range g.edges[node] {
			if to < 0 {
				continue
			}
			if pos < len(obs) && m.ts[k].label == obs[pos] {
				if !add((pos+1)*n+to, 0, byte(k+1)) {
					return p138Unknown("alignment_work_limit", map[string]any{"position": int64(pos), "marking": p138Wire(g.nodes[node])}), nil
				}
			}
			if !add(pos*n+to, cost[k], byte(T+k+1)) {
				return p138Unknown("alignment_work_limit", map[string]any{"position": int64(pos), "marking": p138Wire(g.nodes[node])}), nil
			}
		}
	}
	return map[string]any{"status": "complete", "found": false, "cost": nil, "moves": []any{}}, nil
}
func p138Sound(c context.Context, in al.Inputs) (any, error) {
	if e := p138Start(c, in, 2); e != nil {
		return nil, e
	}
	m, g, u, e := p138GraphInput(c, in, 4096)
	if e != nil {
		return nil, e
	}
	if u != nil {
		return u, nil
	}
	n := len(g.nodes)
	rev := make([][]int, n)
	fired := make([]bool, len(m.ts))
	improper := []any{}
	absorbing := g.final >= 0
	for i, x := range g.nodes {
		dominates := true
		for j, v := range x {
			dominates = dominates && v >= m.final[j]
		}
		if dominates && !p138Same(x, m.final) {
			improper = append(improper, p138Wire(x))
		}
		for j, k := range g.edges[i] {
			if k >= 0 {
				fired[j] = true
				rev[k] = append(rev[k], i)
				if i == g.final {
					absorbing = false
				}
			}
		}
	}
	seen := make([]bool, n)
	if g.final >= 0 {
		q := []int{g.final}
		seen[g.final] = true
		for i := 0; i < len(q); i++ {
			if c.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			for _, j := range rev[q[i]] {
				if !seen[j] {
					seen[j] = true
					q = append(q, j)
				}
			}
		}
	}
	unfinishable := []any{}
	for i, v := range seen {
		if !v {
			unfinishable = append(unfinishable, p138Wire(g.nodes[i]))
		}
	}
	dead := []any{}
	for i, v := range fired {
		if !v {
			dead = append(dead, int64(i))
		}
	}
	return map[string]any{"status": "complete", "reachable_markings": int64(n), "final_reachable": g.final >= 0, "final_absorbing": absorbing, "improper_completion_markings": improper, "cannot_finish_markings": unfinishable, "dead_transitions": dead, "sound_for_declared_model": g.final >= 0 && absorbing && len(improper) == 0 && len(unfinishable) == 0 && len(dead) == 0}, nil
}
func p138Escape(c context.Context, in al.Inputs) (any, error) {
	if e := p138Start(c, in, 2); e != nil {
		return nil, e
	}
	m, e := p138Model(in["model"])
	if e != nil {
		return nil, e
	}
	ts, e := p138ReadTraces(in["traces"], int64(len(m.ts)-1), 64)
	if e != nil {
		return nil, e
	}
	type prefix struct {
		x             []int64
		visits, stops int64
		next          map[int64]bool
	}
	ps := map[string]*prefix{}
	for _, t := range ts {
		x := m.initial
		for i := 0; i <= len(t.a); i++ {
			if c.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			key := p138Key(t.a[:i])
			v := ps[key]
			if v == nil {
				if len(ps) >= 8192 {
					return nil, al.Reject(al.Limit)
				}
				v = &prefix{x: x, next: map[int64]bool{}}
				ps[key] = v
			}
			v.visits += t.count
			if i == len(t.a) {
				v.stops += t.count
				break
			}
			j := t.a[i]
			if !p138Enabled(x, m.ts[j]) {
				return nil, al.Reject(al.Invalid)
			}
			y := p138Fire(x, m.ts[j])
			if !p138Inside(y, m.cap) {
				return p138Unknown("marking_capacity_escape", map[string]any{"prefix": p138IDs(key), "transition": j, "next_marking": p138Wire(y)}), nil
			}
			v.next[j] = true
			x = y
		}
	}
	keys := []string{}
	for k := range ps {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	rows := []any{}
	offered, escaped := int64(0), int64(0)
	for _, k := range keys {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v := ps[k]
		enabled, observed, escaping := []any{}, []any{}, []any{}
		for j, t := range m.ts {
			if !p138Enabled(v.x, t) {
				continue
			}
			y := p138Fire(v.x, t)
			if !p138Inside(y, m.cap) {
				return p138Unknown("marking_capacity_escape", map[string]any{"prefix": p138IDs(k), "transition": int64(j), "next_marking": p138Wire(y)}), nil
			}
			enabled = append(enabled, int64(j))
			offered += v.visits
			if v.next[int64(j)] {
				observed = append(observed, int64(j))
			} else {
				escaping = append(escaping, int64(j))
				escaped += v.visits
			}
		}
		rows = append(rows, map[string]any{"prefix": p138IDs(k), "visits": v.visits, "stops": v.stops, "marking": p138Wire(v.x), "enabled": enabled, "observed_next": observed, "escaping_enabled": escaping, "at_final": p138Same(v.x, m.final)})
	}
	return map[string]any{"status": "complete", "prefixes": rows, "weighted_enabled_count": offered, "weighted_escaping_count": escaped}, nil
}
func p138PlainTraces(v any, alphabet int64, limit, max int) ([][]int64, error) {
	a, e := p138A(v, 1, limit)
	if e != nil {
		return nil, e
	}
	o := [][]int64{}
	for _, x := range a {
		q, e := p138Ints(x, 0, max, 0, alphabet-1)
		if e != nil {
			return nil, e
		}
		o = append(o, q)
	}
	return o, nil
}
func p138Shuffle(c context.Context, in al.Inputs) (any, error) {
	if e := p138Start(c, in, 2); e != nil {
		return nil, e
	}
	n0, e := p138N(in["alphabet"], 2, 8)
	if e != nil {
		return nil, e
	}
	n := int(n0)
	ts, e := p138PlainTraces(in["traces"], n0, 128, 10)
	if e != nil {
		return nil, e
	}
	seen := map[string]bool{}
	used := 0
	for _, t := range ts {
		seen[p138Key(t)] = true
		for _, v := range t {
			used |= 1 << uint(v)
		}
	}
	if used != (1<<uint(n))-1 {
		return nil, al.Reject(al.Invalid)
	}
	rows := []any{}
	work := 0
	for left := 1; left < (1<<uint(n))-1; left += 2 {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		aa, bb := map[string]bool{}, map[string]bool{}
		for t := range seen {
			a, b := "", ""
			for _, v := range []byte(t) {
				if left&(1<<uint(v)) != 0 {
					a += string([]byte{v})
				} else {
					b += string([]byte{v})
				}
			}
			aa[a], bb[b] = true, true
		}
		as, bs := []string{}, []string{}
		for a := range aa {
			as = append(as, a)
		}
		for b := range bb {
			bs = append(bs, b)
		}
		sort.Strings(as)
		sort.Strings(bs)
		var missing any
		stop := false
		for _, a := range as {
			for _, b := range bs {
				var walk func(int, int, string) error
				walk = func(i, j int, x string) error {
					if c.Err() != nil {
						return al.Reject(al.Canceled)
					}
					work++
					if work > 200000 {
						return al.Reject(al.Limit)
					}
					if i == len(a) && j == len(b) {
						if !seen[x] {
							missing = p138IDs(x)
							stop = true
						}
						return nil
					}
					if i < len(a) {
						if e := walk(i+1, j, x+a[i:i+1]); e != nil {
							return e
						}
						if stop {
							return nil
						}
					}
					if j < len(b) {
						if e := walk(i, j+1, x+b[j:j+1]); e != nil {
							return e
						}
					}
					return nil
				}
				if e := walk(0, 0, ""); e != nil {
					if al.CodeOf(e) == al.Limit {
						return p138Unknown("shuffle_work_limit", map[string]any{"left": p138Subset(left, n), "left_projection": p138IDs(a), "right_projection": p138IDs(b)}), nil
					}
					return nil, e
				}
				if stop {
					break
				}
			}
			if stop {
				break
			}
		}
		rows = append(rows, map[string]any{"left": p138Subset(left, n), "right": p138Subset(((1<<uint(n))-1)^left, n), "factorizes": !stop, "missing_shuffle": missing})
	}
	return map[string]any{"status": "complete", "partitions": rows, "distinct_trace_count": int64(len(seen))}, nil
}

type p138DFA struct {
	trans    [][]int64
	start    int
	accept   []bool
	alphabet int
}

func p138ReadDFA(v any) (p138DFA, error) {
	var d p138DFA
	r, e := p138Row(v, "transitions", "start", "accepting")
	if e != nil {
		return d, e
	}
	a, e := p138A(r["transitions"], 1, 32)
	if e != nil {
		return d, e
	}
	n := len(a)
	for _, x := range a {
		l, h := d.alphabet, d.alphabet
		if l == 0 {
			l, h = 1, 12
		}
		q, e := p138Ints(x, l, h, 0, int64(n-1))
		if e != nil {
			return d, e
		}
		d.alphabet = len(q)
		d.trans = append(d.trans, q)
	}
	s, e := p138N(r["start"], 0, int64(n-1))
	if e != nil {
		return d, e
	}
	d.start = int(s)
	b, e := p138A(r["accepting"], n, n)
	if e != nil {
		return d, e
	}
	for _, x := range b {
		v, ok := x.(bool)
		if !ok {
			return d, al.Reject(al.Invalid)
		}
		d.accept = append(d.accept, v)
	}
	return d, nil
}
func p138Hide(c context.Context, in al.Inputs) (any, error) {
	if e := p138Start(c, in, 3); e != nil {
		return nil, e
	}
	d, e := p138ReadDFA(in["dfa"])
	if e != nil {
		return nil, e
	}
	ts, e := p138PlainTraces(in["traces"], int64(d.alphabet), 64, 64)
	if e != nil {
		return nil, e
	}
	cost, e := p138Ints(in["costs"], d.alphabet, d.alphabet, 0, 1000000)
	if e != nil {
		return nil, e
	}
	found := false
	var best int64
	bm, work := 0, 0
	var witness []any
	for mask := 0; mask < 1<<uint(d.alphabet); mask++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		co := int64(0)
		for i, v := range cost {
			if mask&(1<<uint(i)) != 0 {
				co += v
			}
		}
		if found && co >= best {
			continue
		}
		accepted := true
		rows := []any{}
		for _, t := range ts {
			state := d.start
			kept := []any{}
			for _, x := range t {
				work++
				if work > 1000000 {
					return p138Unknown("hide_work_limit", map[string]any{"candidate_hidden": p138Subset(mask, d.alphabet)}), nil
				}
				if mask&(1<<uint(x)) == 0 {
					state = int(d.trans[state][x])
					kept = append(kept, x)
				}
			}
			if !d.accept[state] {
				accepted = false
				break
			}
			rows = append(rows, map[string]any{"retained": kept, "final_state": int64(state)})
		}
		if accepted {
			found, best, bm, witness = true, co, mask, rows
		}
	}
	if !found {
		return map[string]any{"status": "complete", "found": false, "cost": nil, "hidden": []any{}, "traces": []any{}}, nil
	}
	return map[string]any{"status": "complete", "found": true, "cost": best, "hidden": p138Subset(bm, d.alphabet), "traces": witness}, nil
}
func p138Orders(c context.Context, in al.Inputs) (any, error) {
	if e := p138Start(c, in, 2); e != nil {
		return nil, e
	}
	d, e := p138ReadDFA(in["dfa"])
	if e != nil {
		return nil, e
	}
	a, e := p138A(in["events"], 0, 16)
	if e != nil {
		return nil, e
	}
	n := len(a)
	pred, labels := make([]int, n), make([]int64, n)
	all := (1 << uint(n)) - 1
	for i, x := range a {
		r, e := p138Row(x, "label", "predecessors")
		if e != nil {
			return nil, e
		}
		labels[i], e = p138N(r["label"], 0, int64(d.alphabet-1))
		if e != nil {
			return nil, e
		}
		v, e := p138Ints(r["predecessors"], 0, n, 0, int64(n-1))
		if e != nil {
			return nil, e
		}
		for _, j := range v {
			bit := 1 << uint(j)
			if j == int64(i) || pred[i]&bit != 0 {
				return nil, al.Reject(al.Invalid)
			}
			pred[i] |= bit
		}
	}
	reach := 0
	for {
		prev := reach
		for i, p := range pred {
			if reach&p == p {
				reach |= 1 << uint(i)
			}
		}
		if reach == prev {
			break
		}
	}
	if reach != all {
		return nil, al.Reject(al.Invalid)
	}
	type key struct{ mask, state int }
	type counts struct{ yes, no int64 }
	memo := map[key]counts{}
	work := 0
	var rec func(key) (counts, error)
	rec = func(k key) (counts, error) {
		if c.Err() != nil {
			return counts{}, al.Reject(al.Canceled)
		}
		if v, ok := memo[k]; ok {
			return v, nil
		}
		work++
		if work > 200000 {
			return counts{}, al.Reject(al.Limit)
		}
		if k.mask == all {
			v := counts{no: 1}
			if d.accept[k.state] {
				v = counts{yes: 1}
			}
			memo[k] = v
			return v, nil
		}
		v := counts{}
		for i, p := range pred {
			b := 1 << uint(i)
			if k.mask&b != 0 || k.mask&p != p {
				continue
			}
			q, e := rec(key{k.mask | b, int(d.trans[k.state][labels[i]])})
			if e != nil {
				return counts{}, e
			}
			v.yes += q.yes
			v.no += q.no
		}
		memo[k] = v
		return v, nil
	}
	start := key{0, d.start}
	v, e := rec(start)
	if e != nil {
		if al.CodeOf(e) == al.Limit {
			return p138Unknown("partial_order_state_limit", map[string]any{"visited_states": int64(work - 1)}), nil
		}
		return nil, e
	}
	witness := func(yes bool) (any, error) {
		if yes && v.yes == 0 || !yes && v.no == 0 {
			return nil, nil
		}
		k := start
		ids := []any{}
		for k.mask != all {
			for i, p := range pred {
				b := 1 << uint(i)
				if k.mask&b != 0 || k.mask&p != p {
					continue
				}
				next := key{k.mask | b, int(d.trans[k.state][labels[i]])}
				q, e := rec(next)
				if e != nil {
					return nil, e
				}
				if yes && q.yes > 0 || !yes && q.no > 0 {
					ids = append(ids, int64(i))
					k = next
					break
				}
			}
		}
		return ids, nil
	}
	y, e := witness(true)
	if e != nil {
		return nil, e
	}
	z, e := witness(false)
	if e != nil {
		return nil, e
	}
	return map[string]any{"status": "complete", "accepted_count": big.NewInt(v.yes).String(), "rejected_count": big.NewInt(v.no).String(), "accepted_order": y, "rejected_order": z}, nil
}
func p138Diamond(c context.Context, in al.Inputs) (any, error) {
	if e := p138Start(c, in, 2); e != nil {
		return nil, e
	}
	m, g, u, e := p138GraphInput(c, in, 4096)
	if e != nil {
		return nil, e
	}
	if u != nil {
		return u, nil
	}
	rows := []any{}
	for i, x := range g.nodes {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j, a := range g.edges[i] {
			if a < 0 {
				continue
			}
			for k := j + 1; k < len(m.ts); k++ {
				b := g.edges[i][k]
				if b < 0 {
					continue
				}
				if len(rows) >= 8192 {
					return p138Unknown("diamond_output_limit", map[string]any{"marking": p138Wire(x), "transitions": []any{int64(j), int64(k)}}), nil
				}
				joint := true
				for p, v := range x {
					joint = joint && v >= m.ts[j].consume[p]+m.ts[k].consume[p]
				}
				ab, ba := g.edges[a][k], g.edges[b][j]
				var av, bv any
				if ab >= 0 {
					av = p138Wire(g.nodes[ab])
				}
				if ba >= 0 {
					bv = p138Wire(g.nodes[ba])
				}
				rows = append(rows, map[string]any{"marking": p138Wire(x), "transitions": []any{int64(j), int64(k)}, "joint_consumption_enabled": joint, "both_orders_enabled": ab >= 0 && ba >= 0, "same_successor": ab >= 0 && ba >= 0 && ab == ba, "first_then_second": av, "second_then_first": bv})
			}
		}
	}
	return map[string]any{"status": "complete", "reachable_markings": int64(len(g.nodes)), "pairs": rows}, nil
}
func p138Mass(c context.Context, in al.Inputs) (any, error) {
	if e := p138Start(c, in, 3); e != nil {
		return nil, e
	}
	m, e := p138Model(in["model"])
	if e != nil {
		return nil, e
	}
	obs, e := p138Ints(in["observed"], 0, 64, 0, 1000000)
	if e != nil {
		return nil, e
	}
	for _, t := range m.ts {
		if t.label < 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	l, e := p138N(in["state_limit"], 1, 4096)
	if e != nil {
		return nil, e
	}
	g, u, e := p138Explore(c, m, int(l))
	if e != nil {
		return nil, e
	}
	if u != nil {
		return u, nil
	}
	dp := map[int]*big.Rat{0: new(big.Rat).SetInt64(1)}
	history := []any{"1"}
	work := 0
	keys := func(a map[int]*big.Rat) []int {
		o := make([]int, 0, len(a))
		for k := range a {
			o = append(o, k)
		}
		sort.Ints(o)
		return o
	}
	within := func(a *big.Rat) bool { return a.Num().BitLen() <= 16384 && a.Denom().BitLen() <= 16384 }
	sum := func(a map[int]*big.Rat) (*big.Rat, bool) {
		r := new(big.Rat)
		for _, k := range keys(a) {
			r.Add(r, a[k])
			if !within(r) {
				return nil, false
			}
		}
		return r, true
	}
	for step, label := range obs {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := map[int]*big.Rat{}
		for _, i := range keys(dp) {
			if c.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			mass := dp[i]
			den := int64(0)
			for j, k := range g.edges[i] {
				if k >= 0 {
					den += m.ts[j].weight
				}
			}
			for j, k := range g.edges[i] {
				if k < 0 || m.ts[j].label != label {
					continue
				}
				work++
				if work > 200000 {
					return p138Unknown("mass_work_limit", map[string]any{"step": int64(step), "marking": p138Wire(g.nodes[i]), "transition": int64(j)}), nil
				}
				v := new(big.Rat).Mul(mass, new(big.Rat).SetFrac64(m.ts[j].weight, den))
				if next[k] == nil {
					next[k] = new(big.Rat)
				}
				next[k].Add(next[k], v)
				if !within(next[k]) {
					return p138Unknown("mass_rational_limit", map[string]any{"step": int64(step), "marking": p138Wire(g.nodes[k])}), nil
				}
			}
		}
		dp = next
		total, ok := sum(dp)
		if !ok {
			return p138Unknown("mass_rational_limit", map[string]any{"step": int64(step)}), nil
		}
		history = append(history, total.RatString())
	}
	mass, ok := sum(dp)
	if !ok {
		return p138Unknown("mass_rational_limit", map[string]any{"step": int64(len(obs))}), nil
	}
	final := new(big.Rat)
	if v := dp[g.final]; v != nil {
		final.Set(v)
	}
	var conditional any
	if mass.Sign() > 0 {
		q := new(big.Rat).Quo(final, mass)
		if !within(q) {
			return p138Unknown("mass_rational_limit", map[string]any{"step": int64(len(obs))}), nil
		}
		conditional = q.RatString()
	}
	return map[string]any{"status": "complete", "prefix_mass": history, "observation_mass": mass.RatString(), "final_and_observation_mass": final.RatString(), "conditional_final_given_observation": conditional}, nil
}

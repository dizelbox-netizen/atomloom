package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"math/big"
	"slices"
	"strconv"
)

func registerExactOperationalProtocols(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.minimum_exact_hop_walk_int", al.Ports{"node_count": al.Int, "arcs": al.Records, "source": al.Int, "target": al.Int, "hops": al.Int}, al.Object, oprWalk},
		{"records.audit_two_phase_commit_observations", al.Ports{"participants": al.Int, "events": al.Records}, al.Object, oprCommit},
		{"optimization.minimize_reachable_dfa", al.Ports{"transitions": al.Array, "accepting": al.Array, "start": al.Int}, al.Object, oprDFA},
		{"optimization.minimum_cost_rooted_tree_labels_int", al.Ports{"parents": al.Array, "unary": al.Array, "transitions": al.Array}, al.Object, oprTree},
		{"metrics.replay_per_job_quantum_round_robin_int", al.Ports{"jobs": al.Records}, al.Object, oprRoundRobin},
		{"optimization.count_cnf_satisfying_assignments", al.Ports{"variable_count": al.Int, "clauses": al.Array}, al.Object, oprCNF},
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

func oprWalk(ctx context.Context, in al.Inputs) (any, error) {
	n64, h := in["node_count"].(int64), in["hops"].(int64)
	raw := in["arcs"].([]any)
	if n64 > 32 || h > 64 || len(raw) > 256 {
		return nil, al.Reject(al.Limit)
	}
	a, b := in["source"].(int64), in["target"].(int64)
	if n64 < 1 || h < 0 || a < 0 || b < 0 || a >= n64 || b >= n64 {
		return bad()
	}
	n := int(n64)
	type arc struct {
		a, b int
		cost int64
	}
	arcs := []arc{}
	out := make([][]int, n)
	for i, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return bad()
		}
		a, x := r["from"].(int64)
		b, y := r["to"].(int64)
		c, z := r["cost"].(int64)
		if !x || !y || !z || a < 0 || b < 0 || a >= n64 || b >= n64 {
			return bad()
		}
		arcs = append(arcs, arc{int(a), int(b), c})
		out[a] = append(out[a], i)
	}
	type state struct {
		valid bool
		cost  big.Int
		next  int
	}
	dp := make([][]state, h+1)
	for i := range dp {
		dp[i] = make([]state, n)
	}
	dp[0][b].valid = true
	for step := int64(1); step <= h; step++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for i, edges := range out {
			p := &dp[step][i]
			for _, j := range edges {
				e := arcs[j]
				other := &dp[step-1][e.b]
				if !other.valid {
					continue
				}
				var c big.Int
				c.Add(&other.cost, big.NewInt(e.cost))
				if !p.valid || c.Cmp(&p.cost) < 0 {
					p.valid = true
					p.cost.Set(&c)
					p.next = j
				}
			}
		}
	}
	if !dp[h][a].valid {
		return al.Inputs{"feasible": false, "cost_decimal": nil, "nodes": nil, "arc_ordinals": nil}, nil
	}
	nodes, edges := []any{a}, []any{}
	for step, i := h, int(a); step > 0; step-- {
		j := dp[step][i].next
		edges = append(edges, int64(j))
		i = arcs[j].b
		nodes = append(nodes, int64(i))
	}
	return al.Inputs{"feasible": true, "cost_decimal": dp[h][a].cost.String(), "nodes": nodes, "arc_ordinals": edges}, nil
}

func oprCommit(ctx context.Context, in al.Inputs) (any, error) {
	n := in["participants"].(int64)
	raw := in["events"].([]any)
	if n > 32 || len(raw) > 1024 {
		return nil, al.Reject(al.Limit)
	}
	if n < 1 {
		return bad()
	}
	type event struct {
		tx, participant int64
		kind            string
	}
	events := []event{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return bad()
		}
		t, x := r["transaction"].(int64)
		i, y := r["participant"].(int64)
		k, z := r["kind"].(string)
		if !x || !y || !z {
			return bad()
		}
		switch k {
		case "commit", "abort":
			if i != -1 {
				return bad()
			}
		case "prepare", "vote_yes", "vote_no", "applied_commit", "applied_abort":
			if i < 0 || i >= n {
				return bad()
			}
		default:
			return bad()
		}
		events = append(events, event{t, i, k})
	}
	type transaction struct {
		phase    []string
		applied  []bool
		decision string
		invalid  int64
	}
	groups := map[int64]*transaction{}
	order := []int64{}
	out := []any{}
	for i, e := range events {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := groups[e.tx]
		if s == nil {
			s = &transaction{phase: make([]string, n), applied: make([]bool, n), decision: "undecided"}
			groups[e.tx] = s
			order = append(order, e.tx)
		}
		code := "accepted"
		switch e.kind {
		case "prepare":
			if s.decision != "undecided" || s.phase[e.participant] != "" {
				code = "invalid_prepare"
			} else {
				s.phase[e.participant] = "prepared"
			}
		case "vote_yes", "vote_no":
			if s.decision != "undecided" || s.phase[e.participant] != "prepared" {
				code = "invalid_vote"
			} else {
				s.phase[e.participant] = e.kind
			}
		case "commit", "abort":
			if s.decision != "undecided" {
				code = "duplicate_decision"
			} else if e.kind == "commit" {
				for _, p := range s.phase {
					if p != "vote_yes" {
						code = "commit_without_all_yes"
						break
					}
				}
				if code == "accepted" {
					s.decision = "commit"
				}
			} else {
				s.decision = "abort"
			}
		case "applied_commit", "applied_abort":
			if "applied_"+s.decision != e.kind || s.applied[e.participant] {
				code = "invalid_application"
			} else {
				s.applied[e.participant] = true
			}
		}
		if code != "accepted" {
			s.invalid++
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "status": code})
	}
	summary := []any{}
	for _, tx := range order {
		s := groups[tx]
		var votes, applied int64
		for i, p := range s.phase {
			if p == "vote_yes" || p == "vote_no" {
				votes++
			}
			if s.applied[i] {
				applied++
			}
		}
		summary = append(summary, al.Inputs{"transaction": tx, "decision": s.decision, "votes": votes, "applications": applied, "invalid_events": s.invalid})
	}
	return al.Inputs{"events": out, "summary": summary}, nil
}

func oprDFA(ctx context.Context, in al.Inputs) (any, error) {
	raw, accept := in["transitions"].([]any), in["accepting"].([]any)
	if len(raw) > 32 {
		return nil, al.Reject(al.Limit)
	}
	n := len(raw)
	start64 := in["start"].(int64)
	if n < 1 || len(accept) != n || start64 < 0 || start64 >= int64(n) {
		return bad()
	}
	start := int(start64)
	truth := []bool{}
	for _, v := range accept {
		b, ok := v.(bool)
		if !ok {
			return bad()
		}
		truth = append(truth, b)
	}
	trans := [][]int{}
	width := -1
	for _, v := range raw {
		row, ok := v.([]any)
		if !ok || width >= 0 && len(row) != width {
			return bad()
		}
		if len(row) > 8 {
			return nil, al.Reject(al.Limit)
		}
		width = len(row)
		a := []int{}
		for _, v := range row {
			x, ok := v.(int64)
			if !ok || x < 0 || x >= int64(n) {
				return bad()
			}
			a = append(a, int(x))
		}
		trans = append(trans, a)
	}
	reachable := make([]bool, n)
	reachable[start] = true
	queue := []int{start}
	for len(queue) > 0 {
		i := queue[0]
		queue = queue[1:]
		for _, j := range trans[i] {
			if !reachable[j] {
				reachable[j] = true
				queue = append(queue, j)
			}
		}
	}
	classes := make([]int, n)
	for i, v := range truth {
		classes[i] = -1
		if reachable[i] {
			classes[i] = 0
			if v {
				classes[i] = 1
			}
		}
	}
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := make([]int, n)
		groups := map[string]int{}
		for i, ok := range reachable {
			next[i] = -1
			if !ok {
				continue
			}
			key := strconv.AppendBool(nil, truth[i])
			key = append(key, ':')
			for _, j := range trans[i] {
				key = strconv.AppendInt(key, int64(classes[j]), 10)
				key = append(key, ',')
			}
			s := string(key)
			id, ok := groups[s]
			if !ok {
				id = len(groups)
				groups[s] = id
			}
			next[i] = id
		}
		if slices.Equal(next, classes) {
			break
		}
		classes = next
	}
	rep := map[int]int{}
	for i, c := range classes {
		if c >= 0 {
			if _, ok := rep[c]; !ok {
				rep[c] = i
			}
		}
	}
	ids := map[int]int{classes[start]: 0}
	queue = []int{classes[start]}
	rows, accepting := []any{}, []any{}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		i := rep[c]
		row := []any{}
		for _, j := range trans[i] {
			v := classes[j]
			id, ok := ids[v]
			if !ok {
				id = len(ids)
				ids[v] = id
				queue = append(queue, v)
			}
			row = append(row, int64(id))
		}
		rows = append(rows, row)
		accepting = append(accepting, truth[i])
	}
	mapping := []any{}
	for _, c := range classes {
		if c < 0 {
			mapping = append(mapping, nil)
		} else {
			mapping = append(mapping, int64(ids[c]))
		}
	}
	return al.Inputs{"start": int64(0), "accepting": accepting, "transitions": rows, "original_to_minimized": mapping}, nil
}

type oprCost struct {
	valid bool
	cost  int64
}

func oprCostMatrix(raw []any, width int) ([][]oprCost, error) {
	out := [][]oprCost{}
	for _, v := range raw {
		row, ok := v.([]any)
		if !ok || len(row) != width {
			return nil, al.Reject(al.Invalid)
		}
		cells := []oprCost{}
		for _, v := range row {
			if v == nil {
				cells = append(cells, oprCost{})
				continue
			}
			x, ok := v.(int64)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			cells = append(cells, oprCost{true, x})
		}
		out = append(out, cells)
	}
	return out, nil
}
func oprTree(ctx context.Context, in al.Inputs) (any, error) {
	p, raw, tr := in["parents"].([]any), in["unary"].([]any), in["transitions"].([]any)
	if len(p) > 64 || len(tr) > 8 {
		return nil, al.Reject(al.Limit)
	}
	n, k := len(p), len(tr)
	if len(raw) != n || k == 0 {
		return bad()
	}
	children := make([][]int, n)
	for i, v := range p {
		a, ok := v.(int64)
		if !ok || i == 0 && a != -1 || i > 0 && (a < 0 || a >= int64(i)) {
			return bad()
		}
		if i > 0 {
			children[a] = append(children[a], i)
		}
	}
	unary, e := oprCostMatrix(raw, k)
	if e != nil {
		return nil, e
	}
	edges, e := oprCostMatrix(tr, k)
	if e != nil {
		return nil, e
	}
	if n == 0 {
		return al.Inputs{"feasible": true, "cost_decimal": "0", "labels": []any{}}, nil
	}
	type state struct {
		valid   bool
		cost    big.Int
		choices []int
	}
	dp := make([][]state, n)
	for i := n - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		dp[i] = make([]state, k)
		for label, u := range unary[i] {
			if !u.valid {
				continue
			}
			s := &dp[i][label]
			s.valid = true
			s.cost.SetInt64(u.cost)
			for _, child := range children[i] {
				chosen := -1
				var best big.Int
				for q, v := range dp[child] {
					edge := edges[label][q]
					if !v.valid || !edge.valid {
						continue
					}
					var c big.Int
					c.Add(&v.cost, big.NewInt(edge.cost))
					if chosen < 0 || c.Cmp(&best) < 0 {
						chosen = q
						best.Set(&c)
					}
				}
				if chosen < 0 {
					s.valid = false
					break
				}
				s.choices = append(s.choices, chosen)
				s.cost.Add(&s.cost, &best)
			}
		}
	}
	winner := -1
	for i, v := range dp[0] {
		if v.valid && (winner < 0 || v.cost.Cmp(&dp[0][winner].cost) < 0) {
			winner = i
		}
	}
	if winner < 0 {
		return al.Inputs{"feasible": false, "cost_decimal": nil, "labels": nil}, nil
	}
	labels := make([]any, n)
	var collect func(int, int)
	collect = func(i, q int) {
		labels[i] = int64(q)
		for j, child := range children[i] {
			collect(child, dp[i][q].choices[j])
		}
	}
	collect(0, winner)
	return al.Inputs{"feasible": true, "cost_decimal": dp[0][winner].cost.String(), "labels": labels}, nil
}

func oprRoundRobin(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["jobs"].([]any)
	if len(raw) > 128 {
		return nil, al.Reject(al.Limit)
	}
	type job struct{ arrival, duration, quantum int64 }
	jobs := []job{}
	for i, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return bad()
		}
		a, x := r["arrival"].(int64)
		d, y := r["duration"].(int64)
		q, z := r["quantum"].(int64)
		if !x || !y || !z || d <= 0 || q <= 0 || i > 0 && a < jobs[i-1].arrival {
			return bad()
		}
		jobs = append(jobs, job{a, d, q})
	}
	remaining := []int64{}
	for _, j := range jobs {
		remaining = append(remaining, j.duration)
	}
	finish := make([]int64, len(jobs))
	queue := []int{}
	next := 0
	var t int64
	slicesOut := []any{}
	for next < len(jobs) || len(queue) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(queue) == 0 {
			t = jobs[next].arrival
		}
		for next < len(jobs) && jobs[next].arrival <= t {
			queue = append(queue, next)
			next++
		}
		i := queue[0]
		queue = queue[1:]
		d := min(remaining[i], jobs[i].quantum)
		if len(slicesOut) >= 4096 || t > math.MaxInt64-d {
			return nil, al.Reject(al.Limit)
		}
		end := t + d
		remaining[i] -= d
		slicesOut = append(slicesOut, al.Inputs{"job": int64(i), "start": t, "end": end})
		t = end
		for next < len(jobs) && jobs[next].arrival <= t {
			queue = append(queue, next)
			next++
		}
		if remaining[i] > 0 {
			queue = append(queue, i)
		} else {
			finish[i] = t
		}
	}
	summary := []any{}
	for i, t := range finish {
		var wait big.Int
		wait.Sub(big.NewInt(t), big.NewInt(jobs[i].arrival))
		wait.Sub(&wait, big.NewInt(jobs[i].duration))
		summary = append(summary, al.Inputs{"job": int64(i), "finish": t, "wait_decimal": wait.String()})
	}
	return al.Inputs{"slices": slicesOut, "jobs": summary}, nil
}

func oprCNF(ctx context.Context, in al.Inputs) (any, error) {
	n := in["variable_count"].(int64)
	raw := in["clauses"].([]any)
	if n > 16 || len(raw) > 64 {
		return nil, al.Reject(al.Limit)
	}
	if n < 0 {
		return bad()
	}
	type clause struct{ positive, negative int }
	clauses := []clause{}
	for _, v := range raw {
		r, ok := v.([]any)
		if !ok {
			return bad()
		}
		if len(r) > 32 {
			return nil, al.Reject(al.Limit)
		}
		var c clause
		for _, v := range r {
			i, ok := v.(int64)
			if !ok || i == 0 || i < -n || i > n {
				return bad()
			}
			if i > 0 {
				bit := 1 << (n - i)
				if c.positive&bit != 0 {
					return bad()
				}
				c.positive |= bit
			} else {
				bit := 1 << (n + i)
				if c.negative&bit != 0 {
					return bad()
				}
				c.negative |= bit
			}
		}
		clauses = append(clauses, c)
	}
	count := int64(0)
	var first any
	for mask := 0; mask < 1<<n; mask++ {
		if mask%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		valid := true
		for _, c := range clauses {
			if c.positive&mask == 0 && c.negative&^mask == 0 {
				valid = false
				break
			}
		}
		if valid {
			count++
			if first == nil {
				out := []any{}
				for j := int64(0); j < n; j++ {
					out = append(out, mask&(1<<(n-1-j)) != 0)
				}
				first = out
			}
		}
	}
	return al.Inputs{"count": count, "first_assignment": first}, nil
}

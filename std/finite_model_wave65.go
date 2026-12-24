package std

import (
	"context"
	"encoding/json"
	"math/bits"
	"slices"
	"sort"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerFiniteModelWave65(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"logic.evaluate_finite_ctl_model", al.Ports{"labels": al.Array, "arcs": al.Records, "initial": al.Array, "formula": al.Object}, w65CTL},
		{"logic.evaluate_finite_trace_ltl", al.Ports{"labels": al.Array, "formula": al.Object}, w65LTL},
		{"logic.find_generalized_buchi_accepting_lasso", al.Ports{"node_count": al.Int, "arcs": al.Records, "initial": al.Array, "acceptance_sets": al.Array}, w65Buchi},
		{"logic.audit_periodic_action_fairness", al.Ports{"loop": al.Records, "rules": al.Records}, w65Fairness},
		{"logic.synthesize_turn_based_reachability_strategy", al.Ports{"owners": al.Array, "arcs": al.Records, "targets": al.Array}, w65Game},
		{"logic.refine_labelled_strong_bisimulation", al.Ports{"labels": al.Array, "transitions": al.Records}, w65Bisim},
		{"logic.explore_bounded_petri_markings", al.Ports{"initial": al.Array, "capacity": al.Array, "transitions": al.Records}, w65Petri},
		{"logic.analyze_cfg_live_variables", al.Ports{"blocks": al.Records, "arcs": al.Records, "entry": al.Int}, w65Live},
		{"logic.analyze_cfg_reaching_definitions", al.Ports{"blocks": al.Records, "arcs": al.Records, "entry": al.Int}, w65Reaching},
		{"logic.audit_cfg_definite_assignment", al.Ports{"blocks": al.Records, "arcs": al.Records, "entry": al.Int, "entry_defined": al.Array}, w65Definite},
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
func w65Array(v any, cap int, nonempty bool) ([]any, error) {
	a, ok := v.([]any)
	if !ok || nonempty && len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func w65Name(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok && len(s) > 0 && len(s) <= 64 && utf8.ValidString(s)
}
func w65Names(v any, cap int) ([]string, error) {
	a, e := w65Array(v, cap, false)
	if e != nil {
		return nil, e
	}
	out := []string{}
	seen := map[string]bool{}
	for _, x := range a {
		s, ok := w65Name(x)
		if !ok || seen[s] {
			return nil, al.Reject(al.Invalid)
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out, nil
}
func w65Labels(v any, cap int) ([][]string, error) {
	a, e := w65Array(v, cap, true)
	if e != nil {
		return nil, e
	}
	out := [][]string{}
	for _, x := range a {
		s, e := w65Names(x, 32)
		if e != nil {
			return nil, e
		}
		out = append(out, s)
	}
	return out, nil
}
func w65Ord(mask uint64) []any {
	out := []any{}
	for mask != 0 {
		i := bits.TrailingZeros64(mask)
		out = append(out, int64(i))
		mask &= mask - 1
	}
	return out
}
func w65Mask(n int) uint64 {
	if n == 64 {
		return ^uint64(0)
	}
	return (uint64(1) << n) - 1
}
func w65Node(v any, n int) (int, bool) {
	i, ok := v.(int64)
	return int(i), ok && i >= 0 && i < int64(n)
}
func w65Set(v any, n int, nonempty bool) (uint64, error) {
	a, e := w65Array(v, n, nonempty)
	if e != nil {
		return 0, e
	}
	var m uint64
	for _, x := range a {
		i, ok := w65Node(x, n)
		if !ok || m&(uint64(1)<<i) != 0 {
			return 0, al.Reject(al.Invalid)
		}
		m |= uint64(1) << i
	}
	return m, nil
}
func w65Graph(v any, n int) ([]uint64, error) {
	rows, e := w65Array(v, 2048, false)
	if e != nil {
		return nil, e
	}
	g := make([]uint64, n)
	for _, x := range rows {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		a, A := w65Node(m["from"], n)
		b, B := w65Node(m["to"], n)
		if !A || !B || g[a]&(uint64(1)<<b) != 0 {
			return nil, al.Reject(al.Invalid)
		}
		g[a] |= uint64(1) << b
	}
	return g, nil
}
func w65Reach(g []uint64, starts, allowed uint64) uint64 {
	seen := starts & allowed
	front := seen
	for front != 0 {
		i := bits.TrailingZeros64(front)
		front &= front - 1
		new := g[i] & allowed &^ seen
		seen |= new
		front |= new
	}
	return seen
}
func w65Reverse(g []uint64) []uint64 {
	r := make([]uint64, len(g))
	for i, m := range g {
		for m != 0 {
			j := bits.TrailingZeros64(m)
			m &= m - 1
			r[j] |= uint64(1) << i
		}
	}
	return r
}

// Sorted multi-source BFS gives shortest path, lexicographic node order tie.
func w65Path(g []uint64, starts uint64, target int, allowed uint64) []int {
	parent := make([]int, len(g))
	for i := range parent {
		parent[i] = -2
	}
	queue := []int{}
	for m := starts & allowed; m != 0; m &= m - 1 {
		i := bits.TrailingZeros64(m)
		parent[i] = -1
		queue = append(queue, i)
	}
	for h := 0; h < len(queue); h++ {
		i := queue[h]
		if i == target {
			path := []int{}
			for j := i; j >= 0; j = parent[j] {
				path = append(path, j)
			}
			slices.Reverse(path)
			return path
		}
		for m := g[i] & allowed; m != 0; m &= m - 1 {
			j := bits.TrailingZeros64(m)
			if parent[j] == -2 {
				parent[j] = i
				queue = append(queue, j)
			}
		}
	}
	return nil
}
func w65Ints(xs []int) []any {
	out := []any{}
	for _, x := range xs {
		out = append(out, int64(x))
	}
	return out
}
func w65BoundReply(v al.Inputs) (any, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return nil, al.Reject(al.Failed)
	}
	if len(b) > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	return v, nil
}

type w65Expr struct {
	op, label string
	a, b      *w65Expr
}

func w65ParseExpr(v any, ctl bool) (*w65Expr, error) {
	work := 0
	var parse func(any, int) (*w65Expr, error)
	parse = func(v any, depth int) (*w65Expr, error) {
		work++
		if work > 256 || depth > 16 {
			return nil, al.Reject(al.Limit)
		}
		m, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		op, ok := m["op"].(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		r := &w65Expr{op: op}
		var err error
		switch op {
		case "true", "false":
			if len(m) != 1 {
				return nil, al.Reject(al.Invalid)
			}
		case "atom":
			label, ok := w65Name(m["label"])
			if len(m) != 2 || !ok {
				return nil, al.Reject(al.Invalid)
			}
			r.label = label
		case "not", "EX", "AX", "EF", "AF", "EG", "AG", "X", "F", "G":
			if len(m) != 2 || ctl && (op == "X" || op == "F" || op == "G") || !ctl && len(op) == 2 {
				return nil, al.Reject(al.Invalid)
			}
			r.a, err = parse(m["arg"], depth+1)
		case "and", "or", "EU", "AU", "U":
			if len(m) != 3 || ctl && op == "U" || !ctl && (op == "EU" || op == "AU") {
				return nil, al.Reject(al.Invalid)
			}
			r.a, err = parse(m["left"], depth+1)
			if err == nil {
				r.b, err = parse(m["right"], depth+1)
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
		if err != nil {
			return nil, err
		}
		return r, nil
	}
	return parse(v, 1)
}
func w65CTL(ctx context.Context, in al.Inputs) (any, error) {
	labels, e := w65Labels(in["labels"], 64)
	if e != nil {
		return nil, e
	}
	n := len(labels)
	g, e := w65Graph(in["arcs"], n)
	if e != nil {
		return nil, e
	}
	initial, e := w65Set(in["initial"], n, true)
	if e != nil {
		return nil, e
	}
	x, e := w65ParseExpr(in["formula"], true)
	if e != nil {
		return nil, e
	}
	all := w65Mask(n)
	dead := uint64(0)
	for i, m := range g {
		if m == 0 {
			dead |= uint64(1) << i
			g[i] = uint64(1) << i
		}
	}
	pre := func(mask uint64, universal bool) uint64 {
		var out uint64
		for i, m := range g {
			if universal && m&^mask == 0 || !universal && m&mask != 0 {
				out |= uint64(1) << i
			}
		}
		return out
	}
	var eval func(*w65Expr) (uint64, error)
	eval = func(x *w65Expr) (uint64, error) {
		if ctx.Err() != nil {
			return 0, al.Reject(al.Canceled)
		}
		switch x.op {
		case "true":
			return all, nil
		case "false":
			return 0, nil
		case "atom":
			var m uint64
			for i, l := range labels {
				if slices.Contains(l, x.label) {
					m |= uint64(1) << i
				}
			}
			return m, nil
		}
		a, e := eval(x.a)
		if e != nil {
			return 0, e
		}
		var b uint64
		if x.b != nil {
			b, e = eval(x.b)
			if e != nil {
				return 0, e
			}
		}
		switch x.op {
		case "not":
			return all &^ a, nil
		case "and":
			return a & b, nil
		case "or":
			return a | b, nil
		case "EX", "AX":
			return pre(a, x.op == "AX"), nil
		}
		universal := x.op[0] == 'A'
		greatest := x.op == "EG" || x.op == "AG"
		var current uint64
		var step func(uint64) uint64
		if greatest {
			current = all
			step = func(z uint64) uint64 { return a & pre(z, universal) }
		} else if x.op == "EU" || x.op == "AU" {
			step = func(z uint64) uint64 { return b | a&pre(z, universal) }
		} else {
			step = func(z uint64) uint64 { return a | pre(z, universal) }
		}
		for {
			if ctx.Err() != nil {
				return 0, al.Reject(al.Canceled)
			}
			next := step(current)
			if next == current {
				return current, nil
			}
			current = next
		}
	}
	sat, e := eval(x)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"satisfying": w65Ord(sat), "initial_satisfying": w65Ord(sat & initial), "all_initial_satisfy": sat&initial == initial, "stutter_deadlocks": w65Ord(dead)}, nil
}
func w65LTL(ctx context.Context, in al.Inputs) (any, error) {
	labels, e := w65Labels(in["labels"], 128)
	if e != nil {
		return nil, e
	}
	x, e := w65ParseExpr(in["formula"], false)
	if e != nil {
		return nil, e
	}
	n := len(labels)
	var eval func(*w65Expr) ([]bool, error)
	eval = func(x *w65Expr) ([]bool, error) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		out := make([]bool, n)
		switch x.op {
		case "true", "false", "atom":
			for i, l := range labels {
				out[i] = x.op == "true" || x.op == "atom" && slices.Contains(l, x.label)
			}
			return out, nil
		}
		a, e := eval(x.a)
		if e != nil {
			return nil, e
		}
		var b []bool
		if x.b != nil {
			b, e = eval(x.b)
			if e != nil {
				return nil, e
			}
		}
		for i := n - 1; i >= 0; i-- {
			switch x.op {
			case "not":
				out[i] = !a[i]
			case "and":
				out[i] = a[i] && b[i]
			case "or":
				out[i] = a[i] || b[i]
			case "X":
				out[i] = i+1 < n && a[i+1]
			case "F":
				out[i] = a[i] || i+1 < n && out[i+1]
			case "G":
				out[i] = a[i] && (i+1 == n || out[i+1])
			case "U":
				out[i] = b[i] || a[i] && i+1 < n && out[i+1]
			}
		}
		return out, nil
	}
	sat, e := eval(x)
	if e != nil {
		return nil, e
	}
	positions := []any{}
	for i, v := range sat {
		if v {
			positions = append(positions, int64(i))
		}
	}
	return al.Inputs{"at_start": sat[0], "satisfying_positions": positions}, nil
}
func w65Buchi(ctx context.Context, in al.Inputs) (any, error) {
	nv, ok := in["node_count"].(int64)
	if !ok || nv < 1 {
		return nil, al.Reject(al.Invalid)
	}
	if nv > 64 {
		return nil, al.Reject(al.Limit)
	}
	n := int(nv)
	g, e := w65Graph(in["arcs"], n)
	if e != nil {
		return nil, e
	}
	initial, e := w65Set(in["initial"], n, true)
	if e != nil {
		return nil, e
	}
	raw, e := w65Array(in["acceptance_sets"], 8, false)
	if e != nil {
		return nil, e
	}
	accept := []uint64{}
	for _, v := range raw {
		m, e := w65Set(v, n, false)
		if e != nil {
			return nil, e
		}
		accept = append(accept, m)
	}
	all := w65Mask(n)
	reachable := w65Reach(g, initial, all)
	reverse := w65Reverse(g)
	seen := uint64(0)
	var component uint64
	anchor := -1
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		bit := uint64(1) << i
		if reachable&bit == 0 || seen&bit != 0 {
			continue
		}
		c := w65Reach(g, bit, all) & w65Reach(reverse, bit, all)
		seen |= c
		if bits.OnesCount64(c) == 1 && g[i]&bit == 0 {
			continue
		}
		yes := true
		for _, s := range accept {
			if s&c == 0 {
				yes = false
				break
			}
		}
		if yes {
			component = c
			anchor = i
			break
		}
	}
	if anchor < 0 {
		return al.Inputs{"accepted": false, "prefix": []any{}, "loop": []any{}, "component": []any{}}, nil
	}
	prefix := w65Path(g, initial, anchor, all)
	loop := []int{anchor}
	current := anchor
	for _, s := range accept {
		target := bits.TrailingZeros64(s & component)
		path := w65Path(g, uint64(1)<<current, target, component)
		loop = append(loop, path[1:]...)
		current = target
	}
	path := w65Path(g, uint64(1)<<current, anchor, component)
	loop = append(loop, path[1:]...)
	if len(loop) == 1 {
		next := bits.TrailingZeros64(g[anchor] & component)
		loop = append(loop, next)
		path = w65Path(g, uint64(1)<<next, anchor, component)
		loop = append(loop, path[1:]...)
	}
	return al.Inputs{"accepted": true, "prefix": w65Ints(prefix), "loop": w65Ints(loop), "component": w65Ord(component)}, nil
}
func w65Fairness(ctx context.Context, in al.Inputs) (any, error) {
	loop, e := w65Array(in["loop"], 128, true)
	if e != nil {
		return nil, e
	}
	rules, e := w65Array(in["rules"], 32, false)
	if e != nil {
		return nil, e
	}
	enabled := map[string]int64{}
	taken := map[string]int64{}
	for _, v := range loop {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, ok := v.(al.Inputs)
		if !ok || len(m) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		xs, e := w65Names(m["enabled"], 32)
		if e != nil {
			return nil, e
		}
		action, ok := w65Name(m["taken"])
		if !ok || !slices.Contains(xs, action) {
			return nil, al.Reject(al.Invalid)
		}
		for _, x := range xs {
			enabled[x]++
		}
		taken[action]++
	}
	out := []any{}
	all := true
	seen := map[string]bool{}
	for _, v := range rules {
		m, ok := v.(al.Inputs)
		if !ok || len(m) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		action, ok := w65Name(m["action"])
		k, kok := m["kind"].(string)
		if !ok || !kok || (k != "weak" && k != "strong") || seen[action+"\x00"+k] {
			return nil, al.Reject(al.Invalid)
		}
		seen[action+"\x00"+k] = true
		required := k == "weak" && enabled[action] == int64(len(loop)) || k == "strong" && enabled[action] > 0
		satisfied := !required || taken[action] > 0
		all = all && satisfied
		out = append(out, al.Inputs{"action": action, "kind": k, "enabled_positions": enabled[action], "taken_positions": taken[action], "required": required, "satisfied": satisfied})
	}
	return al.Inputs{"fair": all, "rules": out}, nil
}
func w65Game(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := w65Array(in["owners"], 64, true)
	if e != nil {
		return nil, e
	}
	n := len(raw)
	owners := []int64{}
	for _, v := range raw {
		o, ok := v.(int64)
		if !ok || o < 0 || o > 1 {
			return nil, al.Reject(al.Invalid)
		}
		owners = append(owners, o)
	}
	g, e := w65Graph(in["arcs"], n)
	if e != nil {
		return nil, e
	}
	targets, e := w65Set(in["targets"], n, false)
	if e != nil {
		return nil, e
	}
	won := targets
	rank := make([]int64, n)
	for i := range rank {
		rank[i] = -1
		if won&(uint64(1)<<i) != 0 {
			rank[i] = 0
		}
	}
	for depth := int64(1); ; depth++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var next uint64
		for i, s := range g {
			bit := uint64(1) << i
			if won&bit != 0 {
				continue
			}
			if owners[i] == 0 && s&won != 0 || owners[i] == 1 && s != 0 && s&^won == 0 {
				next |= bit
				rank[i] = depth
			}
		}
		if next == 0 {
			break
		}
		won |= next
	}
	rows := []any{}
	for i, s := range g {
		bit := uint64(1) << i
		winning := won&bit != 0
		var r, move any
		if winning {
			r = rank[i]
			if rank[i] > 0 && owners[i] == 0 {
				for m := s; m != 0; m &= m - 1 {
					j := bits.TrailingZeros64(m)
					if rank[j] >= 0 && rank[j] < rank[i] {
						move = int64(j)
						break
					}
				}
			}
		} else if owners[i] == 1 && s&^won != 0 {
			move = int64(bits.TrailingZeros64(s &^ won))
		}
		rows = append(rows, al.Inputs{"state": int64(i), "winning": winning, "rank": r, "strategy_successor": move})
	}
	return al.Inputs{"winning": w65Ord(won), "losing": w65Ord(w65Mask(n) &^ won), "states": rows}, nil
}
func w65Bisim(ctx context.Context, in al.Inputs) (any, error) {
	labels, e := w65Labels(in["labels"], 64)
	if e != nil {
		return nil, e
	}
	n := len(labels)
	raw, e := w65Array(in["transitions"], 2048, false)
	if e != nil {
		return nil, e
	}
	type edge struct {
		to     int
		action string
	}
	g := make([][]edge, n)
	seen := map[struct {
		from, to int
		action   string
	}]bool{}
	for _, v := range raw {
		m, ok := v.(al.Inputs)
		if !ok || len(m) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		a, A := w65Node(m["from"], n)
		b, B := w65Node(m["to"], n)
		action, C := w65Name(m["action"])
		if !A || !B || !C {
			return nil, al.Reject(al.Invalid)
		}
		key := struct {
			from, to int
			action   string
		}{a, b, action}
		if seen[key] {
			return nil, al.Reject(al.Invalid)
		}
		seen[key] = true
		g[a] = append(g[a], edge{b, action})
	}
	classify := func(signatures []string) []int {
		ids := map[string]int{}
		out := []int{}
		for _, s := range signatures {
			i, ok := ids[s]
			if !ok {
				i = len(ids)
				ids[s] = i
			}
			out = append(out, i)
		}
		return out
	}
	sig := []string{}
	for _, l := range labels {
		b, _ := json.Marshal(l)
		sig = append(sig, string(b))
	}
	partition := classify(sig)
	rounds := int64(0)
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		ns := []string{}
		for i, es := range g {
			targets := map[string]map[int]bool{}
			for _, e := range es {
				if targets[e.action] == nil {
					targets[e.action] = map[int]bool{}
				}
				targets[e.action][partition[e.to]] = true
			}
			actions := []string{}
			for k := range targets {
				actions = append(actions, k)
			}
			sort.Strings(actions)
			pairs := []any{}
			for _, a := range actions {
				is := []int{}
				for x := range targets[a] {
					is = append(is, x)
				}
				sort.Ints(is)
				pairs = append(pairs, []any{a, w65Ints(is)})
			}
			b, _ := json.Marshal([]any{partition[i], pairs})
			ns = append(ns, string(b))
		}
		next := classify(ns)
		if slices.Equal(next, partition) {
			break
		}
		partition = next
		rounds++
	}
	count := 0
	for _, x := range partition {
		count = max(count, x+1)
	}
	groups := make([][]int, count)
	for i, c := range partition {
		groups[c] = append(groups[c], i)
	}
	classes := []any{}
	for _, x := range groups {
		classes = append(classes, w65Ints(x))
	}
	return al.Inputs{"class_of": w65Ints(partition), "classes": classes, "refinement_rounds": rounds}, nil
}
func w65PetriVec(v any, n int) ([]int, error) {
	a, e := w65Array(v, 8, true)
	if e != nil {
		return nil, e
	}
	if len(a) != n {
		return nil, al.Reject(al.Invalid)
	}
	out := []int{}
	for _, x := range a {
		z, ok := x.(int64)
		if !ok || z < 0 {
			return nil, al.Reject(al.Invalid)
		}
		if z > 16 {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, int(z))
	}
	return out, nil
}
func w65Petri(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := w65Array(in["initial"], 8, true)
	if e != nil {
		return nil, e
	}
	n := len(raw)
	initial, e := w65PetriVec(raw, n)
	if e != nil {
		return nil, e
	}
	cap, e := w65PetriVec(in["capacity"], n)
	if e != nil {
		return nil, e
	}
	for i, x := range initial {
		if x > cap[i] {
			return nil, al.Reject(al.Invalid)
		}
	}
	tr, e := w65Array(in["transitions"], 16, false)
	if e != nil {
		return nil, e
	}
	type trans struct{ a, b []int }
	ts := []trans{}
	for _, v := range tr {
		m, ok := v.(al.Inputs)
		if !ok || len(m) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		a, e := w65PetriVec(m["consume"], n)
		if e != nil {
			return nil, e
		}
		b, e := w65PetriVec(m["produce"], n)
		if e != nil {
			return nil, e
		}
		ts = append(ts, trans{a, b})
	}
	key := func(m []int) string {
		b := make([]byte, len(m))
		for i, x := range m {
			b[i] = byte(x)
		}
		return string(b)
	}
	type state struct {
		mark        []int
		parent, via int
	}
	states := []state{{initial, -1, -1}}
	ids := map[string]int{key(initial): 0}
	rows, dead := []any{}, []any{}
	for h := 0; h < len(states); h++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := states[h]
		edges := []any{}
		for i, t := range ts {
			enabled := true
			for j, x := range s.mark {
				if x < t.a[j] {
					enabled = false
					break
				}
			}
			if !enabled {
				continue
			}
			next := make([]int, n)
			for j, x := range s.mark {
				next[j] = x - t.a[j] + t.b[j]
				if next[j] > cap[j] {
					return nil, al.Reject(al.Limit)
				}
			}
			k := key(next)
			id, ok := ids[k]
			if !ok {
				if len(states) >= 4096 {
					return nil, al.Reject(al.Limit)
				}
				id = len(states)
				ids[k] = id
				states = append(states, state{next, h, i})
			}
			edges = append(edges, al.Inputs{"transition": int64(i), "to": int64(id)})
		}
		if len(edges) == 0 {
			dead = append(dead, int64(h))
		}
		var parent, via any
		if s.parent >= 0 {
			parent = int64(s.parent)
			via = int64(s.via)
		}
		rows = append(rows, al.Inputs{"id": int64(h), "marking": w65Ints(s.mark), "parent": parent, "via": via, "successors": edges})
	}
	return w65BoundReply(al.Inputs{"states": rows, "deadlocks": dead, "state_count": int64(len(rows))})
}

type w65CFG struct {
	g, rev     []uint64
	reach      uint64
	entry      int
	vars       []string
	uses, defs []uint64
}

func w65CFGLoad(in al.Inputs) (w65CFG, error) {
	var c w65CFG
	raw, e := w65Array(in["blocks"], 64, true)
	if e != nil {
		return c, e
	}
	n := len(raw)
	entry, ok := w65Node(in["entry"], n)
	if !ok {
		return c, al.Reject(al.Invalid)
	}
	g, e := w65Graph(in["arcs"], n)
	if e != nil {
		return c, e
	}
	us, ds := [][]string{}, [][]string{}
	set := map[string]bool{}
	for _, v := range raw {
		m, ok := v.(al.Inputs)
		if !ok || len(m) != 2 {
			return c, al.Reject(al.Invalid)
		}
		u, e := w65Names(m["uses"], 32)
		if e != nil {
			return c, e
		}
		d, e := w65Names(m["defines"], 32)
		if e != nil {
			return c, e
		}
		us = append(us, u)
		ds = append(ds, d)
		for _, x := range append(slices.Clone(u), d...) {
			set[x] = true
		}
	}
	// Entry-only defined variables are legitimate inputs for the must analysis.
	if v, ok := in["entry_defined"]; ok {
		xs, e := w65Names(v, 64)
		if e != nil {
			return c, e
		}
		for _, x := range xs {
			set[x] = true
		}
	}
	if len(set) > 64 {
		return c, al.Reject(al.Limit)
	}
	vars := []string{}
	for x := range set {
		vars = append(vars, x)
	}
	sort.Strings(vars)
	index := map[string]int{}
	for i, x := range vars {
		index[x] = i
	}
	uses, defs := make([]uint64, n), make([]uint64, n)
	for i := 0; i < n; i++ {
		for _, x := range us[i] {
			uses[i] |= uint64(1) << index[x]
		}
		for _, x := range ds[i] {
			defs[i] |= uint64(1) << index[x]
		}
	}
	return w65CFG{g, w65Reverse(g), w65Reach(g, uint64(1)<<entry, w65Mask(n)), entry, vars, uses, defs}, nil
}
func w65VarNames(mask uint64, vars []string) []any {
	out := []any{}
	for mask != 0 {
		i := bits.TrailingZeros64(mask)
		mask &= mask - 1
		out = append(out, vars[i])
	}
	return out
}
func w65Live(ctx context.Context, in al.Inputs) (any, error) {
	c, e := w65CFGLoad(in)
	if e != nil {
		return nil, e
	}
	n := len(c.g)
	a, b := make([]uint64, n), make([]uint64, n)
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		changed := false
		for i := n - 1; i >= 0; i-- {
			if c.reach&(uint64(1)<<i) == 0 {
				continue
			}
			var out uint64
			for m := c.g[i] & c.reach; m != 0; m &= m - 1 {
				out |= a[bits.TrailingZeros64(m)]
			}
			v := c.uses[i] | out&^c.defs[i]
			if v != a[i] || out != b[i] {
				a[i], b[i] = v, out
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	rows := []any{}
	for i := 0; i < n; i++ {
		rows = append(rows, al.Inputs{"block": int64(i), "reachable": c.reach&(uint64(1)<<i) != 0, "live_in": w65VarNames(a[i], c.vars), "live_out": w65VarNames(b[i], c.vars)})
	}
	return w65BoundReply(al.Inputs{"blocks": rows})
}

type w65Definition struct{ block, variable int }

func w65Reaching(ctx context.Context, in al.Inputs) (any, error) {
	c, e := w65CFGLoad(in)
	if e != nil {
		return nil, e
	}
	n := len(c.g)
	defs := []w65Definition{}
	for i := 0; i < n; i++ {
		if c.reach&(uint64(1)<<i) == 0 {
			continue
		}
		for m := c.defs[i]; m != 0; m &= m - 1 {
			defs = append(defs, w65Definition{i, bits.TrailingZeros64(m)})
		}
	}
	if len(defs) > 256 {
		return nil, al.Reject(al.Limit)
	}
	// Four fixed words avoid map iteration and aliasing; each bit describes
	// the last definition of a variable that may reach a block.
	type set [4]uint64
	a, b := make([]set, n), make([]set, n)
	gen, kill := make([]set, n), make([]set, n)
	for j, d := range defs {
		for i := 0; i < n; i++ {
			if c.defs[i]&(uint64(1)<<d.variable) != 0 {
				kill[i][j/64] |= uint64(1) << uint(j%64)
			}
		}
		gen[d.block][j/64] |= uint64(1) << uint(j%64)
	}
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		changed := false
		for i := 0; i < n; i++ {
			if c.reach&(uint64(1)<<i) == 0 {
				continue
			}
			var incoming set
			for m := c.rev[i] & c.reach; m != 0; m &= m - 1 {
				j := bits.TrailingZeros64(m)
				for k := range incoming {
					incoming[k] |= b[j][k]
				}
			}
			var outgoing set
			for k := range outgoing {
				outgoing[k] = gen[i][k] | incoming[k]&^kill[i][k]
			}
			if incoming != a[i] || outgoing != b[i] {
				a[i], b[i] = incoming, outgoing
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	rowsOf := func(s set) []any {
		out := []any{}
		for i, d := range defs {
			if s[i/64]&(uint64(1)<<uint(i%64)) != 0 {
				out = append(out, al.Inputs{"block": int64(d.block), "variable": c.vars[d.variable]})
			}
		}
		return out
	}
	rows := []any{}
	for i := 0; i < n; i++ {
		rows = append(rows, al.Inputs{"block": int64(i), "reachable": c.reach&(uint64(1)<<i) != 0, "reaching_in": rowsOf(a[i]), "reaching_out": rowsOf(b[i])})
	}
	return w65BoundReply(al.Inputs{"blocks": rows})
}
func w65Definite(ctx context.Context, in al.Inputs) (any, error) {
	c, e := w65CFGLoad(in)
	if e != nil {
		return nil, e
	}
	xs, e := w65Names(in["entry_defined"], 64)
	if e != nil {
		return nil, e
	}
	var initial uint64
	for _, x := range xs {
		initial |= uint64(1) << slices.Index(c.vars, x)
	}
	n := len(c.g)
	universe := w65Mask(len(c.vars))
	a, b := make([]uint64, n), make([]uint64, n)
	for i := 0; i < n; i++ {
		if c.reach&(uint64(1)<<i) != 0 {
			a[i], b[i] = universe, universe
		}
	}
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		changed := false
		for i := 0; i < n; i++ {
			if c.reach&(uint64(1)<<i) == 0 {
				continue
			}
			incoming := universe
			if i == c.entry {
				incoming = initial
			}
			for m := c.rev[i] & c.reach; m != 0; m &= m - 1 {
				incoming &= b[bits.TrailingZeros64(m)]
			}
			out := incoming | c.defs[i]
			if incoming != a[i] || out != b[i] {
				a[i], b[i] = incoming, out
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	rows := []any{}
	all := true
	for i := 0; i < n; i++ {
		reachable := c.reach&(uint64(1)<<i) != 0
		var missing uint64
		if reachable {
			missing = c.uses[i] &^ a[i]
		}
		if missing != 0 {
			all = false
		}
		rows = append(rows, al.Inputs{"block": int64(i), "reachable": reachable, "definitely_in": w65VarNames(a[i], c.vars), "definitely_out": w65VarNames(b[i], c.vars), "possibly_unassigned_uses": w65VarNames(missing, c.vars)})
	}
	return al.Inputs{"all_reachable_uses_definitely_assigned": all, "blocks": rows}, nil
}

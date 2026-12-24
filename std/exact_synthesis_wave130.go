package std

import (
	"context"
	"encoding/json"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"sort"
)

func registerSynthesisWave130(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"logic.minimum_cost_finite_semantic_expression_int", al.Ports{"model": al.Object, "examples": al.Records, "target_type": al.Int, "max_nodes": al.Int}, s130Synthesize},
		{"logic.complete_shared_literal_hole_sketch_int", al.Ports{"model": al.Object, "nodes": al.Records, "holes": al.Records, "examples": al.Records}, s130Sketch},
		{"logic.minimum_declared_dag_operator_repair_int", al.Ports{"model": al.Object, "nodes": al.Records, "examples": al.Records}, s130Repair},
		{"optimization.minimum_expected_multiclass_query_tree_int", al.Ports{"scenarios": al.Records, "costs": al.Array}, s130Query},
		{"logic.enumerate_finite_partial_dag_precondition_int", al.Ports{"model": al.Object, "nodes": al.Records, "allowed": al.Array}, s130Precondition},
		{"logic.exact_shared_nondeterministic_dag_outputs_int", al.Ports{"model": al.Object, "nodes": al.Records, "assignments": al.Array}, s130Nondet},
		{"optimization.minimum_peak_live_dag_schedule_int", al.Ports{"nodes": al.Records, "outputs": al.Array}, s130Memory},
		{"optimization.minimum_cost_bounded_dag_recomputation_int", al.Ports{"nodes": al.Records, "outputs": al.Array, "memory": al.Int}, s130Recompute},
		{"optimization.minimum_shared_macro_dictionary_parse_cost_int", al.Ports{"sequences": al.Array, "macros": al.Records}, s130Macro},
		{"logic.enumerate_first_order_rewrite_critical_overlaps_int", al.Ports{"rules": al.Records}, s130Critical},
		{"logic.explore_bounded_ground_rewrite_graph_int", al.Ports{"rules": al.Records, "start": al.Object, "state_limit": al.Int, "node_limit": al.Int}, s130Rewrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func s130Start(c context.Context, in al.Inputs, n int) error {
	if c.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func s130N(v any, min, max int64) (int, error) {
	x, ok := v.(int64)
	if !ok || x < min {
		return 0, al.Reject(al.Invalid)
	}
	if x > max {
		return 0, al.Reject(al.Limit)
	}
	return int(x), nil
}
func s130A(v any, min, max int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func s130Ints(v any, min, max int, lo, hi int64) ([]int, error) {
	a, e := s130A(v, min, max)
	if e != nil {
		return nil, e
	}
	o := make([]int, len(a))
	for i, v := range a {
		o[i], e = s130N(v, lo, hi)
		if e != nil {
			return nil, e
		}
	}
	return o, nil
}
func s130Row(v any, keys ...string) (al.Inputs, error) {
	m, ok := v.(al.Inputs)
	if !ok || len(m) != len(keys) {
		return nil, al.Reject(al.Invalid)
	}
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return m, nil
}
func s130Out(a []int) []any {
	o := make([]any, len(a))
	for i, x := range a {
		if x >= 0 {
			o[i] = int64(x)
		}
	}
	return o
}
func s130Key(v any) string { b, _ := json.Marshal(v); return string(b) }

type s130Op struct {
	args         []int
	result, cost int
	table        [][]int
}
type s130Model struct {
	sizes, inputs []int
	ops           []s130Op
}

func s130ParseModel(v any, nondet bool) (s130Model, error) {
	var out s130Model
	m, e := s130Row(v, "sizes", "inputs", "operators")
	if e != nil {
		return out, e
	}
	out.sizes, e = s130Ints(m["sizes"], 1, 8, 1, 8)
	if e != nil {
		return out, e
	}
	out.inputs, e = s130Ints(m["inputs"], 0, 8, 0, int64(len(out.sizes)-1))
	if e != nil {
		return out, e
	}
	a, e := s130A(m["operators"], 1, 16)
	if e != nil {
		return out, e
	}
	for _, v := range a {
		r, e := s130Row(v, "args", "result", "cost", "table")
		if e != nil {
			return out, e
		}
		var op s130Op
		op.args, e = s130Ints(r["args"], 0, 3, 0, int64(len(out.sizes)-1))
		if e != nil {
			return out, e
		}
		op.result, e = s130N(r["result"], 0, int64(len(out.sizes)-1))
		if e != nil {
			return out, e
		}
		op.cost, e = s130N(r["cost"], 1, 1000000)
		if e != nil {
			return out, e
		}
		n := 1
		for _, t := range op.args {
			n *= out.sizes[t]
		}
		t, e := s130A(r["table"], n, n)
		if e != nil {
			return out, e
		}
		op.table = make([][]int, n)
		for i, x := range t {
			if nondet {
				op.table[i], e = s130Ints(x, 0, out.sizes[op.result], 0, int64(out.sizes[op.result]-1))
				if e != nil {
					return out, e
				}
				for j, y := range op.table[i] {
					if j > 0 && y <= op.table[i][j-1] {
						return out, al.Reject(al.Invalid)
					}
				}
			} else if x != nil {
				u, e := s130N(x, 0, int64(out.sizes[op.result]-1))
				if e != nil {
					return out, e
				}
				op.table[i] = []int{u}
			}
		}
		out.ops = append(out.ops, op)
	}
	return out, nil
}
func (m s130Model) apply(op int, v []int) []int {
	o := m.ops[op]
	i := 0
	for j, x := range v {
		if x < 0 {
			return nil
		}
		i = i*m.sizes[o.args[j]] + x
	}
	return o.table[i]
}
func (m s130Model) vals(v any) ([]int, error) {
	a, e := s130A(v, len(m.inputs), len(m.inputs))
	if e != nil {
		return nil, e
	}
	o := make([]int, len(a))
	for i, x := range a {
		o[i], e = s130N(x, 0, int64(m.sizes[m.inputs[i]]-1))
		if e != nil {
			return nil, e
		}
	}
	return o, nil
}

type s130Example struct {
	v    []int
	want int
}

func (m s130Model) examples(v any, t int) ([]s130Example, error) {
	a, e := s130A(v, 1, 32)
	if e != nil {
		return nil, e
	}
	out := []s130Example{}
	for _, x := range a {
		r, e := s130Row(x, "values", "output")
		if e != nil {
			return nil, e
		}
		v, e := m.vals(r["values"])
		if e != nil {
			return nil, e
		}
		w, e := s130N(r["output"], 0, int64(m.sizes[t]-1))
		if e != nil {
			return nil, e
		}
		out = append(out, s130Example{v, w})
	}
	return out, nil
}

type s130Expr struct {
	t, cost int
	values  []int
	tree    any
	key     string
}

func s130Synthesize(c context.Context, in al.Inputs) (any, error) {
	if e := s130Start(c, in, 4); e != nil {
		return nil, e
	}
	m, e := s130ParseModel(in["model"], false)
	if e != nil {
		return nil, e
	}
	target, e := s130N(in["target_type"], 0, int64(len(m.sizes)-1))
	if e != nil {
		return nil, e
	}
	max, e := s130N(in["max_nodes"], 1, 8)
	if e != nil {
		return nil, e
	}
	ex, e := m.examples(in["examples"], target)
	if e != nil {
		return nil, e
	}
	dp := make([][]s130Expr, max+1)
	work := 0
	var best *s130Expr
	nn := 0
	for n := 1; n <= max; n++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		bucket := map[string]s130Expr{}
		put := func(x s130Expr) {
			k := fmt.Sprint(x.t, ":", x.values)
			x.key = s130Key(x.tree)
			old, ok := bucket[k]
			if !ok || x.cost < old.cost || x.cost == old.cost && x.key < old.key {
				bucket[k] = x
			}
		}
		if n == 1 {
			for i, t := range m.inputs {
				v := make([]int, len(ex))
				for j, x := range ex {
					v[j] = x.v[i]
				}
				put(s130Expr{t: t, values: v, tree: map[string]any{"input": int64(i)}})
			}
		}
		for i, o := range m.ops {
			var walk func([]s130Expr, int) error
			walk = func(args []s130Expr, left int) error {
				if c.Err() != nil {
					return al.Reject(al.Canceled)
				}
				work++
				if work > 200000 {
					return al.Reject(al.Limit)
				}
				if len(args) == len(o.args) {
					if left != 0 {
						return nil
					}
					v := make([]int, len(ex))
					ts := []any{}
					cost := o.cost
					for _, a := range args {
						ts = append(ts, a.tree)
						cost += a.cost
					}
					for j := range ex {
						vv := []int{}
						for _, a := range args {
							vv = append(vv, a.values[j])
						}
						z := m.apply(i, vv)
						v[j] = -1
						if len(z) > 0 {
							v[j] = z[0]
						}
					}
					put(s130Expr{t: o.result, cost: cost, values: v, tree: map[string]any{"op": int64(i), "args": ts}})
					if len(bucket) > 4096 {
						return al.Reject(al.Limit)
					}
					return nil
				}
				for k := 1; k <= left; k++ {
					for _, a := range dp[k] {
						if a.t == o.args[len(args)] {
							if e := walk(append(args, a), left-k); e != nil {
								return e
							}
						}
					}
				}
				return nil
			}
			if e := walk(nil, n-1); e != nil {
				return nil, e
			}
		}
		if len(bucket) > 4096 {
			return nil, al.Reject(al.Limit)
		}
		keys := make([]string, 0, len(bucket))
		for k := range bucket {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			x := bucket[k]
			dp[n] = append(dp[n], x)
			if x.t != target {
				continue
			}
			ok := true
			for i, v := range x.values {
				if v != ex[i].want {
					ok = false
				}
			}
			if ok && (best == nil || x.cost < best.cost || x.cost == best.cost && (n < nn || n == nn && x.key < best.key)) {
				q := x
				best = &q
				nn = n
			}
		}
	}
	if best == nil {
		return map[string]any{"found": false, "cost": nil, "nodes": nil, "tree": nil}, nil
	}
	return map[string]any{"found": true, "cost": int64(best.cost), "nodes": int64(nn), "tree": best.tree}, nil
}

type s130Node struct {
	kind, t, idx     int
	args, ops, costs []int
}
type s130Hole struct {
	t             int
	values, costs []int
}

func s130Nodes(m s130Model, v any, holes []s130Hole, repair bool) ([]s130Node, error) {
	a, e := s130A(v, 1, 24)
	if e != nil {
		return nil, e
	}
	ns := []s130Node{}
	for i, v := range a {
		r, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		var n s130Node
		if x, ok := r["input"]; ok {
			if len(r) != 1 {
				return nil, al.Reject(al.Invalid)
			}
			n.idx, e = s130N(x, 0, int64(len(m.inputs)-1))
			if e != nil {
				return nil, e
			}
			n.t = m.inputs[n.idx]
		} else if x, ok := r["hole"]; ok {
			if len(r) != 1 || repair {
				return nil, al.Reject(al.Invalid)
			}
			n.kind = 1
			n.idx, e = s130N(x, 0, int64(len(holes)-1))
			if e != nil {
				return nil, e
			}
			n.t = holes[n.idx].t
		} else {
			n.kind = 2
			if repair {
				if len(r) != 3 {
					return nil, al.Reject(al.Invalid)
				}
				n.ops, e = s130Ints(r["ops"], 1, 8, 0, int64(len(m.ops)-1))
				if e != nil {
					return nil, e
				}
				n.costs, e = s130Ints(r["costs"], len(n.ops), len(n.ops), 0, 1000000)
				if e != nil {
					return nil, e
				}
				seen := map[int]bool{}
				for _, x := range n.ops {
					if seen[x] {
						return nil, al.Reject(al.Invalid)
					}
					seen[x] = true
				}
			} else {
				if len(r) != 2 {
					return nil, al.Reject(al.Invalid)
				}
				x, e := s130N(r["op"], 0, int64(len(m.ops)-1))
				if e != nil {
					return nil, e
				}
				n.ops = []int{x}
				n.costs = []int{0}
			}
			o := m.ops[n.ops[0]]
			n.t = o.result
			n.args, e = s130Ints(r["args"], len(o.args), len(o.args), 0, int64(i-1))
			if e != nil {
				return nil, e
			}
			for _, x := range n.ops {
				p := m.ops[x]
				if p.result != o.result || len(p.args) != len(n.args) {
					return nil, al.Reject(al.Invalid)
				}
				for j, k := range n.args {
					if p.args[j] != ns[k].t {
						return nil, al.Reject(al.Invalid)
					}
				}
			}
		}
		ns = append(ns, n)
	}
	return ns, nil
}
func s130Eval(m s130Model, ns []s130Node, vs, holes, choices []int) int {
	out := make([]int, len(ns))
	for i, n := range ns {
		switch n.kind {
		case 0:
			out[i] = vs[n.idx]
		case 1:
			out[i] = holes[n.idx]
		default:
			a := []int{}
			for _, j := range n.args {
				a = append(a, out[j])
			}
			k := 0
			if choices != nil {
				k = choices[i]
			}
			r := m.apply(n.ops[k], a)
			if len(r) == 0 {
				return -1
			}
			out[i] = r[0]
		}
	}
	return out[len(out)-1]
}
func s130Sketch(c context.Context, in al.Inputs) (any, error) {
	if e := s130Start(c, in, 4); e != nil {
		return nil, e
	}
	m, e := s130ParseModel(in["model"], false)
	if e != nil {
		return nil, e
	}
	a, e := s130A(in["holes"], 1, 8)
	if e != nil {
		return nil, e
	}
	hs := []s130Hole{}
	prod := 1
	for _, x := range a {
		r, e := s130Row(x, "type", "values", "costs")
		if e != nil {
			return nil, e
		}
		t, e := s130N(r["type"], 0, int64(len(m.sizes)-1))
		if e != nil {
			return nil, e
		}
		v, e := s130Ints(r["values"], 1, 8, 0, int64(m.sizes[t]-1))
		if e != nil {
			return nil, e
		}
		co, e := s130Ints(r["costs"], len(v), len(v), 0, 1000000)
		if e != nil {
			return nil, e
		}
		seen := map[int]bool{}
		for _, x := range v {
			if seen[x] {
				return nil, al.Reject(al.Invalid)
			}
			seen[x] = true
		}
		prod *= len(v)
		if prod > 65536 {
			return nil, al.Reject(al.Limit)
		}
		hs = append(hs, s130Hole{t, v, co})
	}
	ns, e := s130Nodes(m, in["nodes"], hs, false)
	if e != nil {
		return nil, e
	}
	ex, e := m.examples(in["examples"], ns[len(ns)-1].t)
	if e != nil {
		return nil, e
	}
	best := -1
	var w []int
	count := 0
	var walk func([]int, int) error
	walk = func(v []int, cost int) error {
		if c.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if len(v) == len(hs) {
			for _, x := range ex {
				if s130Eval(m, ns, x.v, v, nil) != x.want {
					return nil
				}
			}
			count++
			if best < 0 || cost < best {
				best = cost
				w = append([]int{}, v...)
			}
			return nil
		}
		h := hs[len(v)]
		for i, x := range h.values {
			if e := walk(append(v, x), cost+h.costs[i]); e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk(nil, 0); e != nil {
		return nil, e
	}
	if best < 0 {
		return map[string]any{"solutions": int64(count), "cost": nil, "values": nil}, nil
	}
	return map[string]any{"solutions": int64(count), "cost": int64(best), "values": s130Out(w)}, nil
}
func s130Repair(c context.Context, in al.Inputs) (any, error) {
	if e := s130Start(c, in, 3); e != nil {
		return nil, e
	}
	m, e := s130ParseModel(in["model"], false)
	if e != nil {
		return nil, e
	}
	ns, e := s130Nodes(m, in["nodes"], nil, true)
	if e != nil {
		return nil, e
	}
	ex, e := m.examples(in["examples"], ns[len(ns)-1].t)
	if e != nil {
		return nil, e
	}
	prod := 1
	for _, n := range ns {
		if n.kind == 2 {
			prod *= len(n.ops)
			if prod > 65536 {
				return nil, al.Reject(al.Limit)
			}
		}
	}
	best, cost := -1, -1
	var w []int
	var walk func([]int, int, int) error
	walk = func(v []int, changes, co int) error {
		if c.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if len(v) == len(ns) {
			for _, x := range ex {
				if s130Eval(m, ns, x.v, nil, v) != x.want {
					return nil
				}
			}
			if best < 0 || changes < best || changes == best && co < cost {
				best, cost = changes, co
				w = append([]int{}, v...)
			}
			return nil
		}
		n := ns[len(v)]
		if n.kind == 0 {
			return walk(append(v, 0), changes, co)
		}
		for i := range n.ops {
			k := changes
			if i != 0 {
				k++
			}
			if e := walk(append(v, i), k, co+n.costs[i]); e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk(nil, 0, 0); e != nil {
		return nil, e
	}
	if best < 0 {
		return map[string]any{"found": false, "changes": nil, "cost": nil, "operators": nil}, nil
	}
	o := make([]any, len(ns))
	for i, n := range ns {
		if n.kind == 2 {
			o[i] = int64(n.ops[w[i]])
		}
	}
	return map[string]any{"found": true, "changes": int64(best), "cost": int64(cost), "operators": o}, nil
}
func s130Query(c context.Context, in al.Inputs) (any, error) {
	if e := s130Start(c, in, 2); e != nil {
		return nil, e
	}
	costs, e := s130Ints(in["costs"], 1, 10, 1, 1000000)
	if e != nil {
		return nil, e
	}
	a, e := s130A(in["scenarios"], 1, 16)
	if e != nil {
		return nil, e
	}
	type scenario struct {
		label, weight int
		values        []int
	}
	sc := []scenario{}
	for _, x := range a {
		r, e := s130Row(x, "label", "weight", "answers")
		if e != nil {
			return nil, e
		}
		l, e := s130N(r["label"], 0, 31)
		if e != nil {
			return nil, e
		}
		w, e := s130N(r["weight"], 1, 1000000)
		if e != nil {
			return nil, e
		}
		v, e := s130Ints(r["answers"], len(costs), len(costs), 0, 15)
		if e != nil {
			return nil, e
		}
		sc = append(sc, scenario{l, w, v})
	}
	type result struct {
		ok   bool
		cost int64
		tree any
	}
	memo := map[int]result{}
	var solve func(int) (result, error)
	solve = func(mask int) (result, error) {
		if c.Err() != nil {
			return result{}, al.Reject(al.Canceled)
		}
		if x, ok := memo[mask]; ok {
			return x, nil
		}
		label := -1
		hom := true
		weight := int64(0)
		for i, s := range sc {
			if mask&(1<<uint(i)) != 0 {
				weight += int64(s.weight)
				if label < 0 {
					label = s.label
				} else if s.label != label {
					hom = false
				}
			}
		}
		if hom {
			x := result{true, 0, map[string]any{"label": int64(label)}}
			memo[mask] = x
			return x, nil
		}
		best := result{}
		for j, co := range costs {
			parts := map[int]int{}
			for i, s := range sc {
				if mask&(1<<uint(i)) != 0 {
					parts[s.values[j]] |= 1 << uint(i)
				}
			}
			if len(parts) < 2 {
				continue
			}
			keys := []int{}
			for k := range parts {
				keys = append(keys, k)
			}
			sort.Ints(keys)
			v := weight * int64(co)
			children := []any{}
			ok := true
			for _, k := range keys {
				z, e := solve(parts[k])
				if e != nil {
					return result{}, e
				}
				if !z.ok {
					ok = false
					break
				}
				v += z.cost
				children = append(children, map[string]any{"answer": int64(k), "child": z.tree})
			}
			if ok && (!best.ok || v < best.cost) {
				best = result{true, v, map[string]any{"query": int64(j), "branches": children}}
			}
		}
		memo[mask] = best
		return best, nil
	}
	r, e := solve((1 << uint(len(sc))) - 1)
	if e != nil {
		return nil, e
	}
	w := int64(0)
	for _, x := range sc {
		w += int64(x.weight)
	}
	if !r.ok {
		return map[string]any{"found": false, "weighted_cost": nil, "total_weight": w, "tree": nil}, nil
	}
	return map[string]any{"found": true, "weighted_cost": r.cost, "total_weight": w, "tree": r.tree}, nil
}
func s130Precondition(c context.Context, in al.Inputs) (any, error) {
	if e := s130Start(c, in, 3); e != nil {
		return nil, e
	}
	m, e := s130ParseModel(in["model"], false)
	if e != nil {
		return nil, e
	}
	ns, e := s130Nodes(m, in["nodes"], nil, false)
	if e != nil {
		return nil, e
	}
	t := ns[len(ns)-1].t
	allowed, e := s130Ints(in["allowed"], 1, m.sizes[t], 0, int64(m.sizes[t]-1))
	if e != nil {
		return nil, e
	}
	set := map[int]bool{}
	for _, x := range allowed {
		if set[x] {
			return nil, al.Reject(al.Invalid)
		}
		set[x] = true
	}
	prod := 1
	for _, t := range m.inputs {
		prod *= m.sizes[t]
		if prod > 4096 {
			return nil, al.Reject(al.Limit)
		}
	}
	safe, bad, undefined := []any{}, []any{}, []any{}
	var walk func([]int) error
	walk = func(v []int) error {
		if c.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if len(v) == len(m.inputs) {
			o := s130Eval(m, ns, v, nil, nil)
			r := map[string]any{"values": s130Out(v), "output": nil}
			if o < 0 {
				undefined = append(undefined, r)
			} else {
				r["output"] = int64(o)
				if set[o] {
					safe = append(safe, r)
				} else {
					bad = append(bad, r)
				}
			}
			return nil
		}
		for x := 0; x < m.sizes[m.inputs[len(v)]]; x++ {
			if e := walk(append(v, x)); e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk(nil); e != nil {
		return nil, e
	}
	return map[string]any{"safe": safe, "wrong": bad, "undefined": undefined}, nil
}
func s130Nondet(c context.Context, in al.Inputs) (any, error) {
	if e := s130Start(c, in, 3); e != nil {
		return nil, e
	}
	m, e := s130ParseModel(in["model"], true)
	if e != nil {
		return nil, e
	}
	ns, e := s130Nodes(m, in["nodes"], nil, false)
	if e != nil {
		return nil, e
	}
	a, e := s130A(in["assignments"], 1, 32)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	work := 0
	for _, x := range a {
		v, e := m.vals(x)
		if e != nil {
			return nil, e
		}
		values := map[int]bool{}
		dead := false
		var walk func([]int) error
		walk = func(out []int) error {
			if c.Err() != nil {
				return al.Reject(al.Canceled)
			}
			work++
			if work > 200000 {
				return al.Reject(al.Limit)
			}
			if len(out) == len(ns) {
				values[out[len(out)-1]] = true
				return nil
			}
			n := ns[len(out)]
			if n.kind == 0 {
				return walk(append(out, v[n.idx]))
			}
			args := []int{}
			for _, j := range n.args {
				args = append(args, out[j])
			}
			r := m.apply(n.ops[0], args)
			if len(r) == 0 {
				dead = true
			}
			for _, z := range r {
				if e := walk(append(out, z)); e != nil {
					return e
				}
			}
			return nil
		}
		if e := walk(nil); e != nil {
			return nil, e
		}
		o := []int{}
		for z := range values {
			o = append(o, z)
		}
		sort.Ints(o)
		rows = append(rows, map[string]any{"values": s130Out(v), "possible_outputs": s130Out(o), "undefined_branch": dead})
	}
	return map[string]any{"rows": rows}, nil
}

type s130Mem struct{ deps, consumers, size, cost int }

func s130MemParse(in al.Inputs) ([]s130Mem, int, error) {
	a, e := s130A(in["nodes"], 1, 16)
	if e != nil {
		return nil, 0, e
	}
	ns := make([]s130Mem, len(a))
	for i, x := range a {
		r, e := s130Row(x, "deps", "size", "cost")
		if e != nil {
			return nil, 0, e
		}
		ds, e := s130Ints(r["deps"], 0, i, 0, int64(i-1))
		if e != nil {
			return nil, 0, e
		}
		s, e := s130N(r["size"], 1, 1000000)
		if e != nil {
			return nil, 0, e
		}
		co, e := s130N(r["cost"], 1, 1000000)
		if e != nil {
			return nil, 0, e
		}
		ns[i].size, ns[i].cost = s, co
		for _, d := range ds {
			bit := 1 << uint(d)
			if ns[i].deps&bit != 0 {
				return nil, 0, al.Reject(al.Invalid)
			}
			ns[i].deps |= bit
			ns[d].consumers |= 1 << uint(i)
		}
	}
	o, e := s130Ints(in["outputs"], 1, len(ns), 0, int64(len(ns)-1))
	if e != nil {
		return nil, 0, e
	}
	pins := 0
	for _, i := range o {
		b := 1 << uint(i)
		if pins&b != 0 {
			return nil, 0, al.Reject(al.Invalid)
		}
		pins |= b
	}
	return ns, pins, nil
}
func s130Memory(c context.Context, in al.Inputs) (any, error) {
	if e := s130Start(c, in, 2); e != nil {
		return nil, e
	}
	ns, pins, e := s130MemParse(in)
	if e != nil {
		return nil, e
	}
	n := 1 << uint(len(ns))
	const inf = 1 << 30
	cost := make([]int, n)
	choice := make([]int, n)
	for i := range cost {
		cost[i] = inf
		choice[i] = -1
	}
	cost[n-1] = 0
	for mask := n - 2; mask >= 0; mask-- {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		live := 0
		for i, x := range ns {
			bit := 1 << uint(i)
			if mask&bit != 0 && (pins&bit != 0 || x.consumers&^mask != 0) {
				live += x.size
			}
		}
		for i, x := range ns {
			bit := 1 << uint(i)
			if mask&bit != 0 || x.deps&mask != x.deps {
				continue
			}
			v := live + x.size
			if cost[mask|bit] > v {
				v = cost[mask|bit]
			}
			if v < cost[mask] {
				cost[mask] = v
				choice[mask] = i
			}
		}
	}
	out := []int{}
	for mask := 0; mask != n-1; {
		i := choice[mask]
		if i < 0 {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, i)
		mask |= 1 << uint(i)
	}
	return map[string]any{"peak": int64(cost[0]), "order": s130Out(out)}, nil
}
func s130Recompute(c context.Context, in al.Inputs) (any, error) {
	if e := s130Start(c, in, 3); e != nil {
		return nil, e
	}
	ns, pins, e := s130MemParse(in)
	if e != nil {
		return nil, e
	}
	if len(ns) > 12 {
		return nil, al.Reject(al.Limit)
	}
	cap, e := s130N(in["memory"], 1, 16000000)
	if e != nil {
		return nil, e
	}
	n := 1 << uint(len(ns))
	const inf = int64(1 << 60)
	dist := make([]int64, n)
	prev, act := make([]int, n), make([]int, n)
	done := make([]bool, n)
	for i := range dist {
		dist[i] = inf
		prev[i] = -1
	}
	dist[0] = 0
	goal := -1
	for iter := 0; iter < n; iter++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		u := -1
		for i, v := range dist {
			if !done[i] && v < inf && (u < 0 || v < dist[u]) {
				u = i
			}
		}
		if u < 0 {
			break
		}
		done[u] = true
		if u&pins == pins {
			goal = u
			break
		}
		used := 0
		for i, x := range ns {
			if u&(1<<uint(i)) != 0 {
				used += x.size
			}
		}
		for i, x := range ns {
			bit := 1 << uint(i)
			v, a, k := u, 0, int64(0)
			if u&bit != 0 {
				v = u &^ bit
				a = -(i + 1)
			} else if x.deps&u == x.deps && used+x.size <= cap {
				v = u | bit
				a = i + 1
				k = int64(x.cost)
			} else {
				continue
			}
			if !done[v] && dist[u]+k < dist[v] {
				dist[v] = dist[u] + k
				prev[v] = u
				act[v] = a
			}
		}
	}
	if goal < 0 {
		return map[string]any{"found": false, "cost": nil, "actions": []any{}}, nil
	}
	out := []any{}
	for u := goal; u != 0; u = prev[u] {
		a := act[u]
		if a > 0 {
			out = append(out, map[string]any{"compute": int64(a - 1)})
		} else {
			out = append(out, map[string]any{"drop": int64(-a - 1)})
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return map[string]any{"found": true, "cost": dist[goal], "actions": out}, nil
}
func s130Macro(c context.Context, in al.Inputs) (any, error) {
	if e := s130Start(c, in, 2); e != nil {
		return nil, e
	}
	a, e := s130A(in["sequences"], 1, 16)
	if e != nil {
		return nil, e
	}
	seq := [][]int{}
	total := 0
	for _, v := range a {
		x, e := s130Ints(v, 0, 128, 0, 1000000)
		if e != nil {
			return nil, e
		}
		total += len(x)
		if total > 512 {
			return nil, al.Reject(al.Limit)
		}
		seq = append(seq, x)
	}
	a, e = s130A(in["macros"], 1, 10)
	if e != nil {
		return nil, e
	}
	type macro struct {
		tokens    []int
		cost, use int
	}
	ms := []macro{}
	seen := map[string]bool{}
	for _, x := range a {
		r, e := s130Row(x, "tokens", "dictionary_cost", "use_cost")
		if e != nil {
			return nil, e
		}
		ts, e := s130Ints(r["tokens"], 2, 16, 0, 1000000)
		if e != nil {
			return nil, e
		}
		d, e := s130N(r["dictionary_cost"], 0, 1000000)
		if e != nil {
			return nil, e
		}
		u, e := s130N(r["use_cost"], 1, 1000000)
		if e != nil {
			return nil, e
		}
		k := fmt.Sprint(ts)
		if seen[k] {
			return nil, al.Reject(al.Invalid)
		}
		seen[k] = true
		ms = append(ms, macro{ts, d, u})
	}
	best := -1
	var chosen, parses []any
	for mask := 0; mask < 1<<uint(len(ms)); mask++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		cost := 0
		ids := []any{}
		for i, m := range ms {
			if mask&(1<<uint(i)) != 0 {
				cost += m.cost
				ids = append(ids, int64(i))
			}
		}
		paths := []any{}
		for _, s := range seq {
			dp, ch := make([]int, len(s)+1), make([]int, len(s))
			for i := len(s) - 1; i >= 0; i-- {
				dp[i] = 1 + dp[i+1]
				ch[i] = -1
				for j, m := range ms {
					if mask&(1<<uint(j)) == 0 || i+len(m.tokens) > len(s) {
						continue
					}
					ok := true
					for k, t := range m.tokens {
						if s[i+k] != t {
							ok = false
							break
						}
					}
					if ok && m.use+dp[i+len(m.tokens)] < dp[i] {
						dp[i] = m.use + dp[i+len(m.tokens)]
						ch[i] = j
					}
				}
			}
			cost += dp[0]
			path := []any{}
			for i := 0; i < len(s); {
				j := ch[i]
				if j < 0 {
					path = append(path, map[string]any{"literal": int64(s[i])})
					i++
				} else {
					path = append(path, map[string]any{"macro": int64(j)})
					i += len(ms[j].tokens)
				}
			}
			paths = append(paths, path)
		}
		if best < 0 || cost < best {
			best = cost
			chosen = ids
			parses = paths
		}
	}
	return map[string]any{"cost": int64(best), "macros": chosen, "parses": parses}, nil
}

type s130Term struct {
	v, f int
	args []*s130Term
}
type s130Rule struct{ lhs, rhs *s130Term }

func s130TermParse(v any, arity map[int]int, depth int, count *int) (*s130Term, error) {
	*count++
	if depth > 16 || *count > 128 {
		return nil, al.Reject(al.Limit)
	}
	r, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if x, ok := r["v"]; ok {
		if len(r) != 1 {
			return nil, al.Reject(al.Invalid)
		}
		i, e := s130N(x, 0, 63)
		if e != nil {
			return nil, e
		}
		return &s130Term{v: i}, nil
	}
	if len(r) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	f, e := s130N(r["f"], 0, 63)
	if e != nil {
		return nil, e
	}
	a, e := s130A(r["args"], 0, 4)
	if e != nil {
		return nil, e
	}
	if n, ok := arity[f]; ok && n != len(a) {
		return nil, al.Reject(al.Invalid)
	}
	arity[f] = len(a)
	t := &s130Term{v: -1, f: f}
	for _, x := range a {
		z, e := s130TermParse(x, arity, depth+1, count)
		if e != nil {
			return nil, e
		}
		t.args = append(t.args, z)
	}
	return t, nil
}
func s130TermWire(t *s130Term) any {
	if t.v >= 0 {
		return map[string]any{"v": int64(t.v)}
	}
	a := []any{}
	for _, x := range t.args {
		a = append(a, s130TermWire(x))
	}
	return map[string]any{"f": int64(t.f), "args": a}
}
func s130Vars(t *s130Term, m map[int]bool) {
	if t.v >= 0 {
		m[t.v] = true
	}
	for _, a := range t.args {
		s130Vars(a, m)
	}
}
func s130Rules(v any) ([]s130Rule, map[int]int, error) {
	a, e := s130A(v, 1, 8)
	if e != nil {
		return nil, nil, e
	}
	arity := map[int]int{}
	out := []s130Rule{}
	for _, x := range a {
		r, e := s130Row(x, "lhs", "rhs")
		if e != nil {
			return nil, nil, e
		}
		n := 0
		l, e := s130TermParse(r["lhs"], arity, 1, &n)
		if e != nil {
			return nil, nil, e
		}
		n = 0
		b, e := s130TermParse(r["rhs"], arity, 1, &n)
		if e != nil {
			return nil, nil, e
		}
		if l.v >= 0 {
			return nil, nil, al.Reject(al.Invalid)
		}
		lv, rv := map[int]bool{}, map[int]bool{}
		s130Vars(l, lv)
		s130Vars(b, rv)
		for v := range rv {
			if !lv[v] {
				return nil, nil, al.Reject(al.Invalid)
			}
		}
		out = append(out, s130Rule{l, b})
	}
	return out, arity, nil
}
func s130Rename(t *s130Term, n int) *s130Term {
	o := &s130Term{v: t.v, f: t.f}
	if t.v >= 0 {
		o.v += n
	}
	for _, a := range t.args {
		o.args = append(o.args, s130Rename(a, n))
	}
	return o
}
func s130Sub(t *s130Term, m map[int]*s130Term, count *int) (*s130Term, error) {
	*count++
	if *count > 512 {
		return nil, al.Reject(al.Limit)
	}
	if t.v >= 0 {
		if x, ok := m[t.v]; ok {
			return s130Sub(x, m, count)
		}
		return t, nil
	}
	o := &s130Term{v: -1, f: t.f}
	for _, a := range t.args {
		x, e := s130Sub(a, m, count)
		if e != nil {
			return nil, e
		}
		o.args = append(o.args, x)
	}
	return o, nil
}
func s130Unify(c context.Context, a, b *s130Term) (map[int]*s130Term, bool, error) {
	m := map[int]*s130Term{}
	type pair struct{ a, b *s130Term }
	todo := []pair{{a, b}}
	work := 0
	for len(todo) > 0 {
		if c.Err() != nil {
			return nil, false, al.Reject(al.Canceled)
		}
		work++
		if work > 2048 {
			return nil, false, al.Reject(al.Limit)
		}
		p := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		n := 0
		x, e := s130Sub(p.a, m, &n)
		if e != nil {
			return nil, false, e
		}
		n = 0
		y, e := s130Sub(p.b, m, &n)
		if e != nil {
			return nil, false, e
		}
		if x.v >= 0 && y.v == x.v {
			continue
		}
		if y.v >= 0 && x.v < 0 {
			x, y = y, x
		}
		if x.v >= 0 {
			vs := map[int]bool{}
			s130Vars(y, vs)
			if vs[x.v] {
				return nil, false, nil
			}
			m[x.v] = y
			continue
		}
		if x.f != y.f || len(x.args) != len(y.args) {
			return nil, false, nil
		}
		for i := len(x.args) - 1; i >= 0; i-- {
			todo = append(todo, pair{x.args[i], y.args[i]})
		}
	}
	return m, true, nil
}

type s130Position struct {
	pos []int
	t   *s130Term
}

func s130Positions(t *s130Term) []s130Position {
	out := []s130Position{}
	var walk func(*s130Term, []int)
	walk = func(x *s130Term, p []int) {
		out = append(out, s130Position{append([]int{}, p...), x})
		for i, a := range x.args {
			walk(a, append(p, i))
		}
	}
	walk(t, nil)
	return out
}
func s130Replace(t *s130Term, p []int, v *s130Term) *s130Term {
	if len(p) == 0 {
		return v
	}
	o := &s130Term{v: t.v, f: t.f, args: append([]*s130Term{}, t.args...)}
	o.args[p[0]] = s130Replace(t.args[p[0]], p[1:], v)
	return o
}
func s130Critical(c context.Context, in al.Inputs) (any, error) {
	if e := s130Start(c, in, 1); e != nil {
		return nil, e
	}
	rs, _, e := s130Rules(in["rules"])
	if e != nil {
		return nil, e
	}
	rows := []any{}
	work := 0
	totalNodes := 0
	for i, r := range rs {
		for j, s := range rs {
			l, b := s130Rename(s.lhs, 1000), s130Rename(s.rhs, 1000)
			for _, p := range s130Positions(r.lhs) {
				if c.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				if p.t.v >= 0 {
					continue
				}
				work++
				if work > 8192 {
					return nil, al.Reject(al.Limit)
				}
				m, ok, e := s130Unify(c, p.t, l)
				if e != nil {
					return nil, e
				}
				if !ok {
					continue
				}
				n := 0
				root, e := s130Sub(r.lhs, m, &n)
				if e != nil {
					return nil, e
				}
				n = 0
				left, e := s130Sub(r.rhs, m, &n)
				if e != nil {
					return nil, e
				}
				n = 0
				right, e := s130Sub(s130Replace(r.lhs, p.pos, b), m, &n)
				if e != nil {
					return nil, e
				}
				totalNodes += len(s130Positions(root)) + len(s130Positions(left)) + len(s130Positions(right))
				if totalNodes > 8192 {
					return nil, al.Reject(al.Limit)
				}
				keys := []int{}
				for k := range m {
					keys = append(keys, k)
				}
				sort.Ints(keys)
				bindings := []any{}
				for _, k := range keys {
					n = 0
					v, e := s130Sub(m[k], m, &n)
					if e != nil {
						return nil, e
					}
					totalNodes += len(s130Positions(v))
					if totalNodes > 8192 {
						return nil, al.Reject(al.Limit)
					}
					bindings = append(bindings, map[string]any{"variable": int64(k), "term": s130TermWire(v)})
				}
				rows = append(rows, map[string]any{"outer": int64(i), "inner": int64(j), "position": s130Out(p.pos), "overlap": s130TermWire(root), "outer_result": s130TermWire(left), "inner_result": s130TermWire(right), "bindings": bindings})
				if len(rows) > 128 {
					return nil, al.Reject(al.Limit)
				}
			}
		}
	}
	return map[string]any{"overlaps": rows}, nil
}
func s130Match(pattern, value *s130Term, m map[int]*s130Term) bool {
	if pattern.v >= 0 {
		if x, ok := m[pattern.v]; ok {
			return s130Key(s130TermWire(x)) == s130Key(s130TermWire(value))
		}
		m[pattern.v] = value
		return true
	}
	if value.v >= 0 || pattern.f != value.f || len(pattern.args) != len(value.args) {
		return false
	}
	for i, a := range pattern.args {
		if !s130Match(a, value.args[i], m) {
			return false
		}
	}
	return true
}
func s130Rewrite(c context.Context, in al.Inputs) (any, error) {
	if e := s130Start(c, in, 4); e != nil {
		return nil, e
	}
	rs, ar, e := s130Rules(in["rules"])
	if e != nil {
		return nil, e
	}
	limit, e := s130N(in["state_limit"], 1, 256)
	if e != nil {
		return nil, e
	}
	cap, e := s130N(in["node_limit"], 1, 64)
	if e != nil {
		return nil, e
	}
	n := 0
	start, e := s130TermParse(in["start"], ar, 1, &n)
	if e != nil {
		return nil, e
	}
	if n > cap {
		return nil, al.Reject(al.Limit)
	}
	vars := map[int]bool{}
	s130Vars(start, vars)
	if len(vars) != 0 {
		return nil, al.Reject(al.Invalid)
	}
	ts := []*s130Term{start}
	ids := map[string]int{s130Key(s130TermWire(start)): 0}
	adj := [][]int{{}}
	edges := []any{}
	normal := []int{}
	truncated := false
	for i := 0; i < len(ts); i++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		applied := false
		for j, r := range rs {
			for _, p := range s130Positions(ts[i]) {
				m := map[int]*s130Term{}
				if !s130Match(r.lhs, p.t, m) {
					continue
				}
				applied = true
				n := 0
				b, e := s130Sub(r.rhs, m, &n)
				if e != nil {
					if al.CodeOf(e) == al.Limit {
						truncated = true
						continue
					}
					return nil, e
				}
				t := s130Replace(ts[i], p.pos, b)
				if len(s130Positions(t)) > cap {
					truncated = true
					continue
				}
				k := s130Key(s130TermWire(t))
				z, ok := ids[k]
				if !ok {
					if len(ts) == limit {
						truncated = true
						continue
					}
					z = len(ts)
					ids[k] = z
					ts = append(ts, t)
					adj = append(adj, []int{})
				}
				edges = append(edges, map[string]any{"from": int64(i), "to": int64(z), "rule": int64(j), "position": s130Out(p.pos)})
				if len(edges) > 8192 {
					return nil, al.Reject(al.Limit)
				}
				adj[i] = append(adj[i], z)
			}
		}
		if !applied {
			normal = append(normal, i)
		}
	}
	state := make([]int, len(ts))
	stack := []int{}
	var cycle []int
	var dfs func(int)
	dfs = func(i int) {
		if cycle != nil {
			return
		}
		state[i] = 1
		stack = append(stack, i)
		for _, j := range adj[i] {
			if state[j] == 0 {
				dfs(j)
			} else if state[j] == 1 {
				k := 0
				for stack[k] != j {
					k++
				}
				cycle = append(append([]int{}, stack[k:]...), j)
			}
			if cycle != nil {
				break
			}
		}
		stack = stack[:len(stack)-1]
		state[i] = 2
	}
	dfs(0)
	out := []any{}
	for _, t := range ts {
		out = append(out, s130TermWire(t))
	}
	return map[string]any{"states": out, "edges": edges, "normal_forms": s130Out(normal), "cycle": s130Out(cycle), "truncated": truncated}, nil
}

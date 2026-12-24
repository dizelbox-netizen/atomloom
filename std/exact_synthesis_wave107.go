package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"math/bits"
	"sort"
	"strconv"
)

func registerSynthesisWave107(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "logic.unify_first_order_type_terms", Version: "1.0.0", Inputs: al.Ports{"left": al.Object, "right": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: s107Unify},
		{Descriptor: al.Spec{Name: "logic.anti_unify_ground_type_terms", Version: "1.0.0", Inputs: al.Ports{"left": al.Object, "right": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: s107Anti},
		{Descriptor: al.Spec{Name: "logic.derive_typed_signature_closure", Version: "1.0.0", Inputs: al.Ports{"signatures": al.Records, "sources": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: s107Closure},
		{Descriptor: al.Spec{Name: "optimization.minimum_typed_expression_tree_cost_int", Version: "1.0.0", Inputs: al.Ports{"signatures": al.Records, "sources": al.Array, "target": al.String, "max_nodes": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: s107Tree},
		{Descriptor: al.Spec{Name: "optimization.minimum_shared_typed_construction_cost_int", Version: "1.0.0", Inputs: al.Ports{"signatures": al.Records, "sources": al.Array, "targets": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: s107Shared},
		{Descriptor: al.Spec{Name: "optimization.minimum_typed_source_addition_cost_int", Version: "1.0.0", Inputs: al.Ports{"signatures": al.Records, "sources": al.Array, "targets": al.Array, "candidates": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: s107Sources},
		{Descriptor: al.Spec{Name: "logic.count_typed_expression_trees_by_size", Version: "1.0.0", Inputs: al.Ports{"signatures": al.Records, "sources": al.Array, "target": al.String, "max_nodes": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: s107Count},
		{Descriptor: al.Spec{Name: "logic.enumerate_typed_node_rebinding_mutations", Version: "1.0.0", Inputs: al.Ports{"signatures": al.Records, "plan": al.Object, "step": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: s107Mutation},
		{Descriptor: al.Spec{Name: "logic.inspect_typed_subgraph_cut_interface", Version: "1.0.0", Inputs: al.Ports{"signatures": al.Records, "plan": al.Object, "selected": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: s107Cut},
		{Descriptor: al.Spec{Name: "logic.share_identical_typed_expression_nodes", Version: "1.0.0", Inputs: al.Ports{"signatures": al.Records, "plan": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: s107Share},
		{Descriptor: al.Spec{Name: "optimization.maximum_diverse_scenario_candidate_portfolio_int", Version: "1.0.0", Inputs: al.Ports{"candidates": al.Records, "count": al.Int, "minimum_distance": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: s107Portfolio},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func s107Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func s107Name(v any) (string, error) {
	s, ok := v.(string)
	if !ok || s == "" {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 64 {
		return "", al.Reject(al.Limit)
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '.' || c == '-') {
			return "", al.Reject(al.Invalid)
		}
	}
	return s, nil
}
func s107Arr(v any, min, max int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func s107Num(v any, min, max int64) (int, error) {
	x, ok := v.(int64)
	if !ok || x < min {
		return 0, al.Reject(al.Invalid)
	}
	if x > max {
		return 0, al.Reject(al.Limit)
	}
	return int(x), nil
}
func s107Keys[T any](m map[string]T) []string {
	o := make([]string, 0, len(m))
	for k := range m {
		o = append(o, k)
	}
	sort.Strings(o)
	return o
}
func s107Names(v any, max int, distinct bool) ([]string, error) {
	a, e := s107Arr(v, 0, max)
	if e != nil {
		return nil, e
	}
	o := []string{}
	seen := map[string]bool{}
	for _, z := range a {
		s, e := s107Name(z)
		if e != nil {
			return nil, e
		}
		if distinct && seen[s] {
			return nil, al.Reject(al.Invalid)
		}
		seen[s] = true
		o = append(o, s)
	}
	return o, nil
}
func s107Wire(v any) string { b, _ := json.Marshal(v); return string(b) }

type s107Term struct {
	variable bool
	name     string
	args     []*s107Term
}

func s107TermParse(ctx context.Context, v any, depth int, budget *int, ground bool) (*s107Term, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	*budget++
	if depth > 12 || *budget > 128 {
		return nil, al.Reject(al.Limit)
	}
	r, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(r) == 1 {
		if ground {
			return nil, al.Reject(al.Invalid)
		}
		s, e := s107Name(r["var"])
		if e != nil {
			return nil, e
		}
		return &s107Term{true, s, nil}, nil
	}
	if len(r) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	s, e := s107Name(r["type"])
	if e != nil {
		return nil, e
	}
	a, e := s107Arr(r["args"], 0, 4)
	if e != nil {
		return nil, e
	}
	t := &s107Term{false, s, []*s107Term{}}
	for _, z := range a {
		x, e := s107TermParse(ctx, z, depth+1, budget, ground)
		if e != nil {
			return nil, e
		}
		t.args = append(t.args, x)
	}
	return t, nil
}
func s107Expand(ctx context.Context, t *s107Term, sub map[string]*s107Term, depth int, budget *int) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	*budget++
	if depth > 48 || *budget > 512 {
		return nil, al.Reject(al.Limit)
	}
	if t.variable {
		if v := sub[t.name]; v != nil {
			return s107Expand(ctx, v, sub, depth+1, budget)
		}
		return al.Inputs{"var": t.name}, nil
	}
	a := []any{}
	for _, x := range t.args {
		v, e := s107Expand(ctx, x, sub, depth+1, budget)
		if e != nil {
			return nil, e
		}
		a = append(a, v)
	}
	return al.Inputs{"type": t.name, "args": a}, nil
}
func s107Unify(ctx context.Context, in al.Inputs) (any, error) {
	if e := s107Start(ctx, in, 2); e != nil {
		return nil, e
	}
	budget := 0
	l, e := s107TermParse(ctx, in["left"], 0, &budget, false)
	if e != nil {
		return nil, e
	}
	r, e := s107TermParse(ctx, in["right"], 0, &budget, false)
	if e != nil {
		return nil, e
	}
	sub := map[string]*s107Term{}
	deref := func(t *s107Term) *s107Term {
		for t.variable && sub[t.name] != nil {
			t = sub[t.name]
		}
		return t
	}
	occurs := func(v string, t *s107Term) bool {
		seen := map[*s107Term]bool{}
		var walk func(*s107Term) bool
		walk = func(t *s107Term) bool {
			t = deref(t)
			if t.variable {
				return t.name == v
			}
			if seen[t] {
				return false
			}
			seen[t] = true
			for _, a := range t.args {
				if walk(a) {
					return true
				}
			}
			return false
		}
		return walk(t)
	}
	steps := 0
	var unify func(*s107Term, *s107Term) (string, error)
	unify = func(a, b *s107Term) (string, error) {
		if ctx.Err() != nil {
			return "", al.Reject(al.Canceled)
		}
		steps++
		if steps > 4096 {
			return "", al.Reject(al.Limit)
		}
		a, b = deref(a), deref(b)
		if a.variable && b.variable && a.name == b.name {
			return "", nil
		}
		if a.variable || b.variable {
			if !a.variable {
				a, b = b, a
			}
			if occurs(a.name, b) {
				return "occurs", nil
			}
			sub[a.name] = b
			return "", nil
		}
		if a.name != b.name || len(a.args) != len(b.args) {
			return "constructor_mismatch", nil
		}
		for i, x := range a.args {
			reason, e := unify(x, b.args[i])
			if reason != "" || e != nil {
				return reason, e
			}
		}
		return "", nil
	}
	reason, e := unify(l, r)
	if e != nil {
		return nil, e
	}
	if reason != "" {
		return wave12Finish(ctx, al.Inputs{"unifiable": false, "reason": reason, "substitution": nil, "unified": nil})
	}
	out := al.Inputs{}
	b := 0
	for _, k := range s107Keys(sub) {
		v, e := s107Expand(ctx, sub[k], sub, 0, &b)
		if e != nil {
			return nil, e
		}
		out[k] = v
	}
	u, e := s107Expand(ctx, l, sub, 0, &b)
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"unifiable": true, "reason": nil, "substitution": out, "unified": u})
}
func s107Anti(ctx context.Context, in al.Inputs) (any, error) {
	if e := s107Start(ctx, in, 2); e != nil {
		return nil, e
	}
	budget := 0
	l, e := s107TermParse(ctx, in["left"], 0, &budget, true)
	if e != nil {
		return nil, e
	}
	r, e := s107TermParse(ctx, in["right"], 0, &budget, true)
	if e != nil {
		return nil, e
	}
	memo := map[[2]string]string{}
	left, right := al.Inputs{}, al.Inputs{}
	var gen func(*s107Term, *s107Term) (any, error)
	gen = func(a, b *s107Term) (any, error) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if a.name == b.name && len(a.args) == len(b.args) {
			o := []any{}
			for i, x := range a.args {
				z, e := gen(x, b.args[i])
				if e != nil {
					return nil, e
				}
				o = append(o, z)
			}
			return al.Inputs{"type": a.name, "args": o}, nil
		}
		n := 0
		x, e := s107Expand(ctx, a, nil, 0, &n)
		if e != nil {
			return nil, e
		}
		n = 0
		y, e := s107Expand(ctx, b, nil, 0, &n)
		if e != nil {
			return nil, e
		}
		k := [2]string{s107Wire(x), s107Wire(y)}
		v := memo[k]
		if v == "" {
			v = "G" + strconv.Itoa(len(memo))
			memo[k] = v
			left[v] = x
			right[v] = y
		}
		return al.Inputs{"var": v}, nil
	}
	g, e := gen(l, r)
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"general": g, "left_substitution": left, "right_substitution": right})
}

type s107Signature struct {
	id, output string
	inputs     []string
	cost       int64
}
type s107Catalog struct {
	ops   []s107Signature
	byID  map[string]s107Signature
	types []string
	index map[string]int
}

func s107CatalogParse(ctx context.Context, v any, extra []string) (s107Catalog, error) {
	var c s107Catalog
	raw, e := s107Arr(v, 0, 32)
	if e != nil {
		return c, e
	}
	c.byID = map[string]s107Signature{}
	ts := map[string]bool{}
	for _, x := range extra {
		ts[x] = true
	}
	for _, z := range raw {
		if ctx.Err() != nil {
			return c, al.Reject(al.Canceled)
		}
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 4 {
			return c, al.Reject(al.Invalid)
		}
		id, e := s107Name(r["id"])
		if e != nil {
			return c, e
		}
		if _, ok = c.byID[id]; ok {
			return c, al.Reject(al.Invalid)
		}
		out, e := s107Name(r["output"])
		if e != nil {
			return c, e
		}
		ins, e := s107Names(r["inputs"], 4, false)
		if e != nil {
			return c, e
		}
		cost, e := s107Num(r["cost"], 0, 1000000)
		if e != nil {
			return c, e
		}
		x := s107Signature{id, out, ins, int64(cost)}
		c.byID[id] = x
		ts[out] = true
		for _, s := range ins {
			ts[s] = true
		}
	}
	for _, id := range s107Keys(c.byID) {
		c.ops = append(c.ops, c.byID[id])
	}
	c.types = s107Keys(ts)
	if len(c.types) > 12 {
		return c, al.Reject(al.Limit)
	}
	c.index = map[string]int{}
	for i, s := range c.types {
		c.index[s] = i
	}
	return c, nil
}
func s107Mask(c s107Catalog, types []string) int {
	m := 0
	for _, t := range types {
		m |= 1 << c.index[t]
	}
	return m
}
func s107Close(c s107Catalog, m int) int {
	for {
		old := m
		for _, o := range c.ops {
			need := s107Mask(c, o.inputs)
			if m&need == need {
				m |= 1 << c.index[o.output]
			}
		}
		if old == m {
			return m
		}
	}
}
func s107Closure(ctx context.Context, in al.Inputs) (any, error) {
	if e := s107Start(ctx, in, 2); e != nil {
		return nil, e
	}
	src, e := s107Names(in["sources"], 12, true)
	if e != nil {
		return nil, e
	}
	c, e := s107CatalogParse(ctx, in["signatures"], src)
	if e != nil {
		return nil, e
	}
	depth := map[string]int{}
	witness := map[string]string{}
	for _, s := range src {
		depth[s] = 0
	}
	for t := 1; t <= len(c.types); t++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := map[string]string{}
		for _, o := range c.ops {
			if _, ok := depth[o.output]; ok {
				continue
			}
			ok := true
			for _, s := range o.inputs {
				if _, exists := depth[s]; !exists {
					ok = false
					break
				}
			}
			if ok && next[o.output] == "" {
				next[o.output] = o.id
			}
		}
		if len(next) == 0 {
			break
		}
		for k, v := range next {
			depth[k] = t
			witness[k] = v
		}
	}
	rows, unreachable := []any{}, []any{}
	for _, s := range c.types {
		if d, ok := depth[s]; ok {
			var op any
			if d > 0 {
				op = witness[s]
			}
			rows = append(rows, al.Inputs{"type": s, "round": int64(d), "operation": op})
		} else {
			unreachable = append(unreachable, s)
		}
	}
	return wave12Finish(ctx, al.Inputs{"reachable": rows, "unreachable": unreachable})
}
func s107Compositions(total, n int, visit func([]int) error) error {
	a := make([]int, n)
	var dfs func(int, int) error
	dfs = func(i, left int) error {
		if i == n {
			if left == 0 {
				return visit(a)
			}
			return nil
		}
		for j := 1; j <= left-(n-i-1); j++ {
			a[i] = j
			if e := dfs(i+1, left-j); e != nil {
				return e
			}
		}
		return nil
	}
	return dfs(0, total)
}

type s107Expr struct {
	cost int64
	tree any
	wire string
}

func s107Tree(ctx context.Context, in al.Inputs) (any, error) {
	if e := s107Start(ctx, in, 4); e != nil {
		return nil, e
	}
	src, e := s107Names(in["sources"], 12, true)
	if e != nil {
		return nil, e
	}
	target, e := s107Name(in["target"])
	if e != nil {
		return nil, e
	}
	n, e := s107Num(in["max_nodes"], 1, 16)
	if e != nil {
		return nil, e
	}
	c, e := s107CatalogParse(ctx, in["signatures"], append(append([]string{}, src...), target))
	if e != nil {
		return nil, e
	}
	dp := make([]map[string]s107Expr, n+1)
	for i := range dp {
		dp[i] = map[string]s107Expr{}
	}
	for _, t := range src {
		x := al.Inputs{"source": t}
		dp[1][t] = s107Expr{0, x, s107Wire(x)}
	}
	for size := 1; size <= n; size++ {
		for _, op := range c.ops {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			e = s107Compositions(size-1, len(op.inputs), func(parts []int) error {
				args := []any{}
				cost := op.cost
				for i, k := range parts {
					v, ok := dp[k][op.inputs[i]]
					if !ok {
						return nil
					}
					cost += v.cost
					args = append(args, v.tree)
				}
				tree := al.Inputs{"operation": op.id, "arguments": args}
				wire := s107Wire(tree)
				v, ok := dp[size][op.output]
				if !ok || cost < v.cost || cost == v.cost && wire < v.wire {
					dp[size][op.output] = s107Expr{cost, tree, wire}
				}
				return nil
			})
			if e != nil {
				return nil, e
			}
		}
	}
	best := s107Expr{}
	size := 0
	for i := 1; i <= n; i++ {
		v, ok := dp[i][target]
		if ok && (size == 0 || v.cost < best.cost) {
			best = v
			size = i
		}
	}
	if size == 0 {
		return wave12Finish(ctx, al.Inputs{"found": false, "cost": nil, "node_count": nil, "tree": nil})
	}
	return wave12Finish(ctx, al.Inputs{"found": true, "cost": best.cost, "node_count": int64(size), "tree": best.tree})
}
func s107Count(ctx context.Context, in al.Inputs) (any, error) {
	if e := s107Start(ctx, in, 4); e != nil {
		return nil, e
	}
	src, e := s107Names(in["sources"], 12, true)
	if e != nil {
		return nil, e
	}
	target, e := s107Name(in["target"])
	if e != nil {
		return nil, e
	}
	n, e := s107Num(in["max_nodes"], 1, 20)
	if e != nil {
		return nil, e
	}
	c, e := s107CatalogParse(ctx, in["signatures"], append(append([]string{}, src...), target))
	if e != nil {
		return nil, e
	}
	dp := make([][]*big.Int, n+1)
	for i := range dp {
		dp[i] = make([]*big.Int, len(c.types))
		for j := range dp[i] {
			dp[i][j] = new(big.Int)
		}
	}
	for _, s := range src {
		dp[1][c.index[s]].SetInt64(1)
	}
	for size := 1; size <= n; size++ {
		for _, op := range c.ops {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			e = s107Compositions(size-1, len(op.inputs), func(parts []int) error {
				v := big.NewInt(1)
				for i, j := range parts {
					v.Mul(v, dp[j][c.index[op.inputs[i]]])
				}
				a := dp[size][c.index[op.output]]
				a.Add(a, v)
				if a.BitLen() > 4096 {
					return al.Reject(al.Limit)
				}
				return nil
			})
			if e != nil {
				return nil, e
			}
		}
	}
	rows := []any{}
	for i := 1; i <= n; i++ {
		rows = append(rows, dp[i][c.index[target]].String())
	}
	return wave12Finish(ctx, al.Inputs{"counts": rows})
}

type s107Path struct {
	cost int64
	ids  []string
}

func s107Lex(a, b []string) bool {
	for i, x := range a {
		if x != b[i] {
			return x < b[i]
		}
	}
	return false
}
func s107Better(a, b s107Path) bool {
	return a.cost < b.cost || a.cost == b.cost && (len(a.ids) < len(b.ids) || len(a.ids) == len(b.ids) && s107Lex(a.ids, b.ids))
}
func s107Shared(ctx context.Context, in al.Inputs) (any, error) {
	if e := s107Start(ctx, in, 3); e != nil {
		return nil, e
	}
	src, e := s107Names(in["sources"], 12, true)
	if e != nil {
		return nil, e
	}
	targets, e := s107Names(in["targets"], 12, true)
	if e != nil {
		return nil, e
	}
	if len(targets) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	c, e := s107CatalogParse(ctx, in["signatures"], append(append([]string{}, src...), targets...))
	if e != nil {
		return nil, e
	}
	initial, goal := s107Mask(c, src), s107Mask(c, targets)
	dp := map[int]s107Path{initial: {0, []string{}}}
	var best s107Path
	chosen := -1
	for m := 0; m < 1<<len(c.types); m++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p, ok := dp[m]
		if !ok {
			continue
		}
		if m&goal == goal && (chosen < 0 || s107Better(p, best)) {
			chosen = m
			best = p
		}
		for _, o := range c.ops {
			bit := 1 << c.index[o.output]
			need := s107Mask(c, o.inputs)
			if m&bit != 0 || m&need != need {
				continue
			}
			q := s107Path{p.cost + o.cost, append(append([]string{}, p.ids...), o.id)}
			y := m | bit
			prior, ok := dp[y]
			if !ok || s107Better(q, prior) {
				dp[y] = q
			}
		}
	}
	if chosen < 0 {
		return wave12Finish(ctx, al.Inputs{"found": false, "cost": nil, "operations": nil, "available": nil})
	}
	available := []any{}
	for i, t := range c.types {
		if chosen&(1<<i) != 0 {
			available = append(available, t)
		}
	}
	return wave12Finish(ctx, al.Inputs{"found": true, "cost": best.cost, "operations": best.ids, "available": available})
}
func s107Sources(ctx context.Context, in al.Inputs) (any, error) {
	if e := s107Start(ctx, in, 4); e != nil {
		return nil, e
	}
	src, e := s107Names(in["sources"], 12, true)
	if e != nil {
		return nil, e
	}
	targets, e := s107Names(in["targets"], 12, true)
	if e != nil {
		return nil, e
	}
	if len(targets) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	raw, e := s107Arr(in["candidates"], 0, 12)
	if e != nil {
		return nil, e
	}
	prices := map[string]int64{}
	seen := map[string]bool{}
	for _, s := range src {
		seen[s] = true
	}
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		t, e := s107Name(r["type"])
		if e != nil {
			return nil, e
		}
		cost, e := s107Num(r["cost"], 0, 1000000)
		if e != nil {
			return nil, e
		}
		if seen[t] {
			return nil, al.Reject(al.Invalid)
		}
		seen[t] = true
		prices[t] = int64(cost)
	}
	cs := s107Keys(prices)
	extra := append(append(append([]string{}, src...), targets...), cs...)
	c, e := s107CatalogParse(ctx, in["signatures"], extra)
	if e != nil {
		return nil, e
	}
	initial, goal := s107Mask(c, src), s107Mask(c, targets)
	chosen := -1
	var best s107Path
	for mask := 0; mask < 1<<len(cs); mask++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m := initial
		p := s107Path{0, []string{}}
		for i, t := range cs {
			if mask&(1<<i) != 0 {
				m |= 1 << c.index[t]
				p.cost += prices[t]
				p.ids = append(p.ids, t)
			}
		}
		m = s107Close(c, m)
		if m&goal == goal && (chosen < 0 || s107Better(p, best)) {
			chosen = m
			best = p
		}
	}
	if chosen < 0 {
		return wave12Finish(ctx, al.Inputs{"found": false, "cost": nil, "additions": nil, "available": nil})
	}
	available := []any{}
	for i, t := range c.types {
		if chosen&(1<<i) != 0 {
			available = append(available, t)
		}
	}
	return wave12Finish(ctx, al.Inputs{"found": true, "cost": best.cost, "additions": best.ids, "available": available})
}

type s107Step struct {
	op   s107Signature
	args []int
}
type s107Plan struct {
	inputs, types []string
	steps         []s107Step
	outputs       []int
}

func s107PlanParse(ctx context.Context, sigs, v any) (s107Catalog, s107Plan, error) {
	var c s107Catalog
	var p s107Plan
	r, ok := v.(al.Inputs)
	if !ok || len(r) != 3 {
		return c, p, al.Reject(al.Invalid)
	}
	var e error
	p.inputs, e = s107Names(r["inputs"], 12, false)
	if e != nil {
		return c, p, e
	}
	p.types = append([]string{}, p.inputs...)
	c, e = s107CatalogParse(ctx, sigs, p.inputs)
	if e != nil {
		return c, p, e
	}
	raw, e := s107Arr(r["steps"], 1, 32)
	if e != nil {
		return c, p, e
	}
	for _, z := range raw {
		if ctx.Err() != nil {
			return c, p, al.Reject(al.Canceled)
		}
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 2 {
			return c, p, al.Reject(al.Invalid)
		}
		id, e := s107Name(r["operation"])
		if e != nil {
			return c, p, e
		}
		op, ok := c.byID[id]
		if !ok {
			return c, p, al.Reject(al.Invalid)
		}
		args, e := r80Ints(ctx, r["args"], len(op.inputs), len(op.inputs))
		if e != nil {
			return c, p, e
		}
		a := []int{}
		for i, x := range args {
			if x < 0 || x >= int64(len(p.types)) || p.types[x] != op.inputs[i] {
				return c, p, al.Reject(al.Invalid)
			}
			a = append(a, int(x))
		}
		p.steps = append(p.steps, s107Step{op, a})
		p.types = append(p.types, op.output)
	}
	vout, e := r80Ints(ctx, r["outputs"], 1, 44)
	if e != nil {
		return c, p, e
	}
	for _, x := range vout {
		if x < 0 || x >= int64(len(p.types)) {
			return c, p, al.Reject(al.Invalid)
		}
		// Outputs are positional and may intentionally alias the same node.
		p.outputs = append(p.outputs, int(x))
	}
	return c, p, nil
}
func s107Mutation(ctx context.Context, in al.Inputs) (any, error) {
	if e := s107Start(ctx, in, 3); e != nil {
		return nil, e
	}
	c, p, e := s107PlanParse(ctx, in["signatures"], in["plan"])
	if e != nil {
		return nil, e
	}
	k, e := s107Num(in["step"], 0, int64(len(p.steps)-1))
	if e != nil {
		return nil, e
	}
	old := p.steps[k]
	n := len(p.inputs) + k
	rows := []any{}
	for _, op := range c.ops {
		if op.output != old.op.output {
			continue
		}
		args := make([]int, len(op.inputs))
		var dfs func(int) error
		dfs = func(i int) error {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			if i == len(args) {
				if op.id == old.op.id && s107Wire(args) == s107Wire(old.args) {
					return nil
				}
				if len(rows) >= 256 {
					return al.Reject(al.Limit)
				}
				rows = append(rows, al.Inputs{"operation": op.id, "args": append([]int{}, args...), "cost_delta": op.cost - old.op.cost})
				return nil
			}
			for j := 0; j < n; j++ {
				if p.types[j] == op.inputs[i] {
					args[i] = j
					if e := dfs(i + 1); e != nil {
						return e
					}
				}
			}
			return nil
		}
		if e = dfs(0); e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, al.Inputs{"step": int64(k), "candidates": rows})
}
func s107Cut(ctx context.Context, in al.Inputs) (any, error) {
	if e := s107Start(ctx, in, 3); e != nil {
		return nil, e
	}
	_, p, e := s107PlanParse(ctx, in["signatures"], in["plan"])
	if e != nil {
		return nil, e
	}
	raw, e := r80Ints(ctx, in["selected"], 1, len(p.steps))
	if e != nil {
		return nil, e
	}
	sel := map[int]bool{}
	base := len(p.inputs)
	for _, i := range raw {
		if i < 0 || i >= int64(len(p.steps)) || sel[int(i)+base] {
			return nil, al.Reject(al.Invalid)
		}
		sel[int(i)+base] = true
	}
	type use struct{ step, port int }
	enter, leave := map[int][]use{}, map[int][]use{}
	output := map[int][]int{}
	outsideDep := map[int]bool{}
	reentry := false
	cost := int64(0)
	for i, s := range p.steps {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		id := i + base
		if sel[id] {
			cost += s.op.cost
		}
		for j, k := range s.args {
			if sel[id] && !sel[k] {
				enter[k] = append(enter[k], use{i, j})
				if outsideDep[k] {
					reentry = true
				}
			}
			if !sel[id] && sel[k] {
				leave[k] = append(leave[k], use{i, j})
				outsideDep[id] = true
			}
			if !sel[id] && outsideDep[k] {
				outsideDep[id] = true
			}
		}
	}
	for i, k := range p.outputs {
		if sel[k] {
			output[k] = append(output[k], i)
		}
	}
	ins, outs := []any{}, []any{}
	proof := func(a []use) []any {
		o := []any{}
		for _, u := range a {
			o = append(o, al.Inputs{"step": int64(u.step), "port": int64(u.port)})
		}
		return o
	}
	for k, t := range p.types {
		if a, ok := enter[k]; ok {
			ins = append(ins, al.Inputs{"node": int64(k), "type": t, "consumers": proof(a)})
		}
		a, ok := leave[k]
		b, z := output[k]
		if ok || z {
			if b == nil {
				b = []int{}
			}
			outs = append(outs, al.Inputs{"node": int64(k), "type": t, "consumers": proof(a), "output_positions": b})
		}
	}
	return wave12Finish(ctx, al.Inputs{"inputs": ins, "outputs": outs, "nonconvex_reentry": reentry, "selected_cost": cost})
}
func s107Share(ctx context.Context, in al.Inputs) (any, error) {
	if e := s107Start(ctx, in, 2); e != nil {
		return nil, e
	}
	_, p, e := s107PlanParse(ctx, in["signatures"], in["plan"])
	if e != nil {
		return nil, e
	}
	base := len(p.inputs)
	mapped := make([]int, len(p.types))
	for i := 0; i < base; i++ {
		mapped[i] = i
	}
	seen := map[string]int{}
	steps := []any{}
	before, after := int64(0), int64(0)
	for i, s := range p.steps {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		before += s.op.cost
		a := make([]int, len(s.args))
		for j, k := range s.args {
			a[j] = mapped[k]
		}
		x := al.Inputs{"operation": s.op.id, "args": a}
		key := s107Wire(x)
		id, ok := seen[key]
		if !ok {
			id = base + len(steps)
			seen[key] = id
			steps = append(steps, x)
			after += s.op.cost
		}
		mapped[base+i] = id
	}
	outputs := []int{}
	for _, k := range p.outputs {
		outputs = append(outputs, mapped[k])
	}
	return wave12Finish(ctx, al.Inputs{"inputs": p.inputs, "steps": steps, "outputs": outputs, "old_to_new": mapped, "before_cost": before, "after_cost": after})
}
func s107Portfolio(ctx context.Context, in al.Inputs) (any, error) {
	if e := s107Start(ctx, in, 3); e != nil {
		return nil, e
	}
	raw, e := s107Arr(in["candidates"], 1, 12)
	if e != nil {
		return nil, e
	}
	n := len(raw)
	count, e := s107Num(in["count"], 1, int64(n))
	if e != nil {
		return nil, e
	}
	dist, e := s107Num(in["minimum_distance"], 0, 64)
	if e != nil {
		return nil, e
	}
	type candidate struct {
		id     string
		ops    map[string]bool
		scores []int64
	}
	cs := []candidate{}
	seen := map[string]bool{}
	sc := 0
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := s107Name(r["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return nil, al.Reject(al.Invalid)
		}
		seen[id] = true
		ops, e := s107Names(r["operations"], 32, true)
		if e != nil {
			return nil, e
		}
		lo, hi := 1, 16
		if sc > 0 {
			lo, hi = sc, sc
		}
		scores, e := r80Ints(ctx, r["scores"], lo, hi)
		if e != nil {
			return nil, e
		}
		sc = len(scores)
		for _, x := range scores {
			if x < -1000000 || x > 1000000 {
				return nil, al.Reject(al.Limit)
			}
		}
		m := map[string]bool{}
		for _, o := range ops {
			m[o] = true
		}
		cs = append(cs, candidate{id, m, scores})
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i].id < cs[j].id })
	distance := func(a, b int) int {
		v := 0
		for x := range cs[a].ops {
			if !cs[b].ops[x] {
				v++
			}
		}
		for x := range cs[b].ops {
			if !cs[a].ops[x] {
				v++
			}
		}
		return v
	}
	var chosen []string
	var scores []int64
	worst, total := int64(0), int64(0)
	minimum := 0
	for mask := 1; mask < 1<<n; mask++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if bits.OnesCount(uint(mask)) != count {
			continue
		}
		ids := []int{}
		names := []string{}
		for i := range cs {
			if mask&(1<<i) != 0 {
				ids = append(ids, i)
				names = append(names, cs[i].id)
			}
		}
		ok := true
		md := 65
		for i, a := range ids {
			for _, b := range ids[i+1:] {
				d := distance(a, b)
				if d < md {
					md = d
				}
				if d < dist {
					ok = false
				}
			}
		}
		if !ok {
			continue
		}
		score := append([]int64{}, cs[ids[0]].scores...)
		for _, i := range ids[1:] {
			for j, v := range cs[i].scores {
				if v > score[j] {
					score[j] = v
				}
			}
		}
		w, t := score[0], int64(0)
		for _, v := range score {
			if v < w {
				w = v
			}
			t += v
		}
		if chosen == nil || w > worst || w == worst && (t > total || t == total && s107Lex(names, chosen)) {
			chosen = names
			scores = score
			worst = w
			total = t
			minimum = md
		}
	}
	if chosen == nil {
		return wave12Finish(ctx, al.Inputs{"found": false, "selected": nil, "scenario_best": nil, "worst_score": nil, "sum_score": nil, "minimum_pair_distance": nil})
	}
	var m any
	if count > 1 {
		m = int64(minimum)
	}
	return wave12Finish(ctx, al.Inputs{"found": true, "selected": chosen, "scenario_best": scores, "worst_score": worst, "sum_score": total, "minimum_pair_distance": m})
}

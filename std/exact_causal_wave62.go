package std

import (
	"context"
	"math/big"
	"math/bits"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerCausalWave62(r *al.Registry) error {
	graph := func(extra al.Ports) al.Ports {
		p := al.Ports{"node_count": al.Int, "arcs": al.Records}
		for k, v := range extra {
			p[k] = v
		}
		return p
	}
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "causal.audit_d_separation", Version: "1.0.0", Inputs: graph(al.Ports{"left": al.Array, "right": al.Array, "conditioned": al.Array}), Output: al.Object, Effect: al.Pure}, Apply: c62Dsep},
		{Descriptor: al.Spec{Name: "causal.enumerate_minimal_backdoor_sets", Version: "1.0.0", Inputs: graph(al.Ports{"exposure": al.Int, "outcome": al.Int, "candidates": al.Array}), Output: al.Object, Effect: al.Pure}, Apply: c62Backdoor},
		{Descriptor: al.Spec{Name: "causal.audit_frontdoor_criterion", Version: "1.0.0", Inputs: graph(al.Ports{"exposure": al.Int, "outcome": al.Int, "mediators": al.Array}), Output: al.Object, Effect: al.Pure}, Apply: c62Frontdoor},
		{Descriptor: al.Spec{Name: "causal.audit_dag_markov_equivalence", Version: "1.0.0", Inputs: graph(al.Ports{"other_arcs": al.Records}), Output: al.Object, Effect: al.Pure}, Apply: c62Equivalence},
		{Descriptor: al.Spec{Name: "causal.audit_graphical_instrument_criterion", Version: "1.0.0", Inputs: graph(al.Ports{"instrument": al.Int, "exposure": al.Int, "outcome": al.Int, "conditioned": al.Array}), Output: al.Object, Effect: al.Pure}, Apply: c62Instrument},
		{Descriptor: al.Spec{Name: "probability.binary_bayesian_dag_query_int", Version: "1.0.0", Inputs: graph(al.Ports{"tables": al.Array, "scale": al.Int, "evidence": al.Records, "query": al.Records, "intervention": al.Records}), Output: al.Object, Effect: al.Pure}, Apply: c62Bayes},
		{Descriptor: al.Spec{Name: "causal.binary_scm_counterfactual_int", Version: "1.0.0", Inputs: graph(al.Ports{"mechanisms": al.Array, "noise_weights": al.Array, "scale": al.Int, "evidence": al.Records, "query": al.Records, "intervention": al.Records}), Output: al.Object, Effect: al.Pure}, Apply: c62SCM},
		{Descriptor: al.Spec{Name: "metrics.audit_empirical_conditional_independence_int", Version: "1.0.0", Inputs: al.Ports{"cells": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: c62Empirical},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func c62Err(c al.Code) (any, error) { return nil, al.Reject(c) }

type c62Graph struct {
	n                 int
	parents, children []uint
	order             []int
}

func c62Bit(i int) uint { return uint(1) << i }
func c62All(n int) uint { return c62Bit(n) - 1 }
func c62GraphFrom(ctx context.Context, nv, av any) (c62Graph, error) {
	if ctx.Err() != nil {
		return c62Graph{}, al.Reject(al.Canceled)
	}
	n, ok := nv.(int64)
	a, ok2 := av.([]any)
	if !ok || !ok2 || n < 2 || n > 12 || len(a) > 66 {
		return c62Graph{}, al.Reject(al.Invalid)
	}
	g := c62Graph{n: int(n), parents: make([]uint, n), children: make([]uint, n)}
	for _, r := range a {
		v, e := inferenceRow(ctx, r, "from", "to")
		if e != nil {
			return c62Graph{}, e
		}
		x, y := v[0], v[1]
		if x < 0 || x >= n || y < 0 || y >= n || x == y || g.children[x]&c62Bit(int(y)) != 0 {
			return c62Graph{}, al.Reject(al.Invalid)
		}
		g.children[x] |= c62Bit(int(y))
		g.parents[y] |= c62Bit(int(x))
	}
	var used uint
	for len(g.order) < g.n {
		if ctx.Err() != nil {
			return c62Graph{}, al.Reject(al.Canceled)
		}
		k := -1
		for i := 0; i < g.n; i++ {
			if used&c62Bit(i) == 0 && g.parents[i]&^used == 0 {
				k = i
				break
			}
		}
		if k < 0 {
			return c62Graph{}, al.Reject(al.Invalid)
		}
		g.order = append(g.order, k)
		used |= c62Bit(k)
	}
	return g, nil
}
func c62GetGraph(ctx context.Context, in al.Inputs) (c62Graph, error) {
	return c62GraphFrom(ctx, in["node_count"], in["arcs"])
}
func c62Set(v any, n int, nonempty bool) (uint, bool) {
	a, ok := v.([]any)
	if !ok || len(a) > n || nonempty && len(a) == 0 {
		return 0, false
	}
	var m uint
	for _, r := range a {
		x, ok := r.(int64)
		if !ok || x < 0 || x >= int64(n) || m&c62Bit(int(x)) != 0 {
			return 0, false
		}
		m |= c62Bit(int(x))
	}
	return m, true
}
func c62Node(v any, n int) (uint, bool) {
	x, ok := v.(int64)
	if !ok || x < 0 || x >= int64(n) {
		return 0, false
	}
	return c62Bit(int(x)), true
}
func c62List(x uint) []any {
	out := []any{}
	for x != 0 {
		i := bits.TrailingZeros(x)
		out = append(out, int64(i))
		x &= x - 1
	}
	return out
}
func c62Reach(start, allowed uint, adj []uint) uint {
	seen := start & allowed
	for todo := seen; todo != 0; {
		i := bits.TrailingZeros(todo)
		todo &= todo - 1
		fresh := adj[i] & allowed &^ seen
		seen |= fresh
		todo |= fresh
	}
	return seen
}
func c62RemoveOutgoing(g c62Graph, mask uint) c62Graph {
	h := c62Graph{n: g.n, order: g.order, parents: append([]uint(nil), g.parents...), children: append([]uint(nil), g.children...)}
	for m := mask; m != 0; m &= m - 1 {
		i := bits.TrailingZeros(m)
		for cs := h.children[i]; cs != 0; cs &= cs - 1 {
			j := bits.TrailingZeros(cs)
			h.parents[j] &^= c62Bit(i)
		}
		h.children[i] = 0
	}
	return h
}

// Ancestral moralization is a d-separation decision, not a directed path witness.
func c62Separated(g c62Graph, l, r, z uint) bool {
	anc := c62Reach(l|r|z, c62All(g.n), g.parents)
	adj := make([]uint, g.n)
	for m := anc; m != 0; m &= m - 1 {
		i := bits.TrailingZeros(m)
		p := g.parents[i] & anc
		adj[i] |= p
		for q := p; q != 0; q &= q - 1 {
			j := bits.TrailingZeros(q)
			adj[j] |= c62Bit(i) | (p &^ c62Bit(j))
		}
	}
	return c62Reach(l, anc&^z, adj)&r == 0
}
func c62Dsep(ctx context.Context, in al.Inputs) (any, error) {
	g, e := c62GetGraph(ctx, in)
	if e != nil {
		return nil, e
	}
	l, a := c62Set(in["left"], g.n, true)
	r, b := c62Set(in["right"], g.n, true)
	z, c := c62Set(in["conditioned"], g.n, false)
	if !a || !b || !c || l&r != 0 || (l|r)&z != 0 {
		return c62Err(al.Invalid)
	}
	return inferenceFinish(ctx, al.Inputs{"separated": c62Separated(g, l, r, z)})
}
func c62XY(g c62Graph, in al.Inputs) (uint, uint, bool) {
	x, a := c62Node(in["exposure"], g.n)
	y, b := c62Node(in["outcome"], g.n)
	return x, y, a && b && x != y
}
func c62Backdoor(ctx context.Context, in al.Inputs) (any, error) {
	g, e := c62GetGraph(ctx, in)
	if e != nil {
		return nil, e
	}
	x, y, ok := c62XY(g, in)
	cand, c := c62Set(in["candidates"], g.n, false)
	if !ok || !c || cand&(x|y) != 0 {
		return c62Err(al.Invalid)
	}
	excluded := cand & c62Reach(x, c62All(g.n), g.children)
	cand &^= excluded
	h := c62RemoveOutgoing(g, x)
	chosen := []uint{}
	out := []any{}
	for k := 0; k <= g.n; k++ {
		for m := uint(0); m <= c62All(g.n); m++ {
			if ctx.Err() != nil {
				return c62Err(al.Canceled)
			}
			if m&^cand != 0 || bits.OnesCount(m) != k {
				continue
			}
			minimal := true
			for _, s := range chosen {
				if s&m == s {
					minimal = false
					break
				}
			}
			if minimal && c62Separated(h, x, y, m) {
				chosen = append(chosen, m)
				out = append(out, c62List(m))
			}
		}
	}
	return inferenceFinish(ctx, al.Inputs{"sets": out, "excluded_descendants": c62List(excluded)})
}
func c62Frontdoor(ctx context.Context, in al.Inputs) (any, error) {
	g, e := c62GetGraph(ctx, in)
	if e != nil {
		return nil, e
	}
	x, y, ok := c62XY(g, in)
	m, b := c62Set(in["mediators"], g.n, true)
	if !ok || !b || m&(x|y) != 0 {
		return c62Err(al.Invalid)
	}
	// Require actual directed exposure→outcome path, and each mediator strictly
	// on some such path; the blocking condition cannot be vacuous.
	desc := c62Reach(x, c62All(g.n), g.children)
	anc := c62Reach(y, c62All(g.n), g.parents)
	onPaths := desc&anc&y != 0 && m&^(desc&anc) == 0
	intercept := c62Reach(x, c62All(g.n)&^m, g.children)&y == 0
	xm := c62Separated(c62RemoveOutgoing(g, x), x, m, 0)
	my := c62Separated(c62RemoveOutgoing(g, m), m, y, x)
	return inferenceFinish(ctx, al.Inputs{"mediators_on_directed_paths": onPaths, "intercepts_all_directed_paths": intercept, "exposure_mediator_backdoor_blocked": xm, "mediator_outcome_backdoor_blocked_by_exposure": my, "criterion_met": onPaths && intercept && xm && my})
}
func c62Colliders(g c62Graph) map[[3]int]bool {
	out := map[[3]int]bool{}
	for k := 0; k < g.n; k++ {
		for i := 0; i < g.n; i++ {
			if g.parents[k]&c62Bit(i) == 0 {
				continue
			}
			for j := i + 1; j < g.n; j++ {
				if g.parents[k]&c62Bit(j) != 0 && (g.children[i]|g.parents[i])&c62Bit(j) == 0 {
					out[[3]int{i, k, j}] = true
				}
			}
		}
	}
	return out
}
func c62Equivalence(ctx context.Context, in al.Inputs) (any, error) {
	g, e := c62GetGraph(ctx, in)
	if e != nil {
		return nil, e
	}
	h, e := c62GraphFrom(ctx, in["node_count"], in["other_arcs"])
	if e != nil {
		return nil, e
	}
	same := true
	for i := 0; i < g.n; i++ {
		if g.parents[i]|g.children[i] != h.parents[i]|h.children[i] {
			same = false
		}
	}
	a, b := c62Colliders(g), c62Colliders(h)
	coll := len(a) == len(b)
	for k := range a {
		if !b[k] {
			coll = false
		}
	}
	return inferenceFinish(ctx, al.Inputs{"same_skeleton": same, "same_unshielded_colliders": coll, "equivalent": same && coll})
}
func c62Instrument(ctx context.Context, in al.Inputs) (any, error) {
	g, e := c62GetGraph(ctx, in)
	if e != nil {
		return nil, e
	}
	x, y, ok := c62XY(g, in)
	i, a := c62Node(in["instrument"], g.n)
	z, b := c62Set(in["conditioned"], g.n, false)
	if !ok || !a || !b || i&(x|y) != 0 || z&(x|y|i) != 0 {
		return c62Err(al.Invalid)
	}
	// Conservative sufficient DAG criterion: all conditioning nodes and the
	// instrument are non-descendants of exposure; relevance is only graphical.
	desc := c62Reach(x, c62All(g.n), g.children)
	pre := (i|z)&desc == 0
	relevance := !c62Separated(g, i, x, z)
	exclusion := c62Separated(c62RemoveOutgoing(g, x), i, y, z)
	return inferenceFinish(ctx, al.Inputs{"instrument_and_conditioning_nondescendants": pre, "graphically_connected_to_exposure": relevance, "outcome_separated_after_removing_exposure_outgoing": exclusion, "criterion_met": pre && relevance && exclusion})
}

type c62Assignment struct{ mask, ones uint }

func c62Assignments(ctx context.Context, v any, n int, nonempty bool) (c62Assignment, error) {
	a, ok := v.([]any)
	if !ok || len(a) > n || nonempty && len(a) == 0 {
		return c62Assignment{}, al.Reject(al.Invalid)
	}
	var z c62Assignment
	for _, r := range a {
		v, e := inferenceRow(ctx, r, "node", "value")
		if e != nil {
			return z, e
		}
		if v[0] < 0 || v[0] >= int64(n) || v[1] < 0 || v[1] > 1 {
			return z, al.Reject(al.Invalid)
		}
		b := c62Bit(int(v[0]))
		if z.mask&b != 0 {
			return z, al.Reject(al.Invalid)
		}
		z.mask |= b
		if v[1] == 1 {
			z.ones |= b
		}
	}
	return z, nil
}
func (a c62Assignment) matches(m uint) bool { return m&a.mask == a.ones }
func c62Index(m, parents uint) int {
	i, j := 0, 0
	for p := parents; p != 0; p &= p - 1 {
		if m&c62Bit(bits.TrailingZeros(p)) != 0 {
			i |= 1 << j
		}
		j++
	}
	return i
}
func c62Tables(ctx context.Context, v any, g c62Graph, scale int64, scm bool) ([][]int64, error) {
	a, ok := v.([]any)
	if !ok || len(a) != g.n {
		return nil, al.Reject(al.Invalid)
	}
	z := make([][]int64, g.n)
	for i, v := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k := bits.OnesCount(g.parents[i])
		if k > 6 {
			return nil, al.Reject(al.Limit)
		}
		size := 1 << k
		limit := scale
		if scm {
			size *= 2
			limit = 1
		}
		x, ok := v.([]any)
		if !ok || len(x) != size {
			return nil, al.Reject(al.Invalid)
		}
		z[i] = make([]int64, size)
		for j, q := range x {
			w, ok := q.(int64)
			if !ok || w < 0 || w > limit {
				return nil, al.Reject(al.Invalid)
			}
			z[i][j] = w
		}
	}
	return z, nil
}
func c62QueryInputs(ctx context.Context, g c62Graph, in al.Inputs) (int64, c62Assignment, c62Assignment, c62Assignment, error) {
	s, ok := in["scale"].(int64)
	if !ok || s <= 0 || s > 1000000 {
		return 0, c62Assignment{}, c62Assignment{}, c62Assignment{}, al.Reject(al.Invalid)
	}
	e, er := c62Assignments(ctx, in["evidence"], g.n, false)
	if er != nil {
		return 0, e, c62Assignment{}, c62Assignment{}, er
	}
	q, er := c62Assignments(ctx, in["query"], g.n, true)
	if er != nil {
		return 0, e, q, c62Assignment{}, er
	}
	a, er := c62Assignments(ctx, in["intervention"], g.n, false)
	return s, e, q, a, er
}
func c62Mass(ctx context.Context, n, d, total *big.Int) (any, error) {
	if d.Sign() == 0 {
		return c62Err(al.Invalid)
	}
	return inferenceFinish(ctx, al.Inputs{"evidence_probability": new(big.Rat).SetFrac(d, total).RatString(), "conditional_probability": new(big.Rat).SetFrac(n, d).RatString()})
}
func c62Bayes(ctx context.Context, in al.Inputs) (any, error) {
	g, e := c62GetGraph(ctx, in)
	if e != nil {
		return nil, e
	}
	s, ev, q, do, e := c62QueryInputs(ctx, g, in)
	if e != nil {
		return nil, e
	}
	t, e := c62Tables(ctx, in["tables"], g, s, false)
	if e != nil {
		return nil, e
	}
	num, den := new(big.Int), new(big.Int)
	total := new(big.Int).Exp(big.NewInt(s), big.NewInt(int64(g.n-bits.OnesCount(do.mask))), nil)
	for m := uint(0); m <= c62All(g.n); m++ {
		if ctx.Err() != nil {
			return c62Err(al.Canceled)
		}
		if !do.matches(m) || !ev.matches(m) {
			continue
		}
		w := big.NewInt(1)
		for i := 0; i < g.n; i++ {
			b := c62Bit(i)
			if do.mask&b != 0 {
				continue
			}
			p := t[i][c62Index(m, g.parents[i])]
			if m&b == 0 {
				p = s - p
			}
			w.Mul(w, big.NewInt(p))
		}
		den.Add(den, w)
		if q.matches(m) {
			num.Add(num, w)
		}
	}
	return c62Mass(ctx, num, den, total)
}
func c62Evaluate(g c62Graph, t [][]int64, noise uint, do c62Assignment) uint {
	var m uint
	for _, i := range g.order {
		b := c62Bit(i)
		if do.mask&b != 0 {
			m |= do.ones & b
			continue
		}
		k := c62Index(m, g.parents[i])
		if noise&b != 0 {
			k |= 1 << bits.OnesCount(g.parents[i])
		}
		if t[i][k] == 1 {
			m |= b
		}
	}
	return m
}
func c62SCM(ctx context.Context, in al.Inputs) (any, error) {
	g, e := c62GetGraph(ctx, in)
	if e != nil {
		return nil, e
	}
	s, ev, q, do, e := c62QueryInputs(ctx, g, in)
	if e != nil {
		return nil, e
	}
	t, e := c62Tables(ctx, in["mechanisms"], g, s, true)
	if e != nil {
		return nil, e
	}
	a, ok := in["noise_weights"].([]any)
	if !ok || len(a) != g.n {
		return c62Err(al.Invalid)
	}
	nw := make([]int64, g.n)
	for i, v := range a {
		n, ok := v.(int64)
		if !ok || n < 0 || n > s {
			return c62Err(al.Invalid)
		}
		nw[i] = n
	}
	num, den := new(big.Int), new(big.Int)
	total := new(big.Int).Exp(big.NewInt(s), big.NewInt(int64(g.n)), nil)
	for m := uint(0); m <= c62All(g.n); m++ {
		if ctx.Err() != nil {
			return c62Err(al.Canceled)
		}
		if !ev.matches(c62Evaluate(g, t, m, c62Assignment{})) {
			continue
		}
		w := big.NewInt(1)
		for i, p := range nw {
			if m&c62Bit(i) == 0 {
				p = s - p
			}
			w.Mul(w, big.NewInt(p))
		}
		den.Add(den, w)
		if q.matches(c62Evaluate(g, t, m, do)) {
			num.Add(num, w)
		}
	}
	return c62Mass(ctx, num, den, total)
}

type c62CellGroup struct {
	total  *big.Int
	xs, ys map[int64]*big.Int
	cells  map[[2]int64]*big.Int
}

func c62Inc[K comparable](m map[K]*big.Int, k K, n *big.Int) {
	if m[k] == nil {
		m[k] = new(big.Int)
	}
	m[k].Add(m[k], n)
}
func c62Sorted[K ~int64, V any](m map[K]V) []K {
	a := make([]K, 0, len(m))
	for k := range m {
		a = append(a, k)
	}
	sort.Slice(a, func(i, j int) bool { return a[i] < a[j] })
	return a
}
func c62Empirical(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["cells"], 1024)
	if e != nil {
		return nil, e
	}
	groups := map[int64]*c62CellGroup{}
	for _, r := range rows {
		v, e := inferenceRow(ctx, r, "stratum", "x", "y", "count")
		if e != nil {
			return nil, e
		}
		if v[3] <= 0 {
			return c62Err(al.Invalid)
		}
		g := groups[v[0]]
		if g == nil {
			g = &c62CellGroup{new(big.Int), map[int64]*big.Int{}, map[int64]*big.Int{}, map[[2]int64]*big.Int{}}
			groups[v[0]] = g
		}
		n := big.NewInt(v[3])
		g.total.Add(g.total, n)
		c62Inc(g.xs, v[1], n)
		c62Inc(g.ys, v[2], n)
		c62Inc(g.cells, [2]int64{v[1], v[2]}, n)
	}
	work := 0
	for _, g := range groups {
		work += len(g.xs) * len(g.ys)
		if work > 65536 {
			return c62Err(al.Limit)
		}
	}
	var witness any
	for _, z := range c62Sorted(groups) {
		g := groups[z]
		for _, x := range c62Sorted(g.xs) {
			for _, y := range c62Sorted(g.ys) {
				if ctx.Err() != nil {
					return c62Err(al.Canceled)
				}
				a := g.cells[[2]int64{x, y}]
				if a == nil {
					a = new(big.Int)
				}
				l := new(big.Int).Mul(a, g.total)
				r := new(big.Int).Mul(g.xs[x], g.ys[y])
				if witness == nil && l.Cmp(r) != 0 {
					witness = al.Inputs{"stratum": z, "x": x, "y": y, "joint_times_total": l.String(), "marginal_product": r.String()}
				}
			}
		}
	}
	return inferenceFinish(ctx, al.Inputs{"independent": witness == nil, "strata": int64(len(groups)), "first_witness": witness})
}

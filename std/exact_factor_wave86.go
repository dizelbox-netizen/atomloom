package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerFactorWave86(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "probability.factor_variable_elimination_int", Version: "1.0.0", Inputs: al.Ports{"domains": al.Array, "factors": al.Records, "evidence": al.Records, "eliminate": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: f86Eliminate},
		{Descriptor: al.Spec{Name: "probability.factor_min_fill_schedule_int", Version: "1.0.0", Inputs: al.Ports{"domains": al.Array, "scopes": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: f86Schedule},
		{Descriptor: al.Spec{Name: "probability.factor_top_k_map_int", Version: "1.0.0", Inputs: al.Ports{"domains": al.Array, "factors": al.Records, "evidence": al.Records, "count": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: f86MAP},
		{Descriptor: al.Spec{Name: "probability.factor_tree_sum_product_int", Version: "1.0.0", Inputs: al.Ports{"domains": al.Array, "factors": al.Records, "evidence": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: f86Tree},
		{Descriptor: al.Spec{Name: "probability.factor_loopy_belief_rounds_int", Version: "1.0.0", Inputs: al.Ports{"domains": al.Array, "factors": al.Records, "evidence": al.Records, "rounds": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: f86Loopy},
		{Descriptor: al.Spec{Name: "probability.factor_partition_cell_gradient_int", Version: "1.0.0", Inputs: al.Ports{"domains": al.Array, "factors": al.Records, "evidence": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: f86Gradient},
		{Descriptor: al.Spec{Name: "probability.independent_bernoulli_weighted_cnf_int", Version: "1.0.0", Inputs: al.Ports{"true_weights": al.Array, "scale": al.Int, "clauses": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: f86CNF},
		{Descriptor: al.Spec{Name: "probability.categorical_mixture_em_step_int", Version: "1.0.0", Inputs: al.Ports{"counts": al.Array, "component_weights": al.Array, "category_weights": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: f86EM},
		{Descriptor: al.Spec{Name: "probability.dempster_shafer_combine_int", Version: "1.0.0", Inputs: al.Ports{"frame_size": al.Int, "left": al.Records, "right": al.Records, "queries": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: f86DS},
		{Descriptor: al.Spec{Name: "probability.maximal_categorical_coupling_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: f86Coupling},
		{Descriptor: al.Spec{Name: "probability.independent_interval_prior_posterior_bounds_int", Version: "1.0.0", Inputs: al.Ports{"intervals": al.Records, "scale": al.Int, "likelihood": al.Array, "event": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: f86Credal},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}

type f86Factor struct {
	s []int
	w []*big.Rat
}
type f86Model struct {
	d      []int
	f      []f86Factor
	ev     []int
	states int
}

func f86Zeros(n int) []*big.Rat {
	z := make([]*big.Rat, n)
	for i := range z {
		z[i] = r80R(0)
	}
	return z
}
func f86Ones(n int) []*big.Rat {
	z := f86Zeros(n)
	for _, v := range z {
		v.SetInt64(1)
	}
	return z
}
func f86Sum(z []*big.Rat) *big.Rat {
	s := r80R(0)
	for _, v := range z {
		s.Add(s, v)
	}
	return s
}
func f86Safe(ctx context.Context, z []*big.Rat) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	for _, v := range z {
		if v.Num().BitLen() > 8192 || v.Denom().BitLen() > 8192 {
			return al.Reject(al.Limit)
		}
	}
	return nil
}
func f86Norm(ctx context.Context, z []*big.Rat) ([]*big.Rat, error) {
	s := f86Sum(z)
	if s.Sign() <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	out := []*big.Rat{}
	for _, v := range z {
		out = append(out, r80Div(v, s))
	}
	if e := f86Safe(ctx, out); e != nil {
		return nil, e
	}
	return out, nil
}
func f86Nonnegative(z []int64) bool {
	for _, v := range z {
		if v < 0 {
			return false
		}
	}
	return true
}
func f86Domains(ctx context.Context, v any) ([]int, int, error) {
	x, e := r80Ints(ctx, v, 1, 8)
	if e != nil {
		return nil, 0, e
	}
	d := []int{}
	n := 1
	for _, v := range x {
		if v < 2 || v > 4 {
			return nil, 0, al.Reject(al.Invalid)
		}
		n *= int(v)
		if n > 4096 {
			return nil, 0, al.Reject(al.Limit)
		}
		d = append(d, int(v))
	}
	return d, n, nil
}
func f86Scope(ctx context.Context, v any, n int, empty bool) ([]int, error) {
	min := 1
	if empty {
		min = 0
	}
	x, e := r80Ints(ctx, v, min, n)
	if e != nil {
		return nil, e
	}
	s := []int{}
	seen := map[int64]bool{}
	for _, v := range x {
		if v < 0 || v >= int64(n) || seen[v] {
			return nil, al.Reject(al.Invalid)
		}
		seen[v] = true
		s = append(s, int(v))
	}
	return s, nil
}
func f86Size(d, s []int) int {
	n := 1
	for _, i := range s {
		n *= d[i]
	}
	return n
}
func f86Index(d, s, a []int) int {
	n := 0
	for _, i := range s {
		n = n*d[i] + a[i]
	}
	return n
}
func f86Assign(d, s []int, k int) []int {
	a := make([]int, len(d))
	for j := len(s) - 1; j >= 0; j-- {
		v := s[j]
		a[v] = k % d[v]
		k /= d[v]
	}
	return a
}
func f86All(n int) []int {
	z := []int{}
	for i := 0; i < n; i++ {
		z = append(z, i)
	}
	return z
}
func f86Contains(s []int, v int) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
func f86ModelRead(ctx context.Context, in al.Inputs) (f86Model, error) {
	d, n, e := f86Domains(ctx, in["domains"])
	if e != nil {
		return f86Model{}, e
	}
	a, e := inferenceArray(ctx, in["factors"], 16)
	if e != nil {
		return f86Model{}, e
	}
	m := f86Model{d: d, states: n, ev: make([]int, len(d))}
	for i := range m.ev {
		m.ev[i] = -1
	}
	cells := 0
	for _, raw := range a {
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return m, al.Reject(al.Invalid)
		}
		s, e := f86Scope(ctx, r["scope"], len(d), true)
		if e != nil {
			return m, e
		}
		size := f86Size(d, s)
		w, e := r80Ints(ctx, r["weights"], size, size)
		if e != nil {
			return m, e
		}
		if !f86Nonnegative(w) {
			return m, al.Reject(al.Invalid)
		}
		cells += size
		if cells > 16384 {
			return m, al.Reject(al.Limit)
		}
		m.f = append(m.f, f86Factor{s: s, w: s82Rats(w)})
	}
	ev, ok := in["evidence"].([]any)
	if !ok || len(ev) > len(d) {
		return m, al.Reject(al.Invalid)
	}
	for _, r := range ev {
		x, e := inferenceRow(ctx, r, "variable", "value")
		if e != nil {
			return m, e
		}
		i, v := x[0], x[1]
		if i < 0 || i >= int64(len(d)) || v < 0 || v >= int64(d[i]) || m.ev[i] >= 0 {
			return m, al.Reject(al.Invalid)
		}
		m.ev[i] = int(v)
	}
	return m, nil
}
func f86Matches(m f86Model, a []int) bool {
	for i, v := range m.ev {
		if v >= 0 && a[i] != v {
			return false
		}
	}
	return true
}
func f86Weight(m f86Model, a []int) *big.Rat {
	s := r80R(1)
	for _, f := range m.f {
		s.Mul(s, f.w[f86Index(m.d, f.s, a)])
	}
	return s
}
func f86Product(ctx context.Context, d []int, fs []f86Factor, scope []int) (f86Factor, error) {
	z := f86Factor{s: scope, w: f86Zeros(f86Size(d, scope))}
	for i := range z.w {
		if i%64 == 0 && ctx.Err() != nil {
			return z, al.Reject(al.Canceled)
		}
		a := f86Assign(d, scope, i)
		z.w[i].SetInt64(1)
		for _, f := range fs {
			z.w[i].Mul(z.w[i], f.w[f86Index(d, f.s, a)])
		}
	}
	return z, f86Safe(ctx, z.w)
}
func f86Union(fs []f86Factor) []int {
	set := map[int]bool{}
	for _, f := range fs {
		for _, i := range f.s {
			set[i] = true
		}
	}
	s := []int{}
	for i := range set {
		s = append(s, i)
	}
	sort.Ints(s)
	return s
}
func f86Eliminate(ctx context.Context, in al.Inputs) (any, error) {
	m, e := f86ModelRead(ctx, in)
	if e != nil {
		return nil, e
	}
	order, e := f86Scope(ctx, in["eliminate"], len(m.d), true)
	if e != nil {
		return nil, e
	}
	fs := append([]f86Factor(nil), m.f...)
	// Unary unit factors preserve isolated variables and explicit evidence.
	for i, v := range m.ev {
		w := f86Ones(m.d[i])
		if v >= 0 {
			for j := range w {
				if j != v {
					w[j].SetInt64(0)
				}
			}
		}
		fs = append(fs, f86Factor{s: []int{i}, w: w})
	}
	for _, v := range order {
		selected, rest := []f86Factor{}, []f86Factor{}
		for _, f := range fs {
			if f86Contains(f.s, v) {
				selected = append(selected, f)
			} else {
				rest = append(rest, f)
			}
		}
		scope := f86Union(selected)
		prod, e := f86Product(ctx, m.d, selected, scope)
		if e != nil {
			return nil, e
		}
		next := []int{}
		for _, i := range scope {
			if i != v {
				next = append(next, i)
			}
		}
		sum := f86Zeros(f86Size(m.d, next))
		for i, w := range prod.w {
			a := f86Assign(m.d, scope, i)
			sum[f86Index(m.d, next, a)].Add(sum[f86Index(m.d, next, a)], w)
		}
		fs = append(rest, f86Factor{s: next, w: sum})
	}
	retained := f86Union(fs)
	prod, e := f86Product(ctx, m.d, fs, retained)
	if e != nil {
		return nil, e
	}
	z := f86Sum(prod.w)
	norm, e := f86Norm(ctx, prod.w)
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, map[string]any{"retained": r80Ord(retained), "partition": z.RatString(), "probabilities": r80Wire(norm)})
}
func f86Schedule(ctx context.Context, in al.Inputs) (any, error) {
	d, _, e := f86Domains(ctx, in["domains"])
	if e != nil {
		return nil, e
	}
	raw, e := inferenceArray(ctx, in["scopes"], 16)
	if e != nil {
		return nil, e
	}
	n := len(d)
	g := make([][]bool, n)
	for i := range g {
		g[i] = make([]bool, n)
	}
	for _, v := range raw {
		s, e := f86Scope(ctx, v, n, true)
		if e != nil {
			return nil, e
		}
		for _, i := range s {
			for _, j := range s {
				if i != j {
					g[i][j] = true
				}
			}
		}
	}
	alive := make([]bool, n)
	for i := range alive {
		alive[i] = true
	}
	out := []any{}
	peak := 1
	for t := 0; t < n; t++ {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		best, fill := -1, 1000
		var neigh []int
		for i := 0; i < n; i++ {
			if !alive[i] {
				continue
			}
			s := []int{}
			for j := 0; j < n; j++ {
				if alive[j] && g[i][j] {
					s = append(s, j)
				}
			}
			f := 0
			for j, u := range s {
				for _, v := range s[j+1:] {
					if !g[u][v] {
						f++
					}
				}
			}
			if f < fill {
				fill, best, neigh = f, i, s
			}
		}
		cells := d[best] * f86Size(d, neigh)
		if cells > peak {
			peak = cells
		}
		for _, i := range neigh {
			for _, j := range neigh {
				if i != j {
					g[i][j] = true
				}
			}
		}
		alive[best] = false
		out = append(out, map[string]any{"variable": int64(best), "neighbors": r80Ord(neigh), "fill_edges": int64(fill), "clique_cells": int64(cells)})
	}
	return wave12Finish(ctx, map[string]any{"schedule": out, "peak_cells": int64(peak)})
}
func f86MAP(ctx context.Context, in al.Inputs) (any, error) {
	m, e := f86ModelRead(ctx, in)
	if e != nil {
		return nil, e
	}
	k, ok := s82Int(in, "count")
	if !ok || k < 1 {
		return r80Err(al.Invalid)
	}
	if k > 64 {
		return r80Err(al.Limit)
	}
	type row struct {
		index int
		w     *big.Rat
	}
	rows := []row{}
	z := r80R(0)
	scope := f86All(len(m.d))
	for i := 0; i < m.states; i++ {
		if i%64 == 0 && ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		a := f86Assign(m.d, scope, i)
		if !f86Matches(m, a) {
			continue
		}
		w := f86Weight(m, a)
		if w.Sign() > 0 {
			rows = append(rows, row{i, w})
			z.Add(z, w)
		}
	}
	if z.Sign() == 0 {
		return r80Err(al.Invalid)
	}
	sort.Slice(rows, func(i, j int) bool {
		cmp := rows[i].w.Cmp(rows[j].w)
		if cmp != 0 {
			return cmp > 0
		}
		return rows[i].index < rows[j].index
	})
	out := []any{}
	for i, r := range rows {
		if int64(i) >= k {
			break
		}
		out = append(out, map[string]any{"assignment": r80Ord(f86Assign(m.d, scope, r.index)), "probability": r80Div(r.w, z).RatString()})
	}
	return wave12Finish(ctx, map[string]any{"partition": z.RatString(), "positive_assignments": int64(len(rows)), "assignments": out})
}

type f86Edge struct{ v, f int }
type f86Messages struct{ vf, fv map[f86Edge][]*big.Rat }

func f86Edges(m f86Model) ([]f86Edge, [][]int) {
	edges := []f86Edge{}
	neighbors := make([][]int, len(m.d))
	for i, f := range m.f {
		for _, v := range f.s {
			edges = append(edges, f86Edge{v, i})
			neighbors[v] = append(neighbors[v], i)
		}
	}
	return edges, neighbors
}
func f86Variable(m f86Model, neighbors [][]int, v, except int, fetch func(f86Edge) ([]*big.Rat, error)) ([]*big.Rat, error) {
	z := f86Ones(m.d[v])
	if m.ev[v] >= 0 {
		for i := range z {
			if i != m.ev[v] {
				z[i].SetInt64(0)
			}
		}
	}
	for _, f := range neighbors[v] {
		if f == except {
			continue
		}
		w, e := fetch(f86Edge{v, f})
		if e != nil {
			return nil, e
		}
		for i := range z {
			z[i].Mul(z[i], w[i])
		}
	}
	return z, nil
}
func f86FactorMessage(ctx context.Context, m f86Model, v, f int, fetch func(f86Edge) ([]*big.Rat, error)) ([]*big.Rat, error) {
	factor := m.f[f]
	incoming := map[int][]*big.Rat{}
	for _, u := range factor.s {
		if u != v {
			w, e := fetch(f86Edge{u, f})
			if e != nil {
				return nil, e
			}
			incoming[u] = w
		}
	}
	z := f86Zeros(m.d[v])
	for i, w := range factor.w {
		if i%64 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a := f86Assign(m.d, factor.s, i)
		p := new(big.Rat).Set(w)
		for _, u := range factor.s {
			if u != v {
				p.Mul(p, incoming[u][a[u]])
			}
		}
		z[a[v]].Add(z[a[v]], p)
	}
	return z, nil
}
func f86MessageOutput(ctx context.Context, m f86Model, edges []f86Edge, neighbors [][]int, msg f86Messages, partition *big.Rat) (any, error) {
	rows := []any{}
	for _, edge := range edges {
		a, e := f86Norm(ctx, msg.vf[edge])
		if e != nil {
			return nil, e
		}
		b, e := f86Norm(ctx, msg.fv[edge])
		if e != nil {
			return nil, e
		}
		rows = append(rows, map[string]any{"variable": int64(edge.v), "factor": int64(edge.f), "variable_to_factor": r80Wire(a), "factor_to_variable": r80Wire(b)})
	}
	beliefs := []any{}
	for v := range m.d {
		z, e := f86Variable(m, neighbors, v, -1, func(e f86Edge) ([]*big.Rat, error) { return msg.fv[e], nil })
		if e != nil {
			return nil, e
		}
		z, e = f86Norm(ctx, z)
		if e != nil {
			return nil, e
		}
		beliefs = append(beliefs, r80Wire(z))
	}
	out := map[string]any{"messages": rows, "beliefs": beliefs}
	if partition != nil {
		out["partition"] = partition.RatString()
	}
	return wave12Finish(ctx, out)
}
func f86Tree(ctx context.Context, in al.Inputs) (any, error) {
	m, e := f86ModelRead(ctx, in)
	if e != nil {
		return nil, e
	}
	edges, neigh := f86Edges(m)
	n := len(m.d) + len(m.f)
	if len(edges) != n-1 {
		return r80Err(al.Invalid)
	}
	g := make([][]int, n)
	for _, e := range edges {
		u, v := e.v, len(m.d)+e.f
		g[u] = append(g[u], v)
		g[v] = append(g[v], u)
	}
	seen := map[int]bool{0: true}
	q := []int{0}
	for len(q) > 0 {
		v := q[0]
		q = q[1:]
		for _, u := range g[v] {
			if !seen[u] {
				seen[u] = true
				q = append(q, u)
			}
		}
	}
	if len(seen) != n {
		return r80Err(al.Invalid)
	}
	msg := f86Messages{vf: map[f86Edge][]*big.Rat{}, fv: map[f86Edge][]*big.Rat{}}
	var vf, fv func(f86Edge) ([]*big.Rat, error)
	vf = func(edge f86Edge) ([]*big.Rat, error) {
		if v, ok := msg.vf[edge]; ok {
			return v, nil
		}
		z, e := f86Variable(m, neigh, edge.v, edge.f, fv)
		if e != nil {
			return nil, e
		}
		if e = f86Safe(ctx, z); e != nil {
			return nil, e
		}
		msg.vf[edge] = z
		return z, nil
	}
	fv = func(edge f86Edge) ([]*big.Rat, error) {
		if v, ok := msg.fv[edge]; ok {
			return v, nil
		}
		z, e := f86FactorMessage(ctx, m, edge.v, edge.f, vf)
		if e != nil {
			return nil, e
		}
		if e = f86Safe(ctx, z); e != nil {
			return nil, e
		}
		msg.fv[edge] = z
		return z, nil
	}
	for _, edge := range edges {
		if _, e := vf(edge); e != nil {
			return nil, e
		}
		if _, e := fv(edge); e != nil {
			return nil, e
		}
	}
	z, e := f86Variable(m, neigh, 0, -1, fv)
	if e != nil {
		return nil, e
	}
	return f86MessageOutput(ctx, m, edges, neigh, msg, f86Sum(z))
}
func f86Loopy(ctx context.Context, in al.Inputs) (any, error) {
	m, e := f86ModelRead(ctx, in)
	if e != nil {
		return nil, e
	}
	k, ok := s82Int(in, "rounds")
	if !ok || k < 1 {
		return r80Err(al.Invalid)
	}
	if k > 4 {
		return r80Err(al.Limit)
	}
	edges, neigh := f86Edges(m)
	for _, f := range m.f {
		if len(f.s) == 0 {
			return r80Err(al.Invalid)
		}
	}
	msg := f86Messages{vf: map[f86Edge][]*big.Rat{}, fv: map[f86Edge][]*big.Rat{}}
	for _, edge := range edges {
		z, e := f86Norm(ctx, f86Ones(m.d[edge.v]))
		if e != nil {
			return nil, e
		}
		msg.vf[edge], msg.fv[edge] = z, z
	}
	for t := int64(0); t < k; t++ {
		next := f86Messages{vf: map[f86Edge][]*big.Rat{}, fv: map[f86Edge][]*big.Rat{}}
		for _, edge := range edges {
			a, e := f86Variable(m, neigh, edge.v, edge.f, func(e f86Edge) ([]*big.Rat, error) { return msg.fv[e], nil })
			if e != nil {
				return nil, e
			}
			b, e := f86FactorMessage(ctx, m, edge.v, edge.f, func(e f86Edge) ([]*big.Rat, error) { return msg.vf[e], nil })
			if e != nil {
				return nil, e
			}
			next.vf[edge], e = f86Norm(ctx, a)
			if e != nil {
				return nil, e
			}
			next.fv[edge], e = f86Norm(ctx, b)
			if e != nil {
				return nil, e
			}
		}
		msg = next
	}
	return f86MessageOutput(ctx, m, edges, neigh, msg, nil)
}
func f86Gradient(ctx context.Context, in al.Inputs) (any, error) {
	m, e := f86ModelRead(ctx, in)
	if e != nil {
		return nil, e
	}
	z := r80R(0)
	grad := [][]*big.Rat{}
	for _, f := range m.f {
		grad = append(grad, f86Zeros(len(f.w)))
	}
	scope := f86All(len(m.d))
	for i := 0; i < m.states; i++ {
		if i%64 == 0 && ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		a := f86Assign(m.d, scope, i)
		if !f86Matches(m, a) {
			continue
		}
		idx := []int{}
		prefix := []*big.Rat{r80R(1)}
		for _, f := range m.f {
			j := f86Index(m.d, f.s, a)
			idx = append(idx, j)
			prefix = append(prefix, r80Mul(prefix[len(prefix)-1], f.w[j]))
		}
		z.Add(z, prefix[len(m.f)])
		suffix := r80R(1)
		for j := len(m.f) - 1; j >= 0; j-- {
			grad[j][idx[j]].Add(grad[j][idx[j]], r80Mul(prefix[j], suffix))
			suffix.Mul(suffix, m.f[j].w[idx[j]])
		}
	}
	out := []any{}
	for _, g := range grad {
		out = append(out, r80Wire(g))
	}
	return wave12Finish(ctx, map[string]any{"partition": z.RatString(), "cell_gradients": out})
}
func f86CNF(ctx context.Context, in al.Inputs) (any, error) {
	w, e := r80Ints(ctx, in["true_weights"], 1, 12)
	if e != nil {
		return nil, e
	}
	scale, ok := s82Int(in, "scale")
	if !ok || scale < 1 {
		return r80Err(al.Invalid)
	}
	for _, v := range w {
		if v < 0 || v > scale {
			return r80Err(al.Invalid)
		}
	}
	raw, ok := in["clauses"].([]any)
	if !ok {
		return r80Err(al.Invalid)
	}
	if len(raw) > 32 {
		return r80Err(al.Limit)
	}
	clauses := [][]int64{}
	for _, r := range raw {
		c, e := r80Ints(ctx, r, 0, 24)
		if e != nil {
			return nil, e
		}
		for _, v := range c {
			if v == 0 || v > int64(len(w)) || v < -int64(len(w)) {
				return r80Err(al.Invalid)
			}
		}
		clauses = append(clauses, c)
	}
	z := r80R(0)
	marg := f86Zeros(len(w))
	den := new(big.Int).Exp(r80I(scale), r80I(int64(len(w))), nil)
	for mask := 0; mask < 1<<len(w); mask++ {
		if mask%64 == 0 && ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		sat := true
		for _, c := range clauses {
			yes := false
			for _, v := range c {
				j := v
				if j < 0 {
					j = -j
				}
				bit := mask&(1<<(j-1)) != 0
				if bit == (v > 0) {
					yes = true
					break
				}
			}
			if !yes {
				sat = false
				break
			}
		}
		if !sat {
			continue
		}
		p := big.NewInt(1)
		for j, v := range w {
			if mask&(1<<j) == 0 {
				v = scale - v
			}
			p.Mul(p, r80I(v))
		}
		mass := new(big.Rat).SetFrac(p, den)
		z.Add(z, mass)
		for j := range w {
			if mask&(1<<j) != 0 {
				marg[j].Add(marg[j], mass)
			}
		}
	}
	var cond any
	if z.Sign() > 0 {
		p, e := f86NormEach(ctx, marg, z)
		if e != nil {
			return nil, e
		}
		cond = r80Wire(p)
	}
	return wave12Finish(ctx, map[string]any{"satisfaction_probability": z.RatString(), "conditional_true_probabilities": cond})
}
func f86NormEach(ctx context.Context, w []*big.Rat, z *big.Rat) ([]*big.Rat, error) {
	a := []*big.Rat{}
	for _, v := range w {
		a = append(a, r80Div(v, z))
	}
	return a, f86Safe(ctx, a)
}
func f86EM(ctx context.Context, in al.Inputs) (any, error) {
	counts, e := r80Ints(ctx, in["counts"], 2, 8)
	if e != nil {
		return nil, e
	}
	weights, e := r80Ints(ctx, in["component_weights"], 1, 6)
	if e != nil {
		return nil, e
	}
	cats, e := s82Rows(ctx, in["category_weights"], 1, 6, len(counts), len(counts), true)
	if e != nil {
		return nil, e
	}
	if len(weights) != len(cats) || !s82Positive(weights) || !f86Nonnegative(counts) {
		return r80Err(al.Invalid)
	}
	total := s82Sum(counts)
	if total.Sign() == 0 {
		return r80Err(al.Invalid)
	}
	if total.Cmp(r80R(256)) > 0 {
		return r80Err(al.Limit)
	}
	prior, e := f86Norm(ctx, s82Rats(weights))
	if e != nil {
		return nil, e
	}
	probs := [][]*big.Rat{}
	for _, r := range cats {
		if !f86Nonnegative(r) {
			return r80Err(al.Invalid)
		}
		z, e := f86Norm(ctx, s82Rats(r))
		if e != nil {
			return nil, e
		}
		probs = append(probs, z)
	}
	joint := [][]*big.Rat{}
	for i := range prior {
		joint = append(joint, f86Zeros(len(counts)))
		for j := range counts {
			joint[i][j] = r80Mul(prior[i], probs[i][j])
		}
	}
	resp := []any{}
	expected := [][]*big.Rat{}
	for range prior {
		expected = append(expected, f86Zeros(len(counts)))
	}
	old := r80R(1)
	for j, c := range counts {
		v := []*big.Rat{}
		for i := range prior {
			v = append(v, joint[i][j])
		}
		s := f86Sum(v)
		if s.Sign() == 0 {
			if c > 0 {
				return r80Err(al.Invalid)
			}
			resp = append(resp, nil)
			continue
		}
		post, e := f86Norm(ctx, v)
		if e != nil {
			return nil, e
		}
		resp = append(resp, r80Wire(post))
		for i := range prior {
			expected[i][j] = r80Mul(r80R(c), post[i])
		}
		for t := int64(0); t < c; t++ {
			old.Mul(old, s)
		}
	}
	updatedPrior := []*big.Rat{}
	updatedCat := [][]*big.Rat{}
	for _, r := range expected {
		s := f86Sum(r)
		if s.Sign() == 0 {
			return r80Err(al.Invalid)
		}
		updatedPrior = append(updatedPrior, r80Div(s, total))
		q, e := f86Norm(ctx, r)
		if e != nil {
			return nil, e
		}
		updatedCat = append(updatedCat, q)
	}
	newL := r80R(1)
	for j, c := range counts {
		s := r80R(0)
		for i, p := range updatedPrior {
			s.Add(s, r80Mul(p, updatedCat[i][j]))
		}
		for t := int64(0); t < c; t++ {
			newL.Mul(newL, s)
		}
	}
	if e = f86Safe(ctx, []*big.Rat{old, newL}); e != nil {
		return nil, e
	}
	out := []any{}
	for _, r := range updatedCat {
		out = append(out, r80Wire(r))
	}
	return wave12Finish(ctx, map[string]any{"responsibilities_by_category": resp, "component_probabilities": r80Wire(updatedPrior), "category_probabilities": out, "old_ordered_likelihood": old.RatString(), "new_ordered_likelihood": newL.RatString()})
}
func f86Mass(ctx context.Context, v any, n int) ([]*big.Rat, error) {
	rows, e := r80Pairs(ctx, v, 1, 64, "mask", "weight")
	if e != nil {
		return nil, e
	}
	z := f86Zeros(n)
	seen := map[int64]bool{}
	for _, r := range rows {
		if r[0] < 1 || r[0] >= int64(n) || r[1] <= 0 || seen[r[0]] {
			return nil, al.Reject(al.Invalid)
		}
		seen[r[0]] = true
		z[r[0]].SetInt64(r[1])
	}
	return f86Norm(ctx, z)
}
func f86DS(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return r80Err(al.Canceled)
	}
	n, ok := s82Int(in, "frame_size")
	if !ok || n < 1 || n > 8 {
		return r80Err(al.Invalid)
	}
	N := 1 << n
	a, e := f86Mass(ctx, in["left"], N)
	if e != nil {
		return nil, e
	}
	b, e := f86Mass(ctx, in["right"], N)
	if e != nil {
		return nil, e
	}
	queries, e := r80Ints(ctx, in["queries"], 1, 64)
	if e != nil {
		return nil, e
	}
	z := f86Zeros(N)
	for i, u := range a {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		if u.Sign() == 0 {
			continue
		}
		for j, v := range b {
			if v.Sign() != 0 {
				z[i&j].Add(z[i&j], r80Mul(u, v))
			}
		}
	}
	conflict := new(big.Rat).Set(z[0])
	z[0].SetInt64(0)
	z, e = f86Norm(ctx, z)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for i, v := range z {
		if v.Sign() > 0 {
			out = append(out, map[string]any{"mask": int64(i), "mass": v.RatString()})
		}
	}
	qout := []any{}
	for _, q := range queries {
		if q < 0 || q >= int64(N) {
			return r80Err(al.Invalid)
		}
		bel, pl := r80R(0), r80R(0)
		for i, v := range z {
			if i&int(q) == i {
				bel.Add(bel, v)
			}
			if i&int(q) != 0 {
				pl.Add(pl, v)
			}
		}
		qout = append(qout, map[string]any{"mask": q, "belief": bel.RatString(), "plausibility": pl.RatString()})
	}
	return wave12Finish(ctx, map[string]any{"conflict": conflict.RatString(), "combined": out, "queries": qout})
}
func f86Coupling(ctx context.Context, in al.Inputs) (any, error) {
	a, e := r80Ints(ctx, in["left"], 1, 64)
	if e != nil {
		return nil, e
	}
	b, e := r80Ints(ctx, in["right"], len(a), len(a))
	if e != nil {
		return nil, e
	}
	if !f86Nonnegative(a) || !f86Nonnegative(b) {
		return r80Err(al.Invalid)
	}
	p, e := f86Norm(ctx, s82Rats(a))
	if e != nil {
		return nil, e
	}
	q, e := f86Norm(ctx, s82Rats(b))
	if e != nil {
		return nil, e
	}
	n := len(p)
	z := m84New(n, n)
	shared := r80R(0)
	left, right := []*big.Rat{}, []*big.Rat{}
	for i, v := range p {
		u := v
		if q[i].Cmp(v) < 0 {
			u = q[i]
		}
		z[i][i].Set(u)
		shared.Add(shared, u)
		left = append(left, r80Sub(v, u))
		right = append(right, r80Sub(q[i], u))
	}
	tv := r80Sub(r80R(1), shared)
	if tv.Sign() > 0 {
		for i := range z {
			for j := range z[i] {
				z[i][j].Add(z[i][j], r80Div(r80Mul(left[i], right[j]), tv))
			}
		}
	}
	return wave12Finish(ctx, map[string]any{"joint": m84Wire(z), "equality_probability": shared.RatString(), "total_variation": tv.RatString()})
}
func f86Credal(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := r80Pairs(ctx, in["intervals"], 1, 8, "lower", "upper")
	if e != nil {
		return nil, e
	}
	scale, ok := s82Int(in, "scale")
	if !ok || scale < 1 {
		return r80Err(al.Invalid)
	}
	for _, r := range rows {
		if r[0] < 0 || r[1] < r[0] || r[1] > scale {
			return r80Err(al.Invalid)
		}
	}
	N := 1 << len(rows)
	w, e := r80Ints(ctx, in["likelihood"], N, N)
	if e != nil {
		return nil, e
	}
	if !f86Nonnegative(w) {
		return r80Err(al.Invalid)
	}
	for _, v := range w {
		if v > scale {
			return r80Err(al.Invalid)
		}
	}
	event, ok := in["event"].([]any)
	if !ok || len(event) != N {
		return r80Err(al.Invalid)
	}
	isEvent := []bool{}
	for _, v := range event {
		x, ok := v.(bool)
		if !ok {
			return r80Err(al.Invalid)
		}
		isEvent = append(isEvent, x)
	}
	var lo, hi *big.Rat
	var a, b []int64
	for corner := 0; corner < N; corner++ {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		v := []int64{}
		for i, r := range rows {
			v = append(v, r[(corner>>i)&1])
		}
		num, den := new(big.Int), new(big.Int)
		for mask := 0; mask < N; mask++ {
			p := r80I(w[mask])
			for i, x := range v {
				if mask&(1<<i) == 0 {
					x = scale - x
				}
				p.Mul(p, r80I(x))
			}
			den.Add(den, p)
			if isEvent[mask] {
				num.Add(num, p)
			}
		}
		if den.Sign() == 0 {
			return r80Err(al.Invalid)
		}
		z := new(big.Rat).SetFrac(num, den)
		if lo == nil || z.Cmp(lo) < 0 {
			lo = z
			a = append([]int64(nil), v...)
		}
		if hi == nil || z.Cmp(hi) > 0 {
			hi = z
			b = append([]int64(nil), v...)
		}
	}
	return wave12Finish(ctx, map[string]any{"minimum": lo.RatString(), "maximum": hi.RatString(), "minimum_prior_weights": r80IntWire(a), "maximum_prior_weights": r80IntWire(b)})
}

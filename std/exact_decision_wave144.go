package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"math/bits"
	"sort"
	"strings"
)

func f144A(v any, lo, hi int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func f144N(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func f144Ints(v any, n int, lo, hi int64) ([]int64, error) {
	a, e := f144A(v, n, n)
	if e != nil {
		return nil, e
	}
	r := make([]int64, n)
	for i, x := range a {
		r[i], e = f144N(x, lo, hi)
		if e != nil {
			return nil, e
		}
	}
	return r, nil
}
func f144Wire(a []int64) []any {
	r := make([]any, len(a))
	for i, x := range a {
		r[i] = x
	}
	return r
}
func f144Check(c context.Context, in al.Inputs, n int) error {
	if c.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func f144Rat(v any) (*big.Rat, error) {
	if x, ok := v.(int64); ok {
		if x < 0 || x > 1000000 {
			return nil, al.Reject(al.Invalid)
		}
		return new(big.Rat).SetInt64(x), nil
	}
	s, ok := v.(string)
	if !ok || len(s) > 32 {
		return nil, al.Reject(al.Invalid)
	}
	ps := strings.Split(s, "/")
	if len(ps) > 2 {
		return nil, al.Reject(al.Invalid)
	}
	for _, p := range ps {
		if len(p) == 0 || len(p) > 15 {
			return nil, al.Reject(al.Invalid)
		}
		for _, ch := range p {
			if ch < '0' || ch > '9' {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	q, ok := new(big.Rat).SetString(s)
	if !ok || q.RatString() != s || q.Num().BitLen() > 48 || q.Denom().BitLen() > 48 {
		return nil, al.Reject(al.Invalid)
	}
	return q, nil
}

type f144Domain struct{ lo, hi int64 }
type f144Node struct {
	leaf, class, feature, left, right int
	threshold                         int64
}
type f144Tree struct {
	weight int64
	nodes  []f144Node
}
type f144Model struct {
	domains []f144Domain
	classes int
	trees   []f144Tree
}

func f144Domains(v any) ([]f144Domain, error) {
	a, e := f144A(v, 1, 8)
	if e != nil {
		return nil, e
	}
	r := []f144Domain{}
	for _, x := range a {
		q, e := f144Ints(x, 2, -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		if q[0] > q[1] {
			return nil, al.Reject(al.Invalid)
		}
		r = append(r, f144Domain{q[0], q[1]})
	}
	return r, nil
}
func f144ReadModel(v any) (f144Model, error) {
	var m f144Model
	o, ok := v.(al.Inputs)
	if !ok || len(o) != 3 {
		return m, al.Reject(al.Invalid)
	}
	var e error
	m.domains, e = f144Domains(o["domains"])
	if e != nil {
		return m, e
	}
	k, e := f144N(o["classes"], 2, 8)
	if e != nil {
		return m, e
	}
	m.classes = int(k)
	raw, e := f144A(o["trees"], 1, 8)
	if e != nil {
		return m, e
	}
	for _, r := range raw {
		q, ok := r.(al.Inputs)
		if !ok || len(q) != 2 {
			return m, al.Reject(al.Invalid)
		}
		w, e := f144N(q["weight"], 1, 1000000)
		if e != nil {
			return m, e
		}
		nodes, e := f144A(q["nodes"], 1, 63)
		if e != nil {
			return m, e
		}
		t := f144Tree{weight: w}
		parents := make([]int, len(nodes))
		for i, x := range nodes {
			a, e := f144A(x, 2, 5)
			if e != nil {
				return m, e
			}
			kind, ok := a[0].(string)
			if !ok {
				return m, al.Reject(al.Invalid)
			}
			n := f144Node{}
			switch kind {
			case "leaf":
				if len(a) != 2 {
					return m, al.Reject(al.Invalid)
				}
				v, e := f144N(a[1], 0, int64(m.classes-1))
				if e != nil {
					return m, e
				}
				n.leaf = 1
				n.class = int(v)
			case "split":
				if len(a) != 5 {
					return m, al.Reject(al.Invalid)
				}
				f, e := f144N(a[1], 0, int64(len(m.domains)-1))
				if e != nil {
					return m, e
				}
				z, e := f144N(a[2], -1000000, 1000000)
				if e != nil {
					return m, e
				}
				l, e := f144N(a[3], int64(i+1), int64(len(nodes)-1))
				if e != nil {
					return m, e
				}
				r, e := f144N(a[4], int64(i+1), int64(len(nodes)-1))
				if e != nil {
					return m, e
				}
				if l == r {
					return m, al.Reject(al.Invalid)
				}
				parents[l]++
				parents[r]++
				n.feature, n.threshold, n.left, n.right = int(f), z, int(l), int(r)
			default:
				return m, al.Reject(al.Invalid)
			}
			t.nodes = append(t.nodes, n)
		}
		for i, n := range parents {
			if i == 0 && n != 0 || i > 0 && n != 1 {
				return m, al.Reject(al.Invalid)
			}
		}
		m.trees = append(m.trees, t)
	}
	return m, nil
}
func f144Point(v any, ds []f144Domain) ([]int64, error) {
	a, e := f144A(v, len(ds), len(ds))
	if e != nil {
		return nil, e
	}
	x := make([]int64, len(ds))
	for i, q := range a {
		x[i], e = f144N(q, ds[i].lo, ds[i].hi)
		if e != nil {
			return nil, e
		}
	}
	return x, nil
}
func f144Class(t f144Tree, p []int64) int {
	i := 0
	for {
		n := t.nodes[i]
		if n.leaf == 1 {
			return n.class
		}
		if p[n.feature] <= n.threshold {
			i = n.left
		} else {
			i = n.right
		}
	}
}
func f144Vote(m f144Model, p []int64, mask uint64) []int64 {
	v := make([]int64, m.classes)
	for i, t := range m.trees {
		if mask&(uint64(1)<<uint(i)) != 0 {
			v[f144Class(t, p)] += t.weight
		}
	}
	return v
}
func f144Winner(v []int64) (int, int64, bool) {
	best := 0
	for i, x := range v {
		if x > v[best] {
			best = i
		}
	}
	second := int64(-1)
	for i, x := range v {
		if i != best && x > second {
			second = x
		}
	}
	return best, v[best] - second, v[best] == second
}
func f144All(m f144Model) uint64 { return (uint64(1) << uint(len(m.trees))) - 1 }
func f144Count(ds []f144Domain, cap int64) (int64, error) {
	n := int64(1)
	for _, d := range ds {
		w := d.hi - d.lo + 1
		if n > cap/w {
			return 0, al.Reject(al.Limit)
		}
		n *= w
	}
	return n, nil
}
func f144Each(c context.Context, ds []f144Domain, cap int64, fn func([]int64) error) error {
	n, e := f144Count(ds, cap)
	if e != nil {
		return e
	}
	p := make([]int64, len(ds))
	for i, r := range ds {
		p[i] = r.lo
	}
	for k := int64(0); k < n; k++ {
		if c.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if e := fn(p); e != nil {
			return e
		}
		for j := len(p) - 1; j >= 0; j-- {
			if p[j] < ds[j].hi {
				p[j]++
				break
			}
			p[j] = ds[j].lo
		}
	}
	return nil
}
func f144Volume(ds []f144Domain) *big.Int {
	r := big.NewInt(1)
	for _, d := range ds {
		if d.lo > d.hi {
			return big.NewInt(0)
		}
		r.Mul(r, big.NewInt(d.hi-d.lo+1))
	}
	return r
}
func f144BoxWire(ds []f144Domain) []any {
	r := []any{}
	for _, d := range ds {
		r = append(r, []any{d.lo, d.hi})
	}
	return r
}

type f144Leaf struct {
	id, class int
	box       []f144Domain
}

func f144Leaves(t f144Tree, ds []f144Domain) []f144Leaf {
	out := []f144Leaf{}
	var walk func(int, []f144Domain)
	walk = func(i int, box []f144Domain) {
		n := t.nodes[i]
		if n.leaf == 1 {
			out = append(out, f144Leaf{i, n.class, box})
			return
		}
		l, r := append([]f144Domain(nil), box...), append([]f144Domain(nil), box...)
		if l[n.feature].hi > n.threshold {
			l[n.feature].hi = n.threshold
		}
		if r[n.feature].lo <= n.threshold {
			r[n.feature].lo = n.threshold + 1
		}
		walk(n.left, l)
		walk(n.right, r)
	}
	walk(0, append([]f144Domain(nil), ds...))
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out
}
func f144LeafRegions(c context.Context, in al.Inputs) (any, error) {
	if e := f144Check(c, in, 1); e != nil {
		return nil, e
	}
	m, e := f144ReadModel(in["model"])
	if e != nil {
		return nil, e
	}
	if len(m.trees) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	rows := []any{}
	for _, v := range f144Leaves(m.trees[0], m.domains) {
		n := f144Volume(v.box)
		var box any
		if n.Sign() != 0 {
			box = f144BoxWire(v.box)
		}
		rows = append(rows, al.Inputs{"leaf": int64(v.id), "class": int64(v.class), "box": box, "count": n.String()})
	}
	return al.Inputs{"leaves": rows, "total_count": f144Volume(m.domains).String()}, nil
}
func f144Disagreement(c context.Context, in al.Inputs) (any, error) {
	if e := f144Check(c, in, 1); e != nil {
		return nil, e
	}
	m, e := f144ReadModel(in["model"])
	if e != nil {
		return nil, e
	}
	if len(m.trees) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	mat := make([][]*big.Int, m.classes)
	for i := range mat {
		mat[i] = make([]*big.Int, m.classes)
		for j := range mat[i] {
			mat[i][j] = new(big.Int)
		}
	}
	a, b := f144Leaves(m.trees[0], m.domains), f144Leaves(m.trees[1], m.domains)
	for _, x := range a {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, y := range b {
			p := append([]f144Domain(nil), x.box...)
			for i, v := range y.box {
				if p[i].lo < v.lo {
					p[i].lo = v.lo
				}
				if p[i].hi > v.hi {
					p[i].hi = v.hi
				}
			}
			mat[x.class][y.class].Add(mat[x.class][y.class], f144Volume(p))
		}
	}
	rows := []any{}
	diff := new(big.Int)
	for i, r := range mat {
		a := []any{}
		for j, x := range r {
			a = append(a, x.String())
			if i != j {
				diff.Add(diff, x)
			}
		}
		rows = append(rows, a)
	}
	return al.Inputs{"counts": rows, "disagreement_count": diff.String(), "total_count": f144Volume(m.domains).String()}, nil
}

type f144Sample struct {
	x      []int64
	class  int
	weight int64
}

func f144Rows(v any, ds []f144Domain, classes int, hi int) ([]f144Sample, error) {
	a, e := f144A(v, 1, hi)
	if e != nil {
		return nil, e
	}
	r := []f144Sample{}
	for _, raw := range a {
		q, e := f144A(raw, 3, 3)
		if e != nil {
			return nil, e
		}
		x, e := f144Point(q[0], ds)
		if e != nil {
			return nil, e
		}
		y, e := f144N(q[1], 0, int64(classes-1))
		if e != nil {
			return nil, e
		}
		w, e := f144N(q[2], 1, 1000000)
		if e != nil {
			return nil, e
		}
		r = append(r, f144Sample{x, int(y), w})
	}
	return r, nil
}
func f144Induce(c context.Context, in al.Inputs) (any, error) {
	if e := f144Check(c, in, 5); e != nil {
		return nil, e
	}
	d, e := f144N(in["features"], 1, 8)
	if e != nil {
		return nil, e
	}
	k, e := f144N(in["classes"], 2, 8)
	if e != nil {
		return nil, e
	}
	depth, e := f144N(in["max_depth"], 0, 8)
	if e != nil {
		return nil, e
	}
	pen, e := f144N(in["node_penalty"], 0, 1000000)
	if e != nil {
		return nil, e
	}
	ds := make([]f144Domain, d)
	for i := range ds {
		ds[i] = f144Domain{0, 1}
	}
	rows, e := f144Rows(in["rows"], ds, int(k), 64)
	if e != nil {
		return nil, e
	}
	mask := uint64(0)
	for i := range rows {
		mask |= uint64(1) << uint(i)
	}
	ones := make([]uint64, d)
	for i, r := range rows {
		for j, v := range r.x {
			if v == 1 {
				ones[j] |= uint64(1) << uint(i)
			}
		}
	}
	type key struct {
		s     uint64
		depth int64
	}
	type answer struct {
		cost, loss, nodes int64
		tree              al.Inputs
	}
	memo := map[key]answer{}
	var solve func(uint64, int64) (answer, error)
	solve = func(s uint64, dep int64) (answer, error) {
		mk := key{s, dep}
		if a, ok := memo[mk]; ok {
			return a, nil
		}
		if c.Err() != nil {
			return answer{}, al.Reject(al.Canceled)
		}
		if len(memo) >= 200000 {
			return answer{}, al.Reject(al.Limit)
		}
		counts := make([]int64, k)
		total := int64(0)
		for z := s; z != 0; z &= z - 1 {
			r := rows[bits.TrailingZeros64(z)]
			counts[r.class] += r.weight
			total += r.weight
		}
		best := 0
		for i, v := range counts {
			if v > counts[best] {
				best = i
			}
		}
		loss := total - counts[best]
		a := answer{loss, loss, 1, al.Inputs{"class": int64(best)}}
		if dep > 0 {
			for i, v := range ones {
				l, r := s&^v, s&v
				if l == 0 || r == 0 {
					continue
				}
				x, e := solve(l, dep-1)
				if e != nil {
					return answer{}, e
				}
				y, e := solve(r, dep-1)
				if e != nil {
					return answer{}, e
				}
				cost, nodes := x.cost+y.cost+pen, x.nodes+y.nodes+1
				if cost < a.cost || cost == a.cost && nodes < a.nodes {
					a = answer{cost, x.loss + y.loss, nodes, al.Inputs{"feature": int64(i), "zero": x.tree, "one": y.tree}}
				}
			}
		}
		memo[mk] = a
		return a, nil
	}
	a, e := solve(mask, depth)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"objective": a.cost, "weighted_errors": a.loss, "nodes": a.nodes, "tree": a.tree}, nil
}
func f144Prune(c context.Context, in al.Inputs) (any, error) {
	if e := f144Check(c, in, 2); e != nil {
		return nil, e
	}
	raw, e := f144A(in["nodes"], 1, 63)
	if e != nil {
		return nil, e
	}
	type node struct {
		loss int64
		l, r int
	}
	ns := []node{}
	parents := make([]int, len(raw))
	for i, x := range raw {
		a, e := f144A(x, 3, 3)
		if e != nil {
			return nil, e
		}
		v, e := f144N(a[0], 0, 1000000)
		if e != nil {
			return nil, e
		}
		l, e := f144N(a[1], -1, int64(len(raw)-1))
		if e != nil {
			return nil, e
		}
		r, e := f144N(a[2], -1, int64(len(raw)-1))
		if e != nil {
			return nil, e
		}
		if !(l == -1 && r == -1) {
			if l <= int64(i) || r <= int64(i) || l == r {
				return nil, al.Reject(al.Invalid)
			}
			parents[l]++
			parents[r]++
		}
		ns = append(ns, node{v, int(l), int(r)})
	}
	for i, x := range parents {
		if i == 0 && x != 0 || i > 0 && x != 1 {
			return nil, al.Reject(al.Invalid)
		}
	}
	alphas, e := f144A(in["alphas"], 1, 64)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for _, raw := range alphas {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		alpha, e := f144Rat(raw)
		if e != nil {
			return nil, e
		}
		type answer struct {
			risk, leaves int64
			collapsed    []int64
		}
		v := make([]answer, len(ns))
		obj := func(a answer) *big.Rat {
			return new(big.Rat).Add(new(big.Rat).SetInt64(a.risk), new(big.Rat).Mul(alpha, new(big.Rat).SetInt64(a.leaves)))
		}
		for i := len(ns) - 1; i >= 0; i-- {
			q := ns[i]
			a := answer{q.loss, 1, []int64{int64(i)}}
			if q.l >= 0 {
				x, y := v[q.l], v[q.r]
				b := answer{x.risk + y.risk, x.leaves + y.leaves, append(append([]int64(nil), x.collapsed...), y.collapsed...)}
				if obj(b).Cmp(obj(a)) < 0 {
					a = b
				}
			}
			v[i] = a
		}
		a := v[0]
		out = append(out, al.Inputs{"alpha": alpha.RatString(), "risk": a.risk, "leaves": a.leaves, "objective": obj(a).RatString(), "terminal_nodes": f144Wire(a.collapsed)})
	}
	return al.Inputs{"profiles": out}, nil
}
func f144Profile(c context.Context, in al.Inputs) (any, error) {
	if e := f144Check(c, in, 1); e != nil {
		return nil, e
	}
	m, e := f144ReadModel(in["model"])
	if e != nil {
		return nil, e
	}
	counts := make([]int64, m.classes)
	first := make([]any, m.classes)
	margins := map[int64]int64{}
	ties := int64(0)
	e = f144Each(c, m.domains, 200000, func(p []int64) error {
		k, margin, tie := f144Winner(f144Vote(m, p, f144All(m)))
		counts[k]++
		if first[k] == nil {
			first[k] = f144Wire(p)
		}
		margins[margin]++
		if tie {
			ties++
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	keys := []int64{}
	for k := range margins {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	rows := []any{}
	for _, k := range keys {
		rows = append(rows, al.Inputs{"margin": k, "count": margins[k]})
	}
	return al.Inputs{"winner_counts": f144Wire(counts), "first_winner_points": first, "margin_counts": rows, "ties": ties}, nil
}
func f144Shapley(c context.Context, in al.Inputs) (any, error) {
	if e := f144Check(c, in, 4); e != nil {
		return nil, e
	}
	m, e := f144ReadModel(in["model"])
	if e != nil {
		return nil, e
	}
	n := len(m.domains)
	if n > 6 {
		return nil, al.Reject(al.Limit)
	}
	p, e := f144Point(in["point"], m.domains)
	if e != nil {
		return nil, e
	}
	target, e := f144N(in["target_class"], 0, int64(m.classes-1))
	if e != nil {
		return nil, e
	}
	raw, e := f144A(in["weights"], n, n)
	if e != nil {
		return nil, e
	}
	ws := [][]int64{}
	sums := []int64{}
	budget := int64(1)
	for i, d := range m.domains {
		w := d.hi - d.lo + 1
		if w > 64 || budget > 200000/(w+1) {
			return nil, al.Reject(al.Limit)
		}
		budget *= w + 1
		a, e := f144Ints(raw[i], int(w), 0, 1000000)
		if e != nil {
			return nil, e
		}
		s := int64(0)
		for _, x := range a {
			s += x
		}
		if s == 0 {
			return nil, al.Reject(al.Invalid)
		}
		ws = append(ws, a)
		sums = append(sums, s)
	}
	tw := int64(0)
	for _, t := range m.trees {
		tw += t.weight
	}
	v := make([]*big.Rat, 1<<uint(n))
	for mask := range v {
		ds := append([]f144Domain(nil), m.domains...)
		den := big.NewInt(tw)
		for j, r := range p {
			if mask&(1<<uint(j)) != 0 {
				ds[j] = f144Domain{r, r}
			} else {
				den.Mul(den, big.NewInt(sums[j]))
			}
		}
		num := new(big.Int)
		e := f144Each(c, ds, 200000, func(x []int64) error {
			w := big.NewInt(1)
			for j, a := range x {
				if mask&(1<<uint(j)) == 0 {
					w.Mul(w, big.NewInt(ws[j][a-m.domains[j].lo]))
				}
			}
			votes := f144Vote(m, x, f144All(m))
			w.Mul(w, big.NewInt(votes[target]))
			num.Add(num, w)
			return nil
		})
		if e != nil {
			return nil, e
		}
		v[mask] = new(big.Rat).SetFrac(num, den)
	}
	fact := func(x int) int64 {
		r := int64(1)
		for i := 2; i <= x; i++ {
			r *= int64(i)
		}
		return r
	}
	phi := []any{}
	for j := 0; j < n; j++ {
		s := new(big.Rat)
		for mask, x := range v {
			if mask&(1<<uint(j)) != 0 {
				continue
			}
			k := bits.OnesCount(uint(mask))
			w := new(big.Rat).SetFrac64(fact(k)*fact(n-k-1), fact(n))
			s.Add(s, new(big.Rat).Mul(w, new(big.Rat).Sub(v[mask|(1<<uint(j))], x)))
		}
		phi = append(phi, s.RatString())
	}
	vals := []any{}
	for _, x := range v {
		vals = append(vals, x.RatString())
	}
	return al.Inputs{"baseline": v[0].RatString(), "point_vote_share": v[len(v)-1].RatString(), "shapley": phi, "coalition_values_mask_order": vals}, nil
}
func f144Certificates(c context.Context, in al.Inputs) (any, error) {
	if e := f144Check(c, in, 2); e != nil {
		return nil, e
	}
	m, e := f144ReadModel(in["model"])
	if e != nil {
		return nil, e
	}
	p, e := f144Point(in["point"], m.domains)
	if e != nil {
		return nil, e
	}
	winner, _, _ := f144Winner(f144Vote(m, p, f144All(m)))
	masks := map[int]bool{}
	e = f144Each(c, m.domains, 200000, func(x []int64) error {
		k, _, _ := f144Winner(f144Vote(m, x, f144All(m)))
		if k != winner {
			mask := 0
			for i, a := range x {
				if a != p[i] {
					mask |= 1 << uint(i)
				}
			}
			masks[mask] = true
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	best := len(p) + 1
	out := []any{}
	for mask := 0; mask < 1<<uint(len(p)); mask++ {
		n := bits.OnesCount(uint(mask))
		if n > best {
			continue
		}
		ok := true
		for q := range masks {
			if q&mask == 0 {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		if n < best {
			best = n
			out = []any{}
		}
		a := []int64{}
		for i := range p {
			if mask&(1<<uint(i)) != 0 {
				a = append(a, int64(i))
			}
		}
		out = append(out, f144Wire(a))
	}
	return al.Inputs{"winner": int64(winner), "minimum_features": int64(best), "certificates_mask_order": out}, nil
}
func f144Counter(c context.Context, in al.Inputs) (any, error) {
	if e := f144Check(c, in, 4); e != nil {
		return nil, e
	}
	m, e := f144ReadModel(in["model"])
	if e != nil {
		return nil, e
	}
	p, e := f144Point(in["point"], m.domains)
	if e != nil {
		return nil, e
	}
	target, e := f144N(in["target_class"], 0, int64(m.classes-1))
	if e != nil {
		return nil, e
	}
	w, e := f144Ints(in["weights"], len(p), 0, 1000000)
	if e != nil {
		return nil, e
	}
	best := int64(1 << 62)
	count := int64(0)
	out := []any{}
	e = f144Each(c, m.domains, 200000, func(x []int64) error {
		k, _, _ := f144Winner(f144Vote(m, x, f144All(m)))
		if int64(k) != target {
			return nil
		}
		cost := int64(0)
		for i, v := range x {
			a := v - p[i]
			if a < 0 {
				a = -a
			}
			cost += a * w[i]
		}
		if cost < best {
			best, count = cost, 0
			out = []any{}
		}
		if cost == best {
			count++
			if count <= 64 {
				out = append(out, f144Wire(x))
			}
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	var v any
	if count > 0 {
		v = best
	}
	return al.Inputs{"minimum_cost": v, "count": count, "first_points": out, "truncated_witnesses": count > 64}, nil
}
func f144Monotone(c context.Context, in al.Inputs) (any, error) {
	if e := f144Check(c, in, 2); e != nil {
		return nil, e
	}
	m, e := f144ReadModel(in["model"])
	if e != nil {
		return nil, e
	}
	dir, e := f144Ints(in["directions"], len(m.domains), -1, 1)
	if e != nil {
		return nil, e
	}
	counts := make([]int64, len(dir))
	tested := make([]int64, len(dir))
	first := make([]any, len(dir))
	e = f144Each(c, m.domains, 200000, func(x []int64) error {
		k, _, _ := f144Winner(f144Vote(m, x, f144All(m)))
		for i, s := range dir {
			if s == 0 || x[i] == m.domains[i].hi {
				continue
			}
			tested[i]++
			y := append([]int64(nil), x...)
			y[i]++
			l, _, _ := f144Winner(f144Vote(m, y, f144All(m)))
			if (int64(l)-int64(k))*s < 0 {
				counts[i]++
				if first[i] == nil {
					first[i] = al.Inputs{"lower": f144Wire(x), "upper": f144Wire(y), "lower_class": int64(k), "upper_class": int64(l)}
				}
			}
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return al.Inputs{"tested_adjacent_pairs": f144Wire(tested), "violation_counts": f144Wire(counts), "first_violations": first}, nil
}
func f144Subset(c context.Context, in al.Inputs) (any, error) {
	if e := f144Check(c, in, 2); e != nil {
		return nil, e
	}
	m, e := f144ReadModel(in["model"])
	if e != nil {
		return nil, e
	}
	n := len(m.trees)
	costs, e := f144Ints(in["costs"], n, 0, 1000000)
	if e != nil {
		return nil, e
	}
	cap := 1000000 / int64((1<<uint(n))-1)
	if cap > 200000 {
		cap = 200000
	}
	total, e := f144Count(m.domains, cap)
	if e != nil {
		return nil, e
	}
	type row struct {
		classes []int
		winner  int
	}
	rows := make([]row, 0, int(total))
	e = f144Each(c, m.domains, total, func(x []int64) error {
		a := make([]int, n)
		v := make([]int64, m.classes)
		for i, t := range m.trees {
			a[i] = f144Class(t, x)
			v[a[i]] += t.weight
		}
		k, _, _ := f144Winner(v)
		rows = append(rows, row{a, k})
		return nil
	})
	if e != nil {
		return nil, e
	}
	best := int64(1 << 62)
	bestMask := 0
	ties := int64(0)
	for mask := 1; mask < 1<<uint(n); mask++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		cost := int64(0)
		for i, v := range costs {
			if mask&(1<<uint(i)) != 0 {
				cost += v
			}
		}
		if cost > best {
			continue
		}
		valid := true
		for _, r := range rows {
			v := [8]int64{}
			for i, k := range r.classes {
				if mask&(1<<uint(i)) != 0 {
					v[k] += m.trees[i].weight
				}
			}
			k, _, _ := f144Winner(v[:m.classes])
			if k != r.winner {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		if cost < best {
			best, bestMask, ties = cost, mask, 0
		}
		ties++
	}
	ret := []int64{}
	for i := 0; i < n; i++ {
		if bestMask&(1<<uint(i)) != 0 {
			ret = append(ret, int64(i))
		}
	}
	return al.Inputs{"minimum_cost": best, "retained": f144Wire(ret), "optimal_subset_count": ties, "checked_points": total}, nil
}
func f144DecisionList(c context.Context, in al.Inputs) (any, error) {
	if e := f144Check(c, in, 5); e != nil {
		return nil, e
	}
	ds, e := f144Domains(in["domains"])
	if e != nil {
		return nil, e
	}
	k, e := f144N(in["classes"], 2, 8)
	if e != nil {
		return nil, e
	}
	rows, e := f144Rows(in["rows"], ds, int(k), 64)
	if e != nil {
		return nil, e
	}
	raw, e := f144A(in["rules"], 0, 8)
	if e != nil {
		return nil, e
	}
	limit, e := f144N(in["max_rules"], 0, 4)
	if e != nil {
		return nil, e
	}
	type rule struct {
		match uint64
		class int
		cost  int64
	}
	rules := []rule{}
	for _, x := range raw {
		a, e := f144A(x, 3, 3)
		if e != nil {
			return nil, e
		}
		cond, e := f144A(a[0], 0, len(ds))
		if e != nil {
			return nil, e
		}
		cl, e := f144N(a[1], 0, k-1)
		if e != nil {
			return nil, e
		}
		cost, e := f144N(a[2], 0, 1000000)
		if e != nil {
			return nil, e
		}
		terms := map[int]int64{}
		for _, v := range cond {
			q, e := f144A(v, 2, 2)
			if e != nil {
				return nil, e
			}
			f, e := f144N(q[0], 0, int64(len(ds)-1))
			if e != nil {
				return nil, e
			}
			val, e := f144N(q[1], ds[f].lo, ds[f].hi)
			if e != nil {
				return nil, e
			}
			if _, ok := terms[int(f)]; ok {
				return nil, al.Reject(al.Invalid)
			}
			terms[int(f)] = val
		}
		var match uint64
		for i, r := range rows {
			ok := true
			for f, v := range terms {
				if r.x[f] != v {
					ok = false
				}
			}
			if ok {
				match |= uint64(1) << uint(i)
			}
		}
		rules = append(rules, rule{match, int(cl), cost})
	}
	var all uint64
	for i := range rows {
		all |= uint64(1) << uint(i)
	}
	best := int64(1 << 62)
	var indices []int64
	var def int64
	var bestLoss int64
	var search func(uint64, uint64, []int64, int64, int64) error
	search = func(remaining, used uint64, path []int64, loss, pen int64) error {
		if c.Err() != nil {
			return al.Reject(al.Canceled)
		}
		counts := make([]int64, k)
		total := int64(0)
		for z := remaining; z != 0; z &= z - 1 {
			r := rows[bits.TrailingZeros64(z)]
			counts[r.class] += r.weight
			total += r.weight
		}
		cl := 0
		for i, v := range counts {
			if v > counts[cl] {
				cl = i
			}
		}
		l := loss + total - counts[cl]
		obj := l + pen
		if obj < best || obj == best && len(path) < len(indices) {
			best, bestLoss, def = obj, l, int64(cl)
			indices = append([]int64(nil), path...)
		}
		if int64(len(path)) >= limit {
			return nil
		}
		for i, r := range rules {
			b := uint64(1) << uint(i)
			if used&b != 0 {
				continue
			}
			covered := remaining & r.match
			if covered == 0 {
				continue
			}
			err := int64(0)
			for z := covered; z != 0; z &= z - 1 {
				q := rows[bits.TrailingZeros64(z)]
				if q.class != r.class {
					err += q.weight
				}
			}
			if e := search(remaining&^covered, used|b, append(path, int64(i)), loss+err, pen+r.cost); e != nil {
				return e
			}
		}
		return nil
	}
	if e := search(all, 0, nil, 0, 0); e != nil {
		return nil, e
	}
	return al.Inputs{"objective": best, "weighted_errors": bestLoss, "rule_ordinals": f144Wire(indices), "default_class": def}, nil
}

func registerDecisionWave144(r *al.Registry) error {
	for _, v := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.minimum_cost_bounded_depth_binary_decision_tree_int", al.Ports{"features": al.Int, "classes": al.Int, "rows": al.Array, "max_depth": al.Int, "node_penalty": al.Int}, f144Induce},
		{"optimization.optimal_declared_tree_cost_complexity_pruning_grid_int", al.Ports{"nodes": al.Array, "alphas": al.Array}, f144Prune},
		{"metrics.exact_decision_tree_pair_disagreement_box_counts_int", al.Ports{"model": al.Object}, f144Disagreement},
		{"metrics.finite_decision_ensemble_vote_margin_profile_int", al.Ports{"model": al.Object}, f144Profile},
		{"metrics.finite_decision_ensemble_vote_share_shapley_int", al.Ports{"model": al.Object, "point": al.Array, "target_class": al.Int, "weights": al.Array}, f144Shapley},
		{"logic.minimum_feature_fixing_decision_ensemble_certificates_int", al.Ports{"model": al.Object, "point": al.Array}, f144Certificates},
		{"optimization.minimum_weighted_l1_finite_decision_ensemble_target_points_int", al.Ports{"model": al.Object, "point": al.Array, "target_class": al.Int, "weights": al.Array}, f144Counter},
		{"metrics.audit_finite_ordinal_decision_ensemble_monotonicity_int", al.Ports{"model": al.Object, "directions": al.Array}, f144Monotone},
		{"optimization.minimum_cost_finite_ensemble_winner_preserving_subset_int", al.Ports{"model": al.Object, "costs": al.Array}, f144Subset},
		{"optimization.minimum_cost_ordered_finite_equality_decision_list_int", al.Ports{"domains": al.Array, "classes": al.Int, "rows": al.Array, "rules": al.Array, "max_rules": al.Int}, f144DecisionList},
		{"metrics.exact_decision_tree_leaf_box_reachability_int", al.Ports{"model": al.Object}, f144LeafRegions},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: v.name, Version: "1.0.0", Inputs: v.ports, Output: al.Object, Effect: al.Pure}, Apply: v.fn}); e != nil {
			return e
		}
	}
	return nil
}

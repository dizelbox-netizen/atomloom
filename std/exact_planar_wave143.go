package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"math/bits"
	"sort"
)

type p143R = big.Rat

func p143I(x int64) *p143R       { return new(p143R).SetInt64(x) }
func p143Add(a, b *p143R) *p143R { return new(p143R).Add(a, b) }
func p143Sub(a, b *p143R) *p143R { return new(p143R).Sub(a, b) }
func p143Mul(a, b *p143R) *p143R { return new(p143R).Mul(a, b) }
func p143Div(a, b *p143R) *p143R { return new(p143R).Quo(a, b) }
func p143Abs(a *p143R) *p143R    { return new(p143R).Abs(a) }
func p143A(v any, lo, hi int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func p143N(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func p143Check(c context.Context, in al.Inputs, n int) error {
	if c.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}

type p143P struct{ x, y *p143R }

func p143Plus(a, b p143P) p143P         { return p143P{p143Add(a.x, b.x), p143Add(a.y, b.y)} }
func p143Minus(a, b p143P) p143P        { return p143P{p143Sub(a.x, b.x), p143Sub(a.y, b.y)} }
func p143Scale(a p143P, t *p143R) p143P { return p143P{p143Mul(a.x, t), p143Mul(a.y, t)} }
func p143Dot(a, b p143P) *p143R         { return p143Add(p143Mul(a.x, b.x), p143Mul(a.y, b.y)) }
func p143Cross(a, b p143P) *p143R       { return p143Sub(p143Mul(a.x, b.y), p143Mul(a.y, b.x)) }
func p143Ori(a, b, c p143P) *p143R      { return p143Cross(p143Minus(b, a), p143Minus(c, a)) }
func p143Less(a, b p143P) bool          { return a.x.Cmp(b.x) < 0 || a.x.Cmp(b.x) == 0 && a.y.Cmp(b.y) < 0 }
func p143Eq(a, b p143P) bool            { return a.x.Cmp(b.x) == 0 && a.y.Cmp(b.y) == 0 }
func p143Key(a p143P) string            { return a.x.RatString() + "," + a.y.RatString() }
func p143PW(a p143P) []any              { return []any{a.x.RatString(), a.y.RatString()} }
func p143Point(v any) (p143P, error) {
	a, e := p143A(v, 2, 2)
	if e != nil {
		return p143P{}, e
	}
	x, e := p143N(a[0], -1000000, 1000000)
	if e != nil {
		return p143P{}, e
	}
	y, e := p143N(a[1], -1000000, 1000000)
	if e != nil {
		return p143P{}, e
	}
	return p143P{p143I(x), p143I(y)}, nil
}
func p143Area(p []p143P) *p143R {
	a := p143I(0)
	for i, x := range p {
		a = p143Add(a, p143Cross(x, p[(i+1)%len(p)]))
	}
	return p143Div(a, p143I(2))
}

type p143Seg struct{ a, b p143P }

func p143On(s p143Seg, p p143P) bool {
	return p143Ori(s.a, s.b, p).Sign() == 0 && p143Dot(p143Minus(p, s.a), p143Minus(p, s.b)).Sign() <= 0
}
func p143Between(t *p143R) bool { return t.Sign() >= 0 && t.Cmp(p143I(1)) <= 0 }
func p143Hits(a, b p143Seg) []p143P {
	r, s := p143Minus(a.b, a.a), p143Minus(b.b, b.a)
	den := p143Cross(r, s)
	d := p143Minus(b.a, a.a)
	if den.Sign() != 0 {
		u, v := p143Div(p143Cross(d, s), den), p143Div(p143Cross(d, r), den)
		if p143Between(u) && p143Between(v) {
			return []p143P{p143Plus(a.a, p143Scale(r, u))}
		}
		return nil
	}
	if p143Cross(d, r).Sign() != 0 {
		return nil
	}
	out := []p143P{}
	for _, p := range []p143P{a.a, a.b, b.a, b.b} {
		if p143On(a, p) && p143On(b, p) {
			seen := false
			for _, q := range out {
				if p143Eq(p, q) {
					seen = true
				}
			}
			if !seen {
				out = append(out, p)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return p143Less(out[i], out[j]) })
	return out
}
func p143Edges(p []p143P) []p143Seg {
	r := make([]p143Seg, len(p))
	for i, v := range p {
		r[i] = p143Seg{v, p[(i+1)%len(p)]}
	}
	return r
}
func p143PolyRead(v any) ([]p143P, error) {
	a, e := p143A(v, 3, 24)
	if e != nil {
		return nil, e
	}
	r := []p143P{}
	for _, x := range a {
		p, e := p143Point(x)
		if e != nil {
			return nil, e
		}
		for _, q := range r {
			if p143Eq(p, q) {
				return nil, al.Reject(al.Invalid)
			}
		}
		r = append(r, p)
	}
	if p143Area(r).Sign() <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	n := len(r)
	for i, x := range r {
		if p143Ori(r[(i+n-1)%n], x, r[(i+1)%n]).Sign() == 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	es := p143Edges(r)
	for i, a := range es {
		for j, b := range es[:i] {
			if i == j+1 || j == 0 && i == n-1 {
				continue
			}
			if len(p143Hits(a, b)) > 0 {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	return r, nil
}

// 0 outside, 1 strictly inside, 2 boundary; exact horizontal ray crossing.
func p143Class(p []p143P, q p143P) int {
	inside := false
	for _, s := range p143Edges(p) {
		if p143On(s, q) {
			return 2
		}
		a, b := s.a, s.b
		if (a.y.Cmp(q.y) > 0) != (b.y.Cmp(q.y) > 0) {
			x := p143Add(a.x, p143Div(p143Mul(p143Sub(q.y, a.y), p143Sub(b.x, a.x)), p143Sub(b.y, a.y)))
			if x.Cmp(q.x) > 0 {
				inside = !inside
			}
		}
	}
	if inside {
		return 1
	}
	return 0
}
func p143At(s p143Seg, t *p143R) p143P { return p143Plus(s.a, p143Scale(p143Minus(s.b, s.a), t)) }
func p143Param(s p143Seg, p p143P) *p143R {
	d := p143Minus(s.b, s.a)
	if d.x.Sign() != 0 {
		return p143Div(p143Sub(p.x, s.a.x), d.x)
	}
	return p143Div(p143Sub(p.y, s.a.y), d.y)
}
func p143SortUnique(x []*p143R) []*p143R {
	sort.Slice(x, func(i, j int) bool { return x[i].Cmp(x[j]) < 0 })
	r := []*p143R{}
	for _, v := range x {
		if len(r) == 0 || v.Cmp(r[len(r)-1]) != 0 {
			r = append(r, v)
		}
	}
	return r
}
func p143Cuts(s p143Seg, p []p143P) []*p143R {
	ts := []*p143R{p143I(0), p143I(1)}
	for _, e := range p143Edges(p) {
		for _, q := range p143Hits(s, e) {
			ts = append(ts, p143Param(s, q))
		}
	}
	return p143SortUnique(ts)
}
func p143Visibility(p []p143P, i, j int) bool {
	s := p143Seg{p[i], p[j]}
	ts := p143Cuts(s, p)
	for k := 1; k < len(ts); k++ {
		t := p143Div(p143Add(ts[k-1], ts[k]), p143I(2))
		if p143Class(p, p143At(s, t)) == 0 {
			return false
		}
	}
	return true
}
func p143Triangulation(c context.Context, p []p143P) ([][3]int, *p143R, error) {
	n := len(p)
	vis := make([][]bool, n)
	cost := make([][]*p143R, n)
	split := make([][]int, n)
	for i := 0; i < n; i++ {
		vis[i] = make([]bool, n)
		cost[i] = make([]*p143R, n)
		split[i] = make([]int, n)
		for j := i + 1; j < n; j++ {
			vis[i][j] = p143Visibility(p, i, j)
		}
		if i+1 < n {
			cost[i][i+1] = p143I(0)
		}
	}
	weight := func(i, j int) *p143R {
		if j == i+1 || i == 0 && j == n-1 {
			return p143I(0)
		}
		d := p143Minus(p[i], p[j])
		return p143Dot(d, d)
	}
	for span := 2; span < n; span++ {
		if c.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		for i := 0; i+span < n; i++ {
			j := i + span
			if !vis[i][j] {
				continue
			}
			for k := i + 1; k < j; k++ {
				if cost[i][k] == nil || cost[k][j] == nil || p143Ori(p[i], p[k], p[j]).Sign() <= 0 {
					continue
				}
				v := p143Add(p143Add(cost[i][k], cost[k][j]), p143Add(weight(i, k), weight(k, j)))
				if cost[i][j] == nil || v.Cmp(cost[i][j]) < 0 {
					cost[i][j], split[i][j] = v, k
				}
			}
		}
	}
	if cost[0][n-1] == nil {
		return nil, nil, al.Reject(al.Invalid)
	}
	tri := [][3]int{}
	var walk func(int, int)
	walk = func(i, j int) {
		if j <= i+1 {
			return
		}
		k := split[i][j]
		tri = append(tri, [3]int{i, k, j})
		walk(i, k)
		walk(k, j)
	}
	walk(0, n-1)
	return tri, cost[0][n-1], nil
}
func p143Clip(poly []p143P, t []p143P) []p143P {
	for _, e := range p143Edges(t) {
		if len(poly) == 0 {
			break
		}
		out := []p143P{}
		u := poly[len(poly)-1]
		su := p143Ori(e.a, e.b, u)
		for _, v := range poly {
			sv := p143Ori(e.a, e.b, v)
			if (su.Sign() < 0) != (sv.Sign() < 0) {
				out = append(out, p143Plus(u, p143Scale(p143Minus(v, u), p143Div(su, p143Sub(su, sv)))))
			}
			if sv.Sign() >= 0 {
				out = append(out, v)
			}
			u, su = v, sv
		}
		poly = out
	}
	return poly
}
func p143Tri(p []p143P, f [3]int) []p143P { return []p143P{p[f[0]], p[f[1]], p[f[2]]} }
func p143Intersection(c context.Context, in al.Inputs) (any, error) {
	if e := p143Check(c, in, 2); e != nil {
		return nil, e
	}
	a, e := p143PolyRead(in["left"])
	if e != nil {
		return nil, e
	}
	b, e := p143PolyRead(in["right"])
	if e != nil {
		return nil, e
	}
	ta, _, e := p143Triangulation(c, a)
	if e != nil {
		return nil, e
	}
	tb, _, e := p143Triangulation(c, b)
	if e != nil {
		return nil, e
	}
	total := p143I(0)
	for _, f := range ta {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, g := range tb {
			total = p143Add(total, p143Abs(p143Area(p143Clip(p143Tri(a, f), p143Tri(b, g)))))
		}
	}
	aa, ab := p143Area(a), p143Area(b)
	return al.Inputs{"left_area": aa.RatString(), "right_area": ab.RatString(), "intersection_area": total.RatString(), "union_area": p143Sub(p143Add(aa, ab), total).RatString()}, nil
}
func p143ReadPolys(v any, cap int) ([][]p143P, error) {
	a, e := p143A(v, 1, cap)
	if e != nil {
		return nil, e
	}
	r := [][]p143P{}
	total := 0
	for _, x := range a {
		p, e := p143PolyRead(x)
		if e != nil {
			return nil, e
		}
		total += len(p)
		if total > 96 {
			return nil, al.Reject(al.Limit)
		}
		r = append(r, p)
	}
	return r, nil
}
func p143Y(s p143Seg, x *p143R) *p143R {
	return p143Add(s.a.y, p143Div(p143Mul(p143Sub(x, s.a.x), p143Sub(s.b.y, s.a.y)), p143Sub(s.b.x, s.a.x)))
}
func p143Coverage(c context.Context, in al.Inputs) (any, error) {
	if e := p143Check(c, in, 1); e != nil {
		return nil, e
	}
	ps, e := p143ReadPolys(in["polygons"], 8)
	if e != nil {
		return nil, e
	}
	es := []p143Seg{}
	xs := []*p143R{}
	for _, p := range ps {
		es = append(es, p143Edges(p)...)
		for _, v := range p {
			xs = append(xs, v.x)
		}
	}
	for i, a := range es {
		for _, b := range es[:i] {
			for _, p := range p143Hits(a, b) {
				xs = append(xs, p.x)
			}
		}
	}
	xs = p143SortUnique(xs)
	if len(xs) > 512 {
		return nil, al.Reject(al.Limit)
	}
	area := make([]*p143R, len(ps)+1)
	for i := range area {
		area[i] = p143I(0)
	}
	for i := 1; i < len(xs); i++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		l, r := xs[i-1], xs[i]
		mid := p143Div(p143Add(l, r), p143I(2))
		type yrow struct {
			y *p143R
			s p143Seg
		}
		ys := []yrow{}
		for _, s := range es {
			if s.a.x.Cmp(mid) < 0 && s.b.x.Cmp(mid) > 0 || s.b.x.Cmp(mid) < 0 && s.a.x.Cmp(mid) > 0 {
				ys = append(ys, yrow{p143Y(s, mid), s})
			}
		}
		sort.SliceStable(ys, func(i, j int) bool { return ys[i].y.Cmp(ys[j].y) < 0 })
		for j := 1; j < len(ys); j++ {
			a, b := ys[j-1], ys[j]
			if a.y.Cmp(b.y) == 0 {
				continue
			}
			q := p143P{mid, p143Div(p143Add(a.y, b.y), p143I(2))}
			d := 0
			for _, p := range ps {
				if p143Class(p, q) == 1 {
					d++
				}
			}
			if d == 0 {
				continue
			}
			hl := p143Sub(p143Y(b.s, l), p143Y(a.s, l))
			hr := p143Sub(p143Y(b.s, r), p143Y(a.s, r))
			v := p143Div(p143Mul(p143Sub(r, l), p143Add(hl, hr)), p143I(2))
			area[d] = p143Add(area[d], v)
		}
	}
	rows := []any{}
	union := p143I(0)
	for i := 1; i < len(area); i++ {
		rows = append(rows, al.Inputs{"depth": int64(i), "area": area[i].RatString()})
		union = p143Add(union, area[i])
	}
	return al.Inputs{"depth_areas": rows, "union_area": union.RatString(), "slabs": int64(len(xs) - 1)}, nil
}

type p143Noded struct {
	points []p143P
	edges  [][2]int
	owners [][]int
}

func p143Node(c context.Context, es []p143Seg) (p143Noded, error) {
	var out p143Noded
	cuts := make([][]*p143R, len(es))
	for i := range cuts {
		cuts[i] = []*p143R{p143I(0), p143I(1)}
	}
	for i, a := range es {
		if c.Err() != nil {
			return out, al.Reject(al.Canceled)
		}
		for j, b := range es[:i] {
			for _, p := range p143Hits(a, b) {
				cuts[i] = append(cuts[i], p143Param(a, p))
				cuts[j] = append(cuts[j], p143Param(b, p))
			}
		}
	}
	unique := map[string]p143P{}
	type link struct {
		a, b  string
		owner int
	}
	links := []link{}
	for i, s := range es {
		ts := p143SortUnique(cuts[i])
		if len(links)+len(ts)-1 > 4096 {
			return out, al.Reject(al.Limit)
		}
		for j := 1; j < len(ts); j++ {
			a, b := p143At(s, ts[j-1]), p143At(s, ts[j])
			ka, kb := p143Key(a), p143Key(b)
			unique[ka], unique[kb] = a, b
			links = append(links, link{ka, kb, i})
		}
	}
	if len(unique) > 1024 {
		return out, al.Reject(al.Limit)
	}
	for _, p := range unique {
		out.points = append(out.points, p)
	}
	sort.Slice(out.points, func(i, j int) bool { return p143Less(out.points[i], out.points[j]) })
	ids := map[string]int{}
	for i, p := range out.points {
		ids[p143Key(p)] = i
	}
	owners := map[[2]int][]int{}
	for _, l := range links {
		a, b := ids[l.a], ids[l.b]
		if a > b {
			a, b = b, a
		}
		k := [2]int{a, b}
		owners[k] = append(owners[k], l.owner)
	}
	for k := range owners {
		out.edges = append(out.edges, k)
	}
	sort.Slice(out.edges, func(i, j int) bool {
		return out.edges[i][0] < out.edges[j][0] || out.edges[i][0] == out.edges[j][0] && out.edges[i][1] < out.edges[j][1]
	})
	for _, k := range out.edges {
		out.owners = append(out.owners, owners[k])
	}
	return out, nil
}
func p143IV(a []int) []any {
	r := []any{}
	for _, x := range a {
		r = append(r, int64(x))
	}
	return r
}
func p143NodeWire(n p143Noded) al.Inputs {
	p, e, o := []any{}, []any{}, []any{}
	for _, v := range n.points {
		p = append(p, p143PW(v))
	}
	for i, k := range n.edges {
		e = append(e, []any{int64(k[0]), int64(k[1])})
		o = append(o, p143IV(n.owners[i]))
	}
	return al.Inputs{"vertices": p, "edges": e, "owners": o}
}
func p143ReadSeg(v any) (p143Seg, error) {
	var s p143Seg
	a, e := p143A(v, 2, 2)
	if e != nil {
		return s, e
	}
	s.a, e = p143Point(a[0])
	if e != nil {
		return s, e
	}
	s.b, e = p143Point(a[1])
	if e != nil {
		return s, e
	}
	if p143Eq(s.a, s.b) {
		return s, al.Reject(al.Invalid)
	}
	return s, nil
}
func p143Noding(c context.Context, in al.Inputs) (any, error) {
	if e := p143Check(c, in, 1); e != nil {
		return nil, e
	}
	raw, e := p143A(in["segments"], 0, 48)
	if e != nil {
		return nil, e
	}
	es := []p143Seg{}
	for _, r := range raw {
		s, e := p143ReadSeg(r)
		if e != nil {
			return nil, e
		}
		es = append(es, s)
	}
	n, e := p143Node(c, es)
	if e != nil {
		return nil, e
	}
	return p143NodeWire(n), nil
}
func p143Q(v any) (*p143R, error) {
	if x, ok := v.(int64); ok {
		if x < -1000000 || x > 1000000 {
			return nil, al.Reject(al.Limit)
		}
		return p143I(x), nil
	}
	s, ok := v.(string)
	if !ok || len(s) > 80 {
		return nil, al.Reject(al.Invalid)
	}
	slash := false
	digits := 0
	for i, ch := range s {
		if ch == '-' && i == 0 {
			continue
		}
		if ch == '/' && !slash && digits > 0 {
			slash = true
			digits = 0
			continue
		}
		if ch < '0' || ch > '9' {
			return nil, al.Reject(al.Invalid)
		}
		digits++
		if digits > 39 {
			return nil, al.Reject(al.Invalid)
		}
	}
	if digits == 0 {
		return nil, al.Reject(al.Invalid)
	}
	q, ok := new(p143R).SetString(s)
	if !ok || q.RatString() != s || q.Num().BitLen() > 128 || q.Denom().BitLen() > 128 {
		return nil, al.Reject(al.Invalid)
	}
	return q, nil
}
func p143QPoint(v any) (p143P, error) {
	a, e := p143A(v, 2, 2)
	if e != nil {
		return p143P{}, e
	}
	x, e := p143Q(a[0])
	if e != nil {
		return p143P{}, e
	}
	y, e := p143Q(a[1])
	if e != nil {
		return p143P{}, e
	}
	return p143P{x, y}, nil
}
func p143Walks(c context.Context, in al.Inputs) (any, error) {
	if e := p143Check(c, in, 2); e != nil {
		return nil, e
	}
	raw, e := p143A(in["vertices"], 0, 1024)
	if e != nil {
		return nil, e
	}
	p := []p143P{}
	ids := map[string]bool{}
	for _, x := range raw {
		q, e := p143QPoint(x)
		if e != nil {
			return nil, e
		}
		k := p143Key(q)
		if ids[k] {
			return nil, al.Reject(al.Invalid)
		}
		ids[k] = true
		p = append(p, q)
	}
	rows, e := p143A(in["edges"], 0, 512)
	if e != nil {
		return nil, e
	}
	adj := make([][]int, len(p))
	es := [][2]int{}
	seen := map[[2]int]bool{}
	for _, x := range rows {
		a, e := p143A(x, 2, 2)
		if e != nil {
			return nil, e
		}
		u, e := p143N(a[0], 0, int64(len(p)-1))
		if e != nil {
			return nil, e
		}
		v, e := p143N(a[1], 0, int64(len(p)-1))
		if e != nil {
			return nil, e
		}
		if u == v {
			return nil, al.Reject(al.Invalid)
		}
		if u > v {
			u, v = v, u
		}
		k := [2]int{int(u), int(v)}
		if seen[k] {
			return nil, al.Reject(al.Invalid)
		}
		seen[k] = true
		es = append(es, k)
		adj[u] = append(adj[u], int(v))
		adj[v] = append(adj[v], int(u))
	}
	for i, a := range es {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := p143Seg{p[a[0]], p[a[1]]}
		for j, x := range p {
			if j != a[0] && j != a[1] && p143On(s, x) {
				return nil, al.Reject(al.Invalid)
			}
		}
		for _, b := range es[:i] {
			hs := p143Hits(s, p143Seg{p[b[0]], p[b[1]]})
			for _, q := range hs {
				if !(p143Eq(q, p[a[0]]) || p143Eq(q, p[a[1]])) || !(p143Eq(q, p[b[0]]) || p143Eq(q, p[b[1]])) {
					return nil, al.Reject(al.Invalid)
				}
			}
			if len(hs) > 1 {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	half := func(v p143P) int {
		if v.y.Sign() > 0 || v.y.Sign() == 0 && v.x.Sign() >= 0 {
			return 0
		}
		return 1
	}
	for i := range adj {
		sort.Slice(adj[i], func(j, k int) bool {
			a, b := p143Minus(p[adj[i][j]], p[i]), p143Minus(p[adj[i][k]], p[i])
			ha, hb := half(a), half(b)
			return ha < hb || ha == hb && p143Cross(a, b).Sign() > 0
		})
	}
	arcs := [][2]int{}
	for _, k := range es {
		arcs = append(arcs, k, [2]int{k[1], k[0]})
	}
	sort.Slice(arcs, func(i, j int) bool {
		return arcs[i][0] < arcs[j][0] || arcs[i][0] == arcs[j][0] && arcs[i][1] < arcs[j][1]
	})
	done := map[[2]int]bool{}
	walks := []any{}
	for _, start := range arcs {
		if done[start] {
			continue
		}
		k := start
		vertices := []int{}
		poly := []p143P{}
		for !done[k] {
			done[k] = true
			vertices = append(vertices, k[0])
			poly = append(poly, p[k[0]])
			neighbors := adj[k[1]]
			j := 0
			for neighbors[j] != k[0] {
				j++
			}
			k = [2]int{k[1], neighbors[(j+len(neighbors)-1)%len(neighbors)]}
		}
		if k != start {
			return nil, al.Reject(al.Invalid)
		}
		walks = append(walks, al.Inputs{"vertices": p143IV(vertices), "signed_area": p143Area(poly).RatString()})
	}
	count := int64(0)
	vs := make([]bool, len(p))
	for i := range vs {
		if vs[i] {
			continue
		}
		count++
		vs[i] = true
		q := []int{i}
		for len(q) > 0 {
			u := q[0]
			q = q[1:]
			for _, v := range adj[u] {
				if !vs[v] {
					vs[v] = true
					q = append(q, v)
				}
			}
		}
	}
	return al.Inputs{"walks": walks, "components": count, "bounded_faces_euler": int64(len(es)-len(p)) + count}, nil
}
func p143ClipSegment(c context.Context, in al.Inputs) (any, error) {
	if e := p143Check(c, in, 2); e != nil {
		return nil, e
	}
	p, e := p143PolyRead(in["polygon"])
	if e != nil {
		return nil, e
	}
	s, e := p143ReadSeg(in["segment"])
	if e != nil {
		return nil, e
	}
	ts := p143Cuts(s, p)
	rows, bound := []any{}, []any{}
	for i, t := range ts {
		if p143Class(p, p143At(s, t)) == 2 {
			bound = append(bound, t.RatString())
		}
		if i == 0 {
			continue
		}
		mid := p143Div(p143Add(ts[i-1], t), p143I(2))
		k := p143Class(p, p143At(s, mid))
		status := "outside"
		if k == 1 {
			status = "inside"
		} else if k == 2 {
			status = "boundary"
		}
		rows = append(rows, al.Inputs{"from": ts[i-1].RatString(), "to": t.RatString(), "classification": status})
	}
	return al.Inputs{"intervals": rows, "boundary_parameters": bound}, nil
}
func p143VisGraph(c context.Context, in al.Inputs) (any, error) {
	if e := p143Check(c, in, 1); e != nil {
		return nil, e
	}
	p, e := p143PolyRead(in["polygon"])
	if e != nil {
		return nil, e
	}
	rows := []any{}
	for i, a := range p {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := i + 1; j < len(p); j++ {
			if p143Visibility(p, i, j) {
				d := p143Minus(a, p[j])
				rows = append(rows, al.Inputs{"a": int64(i), "b": int64(j), "distance_squared": p143Dot(d, d).RatString()})
			}
		}
	}
	return al.Inputs{"edges": rows}, nil
}
func p143Nesting(c context.Context, in al.Inputs) (any, error) {
	if e := p143Check(c, in, 2); e != nil {
		return nil, e
	}
	ps, e := p143ReadPolys(in["rings"], 8)
	if e != nil {
		return nil, e
	}
	raw, e := p143A(in["queries"], 0, 256)
	if e != nil {
		return nil, e
	}
	queries := []p143P{}
	for _, v := range raw {
		p, e := p143Point(v)
		if e != nil {
			return nil, e
		}
		queries = append(queries, p)
	}
	for i, p := range ps {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, q := range ps[:i] {
			for _, a := range p143Edges(p) {
				for _, b := range p143Edges(q) {
					if len(p143Hits(a, b)) > 0 {
						return nil, al.Reject(al.Invalid)
					}
				}
			}
		}
	}
	parent := make([]int, len(ps))
	depth := make([]int, len(ps))
	areas := make([]*p143R, len(ps))
	for i, p := range ps {
		areas[i] = p143Area(p)
		parent[i] = -1
	}
	for i, p := range ps {
		for j, q := range ps {
			if i == j || p143Class(q, p[0]) != 1 {
				continue
			}
			depth[i]++
			if parent[i] < 0 || areas[j].Cmp(areas[parent[i]]) < 0 {
				parent[i] = j
			}
		}
	}
	rows := []any{}
	total := p143I(0)
	for i, a := range areas {
		var par any
		if parent[i] >= 0 {
			par = int64(parent[i])
		}
		rows = append(rows, al.Inputs{"parent": par, "depth": int64(depth[i]), "area": a.RatString()})
		if depth[i]%2 == 0 {
			total = p143Add(total, a)
		} else {
			total = p143Sub(total, a)
		}
	}
	classes := []any{}
	for _, q := range queries {
		inside, bound := []int{}, []int{}
		for i, p := range ps {
			switch p143Class(p, q) {
			case 1:
				inside = append(inside, i)
			case 2:
				bound = append(bound, i)
			}
		}
		kind := "outside"
		if len(bound) > 0 {
			kind = "boundary"
		} else if len(inside)%2 == 1 {
			kind = "inside"
		}
		classes = append(classes, al.Inputs{"classification": kind, "containing_rings": p143IV(inside), "boundary_rings": p143IV(bound)})
	}
	return al.Inputs{"rings": rows, "parity_area": total.RatString(), "queries": classes}, nil
}
func p143Boolean(c context.Context, in al.Inputs) (any, error) {
	if e := p143Check(c, in, 2); e != nil {
		return nil, e
	}
	ps, e := p143ReadPolys(in["polygons"], 8)
	if e != nil {
		return nil, e
	}
	op, ok := in["operation"].(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	switch op {
	case "union", "intersection", "difference", "xor":
	default:
		return nil, al.Reject(al.Invalid)
	}
	es := []p143Seg{}
	owner := []int{}
	for i, p := range ps {
		for _, s := range p143Edges(p) {
			es = append(es, s)
			owner = append(owner, i)
		}
	}
	n, e := p143Node(c, es)
	if e != nil {
		return nil, e
	}
	selects := func(x []int) bool {
		switch op {
		case "union":
			return len(x) > 0
		case "intersection":
			return len(x) == len(ps)
		case "difference":
			return len(x) == 1 && x[0] == 0
		default:
			return len(x)%2 == 1
		}
	}
	out := []any{}
	for i, k := range n.edges {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		mid := p143Scale(p143Plus(n.points[k[0]], n.points[k[1]]), p143Div(p143I(1), p143I(2)))
		own := map[int]bool{}
		for _, j := range n.owners[i] {
			if _, ok := own[owner[j]]; ok {
				return nil, al.Reject(al.Invalid)
			}
			own[owner[j]] = p143Less(es[j].a, es[j].b)
		}
		l, r := []int{}, []int{}
		for j, p := range ps {
			if v, ok := own[j]; ok {
				if v {
					l = append(l, j)
				} else {
					r = append(r, j)
				}
			} else {
				cl := p143Class(p, mid)
				if cl == 2 {
					return nil, al.Reject(al.Invalid)
				}
				if cl == 1 {
					l = append(l, j)
					r = append(r, j)
				}
			}
		}
		a, b := selects(l), selects(r)
		if a == b {
			continue
		}
		u, v := k[0], k[1]
		if !a {
			u, v = v, u
			l, r = r, l
		}
		out = append(out, al.Inputs{"from": int64(u), "to": int64(v), "left_polygons": p143IV(l), "right_polygons": p143IV(r), "source_edges": p143IV(n.owners[i])})
	}
	verts := []any{}
	for _, p := range n.points {
		verts = append(verts, p143PW(p))
	}
	return al.Inputs{"vertices": verts, "boundary_edges": out}, nil
}
func p143Grid(c context.Context, in al.Inputs) (any, error) {
	if e := p143Check(c, in, 3); e != nil {
		return nil, e
	}
	p, e := p143PolyRead(in["polygon"])
	if e != nil {
		return nil, e
	}
	read := func(v any) ([]*p143R, error) {
		a, e := p143A(v, 2, 16)
		if e != nil {
			return nil, e
		}
		r := []*p143R{}
		for _, x := range a {
			v, e := p143N(x, -1000000, 1000000)
			if e != nil {
				return nil, e
			}
			q := p143I(v)
			if len(r) > 0 && q.Cmp(r[len(r)-1]) <= 0 {
				return nil, al.Reject(al.Invalid)
			}
			r = append(r, q)
		}
		return r, nil
	}
	xs, e := read(in["x_boundaries"])
	if e != nil {
		return nil, e
	}
	ys, e := read(in["y_boundaries"])
	if e != nil {
		return nil, e
	}
	tri, _, e := p143Triangulation(c, p)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	total := p143I(0)
	for j := 1; j < len(ys); j++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for i := 1; i < len(xs); i++ {
			x, y, X, Y := xs[i-1], ys[j-1], xs[i], ys[j]
			q := []p143P{{x, y}, {X, y}, {X, Y}, {x, Y}}
			a := p143I(0)
			for _, t := range tri {
				a = p143Add(a, p143Abs(p143Area(p143Clip(p143Tri(p, t), q))))
			}
			cell := p143Mul(p143Sub(X, x), p143Sub(Y, y))
			total = p143Add(total, a)
			rows = append(rows, al.Inputs{"row": int64(j - 1), "column": int64(i - 1), "area": a.RatString(), "fraction": p143Div(a, cell).RatString()})
		}
	}
	return al.Inputs{"cells": rows, "covered_area": total.RatString(), "polygon_area": p143Area(p).RatString()}, nil
}
func p143MinTri(c context.Context, in al.Inputs) (any, error) {
	if e := p143Check(c, in, 1); e != nil {
		return nil, e
	}
	p, e := p143PolyRead(in["polygon"])
	if e != nil {
		return nil, e
	}
	tri, cost, e := p143Triangulation(c, p)
	if e != nil {
		return nil, e
	}
	ts := []any{}
	diag := map[[2]int]bool{}
	for _, t := range tri {
		ts = append(ts, []any{int64(t[0]), int64(t[1]), int64(t[2])})
		for j, a := range t {
			b := t[(j+1)%3]
			if a > b {
				a, b = b, a
			}
			if b != a+1 && !(a == 0 && b == len(p)-1) {
				diag[[2]int{a, b}] = true
			}
		}
	}
	keys := [][2]int{}
	for k := range diag {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		return keys[i][0] < keys[j][0] || keys[i][0] == keys[j][0] && keys[i][1] < keys[j][1]
	})
	ds := []any{}
	for _, k := range keys {
		ds = append(ds, []any{int64(k[0]), int64(k[1])})
	}
	return al.Inputs{"triangles": ts, "diagonals": ds, "cost_squared_sum": cost.RatString()}, nil
}

type p143Rect struct {
	r0, c0, r1, c1 int
	mask           uint64
}

func p143RectPartition(c context.Context, in al.Inputs) (any, error) {
	if e := p143Check(c, in, 1); e != nil {
		return nil, e
	}
	raw, e := p143A(in["grid"], 1, 5)
	if e != nil {
		return nil, e
	}
	h, w := len(raw), 0
	var all uint64
	for i, row := range raw {
		a, e := p143A(row, 1, 5)
		if e != nil {
			return nil, e
		}
		if i == 0 {
			w = len(a)
		} else if len(a) != w {
			return nil, al.Reject(al.Invalid)
		}
		for j, x := range a {
			v, ok := x.(bool)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if v {
				all |= uint64(1) << uint(i*w+j)
			}
		}
	}
	rects := make([][]p143Rect, h*w)
	for r0 := 0; r0 < h; r0++ {
		for c0 := 0; c0 < w; c0++ {
			for r1 := r0 + 1; r1 <= h; r1++ {
				for c1 := c0 + 1; c1 <= w; c1++ {
					var mask uint64
					for i := r0; i < r1; i++ {
						for j := c0; j < c1; j++ {
							mask |= uint64(1) << uint(i*w+j)
						}
					}
					if mask&all == mask {
						rects[r0*w+c0] = append(rects[r0*w+c0], p143Rect{r0, c0, r1, c1, mask})
					}
				}
			}
		}
	}
	type answer struct {
		count int
		rect  p143Rect
	}
	memo := map[uint64]answer{0: {}}
	var solve func(uint64) (answer, error)
	solve = func(s uint64) (answer, error) {
		if a, ok := memo[s]; ok {
			return a, nil
		}
		if c.Err() != nil {
			return answer{}, al.Reject(al.Canceled)
		}
		i := bits.TrailingZeros64(s)
		best := answer{count: 26}
		for _, r := range rects[i] {
			if r.mask&s != r.mask {
				continue
			}
			a, e := solve(s &^ r.mask)
			if e != nil {
				return answer{}, e
			}
			if a.count+1 < best.count {
				best = answer{a.count + 1, r}
			}
		}
		if len(memo) >= 200000 {
			return answer{}, al.Reject(al.Limit)
		}
		memo[s] = best
		return best, nil
	}
	a, e := solve(all)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for s := all; s != 0; {
		r := memo[s].rect
		out = append(out, []any{int64(r.r0), int64(r.c0), int64(r.r1), int64(r.c1)})
		s &^= r.mask
	}
	return al.Inputs{"count": int64(a.count), "rectangles": out}, nil
}

func registerPlanarWave143(r *al.Registry) error {
	for _, v := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"math.simple_planar_polygon_intersection_area_exact_int", al.Ports{"left": al.Array, "right": al.Array}, p143Intersection},
		{"math.simple_planar_polygon_coverage_depth_areas_int", al.Ports{"polygons": al.Array}, p143Coverage},
		{"math.node_planar_segment_arrangement_with_provenance_int", al.Ports{"segments": al.Array}, p143Noding},
		{"math.audit_noded_planar_graph_boundary_walks_int", al.Ports{"vertices": al.Array, "edges": al.Array}, p143Walks},
		{"math.classify_segment_intervals_in_simple_planar_polygon_int", al.Ports{"polygon": al.Array, "segment": al.Array}, p143ClipSegment},
		{"math.construct_simple_planar_polygon_vertex_visibility_graph_int", al.Ports{"polygon": al.Array}, p143VisGraph},
		{"math.classify_nested_planar_rings_parity_regions_int", al.Ports{"rings": al.Array, "queries": al.Array}, p143Nesting},
		{"math.extract_planar_polygon_boolean_boundary_edges_int", al.Ports{"polygons": al.Array, "operation": al.String}, p143Boolean},
		{"math.measure_simple_planar_polygon_grid_cell_fractions_int", al.Ports{"polygon": al.Array, "x_boundaries": al.Array, "y_boundaries": al.Array}, p143Grid},
		{"math.minimum_squared_diagonal_simple_polygon_triangulation_int", al.Ports{"polygon": al.Array}, p143MinTri},
		{"optimization.minimum_disjoint_occupied_grid_rectangle_partition_int", al.Ports{"grid": al.Array}, p143RectPartition},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: v.name, Version: "1.0.0", Inputs: v.ports, Output: al.Object, Effect: al.Pure}, Apply: v.fn}); e != nil {
			return e
		}
	}
	return nil
}

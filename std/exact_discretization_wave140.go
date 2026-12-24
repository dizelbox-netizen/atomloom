package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
	"strings"
)

type d140R = big.Rat

func d140I(n int64) *d140R       { return new(d140R).SetInt64(n) }
func d140Add(a, b *d140R) *d140R { return new(d140R).Add(a, b) }
func d140Sub(a, b *d140R) *d140R { return new(d140R).Sub(a, b) }
func d140Mul(a, b *d140R) *d140R { return new(d140R).Mul(a, b) }
func d140Div(a, b *d140R) *d140R { return new(d140R).Quo(a, b) }
func d140Neg(a *d140R) *d140R    { return new(d140R).Neg(a) }
func d140Sq(a *d140R) *d140R     { return d140Mul(a, a) }
func d140A(v any, lo, hi int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func d140N(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func d140Rat(v any) (*d140R, error) {
	if x, ok := v.(int64); ok {
		if x < -1000000 || x > 1000000 {
			return nil, al.Reject(al.Limit)
		}
		return d140I(x), nil
	}
	s, ok := v.(string)
	if !ok || len(s) > 64 {
		return nil, al.Reject(al.Invalid)
	}
	parts := strings.Split(s, "/")
	if len(parts) > 2 {
		return nil, al.Reject(al.Invalid)
	}
	for i, p := range parts {
		if i == 0 && strings.HasPrefix(p, "-") {
			p = p[1:]
		}
		if len(p) == 0 || len(p) > 15 {
			return nil, al.Reject(al.Invalid)
		}
		for _, r := range p {
			if r < '0' || r > '9' {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	q, ok := new(d140R).SetString(s)
	if !ok || q.RatString() != s || q.Num().BitLen() > 48 || q.Denom().BitLen() > 48 {
		return nil, al.Reject(al.Invalid)
	}
	return q, nil
}
func d140Check(c context.Context, in al.Inputs, n int) error {
	if c.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func d140Vec(n int) []*d140R {
	a := make([]*d140R, n)
	for i := range a {
		a[i] = d140I(0)
	}
	return a
}
func d140Mat(n, m int) [][]*d140R {
	a := make([][]*d140R, n)
	for i := range a {
		a[i] = d140Vec(m)
	}
	return a
}
func d140Wire(a []*d140R) []any {
	r := make([]any, len(a))
	for i, v := range a {
		r[i] = v.RatString()
	}
	return r
}
func d140WM(a [][]*d140R) []any {
	r := make([]any, len(a))
	for i, v := range a {
		r[i] = d140Wire(v)
	}
	return r
}
func d140ReadVec(v any, n int) ([]*d140R, error) {
	a, e := d140A(v, n, n)
	if e != nil {
		return nil, e
	}
	r := make([]*d140R, n)
	for i, x := range a {
		r[i], e = d140Rat(x)
		if e != nil {
			return nil, e
		}
	}
	return r, nil
}

type d140P struct{ x, y *d140R }

func d140PS(a, b d140P) d140P           { return d140P{d140Sub(a.x, b.x), d140Sub(a.y, b.y)} }
func d140PA(a, b d140P) d140P           { return d140P{d140Add(a.x, b.x), d140Add(a.y, b.y)} }
func d140Scale(a d140P, t *d140R) d140P { return d140P{d140Mul(a.x, t), d140Mul(a.y, t)} }
func d140Dot(a, b d140P) *d140R         { return d140Add(d140Mul(a.x, b.x), d140Mul(a.y, b.y)) }
func d140Cross(a, b d140P) *d140R       { return d140Sub(d140Mul(a.x, b.y), d140Mul(a.y, b.x)) }
func d140Orient(a, b, c d140P) *d140R   { return d140Cross(d140PS(b, a), d140PS(c, a)) }
func d140Eq(a, b d140P) bool            { return a.x.Cmp(b.x) == 0 && a.y.Cmp(b.y) == 0 }
func d140PW(a d140P) []any              { return []any{a.x.RatString(), a.y.RatString()} }
func d140Point(v any) (d140P, error) {
	a, e := d140A(v, 2, 2)
	if e != nil {
		return d140P{}, e
	}
	x, e := d140Rat(a[0])
	if e != nil {
		return d140P{}, e
	}
	y, e := d140Rat(a[1])
	return d140P{x, y}, e
}
func d140Area(p []d140P) *d140R {
	a := d140I(0)
	for i, x := range p {
		a = d140Add(a, d140Cross(x, p[(i+1)%len(p)]))
	}
	return d140Div(new(d140R).Abs(a), d140I(2))
}
func d140Clip(poly []d140P, t []d140P) []d140P {
	for i, a := range t {
		b := t[(i+1)%len(t)]
		if len(poly) == 0 {
			break
		}
		out := []d140P{}
		u := poly[len(poly)-1]
		su := d140Orient(a, b, u)
		for _, v := range poly {
			sv := d140Orient(a, b, v)
			if (su.Sign() < 0) != (sv.Sign() < 0) {
				f := d140Div(su, d140Sub(su, sv))
				out = append(out, d140PA(u, d140Scale(d140PS(v, u), f)))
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

type d140Mesh struct {
	p []d140P
	f [][3]int
}

func d140Tri(m d140Mesh, f [3]int) []d140P { return []d140P{m.p[f[0]], m.p[f[1]], m.p[f[2]]} }
func d140Edge(a, b int) [2]int {
	if a > b {
		a, b = b, a
	}
	return [2]int{a, b}
}
func d140On(a, b, p d140P) bool {
	return d140Orient(a, b, p).Sign() == 0 && d140Dot(d140PS(p, a), d140PS(p, b)).Sign() <= 0
}
func d140MeshRead(c context.Context, v any) (d140Mesh, error) {
	var m d140Mesh
	o, ok := v.(al.Inputs)
	if !ok || len(o) != 2 {
		return m, al.Reject(al.Invalid)
	}
	ps, e := d140A(o["vertices"], 3, 32)
	if e != nil {
		return m, e
	}
	fs, e := d140A(o["faces"], 1, 32)
	if e != nil {
		return m, e
	}
	for _, raw := range ps {
		p, e := d140Point(raw)
		if e != nil {
			return m, e
		}
		for _, q := range m.p {
			if d140Eq(p, q) {
				return m, al.Reject(al.Invalid)
			}
		}
		m.p = append(m.p, p)
	}
	for _, raw := range fs {
		a, e := d140A(raw, 3, 3)
		if e != nil {
			return m, e
		}
		var f [3]int
		for i, x := range a {
			z, e := d140N(x, 0, int64(len(m.p)-1))
			if e != nil {
				return m, e
			}
			f[i] = int(z)
		}
		t := d140Tri(m, f)
		if d140Orient(t[0], t[1], t[2]).Sign() <= 0 {
			return m, al.Reject(al.Invalid)
		}
		m.f = append(m.f, f)
	}
	for i, f := range m.f {
		if c.Err() != nil {
			return m, al.Reject(al.Canceled)
		}
		t := d140Tri(m, f)
		for j := 0; j < i; j++ {
			g := m.f[j]
			u := d140Tri(m, g)
			if d140Area(d140Clip(t, u)).Sign() != 0 {
				return m, al.Reject(al.Invalid)
			}
			for _, x := range f {
				for k, a := range g {
					b := g[(k+1)%3]
					if x != a && x != b && d140On(m.p[a], m.p[b], m.p[x]) {
						return m, al.Reject(al.Invalid)
					}
				}
			}
			for _, x := range g {
				for k, a := range f {
					b := f[(k+1)%3]
					if x != a && x != b && d140On(m.p[a], m.p[b], m.p[x]) {
						return m, al.Reject(al.Invalid)
					}
				}
			}
		}
	}
	return m, nil
}
func d140Grad(t []d140P) []d140P {
	det := d140Orient(t[0], t[1], t[2])
	r := make([]d140P, 3)
	for i := range r {
		a, b := t[(i+1)%3], t[(i+2)%3]
		r[i] = d140P{d140Div(d140Sub(a.y, b.y), det), d140Div(d140Sub(b.x, a.x), det)}
	}
	return r
}
func d140Field(m d140Mesh, v []*d140R, i int) d140P {
	f := m.f[i]
	g := d140Grad(d140Tri(m, f))
	p := d140P{d140I(0), d140I(0)}
	for j, a := range f {
		p = d140PA(p, d140Scale(g[j], v[a]))
	}
	return p
}
func d140Incident(m d140Mesh) map[[2]int][]int {
	es := map[[2]int][]int{}
	for i, f := range m.f {
		for j, a := range f {
			k := d140Edge(a, f[(j+1)%3])
			es[k] = append(es[k], i)
		}
	}
	return es
}
func d140SortedEdges(es map[[2]int][]int) [][2]int {
	keys := make([][2]int, 0, len(es))
	for k := range es {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		return keys[i][0] < keys[j][0] || keys[i][0] == keys[j][0] && keys[i][1] < keys[j][1]
	})
	return keys
}
func d140EdgeWire(e [2]int) []any { return []any{int64(e[0]), int64(e[1])} }
func d140Assemble(c context.Context, in al.Inputs) (any, error) {
	if e := d140Check(c, in, 3); e != nil {
		return nil, e
	}
	m, e := d140MeshRead(c, in["mesh"])
	if e != nil {
		return nil, e
	}
	k, e := d140ReadVec(in["diffusivity"], len(m.f))
	if e != nil {
		return nil, e
	}
	src, e := d140ReadVec(in["source"], len(m.f))
	if e != nil {
		return nil, e
	}
	n := len(m.p)
	K, M, L := d140Mat(n, n), d140Mat(n, n), d140Vec(n)
	for i, f := range m.f {
		if k[i].Sign() <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		t := d140Tri(m, f)
		a, g := d140Area(t), d140Grad(t)
		for j, u := range f {
			L[u] = d140Add(L[u], d140Div(d140Mul(a, src[i]), d140I(3)))
			for l, v := range f {
				K[u][v] = d140Add(K[u][v], d140Mul(d140Mul(a, k[i]), d140Dot(g[j], g[l])))
				d := int64(12)
				if j == l {
					d = 6
				}
				M[u][v] = d140Add(M[u][v], d140Div(a, d140I(d)))
			}
		}
	}
	return al.Inputs{"stiffness": d140WM(K), "mass": d140WM(M), "load": d140Wire(L)}, nil
}
func d140Jump(c context.Context, in al.Inputs) (any, error) {
	if e := d140Check(c, in, 3); e != nil {
		return nil, e
	}
	m, e := d140MeshRead(c, in["mesh"])
	if e != nil {
		return nil, e
	}
	v, e := d140ReadVec(in["values"], len(m.p))
	if e != nil {
		return nil, e
	}
	k, e := d140ReadVec(in["diffusivity"], len(m.f))
	if e != nil {
		return nil, e
	}
	g := make([]d140P, len(m.f))
	for i := range g {
		if k[i].Sign() <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		g[i] = d140Scale(d140Field(m, v, i), k[i])
	}
	es := d140Incident(m)
	rows, bound := []any{}, []any{}
	for _, edge := range d140SortedEdges(es) {
		f := es[edge]
		if len(f) == 1 {
			bound = append(bound, d140EdgeWire(edge))
			continue
		}
		delta := d140PS(m.p[edge[1]], m.p[edge[0]])
		n := d140P{delta.y, d140Neg(delta.x)}
		jump := d140Dot(d140PS(g[f[0]], g[f[1]]), n)
		rows = append(rows, al.Inputs{"edge": d140EdgeWire(edge), "faces": []any{int64(f[0]), int64(f[1])}, "jump": jump.RatString(), "indicator_squared": d140Sq(jump).RatString()})
	}
	return al.Inputs{"interior": rows, "boundary": bound}, nil
}
func d140Condense(c context.Context, in al.Inputs) (any, error) {
	if e := d140Check(c, in, 4); e != nil {
		return nil, e
	}
	ar, e := d140A(in["matrix"], 1, 24)
	if e != nil {
		return nil, e
	}
	n := len(ar)
	a := make([][]*d140R, n)
	for i, x := range ar {
		a[i], e = d140ReadVec(x, n)
		if e != nil {
			return nil, e
		}
	}
	rhs, e := d140ReadVec(in["rhs"], n)
	if e != nil {
		return nil, e
	}
	type edge struct {
		v int
		d *d140R
	}
	adj := make([][]edge, n)
	rows, e := d140A(in["equalities"], 0, 128)
	if e != nil {
		return nil, e
	}
	for _, raw := range rows {
		q, e := d140A(raw, 3, 3)
		if e != nil {
			return nil, e
		}
		u, e := d140N(q[0], 0, int64(n-1))
		if e != nil {
			return nil, e
		}
		v, e := d140N(q[1], 0, int64(n-1))
		if e != nil {
			return nil, e
		}
		d, e := d140Rat(q[2])
		if e != nil {
			return nil, e
		}
		adj[u] = append(adj[u], edge{int(v), d140Neg(d)})
		adj[v] = append(adj[v], edge{int(u), d})
	}
	fixed, e := d140A(in["fixed"], 0, 128)
	if e != nil {
		return nil, e
	}
	type pin struct {
		u int
		v *d140R
	}
	pins := []pin{}
	for _, raw := range fixed {
		q, e := d140A(raw, 2, 2)
		if e != nil {
			return nil, e
		}
		u, e := d140N(q[0], 0, int64(n-1))
		if e != nil {
			return nil, e
		}
		v, e := d140Rat(q[1])
		if e != nil {
			return nil, e
		}
		pins = append(pins, pin{int(u), v})
	}
	component := make([]int, n)
	off := make([]*d140R, n)
	roots := []int{}
	for i := range component {
		component[i] = -1
	}
	for i := range component {
		if component[i] >= 0 {
			continue
		}
		roots = append(roots, i)
		component[i] = i
		off[i] = d140I(0)
		q := []int{i}
		for len(q) > 0 {
			if c.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			u := q[0]
			q = q[1:]
			for _, x := range adj[u] {
				v := d140Add(off[u], x.d)
				if component[x.v] < 0 {
					component[x.v] = i
					off[x.v] = v
					q = append(q, x.v)
				} else if off[x.v].Cmp(v) != 0 {
					return al.Inputs{"status": "inconsistent_equality", "witness": []any{int64(u), int64(x.v)}, "stored_offset": off[x.v].RatString(), "implied_offset": v.RatString()}, nil
				}
			}
		}
	}
	rootFixed := map[int]*d140R{}
	for _, p := range pins {
		r := component[p.u]
		v := d140Sub(p.v, off[p.u])
		if old, ok := rootFixed[r]; ok && old.Cmp(v) != 0 {
			return al.Inputs{"status": "inconsistent_fixed", "witness": []any{int64(r), int64(p.u)}, "stored_root_value": old.RatString(), "implied_root_value": v.RatString()}, nil
		}
		rootFixed[r] = v
	}
	free := []any{}
	cols := map[int]int{}
	for _, r := range roots {
		if _, ok := rootFixed[r]; !ok {
			cols[r] = len(free)
			free = append(free, int64(r))
		}
	}
	P := d140Mat(n, len(free))
	for i, r := range component {
		if v, ok := rootFixed[r]; ok {
			off[i] = d140Add(off[i], v)
		} else {
			P[i][cols[r]] = d140I(1)
		}
	}
	red := d140Mat(len(free), len(free))
	b := d140Vec(len(free))
	for i, r := range component {
		row, ok := cols[r]
		if !ok {
			continue
		}
		res := rhs[i]
		for j, v := range a[i] {
			res = d140Sub(res, d140Mul(v, off[j]))
			if col, ok := cols[component[j]]; ok {
				red[row][col] = d140Add(red[row][col], v)
			}
		}
		b[row] = d140Add(b[row], res)
	}
	return al.Inputs{"status": "compatible", "free_roots": free, "lifting": d140WM(P), "offset": d140Wire(off), "matrix": d140WM(red), "rhs": d140Wire(b)}, nil
}
func d140Refine(c context.Context, in al.Inputs) (any, error) {
	if e := d140Check(c, in, 2); e != nil {
		return nil, e
	}
	m, e := d140MeshRead(c, in["mesh"])
	if e != nil {
		return nil, e
	}
	raws, e := d140A(in["marked_edges"], 0, 96)
	if e != nil {
		return nil, e
	}
	es := d140Incident(m)
	marked := map[[2]int]bool{}
	for _, raw := range raws {
		a, e := d140A(raw, 2, 2)
		if e != nil {
			return nil, e
		}
		u, e := d140N(a[0], 0, int64(len(m.p)-1))
		if e != nil {
			return nil, e
		}
		v, e := d140N(a[1], 0, int64(len(m.p)-1))
		if e != nil {
			return nil, e
		}
		k := d140Edge(int(u), int(v))
		if marked[k] || len(es[k]) == 0 {
			return nil, al.Reject(al.Invalid)
		}
		marked[k] = true
	}
	points := append([]d140P(nil), m.p...)
	mid := map[[2]int]int{}
	mids := []any{}
	for _, k := range d140SortedEdges(es) {
		if !marked[k] {
			continue
		}
		i := len(points)
		p := d140Scale(d140PA(m.p[k[0]], m.p[k[1]]), d140Div(d140I(1), d140I(2)))
		for _, old := range points {
			if d140Eq(old, p) {
				return nil, al.Reject(al.Invalid)
			}
		}
		points = append(points, p)
		mid[k] = i
		mids = append(mids, al.Inputs{"edge": d140EdgeWire(k), "vertex": int64(i)})
	}
	faces, parents := []any{}, []any{}
	for i, f := range m.f {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		add := func(a, b, c int) {
			faces = append(faces, []any{int64(a), int64(b), int64(c)})
			parents = append(parents, int64(i))
		}
		var ids [3]int
		count := 0
		for j, a := range f {
			ids[j] = -1
			if v, ok := mid[d140Edge(a, f[(j+1)%3])]; ok {
				ids[j] = v
				count++
			}
		}
		switch count {
		case 0:
			add(f[0], f[1], f[2])
		case 1:
			for j, x := range ids {
				if x >= 0 {
					a, b, c := f[j], f[(j+1)%3], f[(j+2)%3]
					add(a, x, c)
					add(x, b, c)
				}
			}
		case 2:
			for j, x := range ids {
				y := ids[(j+1)%3]
				if x >= 0 && y >= 0 {
					a, b, c := f[j], f[(j+1)%3], f[(j+2)%3]
					add(x, b, y)
					add(a, x, y)
					add(a, y, c)
				}
			}
		case 3:
			add(f[0], ids[0], ids[2])
			add(ids[0], f[1], ids[1])
			add(ids[2], ids[1], f[2])
			add(ids[0], ids[1], ids[2])
		}
	}
	verts := []any{}
	for _, p := range points {
		verts = append(verts, d140PW(p))
	}
	return al.Inputs{"vertices": verts, "faces": faces, "parents": parents, "midpoints": mids}, nil
}
func d140Remap(c context.Context, in al.Inputs) (any, error) {
	if e := d140Check(c, in, 3); e != nil {
		return nil, e
	}
	s, e := d140MeshRead(c, in["source_mesh"])
	if e != nil {
		return nil, e
	}
	t, e := d140MeshRead(c, in["target_mesh"])
	if e != nil {
		return nil, e
	}
	v, e := d140ReadVec(in["source_values"], len(s.f))
	if e != nil {
		return nil, e
	}
	areas := d140Mat(len(t.f), len(s.f))
	covered := d140Vec(len(s.f))
	sourceMass, targetCoveredMass := d140I(0), d140I(0)
	for j, f := range s.f {
		sourceMass = d140Add(sourceMass, d140Mul(d140Area(d140Tri(s, f)), v[j]))
	}
	rows := []any{}
	same := true
	for i, f := range t.f {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := d140Tri(t, f)
		area := d140Area(p)
		cov, mass := d140I(0), d140I(0)
		for j, g := range s.f {
			a := d140Area(d140Clip(p, d140Tri(s, g)))
			areas[i][j] = a
			cov = d140Add(cov, a)
			covered[j] = d140Add(covered[j], a)
			mass = d140Add(mass, d140Mul(a, v[j]))
		}
		targetCoveredMass = d140Add(targetCoveredMass, mass)
		var mean any
		if cov.Cmp(area) == 0 {
			mean = d140Div(mass, area).RatString()
		} else {
			same = false
		}
		rows = append(rows, al.Inputs{"area": area.RatString(), "covered_area": cov.RatString(), "covered_mass": mass.RatString(), "mean": mean})
	}
	for j, f := range s.f {
		if covered[j].Cmp(d140Area(d140Tri(s, f))) != 0 {
			same = false
		}
	}
	return al.Inputs{"overlap_areas": d140WM(areas), "target_cells": rows, "source_covered_areas": d140Wire(covered), "same_support_up_to_area": same, "source_mass": sourceMass.RatString(), "target_covered_mass": targetCoveredMass.RatString()}, nil
}
func d140Volume(c context.Context, in al.Inputs) (any, error) {
	if e := d140Check(c, in, 5); e != nil {
		return nil, e
	}
	raw, e := d140A(in["boundaries"], 2, 25)
	if e != nil {
		return nil, e
	}
	n := len(raw) - 1
	x, e := d140ReadVec(raw, len(raw))
	if e != nil {
		return nil, e
	}
	k, e := d140ReadVec(in["diffusivity"], n)
	if e != nil {
		return nil, e
	}
	src, e := d140ReadVec(in["source"], n)
	if e != nil {
		return nil, e
	}
	w := d140Vec(n)
	for i := range w {
		w[i] = d140Sub(x[i+1], x[i])
		if w[i].Sign() <= 0 || k[i].Sign() <= 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	a, b := d140Mat(n, n), d140Vec(n)
	for i := range b {
		b[i] = d140Mul(w[i], src[i])
	}
	half := d140Div(d140I(1), d140I(2))
	conduct := []any{}
	for i := 0; i < n-1; i++ {
		z := d140Div(d140I(1), d140Mul(half, d140Add(d140Div(w[i], k[i]), d140Div(w[i+1], k[i+1]))))
		a[i][i] = d140Add(a[i][i], z)
		a[i+1][i+1] = d140Add(a[i+1][i+1], z)
		a[i][i+1] = d140Neg(z)
		a[i+1][i] = d140Neg(z)
		conduct = append(conduct, z.RatString())
	}
	for side, key := range []string{"left", "right"} {
		q, e := d140A(in[key], 2, 2)
		if e != nil {
			return nil, e
		}
		v, e := d140Rat(q[1])
		if e != nil {
			return nil, e
		}
		i := 0
		if side == 1 {
			i = n - 1
		}
		kind, ok := q[0].(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		switch kind {
		case "dirichlet":
			z := d140Div(k[i], d140Mul(half, w[i]))
			a[i][i] = d140Add(a[i][i], z)
			b[i] = d140Add(b[i], d140Mul(z, v))
		case "inward_flux":
			b[i] = d140Add(b[i], v)
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	return al.Inputs{"matrix": d140WM(a), "rhs": d140Wire(b), "cell_mass": d140Wire(w), "transmissibility": conduct}, nil
}
func d140Solve(c context.Context, a [][]*d140R, b []*d140R) ([]*d140R, error) {
	n := len(b)
	for j := 0; j < n; j++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := j
		for p < n && a[p][j].Sign() == 0 {
			p++
		}
		if p == n {
			return nil, al.Reject(al.Invalid)
		}
		a[j], a[p] = a[p], a[j]
		b[j], b[p] = b[p], b[j]
		pivot := a[j][j]
		for k := j; k < n; k++ {
			a[j][k] = d140Div(a[j][k], pivot)
		}
		b[j] = d140Div(b[j], pivot)
		for i := 0; i < n; i++ {
			if i == j {
				continue
			}
			v := a[i][j]
			if v.Sign() == 0 {
				continue
			}
			for k := j; k < n; k++ {
				a[i][k] = d140Sub(a[i][k], d140Mul(v, a[j][k]))
				if a[i][k].Num().BitLen() > 16384 || a[i][k].Denom().BitLen() > 16384 {
					return nil, al.Reject(al.Limit)
				}
			}
			b[i] = d140Sub(b[i], d140Mul(v, b[j]))
			if b[i].Num().BitLen() > 16384 || b[i].Denom().BitLen() > 16384 {
				return nil, al.Reject(al.Limit)
			}
		}
	}
	return b, nil
}
func d140Flux(c context.Context, in al.Inputs) (any, error) {
	if e := d140Check(c, in, 2); e != nil {
		return nil, e
	}
	raw, e := d140A(in["balances"], 1, 16)
	if e != nil {
		return nil, e
	}
	n := len(raw)
	b, e := d140ReadVec(raw, n)
	if e != nil {
		return nil, e
	}
	rows, e := d140A(in["edges"], 0, 96)
	if e != nil {
		return nil, e
	}
	type edge struct {
		u, v int
		w    *d140R
	}
	es := []edge{}
	adj := make([][]int, n)
	for _, raw := range rows {
		q, e := d140A(raw, 3, 3)
		if e != nil {
			return nil, e
		}
		u, e := d140N(q[0], 0, int64(n-1))
		if e != nil {
			return nil, e
		}
		v, e := d140N(q[1], 0, int64(n-1))
		if e != nil {
			return nil, e
		}
		w, e := d140Rat(q[2])
		if e != nil {
			return nil, e
		}
		if u == v || w.Sign() <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		es = append(es, edge{int(u), int(v), w})
		adj[u] = append(adj[u], int(v))
		adj[v] = append(adj[v], int(u))
	}
	seen := make([]bool, n)
	gauges := []any{}
	isRoot := make([]bool, n)
	for i := 0; i < n; i++ {
		if seen[i] {
			continue
		}
		seen[i] = true
		isRoot[i] = true
		gauges = append(gauges, int64(i))
		q := []int{i}
		members := []any{}
		sum := d140I(0)
		for len(q) > 0 {
			u := q[0]
			q = q[1:]
			members = append(members, int64(u))
			sum = d140Add(sum, b[u])
			for _, v := range adj[u] {
				if !seen[v] {
					seen[v] = true
					q = append(q, v)
				}
			}
		}
		if sum.Sign() != 0 {
			return al.Inputs{"status": "unbalanced_component", "members": members, "sum": sum.RatString()}, nil
		}
	}
	cols := make([]int, n)
	count := 0
	for i := range cols {
		cols[i] = -1
		if !isRoot[i] {
			cols[i] = count
			count++
		}
	}
	a, rhs := d140Mat(count, count), d140Vec(count)
	for i, j := range cols {
		if j >= 0 {
			rhs[j] = b[i]
		}
	}
	for _, q := range es {
		u, v := cols[q.u], cols[q.v]
		w := d140Div(d140I(1), q.w)
		if u >= 0 {
			a[u][u] = d140Add(a[u][u], w)
		}
		if v >= 0 {
			a[v][v] = d140Add(a[v][v], w)
		}
		if u >= 0 && v >= 0 {
			a[u][v] = d140Sub(a[u][v], w)
			a[v][u] = d140Sub(a[v][u], w)
		}
	}
	s, e := d140Solve(c, a, rhs)
	if e != nil {
		return nil, e
	}
	p := d140Vec(n)
	for i, j := range cols {
		if j >= 0 {
			p[i] = s[j]
		}
	}
	f := d140Vec(len(es))
	energy := d140I(0)
	for i, q := range es {
		f[i] = d140Div(d140Sub(p[q.u], p[q.v]), q.w)
		energy = d140Add(energy, d140Mul(q.w, d140Sq(f[i])))
	}
	return al.Inputs{"status": "balanced", "gauges": gauges, "potentials": d140Wire(p), "fluxes": d140Wire(f), "energy": energy.RatString()}, nil
}
func d140Quad(c context.Context, in al.Inputs) (any, error) {
	if e := d140Check(c, in, 1); e != nil {
		return nil, e
	}
	raw, e := d140A(in["vertices"], 4, 4)
	if e != nil {
		return nil, e
	}
	p := make([]d140P, 4)
	for i, v := range raw {
		p[i], e = d140Point(v)
		if e != nil {
			return nil, e
		}
	}
	a, b := d140PS(p[1], p[0]), d140PS(p[3], p[0])
	q := d140PS(d140PS(p[2], p[1]), b)
	corners := []*d140R{d140Cross(a, b), d140Cross(a, d140PA(b, q)), d140Cross(d140PA(a, q), d140PA(b, q)), d140Cross(d140PA(a, q), b)}
	lo, hi := corners[0], corners[0]
	for _, x := range corners {
		if x.Cmp(lo) < 0 {
			lo = x
		}
		if x.Cmp(hi) > 0 {
			hi = x
		}
	}
	status := "degenerate_or_zero"
	if lo.Sign() > 0 {
		status = "positive"
	} else if hi.Sign() < 0 {
		status = "negative"
	} else if lo.Sign() < 0 && hi.Sign() > 0 {
		status = "sign_change"
	}
	return al.Inputs{"status": status, "corner_determinants": d140Wire(corners), "minimum": lo.RatString(), "maximum": hi.RatString()}, nil
}
func d140Recover(c context.Context, in al.Inputs) (any, error) {
	if e := d140Check(c, in, 2); e != nil {
		return nil, e
	}
	m, e := d140MeshRead(c, in["mesh"])
	if e != nil {
		return nil, e
	}
	v, e := d140ReadVec(in["values"], len(m.p))
	if e != nil {
		return nil, e
	}
	p := make([]d140P, len(m.p))
	w := d140Vec(len(m.p))
	for i := range p {
		p[i] = d140P{d140I(0), d140I(0)}
	}
	gr := make([]d140P, len(m.f))
	areas := d140Vec(len(m.f))
	for i, f := range m.f {
		gr[i] = d140Field(m, v, i)
		areas[i] = d140Area(d140Tri(m, f))
		for _, j := range f {
			p[j] = d140PA(p[j], d140Scale(gr[i], areas[i]))
			w[j] = d140Add(w[j], areas[i])
		}
	}
	nodal := []any{}
	for i, x := range p {
		if w[i].Sign() == 0 {
			nodal = append(nodal, nil)
			continue
		}
		p[i] = d140Scale(x, d140Div(d140I(1), w[i]))
		nodal = append(nodal, d140PW(p[i]))
	}
	ind := d140Vec(len(m.f))
	total := d140I(0)
	for i, f := range m.f {
		ds := []d140P{}
		for _, j := range f {
			ds = append(ds, d140PS(p[j], gr[i]))
		}
		s := d140I(0)
		for a, x := range ds {
			for b, y := range ds {
				d := int64(12)
				if a == b {
					d = 6
				}
				s = d140Add(s, d140Div(d140Dot(x, y), d140I(d)))
			}
		}
		ind[i] = d140Mul(areas[i], s)
		total = d140Add(total, ind[i])
	}
	return al.Inputs{"node_gradients": nodal, "element_squared_indicators": d140Wire(ind), "total_squared_indicator": total.RatString()}, nil
}
func d140Prolong(c context.Context, in al.Inputs) (any, error) {
	if e := d140Check(c, in, 2); e != nil {
		return nil, e
	}
	m, e := d140MeshRead(c, in["coarse_mesh"])
	if e != nil {
		return nil, e
	}
	queries, e := d140A(in["points"], 0, 128)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	for _, raw := range queries {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p, e := d140Point(raw)
		if e != nil {
			return nil, e
		}
		var w []*d140R
		faces := []any{}
		for i, f := range m.f {
			t := d140Tri(m, f)
			det := d140Orient(t[0], t[1], t[2])
			v := d140Vec(len(m.p))
			ok := true
			for j, a := range f {
				v[a] = d140Div(d140Orient(t[(j+1)%3], t[(j+2)%3], p), det)
				if v[a].Sign() < 0 {
					ok = false
				}
			}
			if !ok {
				continue
			}
			faces = append(faces, int64(i))
			if w == nil {
				w = v
			} else {
				for j, x := range w {
					if x.Cmp(v[j]) != 0 {
						return nil, al.Reject(al.Invalid)
					}
				}
			}
		}
		var row any
		if w != nil {
			row = d140Wire(w)
		}
		rows = append(rows, al.Inputs{"faces": faces, "weights": row})
	}
	return al.Inputs{"rows": rows}, nil
}
func d140Level(c context.Context, in al.Inputs) (any, error) {
	if e := d140Check(c, in, 3); e != nil {
		return nil, e
	}
	m, e := d140MeshRead(c, in["mesh"])
	if e != nil {
		return nil, e
	}
	v, e := d140ReadVec(in["values"], len(m.p))
	if e != nil {
		return nil, e
	}
	lv, e := d140N(in["level"], -1000000, 1000000)
	level := d140I(lv)
	if e != nil {
		return nil, e
	}
	for i, x := range v {
		v[i] = d140Sub(x, level)
	}
	points := []d140P{}
	vertex := map[int]int{}
	cross := map[[2]int]int{}
	segments := map[[2]int][]int{}
	plateau := []any{}
	addVertex := func(i int) int {
		if v, ok := vertex[i]; ok {
			return v
		}
		j := len(points)
		points = append(points, m.p[i])
		vertex[i] = j
		return j
	}
	for i, f := range m.f {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if v[f[0]].Sign() == 0 && v[f[1]].Sign() == 0 && v[f[2]].Sign() == 0 {
			plateau = append(plateau, int64(i))
			continue
		}
		hits := []int{}
		for j, a := range f {
			b := f[(j+1)%3]
			if v[a].Sign() == 0 {
				hits = append(hits, addVertex(a))
			}
			if v[a].Sign()*v[b].Sign() < 0 {
				k := d140Edge(a, b)
				id, ok := cross[k]
				if !ok {
					t := d140Div(v[a], d140Sub(v[a], v[b]))
					p := d140PA(m.p[a], d140Scale(d140PS(m.p[b], m.p[a]), t))
					id = len(points)
					points = append(points, p)
					cross[k] = id
				}
				hits = append(hits, id)
			}
		}
		if len(hits) == 2 {
			k := d140Edge(hits[0], hits[1])
			segments[k] = append(segments[k], i)
		}
	}
	adj := make([][]int, len(points))
	rows := []any{}
	for _, k := range d140SortedEdges(segments) {
		ids := []any{}
		for _, i := range segments[k] {
			ids = append(ids, int64(i))
		}
		rows = append(rows, al.Inputs{"vertices": d140EdgeWire(k), "faces": ids})
		adj[k[0]] = append(adj[k[0]], k[1])
		adj[k[1]] = append(adj[k[1]], k[0])
	}
	pts := []any{}
	for _, p := range points {
		pts = append(pts, d140PW(p))
	}
	components := []any{}
	seen := make([]bool, len(points))
	for i := range seen {
		if seen[i] {
			continue
		}
		seen[i] = true
		q := []int{i}
		members := []int{}
		for len(q) > 0 {
			u := q[0]
			q = q[1:]
			members = append(members, u)
			for _, v := range adj[u] {
				if !seen[v] {
					seen[v] = true
					q = append(q, v)
				}
			}
		}
		sort.Ints(members)
		z := []any{}
		for _, v := range members {
			z = append(z, int64(v))
		}
		components = append(components, z)
	}
	return al.Inputs{"points": pts, "segments": rows, "components": components, "plateau_faces": plateau}, nil
}

func registerDiscretizationWave140(r *al.Registry) error {
	for _, v := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"science.assemble_planar_p1_scalar_element_matrices_int", al.Ports{"mesh": al.Object, "diffusivity": al.Array, "source": al.Array}, d140Assemble},
		{"science.condense_declared_affine_dof_constraints_int", al.Ports{"matrix": al.Array, "rhs": al.Array, "equalities": al.Array, "fixed": al.Array}, d140Condense},
		{"science.audit_p1_interior_normal_flux_jump_energy_int", al.Ports{"mesh": al.Object, "values": al.Array, "diffusivity": al.Array}, d140Jump},
		{"science.refine_marked_planar_triangle_edges_conforming_int", al.Ports{"mesh": al.Object, "marked_edges": al.Array}, d140Refine},
		{"science.conservative_piecewise_constant_triangle_mesh_remap_int", al.Ports{"source_mesh": al.Object, "target_mesh": al.Object, "source_values": al.Array}, d140Remap},
		{"science.assemble_nonuniform_cell_centered_diffusion_balance_int", al.Ports{"boundaries": al.Array, "diffusivity": al.Array, "source": al.Array, "left": al.Array, "right": al.Array}, d140Volume},
		{"science.minimum_quadratic_energy_balanced_edge_flux_int", al.Ports{"balances": al.Array, "edges": al.Array}, d140Flux},
		{"science.audit_bilinear_quadrilateral_jacobian_orientation_int", al.Ports{"vertices": al.Array}, d140Quad},
		{"science.recover_p1_patch_gradient_error_indicator_int", al.Ports{"mesh": al.Object, "values": al.Array}, d140Recover},
		{"science.construct_nested_planar_p1_prolongation_weights_int", al.Ports{"coarse_mesh": al.Object, "points": al.Array}, d140Prolong},
		{"science.extract_planar_p1_level_set_complex_int", al.Ports{"mesh": al.Object, "values": al.Array, "level": al.Int}, d140Level},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: v.name, Version: "1.0.0", Inputs: v.ports, Output: al.Object, Effect: al.Pure}, Apply: v.fn}); e != nil {
			return e
		}
	}
	return nil
}

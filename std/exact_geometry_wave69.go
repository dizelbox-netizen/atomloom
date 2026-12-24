package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerGeometryWave69(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"math.triangulate_simple_planar_polygon_int", al.Ports{"points": al.Records}, w69Triangulate},
		{"math.minimum_enclosing_planar_circle_int", al.Ports{"points": al.Records}, w69Circle},
		{"math.convex_planar_minkowski_sum_int", al.Ports{"left": al.Records, "right": al.Records}, w69Minkowski},
		{"math.clip_planar_voronoi_cell_int", al.Ports{"polygon": al.Records, "sites": al.Records, "site": al.Int}, w69Voronoi},
		{"math.synchronized_planar_path_closest_approach_int", al.Ports{"left": al.Records, "right": al.Records}, w69Approach},
		{"math.audit_triangle_mesh_edge_incidence_int", al.Ports{"vertex_count": al.Int, "faces": al.Array}, w69Edges},
		{"math.orient_triangle_mesh_faces_int", al.Ports{"vertex_count": al.Int, "faces": al.Array}, w69Orient},
		{"math.audit_triangle_mesh_vertex_links_int", al.Ports{"vertex_count": al.Int, "faces": al.Array}, w69Links},
		{"math.closed_oriented_mesh_volume_centroid_int", al.Ports{"vertices": al.Records, "faces": al.Array}, w69Volume},
		{"math.sample_planar_triangle_mesh_affine_int", al.Ports{"vertices": al.Records, "faces": al.Array, "values": al.Array, "queries": al.Records}, w69Sample},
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
func w69Int(x int64) *big.Int       { return big.NewInt(x) }
func w69Rat(x int64) *big.Rat       { return new(big.Rat).SetInt64(x) }
func w69RI(x *big.Int) *big.Rat     { return new(big.Rat).SetInt(x) }
func w69Add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func w69Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func w69Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func w69Div(a, b *big.Rat) *big.Rat { return new(big.Rat).Quo(a, b) }

type w69RP struct{ x, y *big.Rat }

func w69R(p planarPoint) w69RP   { return w69RP{w69Rat(p.x), w69Rat(p.y)} }
func w69RObj(p w69RP) al.Inputs  { return al.Inputs{"x": p.x.RatString(), "y": p.y.RatString()} }
func w69RSub(a, b w69RP) w69RP   { return w69RP{w69Sub(a.x, b.x), w69Sub(a.y, b.y)} }
func w69Dot(a, b w69RP) *big.Rat { return w69Add(w69Mul(a.x, b.x), w69Mul(a.y, b.y)) }
func w69Interp(a, b w69RP, t *big.Rat) w69RP {
	return w69RP{w69Add(a.x, w69Mul(w69Sub(b.x, a.x), t)), w69Add(a.y, w69Mul(w69Sub(b.y, a.y), t))}
}
func w69RCmp(a, b w69RP) int {
	if c := a.x.Cmp(b.x); c != 0 {
		return c
	}
	return a.y.Cmp(b.y)
}
func w69Cross(a, b, c w69RP) *big.Rat {
	u, v := w69RSub(b, a), w69RSub(c, a)
	return w69Sub(w69Mul(u.x, v.y), w69Mul(u.y, v.x))
}
func w69Array(v any, cap int) ([]any, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func w69IDs(v ...int) []any {
	o := make([]any, len(v))
	for i, x := range v {
		o[i] = int64(x)
	}
	return o
}
func w69Unique(p []planarPoint) bool {
	m := map[planarPoint]bool{}
	for _, v := range p {
		if m[v] {
			return false
		}
		m[v] = true
	}
	return true
}
func w69Polygon(ctx context.Context, raw any, cap int) ([]planarPoint, int, error) {
	p, e := planarPoints(ctx, raw, cap, false)
	if e != nil {
		return nil, 0, e
	}
	n := len(p)
	if n < 3 || !w69Unique(p) {
		return nil, 0, al.Reject(al.Invalid)
	}
	area := new(big.Int)
	for i, a := range p {
		b, c := p[(i+1)%n], p[(i+2)%n]
		if planarOrient(a, b, c).Sign() == 0 {
			return nil, 0, al.Reject(al.Invalid)
		}
		area.Add(area, planarCross(w69Int(a.x), w69Int(a.y), w69Int(b.x), w69Int(b.y)))
		for j := i + 1; j < n; j++ {
			if j == i+1 || i == 0 && j == n-1 {
				continue
			}
			if extendedPlanarIntersects(a, b, p[j], p[(j+1)%n]) {
				return nil, 0, al.Reject(al.Invalid)
			}
		}
		if ctx.Err() != nil {
			return nil, 0, al.Reject(al.Canceled)
		}
	}
	if area.Sign() == 0 {
		return nil, 0, al.Reject(al.Invalid)
	}
	return p, area.Sign(), nil
}
func w69InsideTriangle(p, a, b, c planarPoint, s int) bool {
	return planarOrient(a, b, p).Sign()*s >= 0 && planarOrient(b, c, p).Sign()*s >= 0 && planarOrient(c, a, p).Sign()*s >= 0
}
func w69Triangulate(ctx context.Context, in al.Inputs) (any, error) {
	p, s, e := w69Polygon(ctx, in["points"], 128)
	if e != nil {
		return nil, e
	}
	ids := make([]int, len(p))
	for i := range ids {
		ids[i] = i
	}
	out := []any{}
	for len(ids) > 3 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		found := false
		for k, b := range ids {
			a, c := ids[(k+len(ids)-1)%len(ids)], ids[(k+1)%len(ids)]
			if planarOrient(p[a], p[b], p[c]).Sign()*s <= 0 {
				continue
			}
			good := true
			for _, j := range ids {
				if j != a && j != b && j != c && w69InsideTriangle(p[j], p[a], p[b], p[c], s) {
					good = false
					break
				}
			}
			if good {
				if s > 0 {
					out = append(out, w69IDs(a, b, c))
				} else {
					out = append(out, w69IDs(c, b, a))
				}
				ids = append(ids[:k], ids[k+1:]...)
				found = true
				break
			}
		}
		if !found {
			return nil, al.Reject(al.Invalid)
		}
	}
	if planarOrient(p[ids[0]], p[ids[1]], p[ids[2]]).Sign()*s <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	if s < 0 {
		ids[0], ids[2] = ids[2], ids[0]
	}
	out = append(out, w69IDs(ids...))
	return al.Inputs{"triangles": out}, nil
}
func w69Circ(a, b, c planarPoint) (w69RP, bool) {
	// Solve offset center u with 2*(b-a) dot u=|b-a|² etc.
	bx, by := planarDiff(b.x, a.x), planarDiff(b.y, a.y)
	cx, cy := planarDiff(c.x, a.x), planarDiff(c.y, a.y)
	det := planarCross(bx, by, cx, cy)
	if det.Sign() == 0 {
		return w69RP{}, false
	}
	d := new(big.Int).Lsh(det, 1)
	B, C := planarSquared(a, b), planarSquared(a, c)
	x := new(big.Int).Sub(new(big.Int).Mul(B, cy), new(big.Int).Mul(C, by))
	y := new(big.Int).Sub(new(big.Int).Mul(bx, C), new(big.Int).Mul(cx, B))
	return w69RP{w69Add(w69Rat(a.x), new(big.Rat).SetFrac(x, d)), w69Add(w69Rat(a.y), new(big.Rat).SetFrac(y, d))}, true
}
func w69Circle(ctx context.Context, in al.Inputs) (any, error) {
	p, e := planarPoints(ctx, in["points"], 32, false)
	if e != nil {
		return nil, e
	}
	if !w69Unique(p) {
		return nil, al.Reject(al.Invalid)
	}
	var best *big.Rat
	var center w69RP
	var support []any
	test := func(q w69RP, idx ...int) {
		d := w69RSub(w69R(p[idx[0]]), q)
		r := w69Dot(d, d)
		if best != nil && r.Cmp(best) >= 0 {
			return
		}
		for _, v := range p {
			d = w69RSub(w69R(v), q)
			if w69Dot(d, d).Cmp(r) > 0 {
				return
			}
		}
		best = r
		center = q
		support = w69IDs(idx...)
	}
	for i, a := range p {
		test(w69R(a), i)
	}
	for i, a := range p {
		for j := i + 1; j < len(p); j++ {
			test(w69Interp(w69R(a), w69R(p[j]), new(big.Rat).SetFrac64(1, 2)), i, j)
		}
	}
	for i, a := range p {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := i + 1; j < len(p); j++ {
			for k := j + 1; k < len(p); k++ {
				if q, ok := w69Circ(a, p[j], p[k]); ok {
					test(q, i, j, k)
				}
			}
		}
	}
	if best == nil {
		return nil, al.Reject(al.Invalid)
	}
	return al.Inputs{"center": w69RObj(center), "radius_squared": best.RatString(), "support": support}, nil
}

type w69IP struct{ x, y *big.Int }

func w69ICmp(a, b w69IP) int {
	if c := a.x.Cmp(b.x); c != 0 {
		return c
	}
	return a.y.Cmp(b.y)
}
func w69IOrient(a, b, c w69IP) int {
	return planarCross(new(big.Int).Sub(b.x, a.x), new(big.Int).Sub(b.y, a.y), new(big.Int).Sub(c.x, a.x), new(big.Int).Sub(c.y, a.y)).Sign()
}
func w69Minkowski(ctx context.Context, in al.Inputs) (any, error) {
	a, e := planarPoints(ctx, in["left"], 64, false)
	if e != nil {
		return nil, e
	}
	b, e := planarPoints(ctx, in["right"], 64, false)
	if e != nil {
		return nil, e
	}
	p := []w69IP{}
	for _, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, y := range b {
			p = append(p, w69IP{new(big.Int).Add(w69Int(x.x), w69Int(y.x)), new(big.Int).Add(w69Int(x.y), w69Int(y.y))})
		}
	}
	sort.Slice(p, func(i, j int) bool { return w69ICmp(p[i], p[j]) < 0 })
	u := []w69IP{}
	for _, v := range p {
		if len(u) == 0 || w69ICmp(u[len(u)-1], v) != 0 {
			u = append(u, v)
		}
	}
	hull := func(p []w69IP) []w69IP {
		h := []w69IP{}
		for _, v := range p {
			for len(h) >= 2 && w69IOrient(h[len(h)-2], h[len(h)-1], v) <= 0 {
				h = h[:len(h)-1]
			}
			h = append(h, v)
		}
		return h
	}
	h := u
	if len(u) > 1 {
		l := hull(u)
		rev := append([]w69IP(nil), u...)
		for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
			rev[i], rev[j] = rev[j], rev[i]
		}
		r := hull(rev)
		h = append(l[:len(l)-1], r[:len(r)-1]...)
	}
	out := []any{}
	for _, v := range h {
		out = append(out, al.Inputs{"x": v.x.String(), "y": v.y.String()})
	}
	return al.Inputs{"hull": out}, nil
}
func w69Canonical(p []w69RP) []w69RP {
	q := []w69RP{}
	for _, x := range p {
		if len(q) == 0 || w69RCmp(q[len(q)-1], x) != 0 {
			q = append(q, x)
		}
	}
	if len(q) > 1 && w69RCmp(q[0], q[len(q)-1]) == 0 {
		q = q[:len(q)-1]
	}
	for len(q) > 2 {
		remove := -1
		for i := range q {
			if w69Cross(q[(i+len(q)-1)%len(q)], q[i], q[(i+1)%len(q)]).Sign() == 0 {
				remove = i
				break
			}
		}
		if remove < 0 {
			break
		}
		q = append(q[:remove], q[remove+1:]...)
	}
	if len(q) == 0 {
		return q
	}
	start := 0
	for i := range q {
		if w69RCmp(q[i], q[start]) < 0 {
			start = i
		}
	}
	return append(append([]w69RP{}, q[start:]...), q[:start]...)
}
func w69Voronoi(ctx context.Context, in al.Inputs) (any, error) {
	p, s, e := w69Polygon(ctx, in["polygon"], 64)
	if e != nil {
		return nil, e
	}
	for i := range p {
		if planarOrient(p[i], p[(i+1)%len(p)], p[(i+2)%len(p)]).Sign() != s {
			return nil, al.Reject(al.Invalid)
		}
	}
	sites, e := planarPoints(ctx, in["sites"], 32, false)
	if e != nil {
		return nil, e
	}
	if !w69Unique(sites) {
		return nil, al.Reject(al.Invalid)
	}
	id, ok := in["site"].(int64)
	if !ok || id < 0 || id >= int64(len(sites)) {
		return nil, al.Reject(al.Invalid)
	}
	// Restrict sites to strictly interior so nonempty full-dimensional cells are assured.
	for _, v := range sites {
		for i := range p {
			if planarOrient(p[i], p[(i+1)%len(p)], v).Sign()*s <= 0 {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	q := []w69RP{}
	for _, v := range p {
		q = append(q, w69R(v))
	}
	if s < 0 {
		for i, j := 0, len(q)-1; i < j; i, j = i+1, j-1 {
			q[i], q[j] = q[j], q[i]
		}
	}
	a := w69R(sites[id])
	for i, v := range sites {
		if int64(i) == id {
			continue
		}
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		b := w69R(v)
		d := w69RSub(b, a)
		c := w69Sub(w69Dot(b, b), w69Dot(a, a))
		side := func(x w69RP) *big.Rat { return w69Sub(c, w69Mul(w69Rat(2), w69Dot(d, x))) }
		next := []w69RP{}
		for j, x := range q {
			y := q[(j+1)%len(q)]
			sx, sy := side(x), side(y)
			if sx.Sign() >= 0 {
				next = append(next, x)
			}
			if sx.Sign()*sy.Sign() < 0 {
				next = append(next, w69Interp(x, y, w69Div(sx, w69Sub(sx, sy))))
			}
		}
		q = w69Canonical(next)
	}
	if len(q) < 3 {
		return nil, al.Reject(al.Invalid)
	}
	out := []any{}
	area := new(big.Rat)
	for i, v := range q {
		out = append(out, w69RObj(v))
		w := q[(i+1)%len(q)]
		area.Add(area, w69Sub(w69Mul(v.x, w.y), w69Mul(v.y, w.x)))
	}
	return al.Inputs{"polygon": out, "area": w69Div(area, w69Rat(2)).RatString()}, nil
}

type w69Timed struct {
	t int64
	p planarPoint
}

func w69Path(ctx context.Context, v any) ([]w69Timed, error) {
	a, e := w69Array(v, 128)
	if e != nil {
		return nil, e
	}
	if len(a) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	o := []w69Timed{}
	for _, x := range a {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		t, T := r["t"].(int64)
		p, e := planarReadPoint(ctx, al.Inputs{"x": r["x"], "y": r["y"]})
		if e != nil {
			return nil, e
		}
		if !T || len(o) > 0 && t <= o[len(o)-1].t {
			return nil, al.Reject(al.Invalid)
		}
		o = append(o, w69Timed{t, p})
	}
	return o, nil
}
func w69At(p []w69Timed, t *big.Rat) w69RP {
	i := sort.Search(len(p)-1, func(i int) bool { return w69Rat(p[i+1].t).Cmp(t) >= 0 })
	if i == len(p)-1 {
		i--
	}
	f := w69Div(w69Sub(t, w69Rat(p[i].t)), w69RI(planarDiff(p[i+1].t, p[i].t)))
	return w69Interp(w69R(p[i].p), w69R(p[i+1].p), f)
}
func w69Approach(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w69Path(ctx, in["left"])
	if e != nil {
		return nil, e
	}
	b, e := w69Path(ctx, in["right"])
	if e != nil {
		return nil, e
	}
	lo, hi := max(a[0].t, b[0].t), min(a[len(a)-1].t, b[len(b)-1].t)
	if lo > hi {
		return al.Inputs{"overlap": false, "time": nil, "distance_squared": nil, "left": nil, "right": nil}, nil
	}
	ts := []int64{lo}
	for _, p := range [][]w69Timed{a, b} {
		for _, v := range p {
			if v.t > lo && v.t < hi {
				ts = append(ts, v.t)
			}
		}
	}
	if hi > lo {
		ts = append(ts, hi)
	}
	sort.Slice(ts, func(i, j int) bool { return ts[i] < ts[j] })
	u := []int64{}
	for _, t := range ts {
		if len(u) == 0 || u[len(u)-1] != t {
			u = append(u, t)
		}
	}
	var best, when *big.Rat
	var L, R w69RP
	test := func(t *big.Rat) {
		l, r := w69At(a, t), w69At(b, t)
		d := w69RSub(l, r)
		sq := w69Dot(d, d)
		if best == nil || sq.Cmp(best) < 0 || sq.Cmp(best) == 0 && t.Cmp(when) < 0 {
			best, when, L, R = sq, t, l, r
		}
	}
	test(w69Rat(lo))
	for i := 1; i < len(u); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		t0, t1 := w69Rat(u[i-1]), w69Rat(u[i])
		d0 := w69RSub(w69At(a, t0), w69At(b, t0))
		d1 := w69RSub(w69At(a, t1), w69At(b, t1))
		v := w69RSub(d1, d0)
		den := w69Dot(v, v)
		if den.Sign() > 0 {
			f := w69Div(new(big.Rat).Neg(w69Dot(d0, v)), den)
			if f.Sign() > 0 && f.Cmp(w69Rat(1)) < 0 {
				test(w69Add(t0, w69Mul(w69Sub(t1, t0), f)))
			}
		}
		test(t1)
	}
	return al.Inputs{"overlap": true, "time": when.RatString(), "distance_squared": best.RatString(), "left": w69RObj(L), "right": w69RObj(R)}, nil
}

type w69Face [3]int
type w69Edge [2]int
type w69Use struct {
	face    int
	forward bool
}

func w69EdgeOf(a, b int) w69Edge {
	if a > b {
		a, b = b, a
	}
	return w69Edge{a, b}
}
func w69VertexCount(v any) (int, error) {
	n, ok := v.(int64)
	if !ok || n < 3 {
		return 0, al.Reject(al.Invalid)
	}
	if n > 256 {
		return 0, al.Reject(al.Limit)
	}
	return int(n), nil
}
func w69Faces(ctx context.Context, v any, n int) ([]w69Face, map[w69Edge][]w69Use, error) {
	a, e := w69Array(v, 512)
	if e != nil {
		return nil, nil, e
	}
	if len(a) == 0 {
		return nil, nil, al.Reject(al.Invalid)
	}
	out := []w69Face{}
	edges := map[w69Edge][]w69Use{}
	seen := map[w69Face]bool{}
	for _, x := range a {
		if ctx.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		vs, e := w69Array(x, 3)
		if e != nil {
			return nil, nil, e
		}
		if len(vs) != 3 {
			return nil, nil, al.Reject(al.Invalid)
		}
		var f w69Face
		for j, v := range vs {
			k, ok := v.(int64)
			if !ok || k < 0 || k >= int64(n) {
				return nil, nil, al.Reject(al.Invalid)
			}
			f[j] = int(k)
		}
		key := f
		sort.Ints(key[:])
		if key[0] == key[1] || key[1] == key[2] || seen[key] {
			return nil, nil, al.Reject(al.Invalid)
		}
		seen[key] = true
		for j, u := range f {
			v := f[(j+1)%3]
			k := w69EdgeOf(u, v)
			edges[k] = append(edges[k], w69Use{len(out), u < v})
		}
		out = append(out, f)
	}
	return out, edges, nil
}
func w69SortedEdges(m map[w69Edge][]w69Use) []w69Edge {
	o := []w69Edge{}
	for k := range m {
		o = append(o, k)
	}
	sort.Slice(o, func(i, j int) bool {
		if o[i][0] != o[j][0] {
			return o[i][0] < o[j][0]
		}
		return o[i][1] < o[j][1]
	})
	return o
}
func w69EdgeList(m map[w69Edge][]w69Use) ([]any, []any, []any, map[int][]int) {
	boundary, nonmanifold, conflicts := []any{}, []any{}, []any{}
	adj := map[int][]int{}
	for _, k := range w69SortedEdges(m) {
		u := m[k]
		switch {
		case len(u) == 1:
			boundary = append(boundary, w69IDs(k[:]...))
			adj[k[0]] = append(adj[k[0]], k[1])
			adj[k[1]] = append(adj[k[1]], k[0])
		case len(u) > 2:
			nonmanifold = append(nonmanifold, w69IDs(k[:]...))
		case u[0].forward == u[1].forward:
			conflicts = append(conflicts, w69IDs(k[:]...))
		}
	}
	return boundary, nonmanifold, conflicts, adj
}
func w69Boundary(adj map[int][]int) (bool, []any) {
	ids := []int{}
	for k, a := range adj {
		if len(a) != 2 {
			return false, []any{}
		}
		sort.Ints(a)
		ids = append(ids, k)
	}
	sort.Ints(ids)
	seen := map[int]bool{}
	loops := []any{}
	for _, start := range ids {
		if seen[start] {
			continue
		}
		walk := []int{start}
		seen[start] = true
		prev, cur := start, adj[start][0]
		for cur != start {
			if seen[cur] {
				return false, []any{}
			}
			walk = append(walk, cur)
			seen[cur] = true
			next := adj[cur][0]
			if next == prev {
				next = adj[cur][1]
			}
			prev, cur = cur, next
		}
		walk = append(walk, start)
		loops = append(loops, w69IDs(walk...))
	}
	return true, loops
}
func w69Edges(ctx context.Context, in al.Inputs) (any, error) {
	n, e := w69VertexCount(in["vertex_count"])
	if e != nil {
		return nil, e
	}
	f, m, e := w69Faces(ctx, in["faces"], n)
	if e != nil {
		return nil, e
	}
	b, nm, c, adj := w69EdgeList(m)
	regular, loops := w69Boundary(adj)
	used := map[int]bool{}
	for _, face := range f {
		for _, v := range face {
			used[v] = true
		}
	}
	unused := []any{}
	for i := 0; i < n; i++ {
		if !used[i] {
			unused = append(unused, int64(i))
		}
	}
	return al.Inputs{"edge_count": int64(len(m)), "boundary_edges": b, "nonmanifold_edges": nm, "orientation_conflicts": c, "boundary_cycles_regular": regular, "boundary_cycles": loops, "unused_vertices": unused}, nil
}
func w69Orient(ctx context.Context, in al.Inputs) (any, error) {
	n, e := w69VertexCount(in["vertex_count"])
	if e != nil {
		return nil, e
	}
	f, m, e := w69Faces(ctx, in["faces"], n)
	if e != nil {
		return nil, e
	}
	type arc struct {
		to   int
		flip bool
	}
	g := make([][]arc, len(f))
	for _, u := range m {
		if len(u) > 2 {
			return nil, al.Reject(al.Invalid)
		}
		if len(u) == 2 {
			a, b := u[0], u[1]
			flip := a.forward == b.forward
			g[a.face] = append(g[a.face], arc{b.face, flip})
			g[b.face] = append(g[b.face], arc{a.face, flip})
		}
	}
	visited, flip := make([]bool, len(f)), make([]bool, len(f))
	for i := range f {
		if visited[i] {
			continue
		}
		visited[i] = true
		q := []int{i}
		for len(q) > 0 {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v := q[0]
			q = q[1:]
			for _, a := range g[v] {
				w := flip[v] != a.flip
				if visited[a.to] {
					if flip[a.to] != w {
						return al.Inputs{"orientable": false, "faces": []any{}, "flipped_faces": []any{}}, nil
					}
				} else {
					visited[a.to] = true
					flip[a.to] = w
					q = append(q, a.to)
				}
			}
		}
	}
	out, changed := []any{}, []any{}
	for i, v := range f {
		if flip[i] {
			v[1], v[2] = v[2], v[1]
			changed = append(changed, int64(i))
		}
		out = append(out, w69IDs(v[:]...))
	}
	return al.Inputs{"orientable": true, "faces": out, "flipped_faces": changed}, nil
}
func w69Links(ctx context.Context, in al.Inputs) (any, error) {
	n, e := w69VertexCount(in["vertex_count"])
	if e != nil {
		return nil, e
	}
	f, _, e := w69Faces(ctx, in["faces"], n)
	if e != nil {
		return nil, e
	}
	links := make([]map[int][]int, n)
	for i := range links {
		links[i] = map[int][]int{}
	}
	for _, v := range f {
		for j, x := range v {
			a, b := v[(j+1)%3], v[(j+2)%3]
			links[x][a] = append(links[x][a], b)
			links[x][b] = append(links[x][b], a)
		}
	}
	classes := []any{}
	all := true
	for _, g := range links {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		kind := "nonmanifold"
		if len(g) == 0 {
			kind = "unused"
		} else {
			one, two := 0, 0
			start := 0
			for v, a := range g {
				start = v
				switch len(a) {
				case 1:
					one++
				case 2:
					two++
				}
			}
			seen := map[int]bool{start: true}
			q := []int{start}
			for len(q) > 0 {
				v := q[0]
				q = q[1:]
				for _, w := range g[v] {
					if !seen[w] {
						seen[w] = true
						q = append(q, w)
					}
				}
			}
			if len(seen) == len(g) {
				if two == len(g) {
					kind = "interior"
				} else if one == 2 && one+two == len(g) {
					kind = "boundary"
				}
			}
		}
		if kind != "interior" && kind != "boundary" {
			all = false
		}
		classes = append(classes, kind)
	}
	return al.Inputs{"all_vertices_manifold": all, "classes": classes}, nil
}

type w69P3 [3]int64

func w69Cross3(a, b, c w69P3) [3]*big.Int {
	u, v := [3]*big.Int{}, [3]*big.Int{}
	for i := 0; i < 3; i++ {
		u[i] = planarDiff(b[i], a[i])
		v[i] = planarDiff(c[i], a[i])
	}
	out := [3]*big.Int{}
	for i := 0; i < 3; i++ {
		j, k := (i+1)%3, (i+2)%3
		out[i] = new(big.Int).Sub(new(big.Int).Mul(u[j], v[k]), new(big.Int).Mul(u[k], v[j]))
	}
	return out
}
func w69Volume(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w69Array(in["vertices"], 256)
	if e != nil {
		return nil, e
	}
	if len(a) < 3 {
		return nil, al.Reject(al.Invalid)
	}
	p := []w69P3{}
	for _, v := range a {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		q := w69P3{}
		for j, k := range []string{"x", "y", "z"} {
			x, ok := r[k].(int64)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			q[j] = x
		}
		p = append(p, q)
	}
	f, m, e := w69Faces(ctx, in["faces"], len(p))
	if e != nil {
		return nil, e
	}
	for _, u := range m {
		if len(u) != 2 || u[0].forward == u[1].forward {
			return nil, al.Reject(al.Invalid)
		}
	}
	total := new(big.Int)
	mom := [3]*big.Int{new(big.Int), new(big.Int), new(big.Int)}
	for _, v := range f {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a, b, c := p[v[0]], p[v[1]], p[v[2]]
		norm := w69Cross3(a, b, c)
		if norm[0].Sign() == 0 && norm[1].Sign() == 0 && norm[2].Sign() == 0 {
			return nil, al.Reject(al.Invalid)
		}
		cross := w69Cross3(w69P3{}, b, c)
		det := new(big.Int)
		for i := 0; i < 3; i++ {
			det.Add(det, new(big.Int).Mul(w69Int(a[i]), cross[i]))
		}
		total.Add(total, det)
		for i := 0; i < 3; i++ {
			s := new(big.Int).Add(w69Int(a[i]), w69Int(b[i]))
			s.Add(s, w69Int(c[i]))
			mom[i].Add(mom[i], new(big.Int).Mul(det, s))
		}
	}
	var centroid any
	if total.Sign() != 0 {
		d := new(big.Int).Mul(total, w69Int(4))
		c := al.Inputs{}
		for i, k := range []string{"x", "y", "z"} {
			c[k] = new(big.Rat).SetFrac(mom[i], d).RatString()
		}
		centroid = c
	}
	return al.Inputs{"signed_volume": new(big.Rat).SetFrac(total, w69Int(6)).RatString(), "centroid": centroid}, nil
}
func w69Sample(ctx context.Context, in al.Inputs) (any, error) {
	p, e := planarPoints(ctx, in["vertices"], 256, false)
	if e != nil {
		return nil, e
	}
	if len(p) < 3 {
		return nil, al.Reject(al.Invalid)
	}
	f, _, e := w69Faces(ctx, in["faces"], len(p))
	if e != nil {
		return nil, e
	}
	v, e := w69Array(in["values"], 256)
	if e != nil {
		return nil, e
	}
	if len(v) != len(p) {
		return nil, al.Reject(al.Invalid)
	}
	values := []int64{}
	for _, x := range v {
		n, ok := x.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		values = append(values, n)
	}
	den := []*big.Int{}
	for _, x := range f {
		d := planarOrient(p[x[0]], p[x[1]], p[x[2]])
		if d.Sign() == 0 {
			return nil, al.Reject(al.Invalid)
		}
		den = append(den, d)
	}
	q, e := planarPoints(ctx, in["queries"], 128, true)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for _, x := range q {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		record := al.Inputs{"found": false, "face": nil, "weights": []any{}, "value": nil}
		for j, a := range f {
			w := extendedPlanarWeights(x, p[a[0]], p[a[1]], p[a[2]], den[j])
			if w[0].Sign() < 0 || w[1].Sign() < 0 || w[2].Sign() < 0 {
				continue
			}
			s := new(big.Rat)
			ws := []any{}
			for k, r := range w {
				ws = append(ws, r.RatString())
				s.Add(s, w69Mul(r, w69Rat(values[a[k]])))
			}
			record = al.Inputs{"found": true, "face": int64(j), "weights": ws, "value": s.RatString()}
			break
		}
		out = append(out, record)
	}
	return al.Inputs{"samples": out}, nil
}

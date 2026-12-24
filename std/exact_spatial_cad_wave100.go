package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerSpatialCADWave100(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "math.spatial_segment_plane_intersection_int", Version: "1.0.0", Inputs: al.Ports{"a": al.Array, "b": al.Array, "normal": al.Array, "offset": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: g100SegmentPlane},
		{Descriptor: al.Spec{Name: "math.spatial_segment_triangle_intersection_int", Version: "1.0.0", Inputs: al.Ports{"a": al.Array, "b": al.Array, "triangle": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: g100SegmentTriangle},
		{Descriptor: al.Spec{Name: "math.spatial_closest_point_triangle_int", Version: "1.0.0", Inputs: al.Ports{"point": al.Array, "triangle": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: g100NearestTriangle},
		{Descriptor: al.Spec{Name: "math.spatial_closest_segment_pair_int", Version: "1.0.0", Inputs: al.Ports{"a": al.Array, "b": al.Array, "c": al.Array, "d": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: g100Segments},
		{Descriptor: al.Spec{Name: "math.spatial_axis_box_union_volume_int", Version: "1.0.0", Inputs: al.Ports{"boxes": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: g100Boxes},
		{Descriptor: al.Spec{Name: "math.spatial_tetrahedron_uniform_second_moments_int", Version: "1.0.0", Inputs: al.Ports{"vertices": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: g100Moments},
		{Descriptor: al.Spec{Name: "math.spatial_tetrahedron_plane_section_int", Version: "1.0.0", Inputs: al.Ports{"vertices": al.Array, "normal": al.Array, "offset": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: g100Section},
		{Descriptor: al.Spec{Name: "math.spatial_convex_hull_support_facets_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: g100Hull},
		{Descriptor: al.Spec{Name: "math.spatial_minimum_enclosing_sphere_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: g100Sphere},
		{Descriptor: al.Spec{Name: "math.spatial_delaunay_tetrahedra_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: g100Delaunay},
		{Descriptor: al.Spec{Name: "math.voxel_exterior_cavity_faces_int", Version: "1.0.0", Inputs: al.Ports{"dimensions": al.Array, "occupied": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: g100Voxel},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}

type g100V [3]*big.Rat

func g100R(x int64) *big.Rat           { return new(big.Rat).SetInt64(x) }
func g100Plus(a, b *big.Rat) *big.Rat  { return new(big.Rat).Add(a, b) }
func g100Minus(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func g100Times(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func g100Quo(a, b *big.Rat) *big.Rat   { return new(big.Rat).Quo(a, b) }
func g100Zero() g100V                  { return g100V{g100R(0), g100R(0), g100R(0)} }
func g100Add(a, b g100V) g100V {
	return g100V{g100Plus(a[0], b[0]), g100Plus(a[1], b[1]), g100Plus(a[2], b[2])}
}
func g100Sub(a, b g100V) g100V {
	return g100V{g100Minus(a[0], b[0]), g100Minus(a[1], b[1]), g100Minus(a[2], b[2])}
}
func g100Scale(a g100V, s *big.Rat) g100V {
	return g100V{g100Times(a[0], s), g100Times(a[1], s), g100Times(a[2], s)}
}
func g100Dot(a, b g100V) *big.Rat {
	z := g100R(0)
	for i := 0; i < 3; i++ {
		z.Add(z, g100Times(a[i], b[i]))
	}
	return z
}
func g100Cross(a, b g100V) g100V {
	return g100V{g100Minus(g100Times(a[1], b[2]), g100Times(a[2], b[1])), g100Minus(g100Times(a[2], b[0]), g100Times(a[0], b[2])), g100Minus(g100Times(a[0], b[1]), g100Times(a[1], b[0]))}
}
func g100Norm(a g100V) *big.Rat           { return g100Dot(a, a) }
func g100Dist(a, b g100V) *big.Rat        { return g100Norm(g100Sub(a, b)) }
func g100At(a, b g100V, t *big.Rat) g100V { return g100Add(a, g100Scale(g100Sub(b, a), t)) }
func g100Wire(v g100V) []string {
	return []string{v[0].RatString(), v[1].RatString(), v[2].RatString()}
}
func g100Key(v g100V) string {
	return v[0].RatString() + "," + v[1].RatString() + "," + v[2].RatString()
}
func g100Point(ctx context.Context, v any) (g100V, error) {
	a, e := r80Ints(ctx, v, 3, 3)
	if e != nil {
		return g100V{}, e
	}
	z := g100V{}
	for i, x := range a {
		if x < -1000000 || x > 1000000 {
			return z, al.Reject(al.Limit)
		}
		z[i] = g100R(x)
	}
	return z, nil
}
func g100Points(ctx context.Context, v any, lo, hi int, distinct bool) ([]g100V, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	z := make([]g100V, len(a))
	seen := map[string]bool{}
	for i, x := range a {
		p, e := g100Point(ctx, x)
		if e != nil {
			return nil, e
		}
		k := g100Key(p)
		if distinct && seen[k] {
			return nil, al.Reject(al.Invalid)
		}
		seen[k] = true
		z[i] = p
	}
	return z, nil
}
func g100Plane(ctx context.Context, in al.Inputs) (g100V, *big.Rat, error) {
	n, e := g100Point(ctx, in["normal"])
	if e != nil {
		return n, nil, e
	}
	if g100Norm(n).Sign() == 0 {
		return n, nil, al.Reject(al.Invalid)
	}
	d, ok := in["offset"].(int64)
	if !ok {
		return n, nil, al.Reject(al.Invalid)
	}
	if d < -1000000000000 || d > 1000000000000 {
		return n, nil, al.Reject(al.Limit)
	}
	return n, g100R(d), nil
}
func g100Segment(ctx context.Context, in al.Inputs, a, b string) (g100V, g100V, error) {
	p, e := g100Point(ctx, in[a])
	if e != nil {
		return p, g100V{}, e
	}
	q, e := g100Point(ctx, in[b])
	return p, q, e
}
func g100In(t *big.Rat) bool { return t.Sign() >= 0 && t.Cmp(g100R(1)) <= 0 }
func g100Clamp(t *big.Rat) *big.Rat {
	if t.Sign() < 0 {
		return g100R(0)
	}
	if t.Cmp(g100R(1)) > 0 {
		return g100R(1)
	}
	return t
}
func g100Hit(ctx context.Context, a, b g100V, lo, hi *big.Rat) (any, error) {
	p, q := g100At(a, b, lo), g100At(a, b, hi)
	if g100Dist(p, q).Sign() == 0 {
		return wave12Finish(ctx, al.Inputs{"kind": "point", "point": g100Wire(p), "t": lo.RatString()})
	}
	return wave12Finish(ctx, al.Inputs{"kind": "segment", "first": g100Wire(p), "last": g100Wire(q), "t_min": lo.RatString(), "t_max": hi.RatString()})
}
func g100None(ctx context.Context) (any, error) { return wave12Finish(ctx, al.Inputs{"kind": "none"}) }
func g100SegmentPlane(ctx context.Context, in al.Inputs) (any, error) {
	a, b, e := g100Segment(ctx, in, "a", "b")
	if e != nil {
		return nil, e
	}
	n, d, e := g100Plane(ctx, in)
	if e != nil {
		return nil, e
	}
	x, y := g100Minus(g100Dot(n, a), d), g100Minus(g100Dot(n, b), d)
	if x.Sign() == 0 && y.Sign() == 0 {
		return g100Hit(ctx, a, b, g100R(0), g100R(1))
	}
	if x.Cmp(y) == 0 {
		return g100None(ctx)
	}
	t := g100Quo(x, g100Minus(x, y))
	if !g100In(t) {
		return g100None(ctx)
	}
	return g100Hit(ctx, a, b, t, t)
}
func g100Triangle(ctx context.Context, v any) ([]g100V, g100V, error) {
	p, e := g100Points(ctx, v, 3, 3, true)
	if e != nil {
		return nil, g100V{}, e
	}
	n := g100Cross(g100Sub(p[1], p[0]), g100Sub(p[2], p[0]))
	if g100Norm(n).Sign() == 0 {
		return nil, n, al.Reject(al.Invalid)
	}
	return p, n, nil
}
func g100Bary(p g100V, t []g100V) []*big.Rat {
	u, v := g100Sub(t[1], t[0]), g100Sub(t[2], t[0])
	w := g100Sub(p, t[0])
	a, b, c := g100Dot(u, u), g100Dot(u, v), g100Dot(v, v)
	d, e := g100Dot(u, w), g100Dot(v, w)
	det := g100Minus(g100Times(a, c), g100Times(b, b))
	s := g100Quo(g100Minus(g100Times(d, c), g100Times(e, b)), det)
	q := g100Quo(g100Minus(g100Times(a, e), g100Times(b, d)), det)
	return []*big.Rat{g100Minus(g100Minus(g100R(1), s), q), s, q}
}
func g100Inside(v []*big.Rat) bool {
	for _, x := range v {
		if x.Sign() < 0 {
			return false
		}
	}
	return true
}
func g100SegmentTriangle(ctx context.Context, in al.Inputs) (any, error) {
	a, b, e := g100Segment(ctx, in, "a", "b")
	if e != nil {
		return nil, e
	}
	t, n, e := g100Triangle(ctx, in["triangle"])
	if e != nil {
		return nil, e
	}
	x, y := g100Dot(n, g100Sub(a, t[0])), g100Dot(n, g100Sub(b, t[0]))
	if x.Sign() == 0 && y.Sign() == 0 {
		lo, hi := g100R(0), g100R(1)
		u, v := g100Bary(a, t), g100Bary(b, t)
		for i := 0; i < 3; i++ {
			s := g100Minus(v[i], u[i])
			if s.Sign() == 0 {
				if u[i].Sign() < 0 {
					return g100None(ctx)
				}
				continue
			}
			z := g100Quo(new(big.Rat).Neg(u[i]), s)
			if s.Sign() > 0 && z.Cmp(lo) > 0 {
				lo = z
			}
			if s.Sign() < 0 && z.Cmp(hi) < 0 {
				hi = z
			}
		}
		if lo.Cmp(hi) > 0 {
			return g100None(ctx)
		}
		return g100Hit(ctx, a, b, lo, hi)
	}
	if x.Cmp(y) == 0 {
		return g100None(ctx)
	}
	q := g100Quo(x, g100Minus(x, y))
	if !g100In(q) || !g100Inside(g100Bary(g100At(a, b, q), t)) {
		return g100None(ctx)
	}
	return g100Hit(ctx, a, b, q, q)
}
func g100NearestOn(p, a, b g100V) (g100V, *big.Rat) {
	u := g100Sub(b, a)
	d := g100Norm(u)
	t := g100R(0)
	if d.Sign() != 0 {
		t = g100Clamp(g100Quo(g100Dot(g100Sub(p, a), u), d))
	}
	return g100At(a, b, t), t
}
func g100NearestTriangle(ctx context.Context, in al.Inputs) (any, error) {
	p, e := g100Point(ctx, in["point"])
	if e != nil {
		return nil, e
	}
	t, n, e := g100Triangle(ctx, in["triangle"])
	if e != nil {
		return nil, e
	}
	q := g100Sub(p, g100Scale(n, g100Quo(g100Dot(n, g100Sub(p, t[0])), g100Norm(n))))
	if !g100Inside(g100Bary(q, t)) {
		var best *big.Rat
		for i := 0; i < 3; i++ {
			v, _ := g100NearestOn(p, t[i], t[(i+1)%3])
			d := g100Dist(p, v)
			if best == nil || d.Cmp(best) < 0 {
				best = d
				q = v
			}
		}
	}
	w := g100Bary(q, t)
	return wave12Finish(ctx, al.Inputs{"point": g100Wire(q), "distance_squared": g100Dist(p, q).RatString(), "barycentric": []string{w[0].RatString(), w[1].RatString(), w[2].RatString()}})
}
func g100Segments(ctx context.Context, in al.Inputs) (any, error) {
	a, b, e := g100Segment(ctx, in, "a", "b")
	if e != nil {
		return nil, e
	}
	c, d, e := g100Segment(ctx, in, "c", "d")
	if e != nil {
		return nil, e
	}
	var bs, bt, bd *big.Rat
	consider := func(s, t *big.Rat) {
		z := g100Dist(g100At(a, b, s), g100At(c, d, t))
		if bd == nil || z.Cmp(bd) < 0 || z.Cmp(bd) == 0 && (s.Cmp(bs) < 0 || s.Cmp(bs) == 0 && t.Cmp(bt) < 0) {
			bs, bt, bd = s, t, z
		}
	}
	for _, s := range []*big.Rat{g100R(0), g100R(1)} {
		_, t := g100NearestOn(g100At(a, b, s), c, d)
		consider(s, t)
	}
	for _, t := range []*big.Rat{g100R(0), g100R(1)} {
		_, s := g100NearestOn(g100At(c, d, t), a, b)
		consider(s, t)
	}
	u, v, w := g100Sub(b, a), g100Sub(d, c), g100Sub(a, c)
	A, B, C := g100Dot(u, u), g100Dot(u, v), g100Dot(v, v)
	D, E := g100Dot(u, w), g100Dot(v, w)
	det := g100Minus(g100Times(A, C), g100Times(B, B))
	if det.Sign() > 0 {
		s := g100Quo(g100Minus(g100Times(B, E), g100Times(C, D)), det)
		t := g100Quo(g100Minus(g100Times(A, E), g100Times(B, D)), det)
		if g100In(s) && g100In(t) {
			consider(s, t)
		}
	}
	return wave12Finish(ctx, al.Inputs{"left": g100Wire(g100At(a, b, bs)), "right": g100Wire(g100At(c, d, bt)), "s": bs.RatString(), "t": bt.RatString(), "distance_squared": bd.RatString()})
}
func g100Boxes(ctx context.Context, in al.Inputs) (any, error) {
	rows, ok := in["boxes"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 12 {
		return nil, al.Reject(al.Limit)
	}
	type box struct{ lo, hi [3]int64 }
	bs := []box{}
	axis := [3][]int64{}
	for _, row := range rows {
		m, ok := row.(al.Inputs)
		if !ok || len(m) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		a, b, e := g100Segment(ctx, m, "min", "max")
		if e != nil {
			return nil, e
		}
		z := box{}
		for i := 0; i < 3; i++ {
			z.lo[i], z.hi[i] = a[i].Num().Int64(), b[i].Num().Int64()
			if z.lo[i] >= z.hi[i] {
				return nil, al.Reject(al.Invalid)
			}
			axis[i] = append(axis[i], z.lo[i], z.hi[i])
		}
		bs = append(bs, z)
	}
	for i := range axis {
		sort.Slice(axis[i], func(a, b int) bool { return axis[i][a] < axis[i][b] })
		z := []int64{}
		for _, x := range axis[i] {
			if len(z) == 0 || x != z[len(z)-1] {
				z = append(z, x)
			}
		}
		axis[i] = z
	}
	volume := new(big.Int)
	for i := 0; i+1 < len(axis[0]); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := 0; j+1 < len(axis[1]); j++ {
			for k := 0; k+1 < len(axis[2]); k++ {
				p := [3]int64{axis[0][i], axis[1][j], axis[2][k]}
				for _, b := range bs {
					if p[0] >= b.lo[0] && p[0] < b.hi[0] && p[1] >= b.lo[1] && p[1] < b.hi[1] && p[2] >= b.lo[2] && p[2] < b.hi[2] {
						z := big.NewInt(axis[0][i+1] - p[0])
						z.Mul(z, big.NewInt(axis[1][j+1]-p[1]))
						z.Mul(z, big.NewInt(axis[2][k+1]-p[2]))
						volume.Add(volume, z)
						break
					}
				}
			}
		}
	}
	return wave12Finish(ctx, al.Inputs{"volume": volume.String()})
}
func g100Tetra(ctx context.Context, v any) ([]g100V, *big.Rat, error) {
	p, e := g100Points(ctx, v, 4, 4, true)
	if e != nil {
		return nil, nil, e
	}
	d := g100Dot(g100Sub(p[1], p[0]), g100Cross(g100Sub(p[2], p[0]), g100Sub(p[3], p[0])))
	if d.Sign() == 0 {
		return nil, nil, al.Reject(al.Invalid)
	}
	return p, d, nil
}
func g100Moments(ctx context.Context, in al.Inputs) (any, error) {
	p, d, e := g100Tetra(ctx, in["vertices"])
	if e != nil {
		return nil, e
	}
	sum := g100Zero()
	for _, v := range p {
		sum = g100Add(sum, v)
	}
	mu := g100Scale(sum, g100Quo(g100R(1), g100R(4)))
	cov := [3][3]*big.Rat{}
	raw := [3][3]*big.Rat{}
	tr := g100R(0)
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			z := g100Times(sum[i], sum[j])
			for _, v := range p {
				z.Add(z, g100Times(v[i], v[j]))
			}
			raw[i][j] = g100Quo(z, g100R(20))
			cov[i][j] = g100Minus(raw[i][j], g100Times(mu[i], mu[j]))
			if i == j {
				tr.Add(tr, cov[i][j])
			}
		}
	}
	R, C, I := [][]string{}, [][]string{}, [][]string{}
	for i := 0; i < 3; i++ {
		rr, cc, ii := []string{}, []string{}, []string{}
		for j := 0; j < 3; j++ {
			rr = append(rr, raw[i][j].RatString())
			cc = append(cc, cov[i][j].RatString())
			z := new(big.Rat).Neg(cov[i][j])
			if i == j {
				z.Add(z, tr)
			}
			ii = append(ii, z.RatString())
		}
		R = append(R, rr)
		C = append(C, cc)
		I = append(I, ii)
	}
	return wave12Finish(ctx, al.Inputs{"volume": g100Quo(new(big.Rat).Abs(d), g100R(6)).RatString(), "centroid": g100Wire(mu), "raw_second_moment": R, "centroidal_covariance": C, "unit_mass_centroidal_inertia": I})
}
func g100Proj(n g100V) (int, int) {
	for i := 0; i < 3; i++ {
		if n[i].Sign() != 0 {
			return (i + 1) % 3, (i + 2) % 3
		}
	}
	return 0, 1
}
func g100Hull2(p []g100V, ids []int, n g100V) []int {
	x, y := g100Proj(n)
	q := append([]int{}, ids...)
	sort.Slice(q, func(i, j int) bool {
		a, b := p[q[i]], p[q[j]]
		if c := a[x].Cmp(b[x]); c != 0 {
			return c < 0
		}
		if c := a[y].Cmp(b[y]); c != 0 {
			return c < 0
		}
		return q[i] < q[j]
	})
	if len(q) <= 1 {
		return q
	}
	turn := func(i, j, k int) int {
		a, b, c := p[i], p[j], p[k]
		return g100Minus(g100Times(g100Minus(b[x], a[x]), g100Minus(c[y], a[y])), g100Times(g100Minus(b[y], a[y]), g100Minus(c[x], a[x]))).Sign()
	}
	build := func(a []int) []int {
		z := []int{}
		for _, i := range a {
			for len(z) >= 2 && turn(z[len(z)-2], z[len(z)-1], i) <= 0 {
				z = z[:len(z)-1]
			}
			z = append(z, i)
		}
		return z
	}
	lo := build(q)
	reverse := append([]int{}, q...)
	for i, j := 0, len(reverse)-1; i < j; i, j = i+1, j-1 {
		reverse[i], reverse[j] = reverse[j], reverse[i]
	}
	hi := build(reverse)
	return append(lo[:len(lo)-1], hi[:len(hi)-1]...)
}
func g100Section(ctx context.Context, in al.Inputs) (any, error) {
	p, _, e := g100Tetra(ctx, in["vertices"])
	if e != nil {
		return nil, e
	}
	n, d, e := g100Plane(ctx, in)
	if e != nil {
		return nil, e
	}
	s := make([]*big.Rat, 4)
	q := []g100V{}
	seen := map[string]bool{}
	add := func(v g100V) {
		k := g100Key(v)
		if !seen[k] {
			seen[k] = true
			q = append(q, v)
		}
	}
	for i, v := range p {
		s[i] = g100Minus(g100Dot(n, v), d)
		if s[i].Sign() == 0 {
			add(v)
		}
	}
	for i := 0; i < 4; i++ {
		for j := i + 1; j < 4; j++ {
			if s[i].Sign()*s[j].Sign() < 0 {
				add(g100At(p[i], p[j], g100Quo(s[i], g100Minus(s[i], s[j]))))
			}
		}
	}
	ids := []int{}
	for i := range q {
		ids = append(ids, i)
	}
	if len(ids) > 0 {
		ids = g100Hull2(q, ids, n)
	}
	v := [][]string{}
	area := g100Zero()
	for i, j := range ids {
		v = append(v, g100Wire(q[j]))
		if len(ids) >= 3 {
			area = g100Add(area, g100Cross(q[j], q[ids[(i+1)%len(ids)]]))
		}
	}
	kind := "none"
	switch len(ids) {
	case 1:
		kind = "point"
	case 2:
		kind = "segment"
	case 3, 4:
		kind = "polygon"
	}
	return wave12Finish(ctx, al.Inputs{"kind": kind, "vertices": v, "area_squared": g100Quo(g100Norm(area), g100R(4)).RatString()})
}
func g100Hull(ctx context.Context, in al.Inputs) (any, error) {
	p, e := g100Points(ctx, in["points"], 4, 16, true)
	if e != nil {
		return nil, e
	}
	n := len(p)
	facets := map[uint64][]int{}
	full := false
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := i + 1; j < n; j++ {
			for k := j + 1; k < n; k++ {
				normal := g100Cross(g100Sub(p[j], p[i]), g100Sub(p[k], p[i]))
				if g100Norm(normal).Sign() == 0 {
					continue
				}
				pos, neg := false, false
				mask := uint64(0)
				ids := []int{}
				for t, v := range p {
					s := g100Dot(normal, g100Sub(v, p[i])).Sign()
					if s > 0 {
						pos = true
					} else if s < 0 {
						neg = true
					} else {
						mask |= 1 << t
						ids = append(ids, t)
					}
				}
				if pos || neg {
					full = true
				}
				if pos && neg || !pos && !neg {
					continue
				}
				if _, ok := facets[mask]; !ok {
					h := g100Hull2(p, ids, normal)
					sort.Ints(h)
					facets[mask] = h
				}
			}
		}
	}
	if !full {
		return nil, al.Reject(al.Invalid)
	}
	keys := []uint64{}
	for x := range facets {
		keys = append(keys, x)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	out := []al.Inputs{}
	for _, m := range keys {
		v := []int64{}
		cop := []int64{}
		for _, j := range facets[m] {
			v = append(v, int64(j))
		}
		for i := 0; i < n; i++ {
			if m&(1<<i) != 0 {
				cop = append(cop, int64(i))
			}
		}
		out = append(out, al.Inputs{"vertices": v, "coplanar_points": cop})
	}
	return wave12Finish(ctx, al.Inputs{"facets": out})
}
func g100Circum(p []g100V) (g100V, *big.Rat, bool) {
	if len(p) == 1 {
		return p[0], g100R(0), true
	}
	k := len(p) - 1
	u := make([]g100V, k)
	for i := range u {
		u[i] = g100Sub(p[i+1], p[0])
	}
	A := make([][]*big.Rat, k)
	for i := range A {
		A[i] = make([]*big.Rat, k+1)
		for j := 0; j < k; j++ {
			A[i][j] = g100Dot(u[i], u[j])
		}
		A[i][k] = g100Quo(g100Norm(u[i]), g100R(2))
	}
	for i := 0; i < k; i++ {
		j := i
		for j < k && A[j][i].Sign() == 0 {
			j++
		}
		if j == k {
			return g100V{}, nil, false
		}
		A[j], A[i] = A[i], A[j]
		s := new(big.Rat).Set(A[i][i])
		for z := i; z <= k; z++ {
			A[i][z] = g100Quo(A[i][z], s)
		}
		for j = 0; j < k; j++ {
			if j == i {
				continue
			}
			s = new(big.Rat).Set(A[j][i])
			for z := i; z <= k; z++ {
				A[j][z] = g100Minus(A[j][z], g100Times(s, A[i][z]))
			}
		}
	}
	c := p[0]
	for i, v := range u {
		c = g100Add(c, g100Scale(v, A[i][k]))
	}
	return c, g100Dist(c, p[0]), true
}
func g100Pop(m int) int {
	n := 0
	for m != 0 {
		n++
		m &= m - 1
	}
	return n
}
func g100Ids(m, n int) []int64 {
	a := []int64{}
	for i := 0; i < n; i++ {
		if m&(1<<i) != 0 {
			a = append(a, int64(i))
		}
	}
	return a
}
func g100Sphere(ctx context.Context, in al.Inputs) (any, error) {
	p, e := g100Points(ctx, in["points"], 1, 12, true)
	if e != nil {
		return nil, e
	}
	n := len(p)
	var best *big.Rat
	var center g100V
	support := 0
	for m := 1; m < (1 << n); m++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if g100Pop(m) > 4 {
			continue
		}
		q := []g100V{}
		for i, v := range p {
			if m&(1<<i) != 0 {
				q = append(q, v)
			}
		}
		c, r, ok := g100Circum(q)
		if !ok || best != nil && r.Cmp(best) >= 0 {
			continue
		}
		ok = true
		for _, v := range p {
			if g100Dist(c, v).Cmp(r) > 0 {
				ok = false
				break
			}
		}
		if ok {
			best, center, support = r, c, m
		}
	}
	if best == nil {
		return nil, al.Reject(al.Failed)
	}
	return wave12Finish(ctx, al.Inputs{"center": g100Wire(center), "radius_squared": best.RatString(), "support": g100Ids(support, n)})
}
func g100Delaunay(ctx context.Context, in al.Inputs) (any, error) {
	p, e := g100Points(ctx, in["points"], 4, 10, true)
	if e != nil {
		return nil, e
	}
	n := len(p)
	out := [][]int64{}
	for m := 1; m < (1 << n); m++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if g100Pop(m) != 4 {
			continue
		}
		q := []g100V{}
		for i, v := range p {
			if m&(1<<i) != 0 {
				q = append(q, v)
			}
		}
		c, r, ok := g100Circum(q)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		empty := true
		for i, v := range p {
			if m&(1<<i) != 0 {
				continue
			}
			s := g100Dist(c, v).Cmp(r)
			if s == 0 {
				return nil, al.Reject(al.Invalid)
			}
			if s < 0 {
				empty = false
			}
		}
		if empty {
			out = append(out, g100Ids(m, n))
		}
	}
	return wave12Finish(ctx, al.Inputs{"tetrahedra": out})
}
func g100Voxel(ctx context.Context, in al.Inputs) (any, error) {
	a, e := r80Ints(ctx, in["dimensions"], 3, 3)
	if e != nil {
		return nil, e
	}
	dim := [3]int{}
	for i, v := range a {
		if v < 1 {
			return nil, al.Reject(al.Invalid)
		}
		if v > 16 {
			return nil, al.Reject(al.Limit)
		}
		dim[i] = int(v)
	}
	rows, ok := in["occupied"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	type cell [3]int
	solids := map[cell]bool{}
	for _, row := range rows {
		r, e := r80Ints(ctx, row, 3, 3)
		if e != nil {
			return nil, e
		}
		p := cell{}
		for i, v := range r {
			if v < 0 || v >= int64(dim[i]) {
				return nil, al.Reject(al.Invalid)
			}
			p[i] = int(v)
		}
		if solids[p] {
			return nil, al.Reject(al.Invalid)
		}
		solids[p] = true
	}
	dirs := []cell{{1, 0, 0}, {-1, 0, 0}, {0, 1, 0}, {0, -1, 0}, {0, 0, 1}, {0, 0, -1}}
	plus := func(a, b cell) cell { return cell{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
	valid := func(p cell) bool {
		for i, x := range p {
			if x < -1 || x > dim[i] {
				return false
			}
		}
		return true
	}
	seen := map[cell]bool{}
	flood := func(start cell) (int64, int64, error) {
		queue := []cell{start}
		seen[start] = true
		faces := int64(0)
		for i := 0; i < len(queue); i++ {
			if ctx.Err() != nil {
				return 0, 0, al.Reject(al.Canceled)
			}
			for _, d := range dirs {
				q := plus(queue[i], d)
				if !valid(q) {
					continue
				}
				if solids[q] {
					faces++
					continue
				}
				if !seen[q] {
					seen[q] = true
					queue = append(queue, q)
				}
			}
		}
		return int64(len(queue)), faces, nil
	}
	_, ex, e := flood(cell{-1, -1, -1})
	if e != nil {
		return nil, e
	}
	cav := []al.Inputs{}
	inter := int64(0)
	for x := 0; x < dim[0]; x++ {
		for y := 0; y < dim[1]; y++ {
			for z := 0; z < dim[2]; z++ {
				p := cell{x, y, z}
				if solids[p] || seen[p] {
					continue
				}
				n, f, e := flood(p)
				if e != nil {
					return nil, e
				}
				inter += f
				cav = append(cav, al.Inputs{"first": []int64{int64(x), int64(y), int64(z)}, "cells": n, "faces": f})
			}
		}
	}
	return wave12Finish(ctx, al.Inputs{"exterior_faces": ex, "cavity_faces": inter, "cavities": cav, "occupied_count": int64(len(solids))})
}

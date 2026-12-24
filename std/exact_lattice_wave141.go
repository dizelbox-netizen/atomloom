package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
	"strings"
)

type l141R = big.Rat

func l141I(x int64) *l141R       { return new(l141R).SetInt64(x) }
func l141Add(a, b *l141R) *l141R { return new(l141R).Add(a, b) }
func l141Sub(a, b *l141R) *l141R { return new(l141R).Sub(a, b) }
func l141Mul(a, b *l141R) *l141R { return new(l141R).Mul(a, b) }
func l141Div(a, b *l141R) *l141R { return new(l141R).Quo(a, b) }
func l141Neg(a *l141R) *l141R    { return new(l141R).Neg(a) }
func l141A(v any, lo, hi int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func l141N(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func l141Rat(v any) (*l141R, error) {
	if x, ok := v.(int64); ok {
		if x < -1000000 || x > 1000000 {
			return nil, al.Reject(al.Limit)
		}
		return l141I(x), nil
	}
	s, ok := v.(string)
	if !ok || len(s) > 32 {
		return nil, al.Reject(al.Invalid)
	}
	ps := strings.Split(s, "/")
	if len(ps) > 2 {
		return nil, al.Reject(al.Invalid)
	}
	for i, p := range ps {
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
	q, ok := new(l141R).SetString(s)
	if !ok || q.RatString() != s || q.Num().BitLen() > 48 || q.Denom().BitLen() > 48 {
		return nil, al.Reject(al.Invalid)
	}
	return q, nil
}
func l141Check(c context.Context, in al.Inputs, n int) error {
	if c.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func l141Vec(n int) []*l141R {
	a := make([]*l141R, n)
	for i := range a {
		a[i] = l141I(0)
	}
	return a
}
func l141Mat(n, m int) [][]*l141R {
	a := make([][]*l141R, n)
	for i := range a {
		a[i] = l141Vec(m)
	}
	return a
}
func l141Read(v any, n int) ([]*l141R, error) {
	a, e := l141A(v, n, n)
	if e != nil {
		return nil, e
	}
	r := make([]*l141R, n)
	for i, x := range a {
		r[i], e = l141Rat(x)
		if e != nil {
			return nil, e
		}
	}
	return r, nil
}
func l141Ints(v any, n int, lo, hi int64) ([]int64, error) {
	a, e := l141A(v, n, n)
	if e != nil {
		return nil, e
	}
	r := make([]int64, n)
	for i, x := range a {
		r[i], e = l141N(x, lo, hi)
		if e != nil {
			return nil, e
		}
	}
	return r, nil
}
func l141Wire(a []*l141R) []any {
	r := make([]any, len(a))
	for i, x := range a {
		r[i] = x.RatString()
	}
	return r
}
func l141WM(a [][]*l141R) []any {
	r := make([]any, len(a))
	for i, x := range a {
		r[i] = l141Wire(x)
	}
	return r
}
func l141IW(a []int64) []any {
	r := make([]any, len(a))
	for i, x := range a {
		r[i] = x
	}
	return r
}
func l141Dot(a, b []*l141R) *l141R {
	s := l141I(0)
	for i, x := range a {
		s = l141Add(s, l141Mul(x, b[i]))
	}
	return s
}
func l141Scale(a []*l141R, k *l141R) []*l141R {
	r := make([]*l141R, len(a))
	for i, x := range a {
		r[i] = l141Mul(x, k)
	}
	return r
}
func l141Minus(a, b []*l141R) []*l141R {
	r := make([]*l141R, len(a))
	for i, x := range a {
		r[i] = l141Sub(x, b[i])
	}
	return r
}
func l141Gram(a [][]*l141R) [][]*l141R {
	r := l141Mat(len(a), len(a))
	for i, x := range a {
		for j, y := range a {
			r[i][j] = l141Dot(x, y)
		}
	}
	return r
}
func l141Inverse(a [][]*l141R) ([][]*l141R, *l141R, error) {
	n := len(a)
	w := l141Mat(n, 2*n)
	for i := range a {
		copy(w[i], a[i])
		w[i][n+i] = l141I(1)
	}
	det := l141I(1)
	for j := 0; j < n; j++ {
		p := j
		for p < n && w[p][j].Sign() == 0 {
			p++
		}
		if p == n {
			return nil, nil, al.Reject(al.Invalid)
		}
		if p != j {
			w[p], w[j] = w[j], w[p]
			det = l141Neg(det)
		}
		z := w[j][j]
		det = l141Mul(det, z)
		for k := j; k < 2*n; k++ {
			w[j][k] = l141Div(w[j][k], z)
		}
		for i := 0; i < n; i++ {
			if i == j {
				continue
			}
			z := w[i][j]
			for k := j; k < 2*n; k++ {
				w[i][k] = l141Sub(w[i][k], l141Mul(z, w[j][k]))
			}
		}
	}
	r := l141Mat(n, n)
	for i := range r {
		copy(r[i], w[i][n:])
	}
	return r, det, nil
}
func l141Transpose(a [][]*l141R) [][]*l141R {
	r := l141Mat(len(a[0]), len(a))
	for i, row := range a {
		for j, x := range row {
			r[j][i] = x
		}
	}
	return r
}

// Basis row vectors; dual row vectors are transpose(inverse(B)).
func l141Basis(v any) ([][]*l141R, [][]*l141R, *l141R, error) {
	a, e := l141A(v, 2, 4)
	if e != nil {
		return nil, nil, nil, e
	}
	n := len(a)
	b := l141Mat(n, n)
	for i, row := range a {
		r, e := l141Ints(row, n, -64, 64)
		if e != nil {
			return nil, nil, nil, e
		}
		for j, x := range r {
			b[i][j] = l141I(x)
		}
	}
	iv, det, e := l141Inverse(b)
	if e != nil {
		return nil, nil, nil, e
	}
	return b, l141Transpose(iv), new(l141R).Abs(det), nil
}
func l141Dual(c context.Context, in al.Inputs) (any, error) {
	if e := l141Check(c, in, 1); e != nil {
		return nil, e
	}
	b, d, v, e := l141Basis(in["basis"])
	if e != nil {
		return nil, e
	}
	return al.Inputs{"dual_basis": l141WM(d), "gram": l141WM(l141Gram(b)), "dual_gram": l141WM(l141Gram(d)), "covolume": v.RatString()}, nil
}
func l141Floor(a *l141R) *big.Int { return new(big.Int).Div(a.Num(), a.Denom()) }
func l141Round(a *l141R) *big.Int { return l141Floor(l141Add(a, l141Div(l141I(1), l141I(2)))) }
func l141GS(b [][]*l141R) ([][]*l141R, []*l141R) {
	n := len(b)
	mu := l141Mat(n, n)
	u := l141Mat(n, n)
	norm := l141Vec(n)
	for i := range b {
		copy(u[i], b[i])
		for j := 0; j < i; j++ {
			mu[i][j] = l141Div(l141Dot(b[i], u[j]), norm[j])
			u[i] = l141Minus(u[i], l141Scale(u[j], mu[i][j]))
		}
		norm[i] = l141Dot(u[i], u[i])
	}
	return mu, norm
}
func l141LLL(c context.Context, in al.Inputs) (any, error) {
	if e := l141Check(c, in, 2); e != nil {
		return nil, e
	}
	b, _, _, e := l141Basis(in["basis"])
	if e != nil {
		return nil, e
	}
	deltaRaw, ok := in["delta"].(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	delta, e := l141Rat(deltaRaw)
	if e != nil {
		return nil, e
	}
	if delta.Cmp(l141Div(l141I(1), l141I(2))) < 0 || delta.Cmp(l141I(1)) >= 0 {
		return nil, al.Reject(al.Invalid)
	}
	n := len(b)
	u := l141Mat(n, n)
	for i := range u {
		u[i][i] = l141I(1)
	}
	k, steps := 1, 0
	for k < n {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		steps++
		if steps > 1024 {
			return nil, al.Reject(al.Limit)
		}
		mu, norm := l141GS(b)
		for j := k - 1; j >= 0; j-- {
			q := new(l141R).SetInt(l141Round(mu[k][j]))
			if q.Sign() != 0 {
				b[k] = l141Minus(b[k], l141Scale(b[j], q))
				u[k] = l141Minus(u[k], l141Scale(u[j], q))
				for _, row := range [][]*l141R{b[k], u[k]} {
					for _, x := range row {
						if x.Num().BitLen() > 4096 {
							return nil, al.Reject(al.Limit)
						}
					}
				}
				mu, norm = l141GS(b)
			}
		}
		if norm[k].Cmp(l141Mul(l141Sub(delta, l141Mul(mu[k][k-1], mu[k][k-1])), norm[k-1])) >= 0 {
			k++
		} else {
			b[k], b[k-1] = b[k-1], b[k]
			u[k], u[k-1] = u[k-1], u[k]
			if k > 1 {
				k--
			}
		}
	}
	mu, norm := l141GS(b)
	return al.Inputs{"basis": l141WM(b), "transform": l141WM(u), "mu": l141WM(mu), "orthogonal_norm_squared": l141Wire(norm)}, nil
}
func l141GCD(a, b int64) int64 {
	if a < 0 {
		a = -a
	}
	if b < 0 {
		b = -b
	}
	for b != 0 {
		a, b = b, a%b
	}
	return a
}
func l141LCM(a, b int64) int64 { return a / l141GCD(a, b) * b }
func l141Mod(a, m int64) int64 {
	a %= m
	if a < 0 {
		a += m
	}
	return a
}
func l141HNF(v any) ([3]int64, error) {
	var h [3]int64
	a, e := l141A(v, 2, 32)
	if e != nil {
		return h, e
	}
	p := [][]int64{}
	for _, row := range a {
		x, e := l141Ints(row, 2, -64, 64)
		if e != nil {
			return h, e
		}
		p = append(p, x)
	}
	D := int64(0)
	for i, x := range p {
		for _, y := range p[:i] {
			D = l141GCD(D, x[0]*y[1]-x[1]*y[0])
		}
	}
	if D == 0 {
		return h, al.Reject(al.Invalid)
	}
	g := big.NewInt(0)
	x0 := big.NewInt(0)
	for _, r := range p {
		a, b := new(big.Int), new(big.Int)
		ng := new(big.Int).GCD(a, b, g, big.NewInt(r[1]))
		x0 = new(big.Int).Add(new(big.Int).Mul(a, x0), new(big.Int).Mul(b, big.NewInt(r[0])))
		g = ng
	}
	if g.Sign() == 0 {
		return h, al.Reject(al.Invalid)
	}
	c := g.Int64()
	a0 := D / c
	return [3]int64{a0, new(big.Int).Mod(x0, big.NewInt(a0)).Int64(), c}, nil
}
func l141HWire(h [3]int64) []any { return []any{[]any{h[0], int64(0)}, []any{h[1], h[2]}} }
func l141HCoords(h [3]int64, x, y int64) (int64, int64, bool) {
	if y%h[2] != 0 {
		return 0, 0, false
	}
	v := y / h[2]
	w := x - h[1]*v
	if w%h[0] != 0 {
		return 0, 0, false
	}
	return w / h[0], v, true
}
func l141Canonical(c context.Context, in al.Inputs) (any, error) {
	if e := l141Check(c, in, 1); e != nil {
		return nil, e
	}
	h, e := l141HNF(in["generators"])
	if e != nil {
		return nil, e
	}
	rows := in["generators"].([]any)
	coords := []any{}
	for _, row := range rows {
		x, _ := l141Ints(row, 2, -64, 64)
		u, v, ok := l141HCoords(h, x[0], x[1])
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		coords = append(coords, []any{u, v})
	}
	return al.Inputs{"basis": l141HWire(h), "index": h[0] * h[2], "generator_coordinates": coords}, nil
}
func l141Intersection(c context.Context, in al.Inputs) (any, error) {
	if e := l141Check(c, in, 2); e != nil {
		return nil, e
	}
	a, e := l141HNF(in["left"])
	if e != nil {
		return nil, e
	}
	b, e := l141HNF(in["right"])
	if e != nil {
		return nil, e
	}
	xstep := l141LCM(a[0], b[0])
	ystep := l141LCM(a[2], b[2])
	period := l141LCM(a[0]*a[2], b[0]*b[2])
	if xstep > 200000 || period/ystep > 200000/xstep {
		return nil, al.Reject(al.Limit)
	}
	for y := ystep; y <= period; y += ystep {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for x := int64(0); x < xstep; x++ {
			_, _, ok := l141HCoords(a, x, y)
			_, _, ok2 := l141HCoords(b, x, y)
			if ok && ok2 {
				h := [3]int64{xstep, x, y}
				w := []any{}
				for _, p := range [][2]int64{{xstep, 0}, {x, y}} {
					u, v, _ := l141HCoords(a, p[0], p[1])
					s, t, _ := l141HCoords(b, p[0], p[1])
					w = append(w, al.Inputs{"left": []any{u, v}, "right": []any{s, t}})
				}
				return al.Inputs{"basis": l141HWire(h), "index": xstep * y, "left_basis": l141HWire(a), "right_basis": l141HWire(b), "coordinates": w}, nil
			}
		}
	}
	return nil, al.Reject(al.Invalid)
}
func l141CeilSqrt(a *l141R) (int64, error) {
	if a.Sign() < 0 {
		return 0, al.Reject(al.Invalid)
	}
	q := new(big.Int).Quo(a.Num(), a.Denom())
	r := new(big.Int).Sqrt(q)
	if new(big.Int).Mul(new(big.Int).Mul(new(big.Int).Set(r), r), a.Denom()).Cmp(a.Num()) < 0 {
		r.Add(r, big.NewInt(1))
	}
	if !r.IsInt64() || r.Int64() > 1000000 {
		return 0, al.Reject(al.Limit)
	}
	return r.Int64(), nil
}
func l141Point(b [][]*l141R, z []int64) []*l141R {
	r := l141Vec(len(b))
	for i, x := range z {
		for j, v := range b[i] {
			r[j] = l141Add(r[j], l141Mul(l141I(x), v))
		}
	}
	return r
}
func l141Box(c context.Context, lo, hi []int64, cap int64, fn func([]int64) error) error {
	product := int64(1)
	for i, x := range lo {
		if hi[i] < x {
			return al.Reject(al.Invalid)
		}
		w := hi[i] - x + 1
		if w <= 0 || product > cap/w {
			return al.Reject(al.Limit)
		}
		product *= w
	}
	z := append([]int64(nil), lo...)
	for k := int64(0); k < product; k++ {
		if c.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if e := fn(z); e != nil {
			return e
		}
		for j := len(z) - 1; j >= 0; j-- {
			if z[j] < hi[j] {
				z[j]++
				break
			}
			z[j] = lo[j]
		}
	}
	return nil
}
func l141CVP(c context.Context, in al.Inputs) (any, error) {
	if e := l141Check(c, in, 2); e != nil {
		return nil, e
	}
	b, d, _, e := l141Basis(in["basis"])
	if e != nil {
		return nil, e
	}
	n := len(b)
	t, e := l141Read(in["target"], n)
	if e != nil {
		return nil, e
	}
	q := l141Vec(n)
	initial := make([]int64, n)
	for i, v := range d {
		q[i] = l141Dot(v, t)
		x := l141Round(q[i])
		if !x.IsInt64() || x.Int64() < -1000000 || x.Int64() > 1000000 {
			return nil, al.Reject(al.Limit)
		}
		initial[i] = x.Int64()
	}
	z := l141Minus(l141Point(b, initial), t)
	radius := l141Dot(z, z)
	lo, hi := make([]int64, n), make([]int64, n)
	for i, v := range d {
		r, e := l141CeilSqrt(l141Mul(radius, l141Dot(v, v)))
		if e != nil {
			return nil, e
		}
		f := l141Floor(q[i])
		if !f.IsInt64() {
			return nil, al.Reject(al.Limit)
		}
		lo[i] = f.Int64() - r
		hi[i] = f.Int64() + 1 + r
	}
	best := radius
	ties := []any{}
	e = l141Box(c, lo, hi, 200000, func(x []int64) error {
		p := l141Point(b, x)
		v := l141Minus(p, t)
		w := l141Dot(v, v)
		if w.Cmp(best) < 0 {
			best = w
			ties = []any{}
		}
		if w.Cmp(best) == 0 {
			if len(ties) == 4096 {
				return al.Reject(al.Limit)
			}
			ties = append(ties, al.Inputs{"coefficients": l141IW(x), "point": l141Wire(p)})
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return al.Inputs{"initial_coefficients": l141IW(initial), "initial_distance_squared": radius.RatString(), "box_min": l141IW(lo), "box_max": l141IW(hi), "distance_squared": best.RatString(), "minimizers": ties}, nil
}
func l141Composite(c context.Context, in al.Inputs) (any, error) {
	if e := l141Check(c, in, 4); e != nil {
		return nil, e
	}
	m, e := l141N(in["modulus"], 2, 32)
	if e != nil {
		return nil, e
	}
	n, e := l141N(in["variables"], 1, 4)
	if e != nil {
		return nil, e
	}
	raw, e := l141A(in["matrix"], 0, 32)
	if e != nil {
		return nil, e
	}
	a := [][]int64{}
	for _, row := range raw {
		v, e := l141Ints(row, int(n), -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		a = append(a, v)
	}
	rhs, e := l141Ints(in["rhs"], len(a), -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	lo, hi := make([]int64, n), make([]int64, n)
	for i := range hi {
		hi[i] = m - 1
	}
	sol := []any{}
	count := int64(0)
	e = l141Box(c, lo, hi, 200000, func(x []int64) error {
		for i, r := range a {
			s := int64(0)
			for j, z := range r {
				s += z * x[j]
			}
			if l141Mod(s-rhs[i], m) != 0 {
				return nil
			}
		}
		count++
		if count <= 64 {
			sol = append(sol, l141IW(x))
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return al.Inputs{"count": count, "first_solutions": sol, "truncated_witnesses": count > 64}, nil
}

type l141Aff struct{ a, b []int64 }

func l141AffKey(x l141Aff) string {
	var s []byte
	for _, v := range x.a {
		s = append(s, byte(v))
	}
	for _, v := range x.b {
		s = append(s, byte(v))
	}
	return string(s)
}
func l141AffMul(x, y l141Aff, n int, m int64) l141Aff {
	q := l141Aff{make([]int64, n*n), make([]int64, n)}
	for i := 0; i < n; i++ {
		q.b[i] = x.b[i]
		for j := 0; j < n; j++ {
			q.b[i] += x.a[i*n+j] * y.b[j]
			for k := 0; k < n; k++ {
				q.a[i*n+k] += x.a[i*n+j] * y.a[j*n+k]
			}
		}
		q.b[i] = l141Mod(q.b[i], m)
	}
	for i := range q.a {
		q.a[i] = l141Mod(q.a[i], m)
	}
	return q
}
func l141AffWire(x l141Aff, n int) al.Inputs {
	a := []any{}
	for i := 0; i < n; i++ {
		a = append(a, l141IW(x.a[i*n:(i+1)*n]))
	}
	return al.Inputs{"matrix": a, "offset": l141IW(x.b)}
}
func l141Affine(c context.Context, in al.Inputs) (any, error) {
	if e := l141Check(c, in, 4); e != nil {
		return nil, e
	}
	n0, e := l141N(in["dimension"], 2, 3)
	if e != nil {
		return nil, e
	}
	n := int(n0)
	m, e := l141N(in["modulus"], 2, 16)
	if e != nil {
		return nil, e
	}
	point, e := l141Ints(in["point"], n, 0, m-1)
	if e != nil {
		return nil, e
	}
	raw, e := l141A(in["generators"], 0, 16)
	if e != nil {
		return nil, e
	}
	gens := []l141Aff{}
	for _, v := range raw {
		o, ok := v.(al.Inputs)
		if !ok || len(o) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		rows, e := l141A(o["matrix"], n, n)
		if e != nil {
			return nil, e
		}
		x := l141Aff{[]int64{}, nil}
		a := l141Mat(n, n)
		for i, r := range rows {
			v, e := l141Ints(r, n, 0, m-1)
			if e != nil {
				return nil, e
			}
			x.a = append(x.a, v...)
			for j, t := range v {
				a[i][j] = l141I(t)
			}
		}
		_, det, e := l141Inverse(a)
		if e != nil || l141GCD(det.Num().Int64(), m) != 1 {
			return nil, al.Reject(al.Invalid)
		}
		x.b, e = l141Ints(o["offset"], n, 0, m-1)
		if e != nil {
			return nil, e
		}
		gens = append(gens, x)
	}
	id := l141Aff{make([]int64, n*n), make([]int64, n)}
	for i := 0; i < n; i++ {
		id.a[i*n+i] = 1
	}
	group := []l141Aff{id}
	seen := map[string]bool{l141AffKey(id): true}
	for i := 0; i < len(group); i++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, g := range gens {
			x := l141AffMul(group[i], g, n, m)
			k := l141AffKey(x)
			if !seen[k] {
				if len(group) == 4096 {
					return nil, al.Reject(al.Limit)
				}
				seen[k] = true
				group = append(group, x)
			}
		}
	}
	sort.Slice(group, func(i, j int) bool { return l141AffKey(group[i]) < l141AffKey(group[j]) })
	orbit := map[string][]int64{}
	stabilizers, all := []any{}, []any{}
	for i, g := range group {
		p := make([]int64, n)
		k := []byte{}
		same := true
		for j := range p {
			p[j] = g.b[j]
			for l, x := range point {
				p[j] += g.a[j*n+l] * x
			}
			p[j] = l141Mod(p[j], m)
			k = append(k, byte(p[j]))
			if p[j] != point[j] {
				same = false
			}
		}
		orbit[string(k)] = p
		if same {
			stabilizers = append(stabilizers, int64(i))
		}
		all = append(all, l141AffWire(g, n))
	}
	keys := []string{}
	for k := range orbit {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pts := []any{}
	for _, k := range keys {
		pts = append(pts, l141IW(orbit[k]))
	}
	return al.Inputs{"order": int64(len(group)), "elements": all, "orbit": pts, "stabilizer_ordinals": stabilizers}, nil
}
func l141Shells(c context.Context, in al.Inputs) (any, error) {
	if e := l141Check(c, in, 2); e != nil {
		return nil, e
	}
	_, d, _, e := l141Basis(in["basis"])
	if e != nil {
		return nil, e
	}
	r, e := l141N(in["radius"], 0, 16)
	if e != nil {
		return nil, e
	}
	lo, hi := make([]int64, len(d)), make([]int64, len(d))
	for i := range lo {
		lo[i], hi[i] = -r, r
	}
	type shell struct {
		norm *l141R
		v    []any
	}
	groups := map[string]*shell{}
	count := int64(0)
	e = l141Box(c, lo, hi, 8192, func(z []int64) error {
		p := l141Point(d, z)
		w := l141Dot(p, p)
		if w.Sign() == 0 {
			return nil
		}
		key := w.RatString()
		g := groups[key]
		if g == nil {
			g = &shell{w, []any{}}
			groups[key] = g
		}
		g.v = append(g.v, l141IW(z))
		count++
		return nil
	})
	if e != nil {
		return nil, e
	}
	gs := []*shell{}
	for _, v := range groups {
		gs = append(gs, v)
	}
	sort.Slice(gs, func(i, j int) bool { return gs[i].norm.Cmp(gs[j].norm) < 0 })
	out := []any{}
	for _, g := range gs {
		out = append(out, al.Inputs{"norm_squared": g.norm.RatString(), "multiplicity": int64(len(g.v)), "indices": g.v})
	}
	return al.Inputs{"count": count, "shells": out}, nil
}
func l141Difference(c context.Context, in al.Inputs) (any, error) {
	if e := l141Check(c, in, 2); e != nil {
		return nil, e
	}
	r, e := l141A(in["moduli"], 1, 4)
	if e != nil {
		return nil, e
	}
	m, e := l141Ints(r, len(r), 2, 64)
	if e != nil {
		return nil, e
	}
	raw, e := l141A(in["points"], 0, 64)
	if e != nil {
		return nil, e
	}
	p := [][]int64{}
	w := []*l141R{}
	total := l141I(0)
	for _, v := range raw {
		a, e := l141A(v, 2, 2)
		if e != nil {
			return nil, e
		}
		x, e := l141Ints(a[0], len(m), 0, 63)
		if e != nil {
			return nil, e
		}
		for j, t := range x {
			if t >= m[j] {
				return nil, al.Reject(al.Invalid)
			}
		}
		q, e := l141Rat(a[1])
		if e != nil {
			return nil, e
		}
		p = append(p, x)
		w = append(w, q)
		total = l141Add(total, q)
	}
	type bin struct {
		d []int64
		n int64
		w *l141R
	}
	bins := map[string]bin{}
	for i, a := range p {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j, b := range p {
			d := make([]int64, len(m))
			k := []byte{}
			for l, x := range a {
				d[l] = l141Mod(b[l]-x, m[l])
				k = append(k, byte(d[l]))
			}
			key := string(k)
			v, ok := bins[key]
			if !ok {
				v = bin{d, 0, l141I(0)}
			}
			v.n++
			v.w = l141Add(v.w, l141Mul(w[i], w[j]))
			bins[key] = v
		}
	}
	keys := []string{}
	for k := range bins {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := []any{}
	for _, k := range keys {
		v := bins[k]
		out = append(out, al.Inputs{"difference": l141IW(v.d), "count": v.n, "weight": v.w.RatString()})
	}
	return al.Inputs{"bins": out, "total_pairs": int64(len(p) * len(p)), "total_weight": l141Mul(total, total).RatString()}, nil
}
func l141Poly(c context.Context, in al.Inputs) (any, error) {
	if e := l141Check(c, in, 3); e != nil {
		return nil, e
	}
	a, e := l141A(in["lower"], 2, 4)
	if e != nil {
		return nil, e
	}
	n := len(a)
	lo, e := l141Ints(a, n, -64, 64)
	if e != nil {
		return nil, e
	}
	hi, e := l141Ints(in["upper"], n, -64, 64)
	if e != nil {
		return nil, e
	}
	raw, e := l141A(in["inequalities"], 0, 32)
	if e != nil {
		return nil, e
	}
	coef := [][]*l141R{}
	bound := []*l141R{}
	for _, r := range raw {
		q, e := l141A(r, 2, 2)
		if e != nil {
			return nil, e
		}
		v, e := l141Read(q[0], n)
		if e != nil {
			return nil, e
		}
		w, e := l141Rat(q[1])
		if e != nil {
			return nil, e
		}
		coef = append(coef, v)
		bound = append(bound, w)
	}
	count := int64(0)
	var first, last any
	support := make([]map[int64]int64, n)
	for i := range support {
		support[i] = map[int64]int64{}
	}
	e = l141Box(c, lo, hi, 200000, func(z []int64) error {
		v := l141Vec(n)
		for i, x := range z {
			v[i] = l141I(x)
		}
		for i, a := range coef {
			if l141Dot(a, v).Cmp(bound[i]) > 0 {
				return nil
			}
		}
		count++
		if first == nil {
			first = l141IW(z)
		}
		last = l141IW(z)
		for i, x := range z {
			support[i][x]++
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	s := []any{}
	for i, m := range support {
		row := []any{}
		for x := lo[i]; x <= hi[i]; x++ {
			if m[x] != 0 {
				row = append(row, al.Inputs{"coordinate": x, "count": m[x]})
			}
		}
		s = append(s, row)
	}
	return al.Inputs{"count": count, "first": first, "last": last, "axis_support": s}, nil
}
func l141Cross(a, b []*l141R) *l141R { return l141Sub(l141Mul(a[0], b[1]), l141Mul(a[1], b[0])) }
func l141Plus(a, b []*l141R) []*l141R {
	r := make([]*l141R, len(a))
	for i, v := range a {
		r[i] = l141Add(v, b[i])
	}
	return r
}
func l141Same(a, b []*l141R) bool { return a[0].Cmp(b[0]) == 0 && a[1].Cmp(b[1]) == 0 }
func l141Clip(poly [][]*l141R, v []*l141R, h *l141R) [][]*l141R {
	if len(poly) == 0 {
		return poly
	}
	out := [][]*l141R{}
	u := poly[len(poly)-1]
	su := l141Sub(h, l141Dot(u, v))
	for _, p := range poly {
		sp := l141Sub(h, l141Dot(p, v))
		if (su.Sign() < 0) != (sp.Sign() < 0) {
			t := l141Div(su, l141Sub(su, sp))
			out = append(out, l141Plus(u, l141Scale(l141Minus(p, u), t)))
		}
		if sp.Sign() >= 0 {
			out = append(out, p)
		}
		u, su = p, sp
	}
	return out
}
func l141Clean(poly [][]*l141R) [][]*l141R {
	p := [][]*l141R{}
	for _, v := range poly {
		if len(p) == 0 || !l141Same(p[len(p)-1], v) {
			p = append(p, v)
		}
	}
	if len(p) > 1 && l141Same(p[0], p[len(p)-1]) {
		p = p[:len(p)-1]
	}
	for {
		changed := false
		if len(p) < 3 {
			break
		}
		for i, v := range p {
			a, b := p[(i+len(p)-1)%len(p)], p[(i+1)%len(p)]
			if l141Cross(l141Minus(v, a), l141Minus(b, v)).Sign() == 0 {
				p = append(p[:i], p[i+1:]...)
				changed = true
				break
			}
		}
		if !changed {
			break
		}
	}
	if len(p) == 0 {
		return p
	}
	min := 0
	for i, v := range p {
		if v[0].Cmp(p[min][0]) < 0 || v[0].Cmp(p[min][0]) == 0 && v[1].Cmp(p[min][1]) < 0 {
			min = i
		}
	}
	return append(append([][]*l141R{}, p[min:]...), p[:min]...)
}
func l141Voronoi(c context.Context, in al.Inputs) (any, error) {
	if e := l141Check(c, in, 1); e != nil {
		return nil, e
	}
	b, d, det, e := l141Basis(in["basis"])
	if e != nil {
		return nil, e
	}
	if len(b) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	half := l141Div(l141I(1), l141I(2))
	a := l141Scale(d[0], l141Mul(half, l141Dot(b[0], b[0])))
	q := l141Scale(d[1], l141Mul(half, l141Dot(b[1], b[1])))
	poly := [][]*l141R{l141NegVec(l141Plus(a, q)), l141Minus(a, q), l141Plus(a, q), l141Minus(q, a)}
	if l141Cross(l141Minus(poly[1], poly[0]), l141Minus(poly[2], poly[1])).Sign() < 0 {
		poly[1], poly[3] = poly[3], poly[1]
	}
	radius := l141I(0)
	for _, p := range poly {
		r := l141Dot(p, p)
		if r.Cmp(radius) > 0 {
			radius = r
		}
	}
	limit := l141Mul(l141I(4), radius)
	lo, hi := make([]int64, 2), make([]int64, 2)
	for i, v := range d {
		r, e := l141CeilSqrt(l141Mul(limit, l141Dot(v, v)))
		if e != nil {
			return nil, e
		}
		lo[i], hi[i] = -r, r
	}
	neighbors := int64(0)
	e = l141Box(c, lo, hi, 200000, func(z []int64) error {
		if z[0] == 0 && z[1] == 0 {
			return nil
		}
		v := l141Point(b, z)
		norm := l141Dot(v, v)
		if norm.Cmp(limit) > 0 {
			return nil
		}
		neighbors++
		poly = l141Clip(poly, v, l141Mul(half, norm))
		if len(poly) > 4096 {
			return al.Reject(al.Limit)
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	poly = l141Clean(poly)
	area := l141I(0)
	for i, p := range poly {
		area = l141Add(area, l141Cross(p, poly[(i+1)%len(poly)]))
	}
	area = l141Mul(half, area)
	if len(poly) < 3 || area.Cmp(det) != 0 {
		return nil, al.Reject(al.Invalid)
	}
	return al.Inputs{"polygon": l141WM(poly), "area": area.RatString(), "covolume": det.RatString(), "initial_radius_squared": radius.RatString(), "coefficient_bounds": l141IW(hi), "neighbors_checked": neighbors}, nil
}
func l141NegVec(a []*l141R) []*l141R { return l141Scale(a, l141I(-1)) }

func registerLatticeWave141(r *al.Registry) error {
	for _, v := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"math.compute_integer_lattice_dual_basis_gram_int", al.Ports{"basis": al.Array}, l141Dual},
		{"math.reduce_integer_lattice_basis_lll_exact_int", al.Ports{"basis": al.Array, "delta": al.String}, l141LLL},
		{"math.canonical_rank_two_lattice_column_hnf_int", al.Ports{"generators": al.Array}, l141Canonical},
		{"math.closest_lattice_vector_proven_finite_box_int", al.Ports{"basis": al.Array, "target": al.Array}, l141CVP},
		{"math.intersect_full_rank_planar_integer_lattices_int", al.Ports{"left": al.Array, "right": al.Array}, l141Intersection},
		{"math.enumerate_finite_composite_modular_linear_system_int", al.Ports{"modulus": al.Int, "variables": al.Int, "matrix": al.Array, "rhs": al.Array}, l141Composite},
		{"math.close_declared_affine_periodic_grid_symmetry_group_int", al.Ports{"dimension": al.Int, "modulus": al.Int, "point": al.Array, "generators": al.Array}, l141Affine},
		{"science.enumerate_finite_reciprocal_lattice_metric_shells_int", al.Ports{"basis": al.Array, "radius": al.Int}, l141Shells},
		{"math.periodic_weighted_point_difference_measure_int", al.Ports{"moduli": al.Array, "points": al.Array}, l141Difference},
		{"math.count_integer_points_in_bounded_rational_polyhedron_int", al.Ports{"lower": al.Array, "upper": al.Array, "inequalities": al.Array}, l141Poly},
		{"math.construct_complete_planar_lattice_voronoi_cell_int", al.Ports{"basis": al.Array}, l141Voronoi},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: v.name, Version: "1.0.0", Inputs: v.ports, Output: al.Object, Effect: al.Pure}, Apply: v.fn}); e != nil {
			return e
		}
	}
	return nil
}

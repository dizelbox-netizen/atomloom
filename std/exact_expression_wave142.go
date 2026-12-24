package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
	"strings"
)

type e142R = big.Rat

func e142I(n int64) *e142R       { return new(e142R).SetInt64(n) }
func e142Add(a, b *e142R) *e142R { return new(e142R).Add(a, b) }
func e142Sub(a, b *e142R) *e142R { return new(e142R).Sub(a, b) }
func e142Mul(a, b *e142R) *e142R { return new(e142R).Mul(a, b) }
func e142Div(a, b *e142R) *e142R { return new(e142R).Quo(a, b) }
func e142Neg(a *e142R) *e142R    { return new(e142R).Neg(a) }
func e142Abs(a *e142R) *e142R    { return new(e142R).Abs(a) }
func e142A(v any, lo, hi int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func e142N(v any, lo, hi int64) (int, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return int(x), nil
}
func e142Rat(v any) (*e142R, error) {
	if x, ok := v.(int64); ok {
		if x < -1000000 || x > 1000000 {
			return nil, al.Reject(al.Limit)
		}
		return e142I(x), nil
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
	q, ok := new(e142R).SetString(s)
	if !ok || q.RatString() != s || q.Num().BitLen() > 48 || q.Denom().BitLen() > 48 {
		return nil, al.Reject(al.Invalid)
	}
	return q, nil
}
func e142Check(c context.Context, in al.Inputs, n int) error {
	if c.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func e142Bound(a ...*e142R) error {
	for _, x := range a {
		if x.Num().BitLen() > 4096 || x.Denom().BitLen() > 4096 {
			return al.Reject(al.Limit)
		}
	}
	return nil
}
func e142Vec(n int) []*e142R {
	a := make([]*e142R, n)
	for i := range a {
		a[i] = e142I(0)
	}
	return a
}
func e142Wire(a []*e142R) []any {
	r := make([]any, len(a))
	for i, v := range a {
		r[i] = v.RatString()
	}
	return r
}
func e142Read(v any, n int) ([]*e142R, error) {
	a, e := e142A(v, n, n)
	if e != nil {
		return nil, e
	}
	r := make([]*e142R, n)
	for i, x := range a {
		r[i], e = e142Rat(x)
		if e != nil {
			return nil, e
		}
	}
	return r, nil
}

type e142Node struct {
	op   string
	a, b int
	v    *e142R
}
type e142Model struct {
	n     int
	nodes []e142Node
	out   int
}

func e142ModelRead(v any) (e142Model, error) {
	var m e142Model
	o, ok := v.(al.Inputs)
	if !ok || len(o) != 3 {
		return m, al.Reject(al.Invalid)
	}
	n, e := e142N(o["variables"], 1, 6)
	if e != nil {
		return m, e
	}
	raw, e := e142A(o["nodes"], 1, 64)
	if e != nil {
		return m, e
	}
	m.n = n
	m.out, e = e142N(o["output"], 0, int64(len(raw)-1))
	if e != nil {
		return m, e
	}
	for i, r := range raw {
		a, e := e142A(r, 2, 3)
		if e != nil {
			return m, e
		}
		op, ok := a[0].(string)
		if !ok {
			return m, al.Reject(al.Invalid)
		}
		q := e142Node{op: op}
		switch op {
		case "variable":
			if len(a) != 2 {
				return m, al.Reject(al.Invalid)
			}
			q.a, e = e142N(a[1], 0, int64(n-1))
		case "constant":
			if len(a) != 2 {
				return m, al.Reject(al.Invalid)
			}
			q.v, e = e142Rat(a[1])
		case "+", "-", "*", "/":
			if len(a) != 3 || i == 0 {
				return m, al.Reject(al.Invalid)
			}
			q.a, e = e142N(a[1], 0, int64(i-1))
			if e != nil {
				return m, e
			}
			q.b, e = e142N(a[2], 0, int64(i-1))
		default:
			return m, al.Reject(al.Invalid)
		}
		if e != nil {
			return m, e
		}
		m.nodes = append(m.nodes, q)
	}
	seen := make([]bool, len(raw))
	seen[m.out] = true
	for i := len(raw) - 1; i >= 0; i-- {
		if !seen[i] {
			return m, al.Reject(al.Invalid)
		}
		q := m.nodes[i]
		if q.op != "variable" && q.op != "constant" {
			seen[q.a], seen[q.b] = true, true
		}
	}
	return m, nil
}
func e142Eval(c context.Context, m e142Model, x, dir []*e142R) ([]*e142R, []*e142R, error) {
	v, t := e142Vec(len(m.nodes)), e142Vec(len(m.nodes))
	for i, q := range m.nodes {
		if c.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		switch q.op {
		case "variable":
			v[i], t[i] = x[q.a], dir[q.a]
		case "constant":
			v[i] = q.v
		case "+":
			v[i], t[i] = e142Add(v[q.a], v[q.b]), e142Add(t[q.a], t[q.b])
		case "-":
			v[i], t[i] = e142Sub(v[q.a], v[q.b]), e142Sub(t[q.a], t[q.b])
		case "*":
			v[i] = e142Mul(v[q.a], v[q.b])
			t[i] = e142Add(e142Mul(t[q.a], v[q.b]), e142Mul(v[q.a], t[q.b]))
		case "/":
			if v[q.b].Sign() == 0 {
				return nil, nil, al.Reject(al.Invalid)
			}
			v[i] = e142Div(v[q.a], v[q.b])
			t[i] = e142Div(e142Sub(t[q.a], e142Mul(v[i], t[q.b])), v[q.b])
		}
		if e := e142Bound(v[i], t[i]); e != nil {
			return nil, nil, e
		}
	}
	return v, t, nil
}
func e142Reverse(c context.Context, m e142Model, v, t []*e142R) ([]*e142R, []*e142R, error) {
	adj, dadj := e142Vec(len(v)), e142Vec(len(v))
	adj[m.out] = e142I(1)
	g, h := e142Vec(m.n), e142Vec(m.n)
	for i := len(v) - 1; i >= 0; i-- {
		if c.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		q := m.nodes[i]
		if q.op == "variable" {
			g[q.a] = e142Add(g[q.a], adj[i])
			h[q.a] = e142Add(h[q.a], dadj[i])
			if e := e142Bound(g[q.a], h[q.a]); e != nil {
				return nil, nil, e
			}
			continue
		}
		if q.op == "constant" {
			continue
		}
		var pa, pb, da, db *e142R
		da, db = e142I(0), e142I(0)
		switch q.op {
		case "+":
			pa, pb = e142I(1), e142I(1)
		case "-":
			pa, pb = e142I(1), e142I(-1)
		case "*":
			pa, pb = v[q.b], v[q.a]
			da, db = t[q.b], t[q.a]
		case "/":
			pa = e142Div(e142I(1), v[q.b])
			pb = e142Neg(e142Mul(v[i], pa))
			da = e142Neg(e142Mul(t[q.b], e142Mul(pa, pa)))
			db = e142Neg(e142Add(e142Mul(t[i], pa), e142Mul(v[i], da)))
		}
		for j, k := range []int{q.a, q.b} {
			p, d := pa, da
			if j == 1 {
				p, d = pb, db
			}
			adj[k] = e142Add(adj[k], e142Mul(adj[i], p))
			dadj[k] = e142Add(dadj[k], e142Add(e142Mul(dadj[i], p), e142Mul(adj[i], d)))
			if e := e142Bound(adj[k], dadj[k]); e != nil {
				return nil, nil, e
			}
		}
	}
	return g, h, nil
}
func e142Gradient(c context.Context, in al.Inputs) (any, error) {
	if e := e142Check(c, in, 2); e != nil {
		return nil, e
	}
	m, e := e142ModelRead(in["model"])
	if e != nil {
		return nil, e
	}
	x, e := e142Read(in["point"], m.n)
	if e != nil {
		return nil, e
	}
	v, t, e := e142Eval(c, m, x, e142Vec(m.n))
	if e != nil {
		return nil, e
	}
	g, _, e := e142Reverse(c, m, v, t)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"value": v[m.out].RatString(), "gradient": e142Wire(g)}, nil
}
func e142Hessian(c context.Context, in al.Inputs) (any, error) {
	if e := e142Check(c, in, 3); e != nil {
		return nil, e
	}
	m, e := e142ModelRead(in["model"])
	if e != nil {
		return nil, e
	}
	x, e := e142Read(in["point"], m.n)
	if e != nil {
		return nil, e
	}
	d, e := e142Read(in["direction"], m.n)
	if e != nil {
		return nil, e
	}
	v, t, e := e142Eval(c, m, x, d)
	if e != nil {
		return nil, e
	}
	g, h, e := e142Reverse(c, m, v, t)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"value": v[m.out].RatString(), "gradient": e142Wire(g), "directional_derivative": t[m.out].RatString(), "hessian_vector": e142Wire(h)}, nil
}
func e142Taylor(c context.Context, in al.Inputs) (any, error) {
	if e := e142Check(c, in, 4); e != nil {
		return nil, e
	}
	m, e := e142ModelRead(in["model"])
	if e != nil {
		return nil, e
	}
	x, e := e142Read(in["point"], m.n)
	if e != nil {
		return nil, e
	}
	d, e := e142Read(in["direction"], m.n)
	if e != nil {
		return nil, e
	}
	order, e := e142N(in["order"], 0, 16)
	if e != nil {
		return nil, e
	}
	v := make([][]*e142R, len(m.nodes))
	for i, q := range m.nodes {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := e142Vec(order + 1)
		switch q.op {
		case "variable":
			r[0] = x[q.a]
			if order > 0 {
				r[1] = d[q.a]
			}
		case "constant":
			r[0] = q.v
		default:
			a, b := v[q.a], v[q.b]
			if q.op == "/" && b[0].Sign() == 0 {
				return nil, al.Reject(al.Invalid)
			}
			for j := range r {
				switch q.op {
				case "+":
					r[j] = e142Add(a[j], b[j])
				case "-":
					r[j] = e142Sub(a[j], b[j])
				case "*":
					for k := 0; k <= j; k++ {
						r[j] = e142Add(r[j], e142Mul(a[k], b[j-k]))
					}
				case "/":
					r[j] = a[j]
					for k := 1; k <= j; k++ {
						r[j] = e142Sub(r[j], e142Mul(b[k], r[j-k]))
					}
					r[j] = e142Div(r[j], b[0])
				}
				if e := e142Bound(r[j]); e != nil {
					return nil, e
				}
			}
		}
		v[i] = r
	}
	return al.Inputs{"coefficients": e142Wire(v[m.out])}, nil
}

type e142Poly map[string]*e142R

func e142Const(n int, v *e142R) e142Poly {
	r := e142Poly{}
	if v.Sign() != 0 {
		r[string(make([]byte, n))] = v
	}
	return r
}
func e142PKeys(p e142Poly) []string {
	r := make([]string, 0, len(p))
	for k := range p {
		r = append(r, k)
	}
	sort.Strings(r)
	return r
}
func e142PAdd(a, b e142Poly, neg bool) (e142Poly, error) {
	r := e142Poly{}
	for k, v := range a {
		r[k] = v
	}
	for _, k := range e142PKeys(b) {
		v := b[k]
		if neg {
			v = e142Neg(v)
		}
		if old, ok := r[k]; ok {
			v = e142Add(old, v)
		}
		if e := e142Bound(v); e != nil {
			return nil, e
		}
		if v.Sign() == 0 {
			delete(r, k)
		} else {
			r[k] = v
		}
	}
	if len(r) > 256 {
		return nil, al.Reject(al.Limit)
	}
	return r, nil
}
func e142PMul(c context.Context, a, b e142Poly) (e142Poly, error) {
	r := e142Poly{}
	for _, k := range e142PKeys(a) {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, l := range e142PKeys(b) {
			z := []byte(k)
			degree := 0
			for i, x := range []byte(l) {
				z[i] += x
				degree += int(z[i])
			}
			if degree > 12 {
				return nil, al.Reject(al.Limit)
			}
			key := string(z)
			v := e142Mul(a[k], b[l])
			if old, ok := r[key]; ok {
				v = e142Add(old, v)
			}
			if e := e142Bound(v); e != nil {
				return nil, e
			}
			if v.Sign() == 0 {
				delete(r, key)
			} else {
				r[key] = v
			}
			if len(r) > 256 {
				return nil, al.Reject(al.Limit)
			}
		}
	}
	return r, nil
}
func e142PWire(p e142Poly) []any {
	r := []any{}
	for _, k := range e142PKeys(p) {
		ex := []any{}
		for _, x := range []byte(k) {
			ex = append(ex, int64(x))
		}
		r = append(r, al.Inputs{"powers": ex, "coefficient": p[k].RatString()})
	}
	return r
}

type e142Rational struct{ num, den e142Poly }

func e142Expand(c context.Context, m e142Model, rational bool) (e142Rational, bool, error) {
	v := make([]e142Rational, len(m.nodes))
	one := e142Const(m.n, e142I(1))
	for i, q := range m.nodes {
		if c.Err() != nil {
			return e142Rational{}, false, al.Reject(al.Canceled)
		}
		r := e142Rational{den: one}
		switch q.op {
		case "constant":
			r.num = e142Const(m.n, q.v)
		case "variable":
			key := make([]byte, m.n)
			key[q.a] = 1
			r.num = e142Poly{string(key): e142I(1)}
		default:
			a, b := v[q.a], v[q.b]
			if q.op == "/" && !rational {
				return r, false, al.Reject(al.Invalid)
			}
			if q.op == "/" && len(b.num) == 0 {
				return r, false, nil
			}
			var e error
			switch q.op {
			case "+", "-":
				x, e := e142PMul(c, a.num, b.den)
				if e != nil {
					return r, false, e
				}
				y, e := e142PMul(c, b.num, a.den)
				if e != nil {
					return r, false, e
				}
				r.num, e = e142PAdd(x, y, q.op == "-")
				if e != nil {
					return r, false, e
				}
				r.den, e = e142PMul(c, a.den, b.den)
				if e != nil {
					return r, false, e
				}
			case "*":
				r.num, e = e142PMul(c, a.num, b.num)
				if e != nil {
					return r, false, e
				}
				r.den, e = e142PMul(c, a.den, b.den)
				if e != nil {
					return r, false, e
				}
			case "/":
				r.num, e = e142PMul(c, a.num, b.den)
				if e != nil {
					return r, false, e
				}
				r.den, e = e142PMul(c, a.den, b.num)
				if e != nil {
					return r, false, e
				}
			}
		}
		v[i] = r
	}
	return v[m.out], true, nil
}
func e142Polynomial(c context.Context, in al.Inputs) (any, error) {
	if e := e142Check(c, in, 1); e != nil {
		return nil, e
	}
	m, e := e142ModelRead(in["model"])
	if e != nil {
		return nil, e
	}
	v, ok, e := e142Expand(c, m, false)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	return al.Inputs{"terms": e142PWire(v.num)}, nil
}
func e142Identity(c context.Context, in al.Inputs) (any, error) {
	if e := e142Check(c, in, 2); e != nil {
		return nil, e
	}
	a, e := e142ModelRead(in["left"])
	if e != nil {
		return nil, e
	}
	b, e := e142ModelRead(in["right"])
	if e != nil {
		return nil, e
	}
	if a.n != b.n {
		return nil, al.Reject(al.Invalid)
	}
	x, ok, e := e142Expand(c, a, true)
	if e != nil {
		return nil, e
	}
	y, ok2, e := e142Expand(c, b, true)
	if e != nil {
		return nil, e
	}
	if !ok || !ok2 {
		return al.Inputs{"status": "identically_undefined_operand", "difference_terms": nil}, nil
	}
	p, e := e142PMul(c, x.num, y.den)
	if e != nil {
		return nil, e
	}
	q, e := e142PMul(c, y.num, x.den)
	if e != nil {
		return nil, e
	}
	r, e := e142PAdd(p, q, true)
	if e != nil {
		return nil, e
	}
	status := "not_rational_identity"
	if len(r) == 0 {
		status = "equal_on_common_defined_domain"
	}
	return al.Inputs{"status": status, "difference_terms": e142PWire(r)}, nil
}

type e142Interval struct{ lo, hi *e142R }

func e142IV(a, b *e142R) e142Interval { return e142Interval{a, b} }
func e142Point(a *e142R) e142Interval { return e142IV(a, a) }
func e142IRead(v any) (e142Interval, error) {
	var z e142Interval
	a, e := e142A(v, 2, 2)
	if e != nil {
		return z, e
	}
	lo, e := e142Rat(a[0])
	if e != nil {
		return z, e
	}
	hi, e := e142Rat(a[1])
	if e != nil {
		return z, e
	}
	if lo.Cmp(hi) > 0 {
		return z, al.Reject(al.Invalid)
	}
	return e142IV(lo, hi), nil
}
func e142BoxRead(v any, n int) ([]e142Interval, error) {
	a, e := e142A(v, n, n)
	if e != nil {
		return nil, e
	}
	r := make([]e142Interval, n)
	for i, x := range a {
		r[i], e = e142IRead(x)
		if e != nil {
			return nil, e
		}
	}
	return r, nil
}
func e142IWire(a e142Interval) []any { return []any{a.lo.RatString(), a.hi.RatString()} }
func e142BWire(a []e142Interval) []any {
	r := []any{}
	for _, v := range a {
		r = append(r, e142IWire(v))
	}
	return r
}
func e142IMin(a, b *e142R) *e142R {
	if a.Cmp(b) < 0 {
		return a
	}
	return b
}
func e142IMax(a, b *e142R) *e142R {
	if a.Cmp(b) > 0 {
		return a
	}
	return b
}
func e142IAdd(a, b e142Interval) e142Interval {
	return e142IV(e142Add(a.lo, b.lo), e142Add(a.hi, b.hi))
}
func e142ISub(a, b e142Interval) e142Interval {
	return e142IV(e142Sub(a.lo, b.hi), e142Sub(a.hi, b.lo))
}
func e142IMul(a, b e142Interval) e142Interval {
	x := e142Mul(a.lo, b.lo)
	lo, hi := x, x
	for _, v := range []*e142R{e142Mul(a.lo, b.hi), e142Mul(a.hi, b.lo), e142Mul(a.hi, b.hi)} {
		lo, hi = e142IMin(lo, v), e142IMax(hi, v)
	}
	return e142IV(lo, hi)
}
func e142Nonzero(a e142Interval) bool { return a.lo.Sign() > 0 || a.hi.Sign() < 0 }
func e142IDiv(a, b e142Interval) e142Interval {
	return e142IMul(a, e142IV(e142Div(e142I(1), b.hi), e142Div(e142I(1), b.lo)))
}
func e142Intersect(a, b e142Interval) (e142Interval, bool) {
	r := e142IV(e142IMax(a.lo, b.lo), e142IMin(a.hi, b.hi))
	return r, r.lo.Cmp(r.hi) <= 0
}
func e142Forward(c context.Context, m e142Model, x []e142Interval) ([]e142Interval, int, error) {
	v := make([]e142Interval, len(m.nodes))
	for i, q := range m.nodes {
		if c.Err() != nil {
			return nil, -1, al.Reject(al.Canceled)
		}
		switch q.op {
		case "variable":
			v[i] = x[q.a]
		case "constant":
			v[i] = e142Point(q.v)
		case "+":
			v[i] = e142IAdd(v[q.a], v[q.b])
		case "-":
			v[i] = e142ISub(v[q.a], v[q.b])
		case "*":
			v[i] = e142IMul(v[q.a], v[q.b])
		case "/":
			if !e142Nonzero(v[q.b]) {
				return nil, i, nil
			}
			v[i] = e142IDiv(v[q.a], v[q.b])
		}
		if e := e142Bound(v[i].lo, v[i].hi); e != nil {
			return nil, -1, e
		}
	}
	return v, -1, nil
}
func e142IntervalEval(c context.Context, in al.Inputs) (any, error) {
	if e := e142Check(c, in, 2); e != nil {
		return nil, e
	}
	m, e := e142ModelRead(in["model"])
	if e != nil {
		return nil, e
	}
	x, e := e142BoxRead(in["box"], m.n)
	if e != nil {
		return nil, e
	}
	v, bad, e := e142Forward(c, m, x)
	if e != nil {
		return nil, e
	}
	if bad >= 0 {
		return al.Inputs{"status": "unknown_zero_denominator", "node": int64(bad), "range": nil}, nil
	}
	return al.Inputs{"status": "enclosed", "node": nil, "range": e142IWire(v[m.out])}, nil
}

type e142AffineForm struct {
	center *e142R
	coef   []*e142R
}

func e142AFFRadius(a e142AffineForm) *e142R {
	r := e142I(0)
	for _, x := range a.coef {
		r = e142Add(r, e142Abs(x))
	}
	return r
}
func e142Affine(c context.Context, in al.Inputs) (any, error) {
	if e := e142Check(c, in, 2); e != nil {
		return nil, e
	}
	m, e := e142ModelRead(in["model"])
	if e != nil {
		return nil, e
	}
	x, e := e142BoxRead(in["box"], m.n)
	if e != nil {
		return nil, e
	}
	n := m.n + len(m.nodes)
	v := make([]e142AffineForm, len(m.nodes))
	half := e142Div(e142I(1), e142I(2))
	for i, q := range m.nodes {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := e142AffineForm{e142I(0), e142Vec(n)}
		switch q.op {
		case "variable":
			r.center = e142Mul(half, e142Add(x[q.a].lo, x[q.a].hi))
			r.coef[q.a] = e142Mul(half, e142Sub(x[q.a].hi, x[q.a].lo))
		case "constant":
			r.center = q.v
		case "/":
			return nil, al.Reject(al.Invalid)
		case "+", "-":
			a, b := v[q.a], v[q.b]
			f := e142Add
			if q.op == "-" {
				f = e142Sub
			}
			r.center = f(a.center, b.center)
			for j := range r.coef {
				r.coef[j] = f(a.coef[j], b.coef[j])
			}
		case "*":
			a, b := v[q.a], v[q.b]
			r.center = e142Mul(a.center, b.center)
			for j := range r.coef {
				r.coef[j] = e142Add(e142Mul(a.center, b.coef[j]), e142Mul(b.center, a.coef[j]))
			}
			r.coef[m.n+i] = e142Mul(e142AFFRadius(a), e142AFFRadius(b))
		}
		if e := e142Bound(append([]*e142R{r.center}, r.coef...)...); e != nil {
			return nil, e
		}
		v[i] = r
	}
	r := v[m.out]
	rad := e142AFFRadius(r)
	if e := e142Bound(rad); e != nil {
		return nil, e
	}
	return al.Inputs{"center": r.center.RatString(), "coefficients": e142Wire(r.coef), "range": e142IWire(e142IV(e142Sub(r.center, rad), e142Add(r.center, rad)))}, nil
}
func e142Contract(c context.Context, in al.Inputs) (any, error) {
	if e := e142Check(c, in, 4); e != nil {
		return nil, e
	}
	m, e := e142ModelRead(in["model"])
	if e != nil {
		return nil, e
	}
	x, e := e142BoxRead(in["box"], m.n)
	if e != nil {
		return nil, e
	}
	target, e := e142IRead(in["target"])
	if e != nil {
		return nil, e
	}
	steps, e := e142N(in["iterations"], 1, 64)
	if e != nil {
		return nil, e
	}
	status := "iteration_limit_enclosure"
	for k := 0; k < steps; k++ {
		v, bad, e := e142Forward(c, m, x)
		if e != nil {
			return nil, e
		}
		if bad >= 0 {
			return al.Inputs{"status": "unknown_zero_denominator", "node": int64(bad), "box": e142BWire(x), "iterations": int64(k)}, nil
		}
		var ok bool
		v[m.out], ok = e142Intersect(v[m.out], target)
		empty := func() (any, error) {
			return al.Inputs{"status": "empty", "node": nil, "box": nil, "iterations": int64(k + 1)}, nil
		}
		if !ok {
			return empty()
		}
		changed := false
		for i := len(v) - 1; i >= 0; i-- {
			q := m.nodes[i]
			r := v[i]
			if q.op == "constant" {
				if q.v.Cmp(r.lo) < 0 || q.v.Cmp(r.hi) > 0 {
					return empty()
				}
				continue
			}
			if q.op == "variable" {
				w, ok := e142Intersect(x[q.a], r)
				if !ok {
					return empty()
				}
				if w.lo.Cmp(x[q.a].lo) != 0 || w.hi.Cmp(x[q.a].hi) != 0 {
					changed = true
				}
				x[q.a] = w
				continue
			}
			a, b := v[q.a], v[q.b]
			var ca, cb e142Interval
			switch q.op {
			case "+":
				ca, cb = e142ISub(r, b), e142ISub(r, a)
			case "-":
				ca, cb = e142IAdd(r, b), e142ISub(a, r)
			case "*":
				ca, cb = a, b
				if e142Nonzero(b) {
					ca = e142IDiv(r, b)
				}
				if e142Nonzero(a) {
					cb = e142IDiv(r, a)
				}
			case "/":
				ca, cb = e142IMul(r, b), b
				if e142Nonzero(r) {
					cb = e142IDiv(a, r)
				}
			}
			v[q.a], ok = e142Intersect(v[q.a], ca)
			if !ok {
				return empty()
			}
			v[q.b], ok = e142Intersect(v[q.b], cb)
			if !ok {
				return empty()
			}
			if e := e142Bound(v[q.a].lo, v[q.a].hi, v[q.b].lo, v[q.b].hi); e != nil {
				return nil, e
			}
		}
		if !changed {
			return al.Inputs{"status": "fixed_box_enclosure", "node": nil, "box": e142BWire(x), "iterations": int64(k + 1)}, nil
		}
	}
	return al.Inputs{"status": status, "node": nil, "box": e142BWire(x), "iterations": int64(steps)}, nil
}
func e142IntervalGradient(c context.Context, in al.Inputs) (any, error) {
	if e := e142Check(c, in, 2); e != nil {
		return nil, e
	}
	m, e := e142ModelRead(in["model"])
	if e != nil {
		return nil, e
	}
	x, e := e142BoxRead(in["box"], m.n)
	if e != nil {
		return nil, e
	}
	v, bad, e := e142Forward(c, m, x)
	if e != nil {
		return nil, e
	}
	if bad >= 0 {
		return al.Inputs{"status": "unknown_zero_denominator", "node": int64(bad), "gradient": nil, "signs": nil}, nil
	}
	g := make([][]e142Interval, len(m.nodes))
	z := e142Point(e142I(0))
	one := e142Point(e142I(1))
	for i, q := range m.nodes {
		g[i] = make([]e142Interval, m.n)
		for j := range g[i] {
			r := z
			switch q.op {
			case "variable":
				if q.a == j {
					r = one
				}
			case "constant":
			case "+":
				r = e142IAdd(g[q.a][j], g[q.b][j])
			case "-":
				r = e142ISub(g[q.a][j], g[q.b][j])
			case "*":
				r = e142IAdd(e142IMul(g[q.a][j], v[q.b]), e142IMul(v[q.a], g[q.b][j]))
			case "/":
				r = e142IDiv(e142ISub(g[q.a][j], e142IMul(v[i], g[q.b][j])), v[q.b])
			}
			if e := e142Bound(r.lo, r.hi); e != nil {
				return nil, e
			}
			g[i][j] = r
		}
	}
	signs := []any{}
	for _, v := range g[m.out] {
		s := "unknown_sign"
		if v.lo.Sign() == 0 && v.hi.Sign() == 0 {
			s = "zero"
		} else if v.lo.Sign() >= 0 {
			s = "nondecreasing"
		} else if v.hi.Sign() <= 0 {
			s = "nonincreasing"
		}
		signs = append(signs, s)
	}
	return al.Inputs{"status": "enclosed", "node": nil, "gradient": e142BWire(g[m.out]), "signs": signs}, nil
}
func e142Choose(n, k int) int64 {
	if k < 0 || k > n {
		return 0
	}
	r := int64(1)
	for i := 1; i <= k; i++ {
		r = r * int64(n-i+1) / int64(i)
	}
	return r
}
func e142Pow(a *e142R, n int) *e142R {
	r := e142I(1)
	for i := 0; i < n; i++ {
		r = e142Mul(r, a)
	}
	return r
}
func e142Each(deg []int, fn func([]int) error) error {
	k := make([]int, len(deg))
	for {
		if e := fn(k); e != nil {
			return e
		}
		j := len(k) - 1
		for j >= 0 && k[j] == deg[j] {
			k[j] = 0
			j--
		}
		if j < 0 {
			return nil
		}
		k[j]++
	}
}
func e142Bernstein(c context.Context, in al.Inputs) (any, error) {
	if e := e142Check(c, in, 2); e != nil {
		return nil, e
	}
	m, e := e142ModelRead(in["model"])
	if e != nil {
		return nil, e
	}
	box, e := e142BoxRead(in["box"], m.n)
	if e != nil {
		return nil, e
	}
	for _, r := range box {
		if r.lo.Cmp(r.hi) == 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	p, ok, e := e142Expand(c, m, false)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	deg := make([]int, m.n)
	for k := range p.num {
		for i, x := range []byte(k) {
			if int(x) > deg[i] {
				deg[i] = int(x)
			}
		}
	}
	size := 1
	for _, d := range deg {
		if size > 4096/(d+1) {
			return nil, al.Reject(al.Limit)
		}
		size *= d + 1
	}
	converted := e142Poly{}
	for _, key := range e142PKeys(p.num) {
		powers := make([]int, m.n)
		for i, x := range []byte(key) {
			powers[i] = int(x)
		}
		e := e142Each(powers, func(k []int) error {
			if c.Err() != nil {
				return al.Reject(al.Canceled)
			}
			v := p.num[key]
			b := make([]byte, m.n)
			for i, j := range k {
				b[i] = byte(j)
				v = e142Mul(v, e142Mul(e142I(e142Choose(powers[i], j)), e142Mul(e142Pow(box[i].lo, powers[i]-j), e142Pow(e142Sub(box[i].hi, box[i].lo), j))))
			}
			z := string(b)
			if old, ok := converted[z]; ok {
				v = e142Add(v, old)
			}
			if e := e142Bound(v); e != nil {
				return e
			}
			if v.Sign() == 0 {
				delete(converted, z)
			} else {
				converted[z] = v
			}
			return nil
		})
		if e != nil {
			return nil, e
		}
	}
	keys := e142PKeys(converted)
	if len(keys) > 0 && size > 1000000/len(keys) {
		return nil, al.Reject(al.Limit)
	}
	var lo, hi *e142R
	rows := []any{}
	e = e142Each(deg, func(k []int) error {
		if c.Err() != nil {
			return al.Reject(al.Canceled)
		}
		v := e142I(0)
		for _, key := range keys {
			r := converted[key]
			for i, x := range []byte(key) {
				if int(x) > k[i] {
					r = e142I(0)
					break
				}
				r = e142Mul(r, e142Div(e142I(e142Choose(k[i], int(x))), e142I(e142Choose(deg[i], int(x)))))
			}
			v = e142Add(v, r)
		}
		if e := e142Bound(v); e != nil {
			return e
		}
		if lo == nil || v.Cmp(lo) < 0 {
			lo = v
		}
		if hi == nil || v.Cmp(hi) > 0 {
			hi = v
		}
		idx := []any{}
		for _, x := range k {
			idx = append(idx, int64(x))
		}
		rows = append(rows, al.Inputs{"index": idx, "coefficient": v.RatString()})
		return nil
	})
	if e != nil {
		return nil, e
	}
	ds := []any{}
	for _, x := range deg {
		ds = append(ds, int64(x))
	}
	return al.Inputs{"degrees": ds, "coefficients": rows, "range": e142IWire(e142IV(lo, hi))}, nil
}

type e142Leaf struct {
	box []e142Interval
	r   e142Interval
}

func e142Branch(c context.Context, in al.Inputs) (any, error) {
	if e := e142Check(c, in, 3); e != nil {
		return nil, e
	}
	m, e := e142ModelRead(in["model"])
	if e != nil {
		return nil, e
	}
	box, e := e142BoxRead(in["box"], m.n)
	if e != nil {
		return nil, e
	}
	limit, e := e142N(in["leaf_limit"], 1, 128)
	if e != nil {
		return nil, e
	}
	leaves := []e142Leaf{}
	var sampleMin, sampleMax *e142R
	var pmin, pmax []*e142R
	half := e142Div(e142I(1), e142I(2))
	add := func(b []e142Interval) (int, error) {
		v, bad, e := e142Forward(c, m, b)
		if e != nil || bad >= 0 {
			return bad, e
		}
		p := e142Vec(m.n)
		for i, r := range b {
			p[i] = e142Mul(half, e142Add(r.lo, r.hi))
		}
		x, _, e := e142Eval(c, m, p, e142Vec(m.n))
		if e != nil {
			return -1, e
		}
		w := x[m.out]
		if sampleMin == nil || w.Cmp(sampleMin) < 0 {
			sampleMin, pmin = w, p
		}
		if sampleMax == nil || w.Cmp(sampleMax) > 0 {
			sampleMax, pmax = w, p
		}
		leaves = append(leaves, e142Leaf{b, v[m.out]})
		return -1, nil
	}
	bad, e := add(box)
	if e != nil {
		return nil, e
	}
	unknown := func(i int) (any, error) {
		return al.Inputs{"status": "unknown_zero_denominator", "node": int64(i), "outer_range": nil, "sample_range": nil}, nil
	}
	if bad >= 0 {
		return unknown(bad)
	}
	for len(leaves) < limit {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		pick, axis := -1, -1
		var width *e142R
		for i, q := range leaves {
			for j, r := range q.box {
				w := e142Sub(r.hi, r.lo)
				if w.Sign() > 0 && (width == nil || w.Cmp(width) > 0) {
					pick, axis, width = i, j, w
				}
			}
		}
		if pick < 0 {
			break
		}
		q := leaves[pick]
		leaves = append(leaves[:pick], leaves[pick+1:]...)
		r := q.box[axis]
		mid := e142Mul(half, e142Add(r.lo, r.hi))
		a, b := append([]e142Interval(nil), q.box...), append([]e142Interval(nil), q.box...)
		a[axis].hi = mid
		b[axis].lo = mid
		for _, child := range [][]e142Interval{a, b} {
			bad, e := add(child)
			if e != nil {
				return nil, e
			}
			if bad >= 0 {
				return unknown(bad)
			}
		}
	}
	lo, hi := leaves[0].r.lo, leaves[0].r.hi
	for _, q := range leaves {
		lo = e142IMin(lo, q.r.lo)
		hi = e142IMax(hi, q.r.hi)
	}
	return al.Inputs{"status": "enclosed", "node": nil, "leaf_count": int64(len(leaves)), "outer_range": e142IWire(e142IV(lo, hi)), "sample_range": e142IWire(e142IV(sampleMin, sampleMax)), "minimum_sample_point": e142Wire(pmin), "maximum_sample_point": e142Wire(pmax), "minimum_gap": e142Sub(sampleMin, lo).RatString(), "maximum_gap": e142Sub(hi, sampleMax).RatString()}, nil
}

func registerExpressionWave142(r *al.Registry) error {
	for _, v := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"math.evaluate_rational_expression_dag_reverse_gradient_int", al.Ports{"model": al.Object, "point": al.Array}, e142Gradient},
		{"math.evaluate_rational_expression_dag_hessian_vector_int", al.Ports{"model": al.Object, "point": al.Array, "direction": al.Array}, e142Hessian},
		{"math.evaluate_rational_expression_dag_directional_taylor_jet_int", al.Ports{"model": al.Object, "point": al.Array, "direction": al.Array, "order": al.Int}, e142Taylor},
		{"math.expand_multivariate_expression_dag_sparse_polynomial_int", al.Ports{"model": al.Object}, e142Polynomial},
		{"math.audit_rational_expression_dag_cross_product_identity_int", al.Ports{"left": al.Object, "right": al.Object}, e142Identity},
		{"math.enclose_rational_expression_dag_interval_int", al.Ports{"model": al.Object, "box": al.Array}, e142IntervalEval},
		{"math.enclose_polynomial_expression_dag_correlated_affine_int", al.Ports{"model": al.Object, "box": al.Array}, e142Affine},
		{"math.contract_rational_expression_dag_root_range_int", al.Ports{"model": al.Object, "box": al.Array, "target": al.Array, "iterations": al.Int}, e142Contract},
		{"math.multivariate_expression_dag_tensor_bernstein_bounds_int", al.Ports{"model": al.Object, "box": al.Array}, e142Bernstein},
		{"math.enclose_rational_expression_dag_gradient_box_int", al.Ports{"model": al.Object, "box": al.Array}, e142IntervalGradient},
		{"optimization.certify_bounded_expression_box_range_sample_gaps_int", al.Ports{"model": al.Object, "box": al.Array, "leaf_limit": al.Int}, e142Branch},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: v.name, Version: "1.0.0", Inputs: v.ports, Output: al.Object, Effect: al.Pure}, Apply: v.fn}); e != nil {
			return e
		}
	}
	return nil
}

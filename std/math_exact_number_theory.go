package std

import (
	"context"
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactNumberTheory(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "math.polynomial_compose_int", Version: "1.0.0", Inputs: al.Ports{"outer": al.Array, "inner": al.Array}, Output: al.Array, Effect: al.Pure}, Apply: ntCompose},
		{Descriptor: al.Spec{Name: "math.polynomial_resultant_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array}, Output: al.String, Effect: al.Pure}, Apply: ntResultant},
		{Descriptor: al.Spec{Name: "math.polynomial_deflate_int", Version: "1.0.0", Inputs: al.Ports{"coefficients": al.Array, "root": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: ntDeflate},
		{Descriptor: al.Spec{Name: "math.integer_nth_root_int", Version: "1.0.0", Inputs: al.Ports{"value": al.Int, "degree": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: ntNthRoot},
		{Descriptor: al.Spec{Name: "math.rational_continued_fraction_int", Version: "1.0.0", Inputs: al.Ports{"numerator": al.Int, "denominator": al.Int}, Output: al.Array, Effect: al.Pure}, Apply: ntContinuedFraction},
		{Descriptor: al.Spec{Name: "math.bounded_diophantine_count_int", Version: "1.0.0", Inputs: al.Ports{"a": al.Int, "b": al.Int, "c": al.Int, "x_min": al.Int, "x_max": al.Int, "y_min": al.Int, "y_max": al.Int}, Output: al.String, Effect: al.Pure}, Apply: ntDiophantineCount},
	} {
		if err := r.Register(spec); err != nil {
			return err
		}
	}
	return nil
}

// Exact signed-int64 input coefficients, ascending degree, trailing zeros trimmed.
func ntReadPoly(ctx context.Context, v any, cap int) ([]int64, error) {
	a, e := algebraInts(ctx, v, cap)
	if e != nil {
		return nil, e
	}
	for len(a) > 1 && a[len(a)-1] == 0 {
		a = a[:len(a)-1]
	}
	return a, nil
}
func ntBigPoly(a []int64) []*big.Int {
	p := make([]*big.Int, len(a))
	for i, v := range a {
		p[i] = big.NewInt(v)
	}
	return p
}
func ntStrings(p []*big.Int) []any {
	out := make([]any, len(p))
	for i, v := range p {
		out[i] = v.String()
	}
	return out
}
func ntTrimBig(p []*big.Int) []*big.Int {
	for len(p) > 1 && p[len(p)-1].Sign() == 0 {
		p = p[:len(p)-1]
	}
	return p
}
func ntCompose(ctx context.Context, in al.Inputs) (any, error) {
	a, e := ntReadPoly(ctx, in["outer"], 17)
	if e != nil {
		return nil, e
	}
	b, e := ntReadPoly(ctx, in["inner"], 17)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	q := ntBigPoly(b)
	p := []*big.Int{big.NewInt(a[len(a)-1])}
	// Horner in the polynomial ring over Z.
	for i := len(a) - 2; i >= 0; i-- {
		next := make([]*big.Int, len(p)+len(q)-1)
		for j := range next {
			next[j] = new(big.Int)
		}
		for j, x := range p {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			for k, y := range q {
				next[j+k].Add(next[j+k], new(big.Int).Mul(x, y))
			}
		}
		next[0].Add(next[0], big.NewInt(a[i]))
		p = ntTrimBig(next)
	}
	return algebraFinish(ctx, ntStrings(p))
}
func ntResultant(ctx context.Context, in al.Inputs) (any, error) {
	a, e := ntReadPoly(ctx, in["left"], 9)
	if e != nil {
		return nil, e
	}
	b, e := ntReadPoly(ctx, in["right"], 9)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) == 1 && a[0] == 0 || len(b) == 1 && b[0] == 0 {
		return nil, al.Reject(al.Invalid)
	}
	m, n := len(a)-1, len(b)-1
	if m+n == 0 {
		return algebraFinish(ctx, "1")
	}
	// Sylvester matrix: n shifted descending coefficients of left,
	// followed by m shifted descending coefficients of right.
	mat := make([][]int64, m+n)
	for i := range mat {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		mat[i] = make([]int64, m+n)
		p, offset := a, i
		if i >= n {
			p, offset = b, i-n
		}
		for j := range p {
			mat[i][offset+j] = p[len(p)-1-j]
		}
	}
	pivots, det, e := algebraReduce(ctx, algebraRational(mat, nil), len(mat))
	if e != nil {
		return nil, e
	}
	if len(pivots) < len(mat) {
		return algebraFinish(ctx, "0")
	}
	if !det.IsInt() {
		return nil, al.Reject(al.Failed)
	}
	return algebraFinish(ctx, det.Num().String())
}
func ntDeflate(ctx context.Context, in al.Inputs) (any, error) {
	a, e := ntReadPoly(ctx, in["coefficients"], 65)
	if e != nil {
		return nil, e
	}
	root, ok := in["root"].(int64)
	if !ok || len(in) != 2 || len(a) == 1 && a[0] == 0 {
		return nil, al.Reject(al.Invalid)
	}
	r := big.NewInt(root)
	p := ntBigPoly(a)
	multiplicity := int64(0)
	for len(p) > 1 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		q := make([]*big.Int, len(p)-1)
		q[len(q)-1] = new(big.Int).Set(p[len(p)-1])
		for i := len(q) - 2; i >= 0; i-- {
			q[i] = new(big.Int).Add(p[i+1], new(big.Int).Mul(r, q[i+1]))
		}
		rem := new(big.Int).Add(p[0], new(big.Int).Mul(r, q[0]))
		if rem.Sign() != 0 {
			break
		}
		p = q
		multiplicity++
	}
	return algebraFinish(ctx, al.Inputs{"multiplicity": multiplicity, "coefficients": ntStrings(p)})
}
func ntNthRoot(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	value, vok := in["value"].(int64)
	degree, dok := in["degree"].(int64)
	if len(in) != 2 || !vok || !dok || value < 0 || degree < 1 || degree > 63 {
		return nil, al.Reject(al.Invalid)
	}
	v, k := big.NewInt(value), big.NewInt(degree)
	lo, hi := new(big.Int), new(big.Int).Add(v, big.NewInt(1))
	for new(big.Int).Sub(hi, lo).Cmp(big.NewInt(1)) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		mid := new(big.Int).Rsh(new(big.Int).Add(hi, lo), 1)
		if new(big.Int).Exp(mid, k, nil).Cmp(v) <= 0 {
			lo = mid
		} else {
			hi = mid
		}
	}
	rem := new(big.Int).Sub(v, new(big.Int).Exp(lo, k, nil))
	return algebraFinish(ctx, al.Inputs{"root": lo.Int64(), "remainder": rem.Int64()})
}
func ntContinuedFraction(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	num, nok := in["numerator"].(int64)
	den, dok := in["denominator"].(int64)
	if len(in) != 2 || !nok || !dok || den == 0 {
		return nil, al.Reject(al.Invalid)
	}
	n, d := big.NewInt(num), big.NewInt(den)
	if d.Sign() < 0 {
		n.Neg(n)
		d.Neg(d)
	}
	out := []any{}
	for d.Sign() != 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		q, rem := new(big.Int), new(big.Int)
		q.DivMod(n, d, rem)
		out = append(out, q.String())
		n, d = d, rem
	}
	return algebraFinish(ctx, out)
}

// Exact inclusive integer interval of t for low <= base + step*t <= high.
func ntFloor(n, d *big.Int) *big.Int { return new(big.Int).Div(n, d) }
func ntCeil(n, d *big.Int) *big.Int  { return new(big.Int).Neg(ntFloor(new(big.Int).Neg(n), d)) }
func ntParameterBounds(base, step, low, high *big.Int) (*big.Int, *big.Int) {
	l, h := new(big.Int).Sub(low, base), new(big.Int).Sub(high, base)
	if step.Sign() < 0 {
		step = new(big.Int).Neg(step)
		l, h = new(big.Int).Neg(h), new(big.Int).Neg(l)
	}
	return ntCeil(l, step), ntFloor(h, step)
}
func ntInclusiveSize(low, high *big.Int) *big.Int {
	if low.Cmp(high) > 0 {
		return new(big.Int)
	}
	return new(big.Int).Add(new(big.Int).Sub(high, low), big.NewInt(1))
}
func ntDiophantineCount(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	keys := []string{"a", "b", "c", "x_min", "x_max", "y_min", "y_max"}
	if len(in) != len(keys) {
		return nil, al.Reject(al.Invalid)
	}
	v := make([]*big.Int, len(keys))
	for i, k := range keys {
		n, ok := in[k].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		v[i] = big.NewInt(n)
	}
	a, b, c, xl, xh, yl, yh := v[0], v[1], v[2], v[3], v[4], v[5], v[6]
	if xl.Cmp(xh) > 0 || yl.Cmp(yh) > 0 {
		return nil, al.Reject(al.Invalid)
	}
	if a.Sign() == 0 && b.Sign() == 0 {
		if c.Sign() != 0 {
			return algebraFinish(ctx, "0")
		}
		return algebraFinish(ctx, new(big.Int).Mul(ntInclusiveSize(xl, xh), ntInclusiveSize(yl, yh)).String())
	}
	if a.Sign() == 0 || b.Sign() == 0 {
		coeff, low, high, freeLow, freeHigh := a, xl, xh, yl, yh
		if a.Sign() == 0 {
			coeff, low, high, freeLow, freeHigh = b, yl, yh, xl, xh
		}
		q, r := new(big.Int), new(big.Int)
		q.QuoRem(c, coeff, r)
		if r.Sign() != 0 || q.Cmp(low) < 0 || q.Cmp(high) > 0 {
			return algebraFinish(ctx, "0")
		}
		return algebraFinish(ctx, ntInclusiveSize(freeLow, freeHigh).String())
	}
	// Bezout general solution x=x0+(b/g)t, y=y0-(a/g)t.
	s, t, g := new(big.Int), new(big.Int), new(big.Int)
	g.GCD(s, t, a, b)
	scale, rem := new(big.Int), new(big.Int)
	scale.QuoRem(c, g, rem)
	if rem.Sign() != 0 {
		return algebraFinish(ctx, "0")
	}
	x0, y0 := new(big.Int).Mul(s, scale), new(big.Int).Mul(t, scale)
	dx, dy := new(big.Int).Quo(b, g), new(big.Int).Neg(new(big.Int).Quo(a, g))
	l, h := ntParameterBounds(x0, dx, xl, xh)
	p, q := ntParameterBounds(y0, dy, yl, yh)
	if l.Cmp(p) < 0 {
		l = p
	}
	if h.Cmp(q) > 0 {
		h = q
	}
	return algebraFinish(ctx, ntInclusiveSize(l, h).String())
}

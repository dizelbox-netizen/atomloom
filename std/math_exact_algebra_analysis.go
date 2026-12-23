package std

import (
	"context"
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactAlgebraAnalysis(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "math.polynomial_real_root_count_int", Version: "1.0.0", Inputs: al.Ports{"coefficients": al.Array, "lower": al.Int, "upper": al.Int}, Output: al.Int, Effect: al.Pure}, Apply: alg25Roots},
		{Descriptor: al.Spec{Name: "math.polynomial_integral_rational_int", Version: "1.0.0", Inputs: al.Ports{"coefficients": al.Array, "start": al.Object, "end": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: alg25Integral},
		{Descriptor: al.Spec{Name: "math.matrix_characteristic_polynomial_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array}, Output: al.Array, Effect: al.Pure}, Apply: alg25Characteristic},
		{Descriptor: al.Spec{Name: "math.matrix_nullspace_basis_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: alg25Nullspace},
		{Descriptor: al.Spec{Name: "math.matrix_ldlt_positive_definite_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: alg25LDLT},
		{Descriptor: al.Spec{Name: "math.matrix_least_squares_full_rank_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array, "rhs": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: alg25LeastSquares},
	} {
		if err := r.Register(spec); err != nil {
			return err
		}
	}
	return nil
}
func alg25Trim(p []*big.Rat) []*big.Rat {
	for len(p) > 0 && p[len(p)-1].Sign() == 0 {
		p = p[:len(p)-1]
	}
	return p
}
func alg25Polynomial(ctx context.Context, raw any, cap int) ([]*big.Rat, error) {
	a, e := algebraInts(ctx, raw, cap)
	if e != nil {
		return nil, e
	}
	out := make([]*big.Rat, len(a))
	for i, v := range a {
		out[i] = new(big.Rat).SetInt64(v)
	}
	return alg25Trim(out), nil
}
func alg25Eval(p []*big.Rat, x *big.Rat) *big.Rat {
	z := new(big.Rat)
	for i := len(p) - 1; i >= 0; i-- {
		z.Add(z.Mul(z, x), p[i])
	}
	return z
}
func alg25Remainder(ctx context.Context, a, b []*big.Rat) ([]*big.Rat, error) {
	r := make([]*big.Rat, len(a))
	for i, v := range a {
		r[i] = new(big.Rat).Set(v)
	}
	for len(r) >= len(b) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k := len(r) - len(b)
		factor := new(big.Rat).Quo(r[len(r)-1], b[len(b)-1])
		for j, v := range b {
			r[j+k].Sub(r[j+k], new(big.Rat).Mul(factor, v))
		}
		r = alg25Trim(r)
	}
	return r, nil
}
func alg25Variations(sequence [][]*big.Rat, x *big.Rat) int64 {
	prev := 0
	var count int64
	for _, p := range sequence {
		s := alg25Eval(p, x).Sign()
		if s == 0 {
			continue
		}
		if prev != 0 && prev != s {
			count++
		}
		prev = s
	}
	return count
}
func alg25Roots(ctx context.Context, in al.Inputs) (any, error) {
	p, e := alg25Polynomial(ctx, in["coefficients"], 17)
	if e != nil {
		return nil, e
	}
	lower, lok := in["lower"].(int64)
	upper, uok := in["upper"].(int64)
	if len(in) != 3 || !lok || !uok || lower >= upper || len(p) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	l, u := new(big.Rat).SetInt64(lower), new(big.Rat).SetInt64(upper)
	if alg25Eval(p, l).Sign() == 0 || alg25Eval(p, u).Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(p) == 1 {
		return inferenceFinish(ctx, int64(0))
	}
	derivative := make([]*big.Rat, len(p)-1)
	for i := 1; i < len(p); i++ {
		derivative[i-1] = new(big.Rat).Mul(p[i], big.NewRat(int64(i), 1))
	}
	sequence := [][]*big.Rat{p, derivative}
	for len(derivative) > 0 {
		r, e := alg25Remainder(ctx, p, derivative)
		if e != nil {
			return nil, e
		}
		if len(r) == 0 {
			break
		}
		for _, v := range r {
			v.Neg(v)
		}
		sequence = append(sequence, r)
		p, derivative = derivative, r
	}
	count := alg25Variations(sequence, l) - alg25Variations(sequence, u)
	if count < 0 {
		return nil, al.Reject(al.Failed)
	}
	return inferenceFinish(ctx, count)
}
func alg25Endpoint(ctx context.Context, v any) (*big.Rat, error) {
	pair, e := inferenceRow(ctx, v, "numerator", "denominator")
	if e != nil {
		return nil, e
	}
	if pair[1] <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	return big.NewRat(pair[0], pair[1]), nil
}
func alg25Integral(ctx context.Context, in al.Inputs) (any, error) {
	p, e := alg25Polynomial(ctx, in["coefficients"], 65)
	if e != nil {
		return nil, e
	}
	a, e := alg25Endpoint(ctx, in["start"])
	if e != nil {
		return nil, e
	}
	b, e := alg25Endpoint(ctx, in["end"])
	if e != nil {
		return nil, e
	}
	if len(in) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	antiderivative := make([]*big.Rat, len(p)+1)
	antiderivative[0] = new(big.Rat)
	for i, v := range p {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		antiderivative[i+1] = new(big.Rat).Quo(v, big.NewRat(int64(i+1), 1))
	}
	return inferenceFinish(ctx, inferenceRat(new(big.Rat).Sub(alg25Eval(antiderivative, b), alg25Eval(antiderivative, a))))
}
func alg25Characteristic(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["matrix"], 8)
	if e != nil {
		return nil, e
	}
	n := len(a)
	if len(in) != 1 || len(a[0]) != n {
		return nil, al.Reject(al.Invalid)
	}
	b := make([][]*big.Int, n)
	am := make([][]*big.Int, n)
	for i, row := range a {
		b[i] = make([]*big.Int, n)
		am[i] = make([]*big.Int, n)
		for j, x := range row {
			am[i][j] = big.NewInt(x)
			b[i][j] = new(big.Int)
			if i == j {
				b[i][j].SetInt64(1)
			}
		}
	}
	out := make([]any, n+1)
	out[n] = "1"
	for k := 1; k <= n; k++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		c := make([][]*big.Int, n)
		trace := new(big.Int)
		for i := 0; i < n; i++ {
			c[i] = make([]*big.Int, n)
			for j := 0; j < n; j++ {
				z := new(big.Int)
				for l := 0; l < n; l++ {
					z.Add(z, new(big.Int).Mul(am[i][l], b[l][j]))
				}
				c[i][j] = z
			}
			trace.Add(trace, c[i][i])
		}
		coef, rem := new(big.Int), new(big.Int)
		coef.QuoRem(trace.Neg(trace), big.NewInt(int64(k)), rem)
		if rem.Sign() != 0 {
			return nil, al.Reject(al.Failed)
		}
		out[n-k] = coef.String()
		for i := 0; i < n; i++ {
			c[i][i].Add(c[i][i], coef)
		}
		b = c
	}
	return inferenceFinish(ctx, out)
}
func alg25Nullspace(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["matrix"], 16)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	cols := len(a[0])
	r := algebraRational(a, nil)
	piv, _, e := algebraReduce(ctx, r, cols)
	if e != nil {
		return nil, e
	}
	pivot := make([]bool, cols)
	for _, j := range piv {
		pivot[j] = true
	}
	free, basis := []any{}, []any{}
	for j := 0; j < cols; j++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if pivot[j] {
			continue
		}
		free = append(free, int64(j))
		v := make([]any, cols)
		for i := range v {
			v[i] = inferenceRat(new(big.Rat))
		}
		v[j] = inferenceRat(big.NewRat(1, 1))
		for i, k := range piv {
			v[k] = inferenceRat(new(big.Rat).Neg(r[i][j]))
		}
		basis = append(basis, v)
	}
	return inferenceFinish(ctx, al.Inputs{"rank": int64(len(piv)), "free_columns": free, "basis": basis})
}
func alg25LDLT(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["matrix"], 12)
	if e != nil {
		return nil, e
	}
	n := len(a)
	if len(in) != 1 || len(a[0]) != n {
		return nil, al.Reject(al.Invalid)
	}
	for i := range a {
		for j := 0; j < i; j++ {
			if a[i][j] != a[j][i] {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	l := make([][]*big.Rat, n)
	diag := make([]*big.Rat, n)
	for i := range l {
		l[i] = make([]*big.Rat, n)
		for j := range l[i] {
			l[i][j] = new(big.Rat)
		}
		l[i][i].SetInt64(1)
	}
	for k := 0; k < n; k++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		d := new(big.Rat).SetInt64(a[k][k])
		for j := 0; j < k; j++ {
			d.Sub(d, new(big.Rat).Mul(diag[j], new(big.Rat).Mul(l[k][j], l[k][j])))
		}
		if d.Sign() <= 0 {
			return inferenceFinish(ctx, al.Inputs{"positive_definite": false, "first_nonpositive_pivot": int64(k), "lower": nil, "diagonal": nil})
		}
		diag[k] = d
		for i := k + 1; i < n; i++ {
			z := new(big.Rat).SetInt64(a[i][k])
			for j := 0; j < k; j++ {
				z.Sub(z, new(big.Rat).Mul(diag[j], new(big.Rat).Mul(l[i][j], l[k][j])))
			}
			l[i][k] = z.Quo(z, d)
		}
	}
	lower, diagonal := make([]any, n), make([]any, n)
	for i := range l {
		row := make([]any, n)
		for j, v := range l[i] {
			row[j] = inferenceRat(v)
		}
		lower[i] = row
		diagonal[i] = inferenceRat(diag[i])
	}
	return inferenceFinish(ctx, al.Inputs{"positive_definite": true, "first_nonpositive_pivot": nil, "lower": lower, "diagonal": diagonal})
}
func alg25LeastSquares(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["matrix"], 64)
	if e != nil {
		return nil, e
	}
	rhs, e := algebraInts(ctx, in["rhs"], 64)
	if e != nil {
		return nil, e
	}
	n, p := len(a), len(a[0])
	if len(in) != 2 || len(rhs) != n {
		return nil, al.Reject(al.Invalid)
	}
	if p > 8 {
		return nil, al.Reject(al.Limit)
	}
	// Exact, not floating-point normal equations. Singular design is not
	// replaced by an arbitrary coefficient choice.
	normal := make([][]*big.Int, p)
	for i := range normal {
		normal[i] = make([]*big.Int, p+1)
		for j := range normal[i] {
			normal[i][j] = new(big.Int)
		}
	}
	for k, row := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for i, x := range row {
			for j, y := range row {
				normal[i][j].Add(normal[i][j], new(big.Int).Mul(big.NewInt(x), big.NewInt(y)))
			}
			normal[i][p].Add(normal[i][p], new(big.Int).Mul(big.NewInt(x), big.NewInt(rhs[k])))
		}
	}
	r := make([][]*big.Rat, p)
	for i := range r {
		r[i] = make([]*big.Rat, p+1)
		for j, v := range normal[i] {
			r[i][j] = new(big.Rat).SetInt(v)
		}
	}
	piv, _, e := algebraReduce(ctx, r, p)
	if e != nil {
		return nil, e
	}
	if len(piv) != p {
		return inferenceFinish(ctx, al.Inputs{"full_rank": false, "coefficients": nil, "squared_error": nil})
	}
	out := make([]any, p)
	for i := range out {
		out[i] = inferenceRat(r[i][p])
	}
	sse := new(big.Rat)
	for k, row := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		residual := new(big.Rat).SetInt64(rhs[k])
		for j, v := range row {
			residual.Sub(residual, new(big.Rat).Mul(new(big.Rat).SetInt64(v), r[j][p]))
		}
		sse.Add(sse, residual.Mul(residual, residual))
	}
	return inferenceFinish(ctx, al.Inputs{"full_rank": true, "coefficients": out, "squared_error": inferenceRat(sse)})
}

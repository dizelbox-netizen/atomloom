package std

import (
	"context"
	"math/big"
	"math/bits"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactAdvancedLinearAlgebra(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "math.matrix_permanent_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array}, Output: al.String, Effect: al.Pure}, Apply: lin27Permanent},
		{Descriptor: al.Spec{Name: "math.matrix_symmetric_inertia_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: lin27Inertia},
		{Descriptor: al.Spec{Name: "math.matrix_column_orthogonal_basis_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: lin27Orthogonal},
		{Descriptor: al.Spec{Name: "metrics.mahalanobis_squared_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "query": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: lin27Mahalanobis},
		{Descriptor: al.Spec{Name: "math.matrix_ridge_regression_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array, "rhs": al.Array, "lambda_numerator": al.Int, "lambda_denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: lin27Ridge},
		{Descriptor: al.Spec{Name: "math.matrix_sylvester_solve_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array, "rhs": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: lin27Sylvester},
	} {
		if err := r.Register(spec); err != nil {
			return err
		}
	}
	return nil
}
func lin27Permanent(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["matrix"], 14)
	if e != nil {
		return nil, e
	}
	n := len(a)
	if len(in) != 1 || len(a[0]) != n {
		return nil, al.Reject(al.Invalid)
	}
	size := 1 << n
	dp := make([]*big.Int, size)
	for i := range dp {
		dp[i] = new(big.Int)
	}
	dp[0].SetInt64(1)
	for mask := 0; mask < size-1; mask++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if dp[mask].Sign() == 0 {
			continue
		}
		row := bits.OnesCount(uint(mask))
		for j, v := range a[row] {
			if mask&(1<<j) == 0 {
				target := mask | (1 << j)
				dp[target].Add(dp[target], new(big.Int).Mul(dp[mask], big.NewInt(v)))
			}
		}
	}
	return inferenceFinish(ctx, dp[size-1].String())
}
func lin27SwapSym(a [][]*big.Rat, i, j int) {
	if i == j {
		return
	}
	a[i], a[j] = a[j], a[i]
	for k := range a {
		a[k][i], a[k][j] = a[k][j], a[k][i]
	}
}
func lin27Inertia(ctx context.Context, in al.Inputs) (any, error) {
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
	m := algebraRational(a, nil)
	var positive, negative, zero int64
	for len(m) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n := len(m)
		pivot := -1
		for i := 0; i < n; i++ {
			if m[i][i].Sign() != 0 {
				pivot = i
				break
			}
		}
		if pivot >= 0 {
			lin27SwapSym(m, 0, pivot)
			d := m[0][0]
			if d.Sign() > 0 {
				positive++
			} else {
				negative++
			}
			next := make([][]*big.Rat, n-1)
			for i := 1; i < n; i++ {
				next[i-1] = make([]*big.Rat, n-1)
				for j := 1; j < n; j++ {
					next[i-1][j-1] = new(big.Rat).Sub(m[i][j], new(big.Rat).Quo(new(big.Rat).Mul(m[i][0], m[0][j]), d))
				}
			}
			m = next
			continue
		}
		// All diagonal entries are zero. A nonzero off-diagonal block
		// [[0,d],[d,0]] has exactly one eigenvalue of each sign.
		u, v := -1, -1
		for i := 0; i < n && u < 0; i++ {
			for j := i + 1; j < n; j++ {
				if m[i][j].Sign() != 0 {
					u, v = i, j
					break
				}
			}
		}
		if u < 0 {
			zero += int64(n)
			break
		}
		lin27SwapSym(m, 0, u)
		lin27SwapSym(m, 1, v)
		d := m[0][1]
		positive++
		negative++
		next := make([][]*big.Rat, n-2)
		for i := 2; i < n; i++ {
			next[i-2] = make([]*big.Rat, n-2)
			for j := 2; j < n; j++ {
				cross := new(big.Rat).Add(new(big.Rat).Mul(m[i][0], m[1][j]), new(big.Rat).Mul(m[i][1], m[0][j]))
				next[i-2][j-2] = new(big.Rat).Sub(m[i][j], cross.Quo(cross, d))
			}
		}
		m = next
	}
	return inferenceFinish(ctx, al.Inputs{"positive": positive, "negative": negative, "zero": zero})
}
func lin27Dot(a, b []*big.Rat) *big.Rat {
	z := new(big.Rat)
	for i, v := range a {
		z.Add(z, new(big.Rat).Mul(v, b[i]))
	}
	return z
}
func lin27Vector(a []int64) []*big.Rat {
	out := make([]*big.Rat, len(a))
	for i, v := range a {
		out[i] = new(big.Rat).SetInt64(v)
	}
	return out
}
func lin27RatArray(a []*big.Rat) []any {
	out := make([]any, len(a))
	for i, v := range a {
		out[i] = inferenceRat(v)
	}
	return out
}
func lin27Orthogonal(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["matrix"], 16)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	basis := [][]*big.Rat{}
	norms := []*big.Rat{}
	ordinals := []any{}
	for j := range a[0] {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v := make([]*big.Rat, len(a))
		for i, row := range a {
			v[i] = new(big.Rat).SetInt64(row[j])
		}
		for k, b := range basis {
			coef := new(big.Rat).Quo(lin27Dot(v, b), norms[k])
			for i, x := range b {
				v[i].Sub(v[i], new(big.Rat).Mul(coef, x))
			}
		}
		norm := lin27Dot(v, v)
		if norm.Sign() != 0 {
			basis = append(basis, v)
			norms = append(norms, norm)
			ordinals = append(ordinals, int64(j))
		}
	}
	out := make([]any, len(basis))
	for i, v := range basis {
		out[i] = lin27RatArray(v)
	}
	return inferenceFinish(ctx, al.Inputs{"rank": int64(len(basis)), "source_columns": ordinals, "basis": out, "squared_norms": lin27RatArray(norms)})
}
func lin27Mahalanobis(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["samples"], 64)
	if e != nil {
		return nil, e
	}
	q, e := algebraInts(ctx, in["query"], 8)
	if e != nil {
		return nil, e
	}
	n, k := len(a), len(a[0])
	if len(in) != 2 || len(q) != k || n < 2 {
		return nil, al.Reject(al.Invalid)
	}
	if k > 8 {
		return nil, al.Reject(al.Limit)
	}
	mean := make([]*big.Rat, k)
	for i := range mean {
		mean[i] = new(big.Rat)
	}
	for _, row := range a {
		for j, v := range row {
			mean[j].Add(mean[j], new(big.Rat).SetInt64(v))
		}
	}
	for _, v := range mean {
		v.Quo(v, big.NewRat(int64(n), 1))
	}
	covariance := make([][]*big.Rat, k)
	for i := range covariance {
		covariance[i] = make([]*big.Rat, k+1)
		for j := range covariance[i] {
			covariance[i][j] = new(big.Rat)
		}
	}
	for _, row := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := lin27Vector(row)
		for i := range r {
			r[i].Sub(r[i], mean[i])
		}
		for i, x := range r {
			for j, y := range r {
				covariance[i][j].Add(covariance[i][j], new(big.Rat).Mul(x, y))
			}
		}
	}
	delta := lin27Vector(q)
	for i := 0; i < k; i++ {
		delta[i].Sub(delta[i], mean[i])
		for j := 0; j < k; j++ {
			covariance[i][j].Quo(covariance[i][j], big.NewRat(int64(n), 1))
		}
		covariance[i][k].Set(delta[i])
	}
	piv, _, e := algebraReduce(ctx, covariance, k)
	if e != nil {
		return nil, e
	}
	if len(piv) != k {
		return inferenceFinish(ctx, al.Inputs{"defined": false, "distance_squared": nil})
	}
	solution := make([]*big.Rat, k)
	for i := range solution {
		solution[i] = covariance[i][k]
	}
	distance := lin27Dot(delta, solution)
	if distance.Sign() < 0 {
		return nil, al.Reject(al.Failed)
	}
	return inferenceFinish(ctx, al.Inputs{"defined": true, "distance_squared": inferenceRat(distance)})
}
func lin27Ridge(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["matrix"], 64)
	if e != nil {
		return nil, e
	}
	y, e := algebraInts(ctx, in["rhs"], 64)
	if e != nil {
		return nil, e
	}
	ln, nok := in["lambda_numerator"].(int64)
	ld, dok := in["lambda_denominator"].(int64)
	n, k := len(a), len(a[0])
	if len(in) != 4 || !nok || !dok || ln <= 0 || ld <= 0 || len(y) != n {
		return nil, al.Reject(al.Invalid)
	}
	if k > 8 {
		return nil, al.Reject(al.Limit)
	}
	lambda := big.NewRat(ln, ld)
	m := make([][]*big.Rat, k)
	for i := range m {
		m[i] = make([]*big.Rat, k+1)
		for j := range m[i] {
			m[i][j] = new(big.Rat)
		}
		m[i][i].Set(lambda)
	}
	for i, row := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v := lin27Vector(row)
		rhs := new(big.Rat).SetInt64(y[i])
		for j, x := range v {
			for k, z := range v {
				m[j][k].Add(m[j][k], new(big.Rat).Mul(x, z))
			}
			m[j][len(v)].Add(m[j][len(v)], new(big.Rat).Mul(x, rhs))
		}
	}
	piv, _, e := algebraReduce(ctx, m, k)
	if e != nil {
		return nil, e
	}
	if len(piv) != k {
		return nil, al.Reject(al.Failed)
	}
	coefficients := make([]*big.Rat, k)
	for i, row := range m {
		coefficients[i] = row[k]
	}
	sse := new(big.Rat)
	norm := lin27Dot(coefficients, coefficients)
	for i, row := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		residual := new(big.Rat).Sub(new(big.Rat).SetInt64(y[i]), lin27Dot(lin27Vector(row), coefficients))
		sse.Add(sse, residual.Mul(residual, residual))
	}
	objective := new(big.Rat).Add(sse, new(big.Rat).Mul(lambda, norm))
	return inferenceFinish(ctx, al.Inputs{"coefficients": lin27RatArray(coefficients), "squared_error": inferenceRat(sse), "squared_norm": inferenceRat(norm), "objective": inferenceRat(objective)})
}
func lin27Sylvester(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["left"], 4)
	if e != nil {
		return nil, e
	}
	b, e := algebraMatrix(ctx, in["right"], 4)
	if e != nil {
		return nil, e
	}
	c, e := algebraMatrix(ctx, in["rhs"], 4)
	if e != nil {
		return nil, e
	}
	n, m := len(a), len(b)
	if len(in) != 3 || len(a[0]) != n || len(b[0]) != m || len(c) != n || len(c[0]) != m {
		return nil, al.Reject(al.Invalid)
	}
	k := n * m
	r := make([][]*big.Rat, k)
	for i := 0; i < n; i++ {
		for j := 0; j < m; j++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			eq := r[i*m+j]
			eq = make([]*big.Rat, k+1)
			for z := range eq {
				eq[z] = new(big.Rat)
			}
			for u := 0; u < n; u++ {
				eq[u*m+j].Add(eq[u*m+j], new(big.Rat).SetInt64(a[i][u]))
			}
			for v := 0; v < m; v++ {
				eq[i*m+v].Add(eq[i*m+v], new(big.Rat).SetInt64(b[v][j]))
			}
			eq[k].SetInt64(c[i][j])
			r[i*m+j] = eq
		}
	}
	piv, _, e := algebraReduce(ctx, r, k)
	if e != nil {
		return nil, e
	}
	isPivot := make([]bool, k)
	for _, j := range piv {
		isPivot[j] = true
	}
	free := []any{}
	for j, v := range isPivot {
		if !v {
			free = append(free, int64(j))
		}
	}
	for i := len(piv); i < k; i++ {
		if r[i][k].Sign() != 0 {
			return inferenceFinish(ctx, al.Inputs{"status": "inconsistent", "rank": int64(len(piv)), "free_columns": free, "solution": nil})
		}
	}
	out := make([][]any, n)
	for i := range out {
		out[i] = make([]any, m)
		for j := range out[i] {
			out[i][j] = inferenceRat(new(big.Rat))
		}
	}
	for i, j := range piv {
		out[j/m][j%m] = inferenceRat(r[i][k])
	}
	solution := make([]any, n)
	for i, row := range out {
		solution[i] = row
	}
	status := "underdetermined"
	if len(piv) == k {
		status = "unique"
	}
	return inferenceFinish(ctx, al.Inputs{"status": status, "rank": int64(len(piv)), "free_columns": free, "solution": solution})
}

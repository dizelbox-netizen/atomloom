package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
)

func registerExactAlgebra(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "math.matrix_determinant_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array}, Output: al.String, Effect: al.Pure}, Apply: algebraDeterminant},
		{Descriptor: al.Spec{Name: "math.matrix_rank_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array}, Output: al.Int, Effect: al.Pure}, Apply: algebraRank},
		{Descriptor: al.Spec{Name: "math.solve_linear_system_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array, "rhs": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: algebraSolve},
		{Descriptor: al.Spec{Name: "math.matrix_multiply_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array}, Output: al.Array, Effect: al.Pure}, Apply: algebraMultiply},
		{Descriptor: al.Spec{Name: "math.chinese_remainder_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: algebraCRT},
		{Descriptor: al.Spec{Name: "math.interpolate_polynomial_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Records, "queries": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: algebraInterpolate},
	} {
		if e := r.Register(spec); e != nil {
			return e
		}
	}
	return nil
}
func algebraArray(ctx context.Context, raw any, cap int) ([]any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	x, ok := raw.([]any)
	if !ok || len(x) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(x) > cap {
		return nil, al.Reject(al.Limit)
	}
	return x, nil
}
func algebraInts(ctx context.Context, raw any, cap int) ([]int64, error) {
	x, e := algebraArray(ctx, raw, cap)
	if e != nil {
		return nil, e
	}
	out := make([]int64, len(x))
	for i, v := range x {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, ok := v.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = n
	}
	return out, nil
}
func algebraMatrix(ctx context.Context, raw any, cap int) ([][]int64, error) {
	rows, e := algebraArray(ctx, raw, cap)
	if e != nil {
		return nil, e
	}
	a := make([][]int64, len(rows))
	for i, row := range rows {
		x, e := algebraInts(ctx, row, cap)
		if e != nil {
			return nil, e
		}
		if i > 0 && len(x) != len(a[0]) {
			return nil, al.Reject(al.Invalid)
		}
		a[i] = x
	}
	return a, nil
}
func algebraFinish(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func algebraRat(v *big.Rat) al.Inputs {
	return al.Inputs{"numerator": v.Num().String(), "denominator": v.Denom().String()}
}
func algebraRational(a [][]int64, rhs []int64) [][]*big.Rat {
	out := make([][]*big.Rat, len(a))
	for i, row := range a {
		n := len(row)
		if rhs != nil {
			n++
		}
		out[i] = make([]*big.Rat, n)
		for j, v := range row {
			out[i][j] = new(big.Rat).SetInt64(v)
		}
		if rhs != nil {
			out[i][n-1] = new(big.Rat).SetInt64(rhs[i])
		}
	}
	return out
}

// In-place exact RREF over coefficient columns; final optional RHS is never a pivot.
// First nonzero row pivot in current row order.
func algebraReduce(ctx context.Context, a [][]*big.Rat, cols int) ([]int, *big.Rat, error) {
	pivots := []int{}
	det := big.NewRat(1, 1)
	r := 0
	for c := 0; c < cols && r < len(a); c++ {
		if ctx.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		p := r
		for p < len(a) && a[p][c].Sign() == 0 {
			p++
		}
		if p == len(a) {
			continue
		}
		if p != r {
			a[p], a[r] = a[r], a[p]
			det.Neg(det)
		}
		pivot := new(big.Rat).Set(a[r][c])
		det.Mul(det, pivot)
		for j := c; j < len(a[r]); j++ {
			a[r][j].Quo(a[r][j], pivot)
		}
		for i := range a {
			if ctx.Err() != nil {
				return nil, nil, al.Reject(al.Canceled)
			}
			if i == r || a[i][c].Sign() == 0 {
				continue
			}
			factor := new(big.Rat).Set(a[i][c])
			for j := c; j < len(a[i]); j++ {
				a[i][j].Sub(a[i][j], new(big.Rat).Mul(factor, a[r][j]))
			}
		}
		pivots = append(pivots, c)
		r++
	}
	return pivots, det, nil
}
func algebraDeterminant(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["matrix"], 16)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(a) != len(a[0]) {
		return nil, al.Reject(al.Invalid)
	}
	p, det, e := algebraReduce(ctx, algebraRational(a, nil), len(a))
	if e != nil {
		return nil, e
	}
	if len(p) < len(a) {
		return algebraFinish(ctx, "0")
	}
	if !det.IsInt() {
		return nil, al.Reject(al.Failed)
	}
	return algebraFinish(ctx, det.Num().String())
}
func algebraRank(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["matrix"], 16)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	p, _, e := algebraReduce(ctx, algebraRational(a, nil), len(a[0]))
	if e != nil {
		return nil, e
	}
	return algebraFinish(ctx, int64(len(p)))
}
func algebraSolve(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["matrix"], 16)
	if e != nil {
		return nil, e
	}
	rhs, e := algebraInts(ctx, in["rhs"], 16)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 || len(rhs) != len(a) {
		return nil, al.Reject(al.Invalid)
	}
	cols := len(a[0])
	r := algebraRational(a, rhs)
	p, _, e := algebraReduce(ctx, r, cols)
	if e != nil {
		return nil, e
	}
	free := []any{}
	isPivot := map[int]bool{}
	for _, j := range p {
		isPivot[j] = true
	}
	for j := 0; j < cols; j++ {
		if !isPivot[j] {
			free = append(free, int64(j))
		}
	}
	out := al.Inputs{"status": "inconsistent", "rank": int64(len(p)), "free_columns": free, "particular": nil}
	for i := len(p); i < len(r); i++ {
		if r[i][cols].Sign() != 0 {
			return algebraFinish(ctx, out)
		}
	}
	values := make([]any, cols)
	for j := range values {
		values[j] = algebraRat(new(big.Rat))
	}
	for i, j := range p {
		values[j] = algebraRat(r[i][cols])
	}
	status := "underdetermined"
	if len(p) == cols {
		status = "unique"
	}
	out["status"] = status
	out["particular"] = values
	return algebraFinish(ctx, out)
}
func algebraMultiply(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["left"], 32)
	if e != nil {
		return nil, e
	}
	b, e := algebraMatrix(ctx, in["right"], 32)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 || len(a[0]) != len(b) {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]any, len(a))
	for i, row := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := make([]any, len(b[0]))
		for j := range r {
			sum := new(big.Int)
			for k, v := range row {
				sum.Add(sum, new(big.Int).Mul(big.NewInt(v), big.NewInt(b[k][j])))
			}
			r[j] = sum.String()
		}
		out[i] = r
	}
	return algebraFinish(ctx, out)
}
func algebraCRT(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := algebraArray(ctx, in["rows"], 64)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	// Validate all rows before reasoning about consistency.
	type congruence struct{ a, m *big.Int }
	rows := make([]congruence, len(raw))
	for i, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		o, ok := v.(al.Inputs)
		a, aok := o["remainder"].(int64)
		m, mok := o["modulus"].(int64)
		if !ok || len(o) != 2 || !aok || !mok || m <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		rows[i] = congruence{big.NewInt(a), big.NewInt(m)}
	}
	x, m := new(big.Int), big.NewInt(1)
	for _, row := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		g := new(big.Int).GCD(nil, nil, m, row.m)
		delta := new(big.Int).Sub(row.a, x)
		q, rem := new(big.Int), new(big.Int)
		q.QuoRem(delta, g, rem)
		if rem.Sign() != 0 {
			return algebraFinish(ctx, al.Inputs{"consistent": false, "remainder": nil, "modulus": nil})
		}
		reduced := new(big.Int).Quo(row.m, g)
		if reduced.Cmp(big.NewInt(1)) == 0 {
			continue
		}
		inv := new(big.Int).ModInverse(new(big.Int).Quo(m, g), reduced)
		if inv == nil {
			return nil, al.Reject(al.Failed)
		}
		k := new(big.Int).Mod(new(big.Int).Mul(q, inv), reduced)
		x.Add(x, new(big.Int).Mul(m, k))
		m.Mul(m, reduced)
		x.Mod(x, m)
	}
	return algebraFinish(ctx, al.Inputs{"consistent": true, "remainder": x.String(), "modulus": m.String()})
}
func algebraInterpolate(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := algebraArray(ctx, in["points"], 32)
	if e != nil {
		return nil, e
	}
	qs, e := algebraInts(ctx, in["queries"], 64)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	x, y := make([]int64, len(raw)), make([]int64, len(raw))
	seen := map[int64]bool{}
	for i, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		o, ok := v.(al.Inputs)
		a, aok := o["x"].(int64)
		b, bok := o["y"].(int64)
		if !ok || len(o) != 2 || !aok || !bok || seen[a] {
			return nil, al.Reject(al.Invalid)
		}
		seen[a] = true
		x[i], y[i] = a, b
	}
	// Lagrange basis denominators are fixed for distinct x values.
	den := make([]*big.Int, len(x))
	for i, a := range x {
		d := big.NewInt(1)
		for j, b := range x {
			if i != j {
				d.Mul(d, new(big.Int).Sub(big.NewInt(a), big.NewInt(b)))
			}
		}
		den[i] = d
	}
	out := make([]any, len(qs))
	for qi, q := range qs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		sum := new(big.Rat)
		for i, v := range y {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			num := big.NewInt(v)
			for j, a := range x {
				if i != j {
					num.Mul(num, new(big.Int).Sub(big.NewInt(q), big.NewInt(a)))
				}
			}
			sum.Add(sum, new(big.Rat).SetFrac(num, den[i]))
		}
		out[qi] = al.Inputs{"ordinal": int64(qi), "value": algebraRat(sum)}
	}
	return algebraFinish(ctx, out)
}

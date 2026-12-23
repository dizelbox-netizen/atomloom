package std

import (
	"context"
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactRationalApproximation(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "math.pade_approximant_int", Version: "1.0.0", Inputs: al.Ports{"coefficients": al.Array, "numerator_degree": al.Int, "denominator_degree": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: approx26Pade},
		{Descriptor: al.Spec{Name: "math.polynomial_bernstein_bounds_int", Version: "1.0.0", Inputs: al.Ports{"coefficients": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: approx26Bernstein},
		{Descriptor: al.Spec{Name: "math.polynomial_root_bisection_int", Version: "1.0.0", Inputs: al.Ports{"coefficients": al.Array, "lower": al.Object, "upper": al.Object, "iterations": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: approx26Bisection},
		{Descriptor: al.Spec{Name: "math.romberg_integral_samples_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "start": al.Object, "end": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: approx26Romberg},
		{Descriptor: al.Spec{Name: "optimization.bounded_linear_program_int", Version: "1.0.0", Inputs: al.Ports{"objective": al.Array, "lower": al.Array, "upper": al.Array, "constraints": al.Records, "maximize": al.Bool}, Output: al.Object, Effect: al.Pure}, Apply: approx26LP},
		{Descriptor: al.Spec{Name: "math.matrix_adjugate_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array}, Output: al.Array, Effect: al.Pure}, Apply: approx26Adjugate},
	} {
		if err := r.Register(spec); err != nil {
			return err
		}
	}
	return nil
}
func approx26Pade(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraInts(ctx, in["coefficients"], 17)
	if e != nil {
		return nil, e
	}
	p, pok := in["numerator_degree"].(int64)
	q, qok := in["denominator_degree"].(int64)
	if len(in) != 3 || !pok || !qok || p < 0 || q < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if p > 8 || q > 8 {
		return nil, al.Reject(al.Limit)
	}
	if int64(len(a)) != p+q+1 {
		return nil, al.Reject(al.Invalid)
	}
	den := make([]*big.Rat, q+1)
	den[0] = big.NewRat(1, 1)
	if q > 0 {
		m := make([][]*big.Rat, q)
		for i := int64(0); i < q; i++ {
			k := p + 1 + i
			m[i] = make([]*big.Rat, q+1)
			for j := int64(1); j <= q; j++ {
				m[i][j-1] = new(big.Rat)
				if k >= j {
					m[i][j-1].SetInt64(a[k-j])
				}
			}
			m[i][q] = new(big.Rat).Neg(new(big.Rat).SetInt64(a[k]))
		}
		piv, _, e := algebraReduce(ctx, m, int(q))
		if e != nil {
			return nil, e
		}
		if len(piv) < int(q) {
			status := "underdetermined"
			for i := len(piv); i < len(m); i++ {
				if m[i][q].Sign() != 0 {
					status = "inconsistent"
					break
				}
			}
			return inferenceFinish(ctx, al.Inputs{"status": status, "numerator": nil, "denominator": nil})
		}
		for i := int64(0); i < q; i++ {
			den[i+1] = m[i][q]
		}
	}
	numerator := make([]any, p+1)
	denominator := make([]any, q+1)
	for i, v := range den {
		denominator[i] = inferenceRat(v)
	}
	for k := int64(0); k <= p; k++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v := new(big.Rat)
		for j := int64(0); j <= min(k, q); j++ {
			v.Add(v, new(big.Rat).Mul(den[j], new(big.Rat).SetInt64(a[k-j])))
		}
		numerator[k] = inferenceRat(v)
	}
	return inferenceFinish(ctx, al.Inputs{"status": "unique", "numerator": numerator, "denominator": denominator})
}
func approx26Bernstein(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraInts(ctx, in["coefficients"], 65)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	n := int64(len(a) - 1)
	out := make([]any, len(a))
	var lo, hi *big.Rat
	for k := int64(0); k <= n; k++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		b := new(big.Rat)
		for j := int64(0); j <= k; j++ {
			v := new(big.Rat).SetFrac(new(big.Int).Mul(big.NewInt(a[j]), new(big.Int).Binomial(k, j)), new(big.Int).Binomial(n, j))
			b.Add(b, v)
		}
		out[k] = inferenceRat(b)
		if lo == nil || b.Cmp(lo) < 0 {
			lo = new(big.Rat).Set(b)
		}
		if hi == nil || b.Cmp(hi) > 0 {
			hi = new(big.Rat).Set(b)
		}
	}
	return inferenceFinish(ctx, al.Inputs{"coefficients": out, "lower_bound": inferenceRat(lo), "upper_bound": inferenceRat(hi)})
}
func approx26Endpoint(ctx context.Context, v any) (*big.Rat, error) {
	row, e := inferenceRow(ctx, v, "numerator", "denominator")
	if e != nil {
		return nil, e
	}
	if row[1] <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	return big.NewRat(row[0], row[1]), nil
}
func approx26Eval(a []int64, x *big.Rat) *big.Rat {
	y := new(big.Rat)
	for i := len(a) - 1; i >= 0; i-- {
		y.Add(y.Mul(y, x), new(big.Rat).SetInt64(a[i]))
	}
	return y
}
func approx26Bracket(l, u *big.Rat, ls, us int, n int64) al.Inputs {
	return al.Inputs{"lower": inferenceRat(l), "upper": inferenceRat(u), "lower_sign": int64(ls), "upper_sign": int64(us), "exact": l.Cmp(u) == 0, "iterations_performed": n}
}
func approx26Bisection(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraInts(ctx, in["coefficients"], 17)
	if e != nil {
		return nil, e
	}
	l, e := approx26Endpoint(ctx, in["lower"])
	if e != nil {
		return nil, e
	}
	u, e := approx26Endpoint(ctx, in["upper"])
	if e != nil {
		return nil, e
	}
	iterations, ok := in["iterations"].(int64)
	if len(in) != 4 || !ok || iterations < 0 || l.Cmp(u) >= 0 {
		return nil, al.Reject(al.Invalid)
	}
	if iterations > 64 {
		return nil, al.Reject(al.Limit)
	}
	nonzero := false
	for _, v := range a {
		if v != 0 {
			nonzero = true
			break
		}
	}
	if !nonzero {
		return nil, al.Reject(al.Invalid)
	}
	ls, us := approx26Eval(a, l).Sign(), approx26Eval(a, u).Sign()
	if ls == 0 {
		return inferenceFinish(ctx, approx26Bracket(l, l, 0, 0, 0))
	}
	if us == 0 {
		return inferenceFinish(ctx, approx26Bracket(u, u, 0, 0, 0))
	}
	if ls == us {
		return nil, al.Reject(al.Invalid)
	}
	for k := int64(0); k < iterations; k++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		mid := new(big.Rat).Quo(new(big.Rat).Add(l, u), big.NewRat(2, 1))
		s := approx26Eval(a, mid).Sign()
		if s == 0 {
			return inferenceFinish(ctx, approx26Bracket(mid, mid, 0, 0, k+1))
		}
		if s == ls {
			l, ls = mid, s
		} else {
			u, us = mid, s
		}
	}
	return inferenceFinish(ctx, approx26Bracket(l, u, ls, us, iterations))
}
func approx26Romberg(ctx context.Context, in al.Inputs) (any, error) {
	samples, e := algebraInts(ctx, in["samples"], 257)
	if e != nil {
		return nil, e
	}
	start, e := approx26Endpoint(ctx, in["start"])
	if e != nil {
		return nil, e
	}
	end, e := approx26Endpoint(ctx, in["end"])
	if e != nil {
		return nil, e
	}
	n := len(samples) - 1
	if len(in) != 3 || n < 1 || n&(n-1) != 0 {
		return nil, al.Reject(al.Invalid)
	}
	width := new(big.Rat).Sub(end, start)
	table := [][]*big.Rat{}
	out := []any{}
	for intervals := 1; intervals <= n; intervals *= 2 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		stride := n / intervals
		level := len(table)
		row := make([]*big.Rat, level+1)
		sum := new(big.Int).Add(big.NewInt(samples[0]), big.NewInt(samples[n]))
		for i := stride; i < n; i += stride {
			sum.Add(sum, new(big.Int).Lsh(big.NewInt(samples[i]), 1))
		}
		row[0] = new(big.Rat).Mul(width, new(big.Rat).SetFrac(sum, big.NewInt(int64(2*intervals))))
		for k := 1; k <= level; k++ {
			factor := new(big.Int).Lsh(big.NewInt(1), uint(2*k))
			f := new(big.Rat).SetInt(factor)
			row[k] = new(big.Rat).Quo(new(big.Rat).Sub(new(big.Rat).Mul(f, row[k-1]), table[level-1][k-1]), new(big.Rat).SetInt(new(big.Int).Sub(factor, big.NewInt(1))))
		}
		table = append(table, row)
		vals := make([]any, len(row))
		for i, v := range row {
			vals[i] = inferenceRat(v)
		}
		out = append(out, vals)
	}
	last := table[len(table)-1]
	return inferenceFinish(ctx, al.Inputs{"estimate": inferenceRat(last[len(last)-1]), "table": out})
}

type approx26Constraint struct {
	a []*big.Int
	b *big.Int
}

func approx26Bigs(a []int64) []*big.Int {
	out := make([]*big.Int, len(a))
	for i, v := range a {
		out[i] = big.NewInt(v)
	}
	return out
}
func approx26Dot(a []*big.Int, x []*big.Rat) *big.Rat {
	z := new(big.Rat)
	for i, v := range a {
		z.Add(z, new(big.Rat).Mul(new(big.Rat).SetInt(v), x[i]))
	}
	return z
}
func approx26Lex(a, b []*big.Rat) bool {
	for i, v := range a {
		c := v.Cmp(b[i])
		if c != 0 {
			return c < 0
		}
	}
	return false
}
func approx26LP(ctx context.Context, in al.Inputs) (any, error) {
	objective, e := algebraInts(ctx, in["objective"], 4)
	if e != nil {
		return nil, e
	}
	lower, e := algebraInts(ctx, in["lower"], 4)
	if e != nil {
		return nil, e
	}
	upper, e := algebraInts(ctx, in["upper"], 4)
	if e != nil {
		return nil, e
	}
	rows, rok := in["constraints"].([]any)
	maximize, mok := in["maximize"].(bool)
	n := len(objective)
	if len(in) != 5 || !rok || !mok || len(lower) != n || len(upper) != n {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 12 {
		return nil, al.Reject(al.Limit)
	}
	constraints := []approx26Constraint{}
	for i, l := range lower {
		if l > upper[i] {
			return nil, al.Reject(al.Invalid)
		}
		a, b := make([]int64, n), make([]int64, n)
		a[i], b[i] = -1, 1
		constraints = append(constraints, approx26Constraint{approx26Bigs(a), new(big.Int).Neg(big.NewInt(l))}, approx26Constraint{approx26Bigs(b), big.NewInt(upper[i])})
	}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		bound, bok := row["bound"].(int64)
		if !ok || !bok || len(row) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		a, e := algebraInts(ctx, row["coefficients"], 4)
		if e != nil {
			return nil, e
		}
		if len(a) != n {
			return nil, al.Reject(al.Invalid)
		}
		constraints = append(constraints, approx26Constraint{approx26Bigs(a), big.NewInt(bound)})
	}
	obj := approx26Bigs(objective)
	selected := make([]int, n)
	var best *big.Rat
	var winner []*big.Rat
	var visit func(int, int) error
	visit = func(depth, start int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if depth == n {
			a := make([][]*big.Rat, n)
			for i, k := range selected {
				c := constraints[k]
				a[i] = make([]*big.Rat, n+1)
				for j, v := range c.a {
					a[i][j] = new(big.Rat).SetInt(v)
				}
				a[i][n] = new(big.Rat).SetInt(c.b)
			}
			piv, _, e := algebraReduce(ctx, a, n)
			if e != nil {
				return e
			}
			if len(piv) != n {
				return nil
			}
			x := make([]*big.Rat, n)
			for i := range x {
				x[i] = a[i][n]
			}
			for _, c := range constraints {
				if approx26Dot(c.a, x).Cmp(new(big.Rat).SetInt(c.b)) > 0 {
					return nil
				}
			}
			val := approx26Dot(obj, x)
			if best == nil || maximize && val.Cmp(best) > 0 || !maximize && val.Cmp(best) < 0 || val.Cmp(best) == 0 && approx26Lex(x, winner) {
				best = val
				winner = x
			}
			return nil
		}
		for i := start; i <= len(constraints)-(n-depth); i++ {
			selected[depth] = i
			if e := visit(depth+1, i+1); e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(0, 0); e != nil {
		return nil, e
	}
	if best == nil {
		return inferenceFinish(ctx, al.Inputs{"feasible": false, "objective": nil, "point": nil})
	}
	out := make([]any, n)
	for i, v := range winner {
		out[i] = inferenceRat(v)
	}
	return inferenceFinish(ctx, al.Inputs{"feasible": true, "objective": inferenceRat(best), "point": out})
}
func approx26Adjugate(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["matrix"], 8)
	if e != nil {
		return nil, e
	}
	n := len(a)
	if len(in) != 1 || len(a[0]) != n {
		return nil, al.Reject(al.Invalid)
	}
	if n == 1 {
		return inferenceFinish(ctx, []any{[]any{"1"}})
	}
	out := make([]any, n)
	for i := 0; i < n; i++ {
		row := make([]any, n)
		for j := 0; j < n; j++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			// adj[i,j] = cofactor of A at (j,i)
			minor := make([][]int64, 0, n-1)
			for u, v := range a {
				if u == j {
					continue
				}
				r := make([]int64, 0, n-1)
				for k, x := range v {
					if k != i {
						r = append(r, x)
					}
				}
				minor = append(minor, r)
			}
			piv, d, e := algebraReduce(ctx, algebraRational(minor, nil), n-1)
			if e != nil {
				return nil, e
			}
			if len(piv) < n-1 {
				d.SetInt64(0)
			}
			if !d.IsInt() {
				return nil, al.Reject(al.Failed)
			}
			if (i+j)%2 != 0 {
				d.Neg(d)
			}
			row[j] = d.Num().String()
		}
		out[i] = row
	}
	return inferenceFinish(ctx, out)
}

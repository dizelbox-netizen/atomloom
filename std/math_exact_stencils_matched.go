package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerExactStencilsMatched(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "math.finite_difference_derivative_weights_int", Version: "1.0.0", Inputs: al.Ports{"nodes": al.Array, "at": al.Int, "order": al.Int}, Output: al.Array, Effect: al.Pure}, Apply: stencil32Weights},
		{Descriptor: al.Spec{Name: "math.polynomial_series_reciprocal_int", Version: "1.0.0", Inputs: al.Ports{"coefficients": al.Array, "terms": al.Int}, Output: al.Array, Effect: al.Pure}, Apply: stencil32Reciprocal},
		{Descriptor: al.Spec{Name: "math.polynomial_series_reversion_int", Version: "1.0.0", Inputs: al.Ports{"coefficients": al.Array, "terms": al.Int}, Output: al.Array, Effect: al.Pure}, Apply: stencil32Reversion},
		{Descriptor: al.Spec{Name: "metrics.cochran_q_statistic_int", Version: "1.0.0", Inputs: al.Ports{"blocks": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: stencil32Cochran},
		{Descriptor: al.Spec{Name: "metrics.friedman_rank_statistic_int", Version: "1.0.0", Inputs: al.Ports{"blocks": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: stencil32Friedman},
		{Descriptor: al.Spec{Name: "metrics.cmh_score_statistic_int", Version: "1.0.0", Inputs: al.Ports{"strata": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: stencil32CMH},
	} {
		if e := r.Register(spec); e != nil {
			return e
		}
	}
	return nil
}
func stencil32Weights(ctx context.Context, in al.Inputs) (any, error) {
	nodes, e := algebraInts(ctx, in["nodes"], 16)
	if e != nil {
		return nil, e
	}
	at, ok := in["at"].(int64)
	order, ok2 := in["order"].(int64)
	if len(in) != 3 || !ok || !ok2 || order < 0 || order >= int64(len(nodes)) {
		return nil, al.Reject(al.Invalid)
	}
	seen := map[int64]bool{}
	for _, x := range nodes {
		if seen[x] {
			return nil, al.Reject(al.Invalid)
		}
		seen[x] = true
	}
	out := []any{}
	factorial := new(big.Int).MulRange(1, order)
	for i, x := range nodes {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		// In centered variable z, L_i(at+z) = product(z+at-xj)/(xi-xj).
		p := []*big.Int{big.NewInt(1)}
		d := big.NewInt(1)
		for j, y := range nodes {
			if i == j {
				continue
			}
			constant := new(big.Int).Sub(big.NewInt(at), big.NewInt(y))
			q := make([]*big.Int, len(p)+1)
			for k := range q {
				q[k] = new(big.Int)
			}
			for k, v := range p {
				q[k].Add(q[k], new(big.Int).Mul(v, constant))
				q[k+1].Add(q[k+1], v)
			}
			p = q
			d.Mul(d, new(big.Int).Sub(big.NewInt(x), big.NewInt(y)))
		}
		out = append(out, inferenceRat(new(big.Rat).SetFrac(new(big.Int).Mul(p[order], factorial), d)))
	}
	return inferenceFinish(ctx, out)
}
func stencil32Series(ctx context.Context, in al.Inputs) ([]int64, int, error) {
	a, e := algebraInts(ctx, in["coefficients"], 16)
	if e != nil {
		return nil, 0, e
	}
	n, ok := in["terms"].(int64)
	if len(in) != 2 || !ok || n < 1 {
		return nil, 0, al.Reject(al.Invalid)
	}
	if n > 16 {
		return nil, 0, al.Reject(al.Limit)
	}
	return a, int(n), nil
}
func stencil32Inv(ctx context.Context, a []int64, n int) ([]*big.Rat, error) {
	if a[0] == 0 {
		return nil, al.Reject(al.Invalid)
	}
	b := make([]*big.Rat, n)
	b[0] = big.NewRat(1, a[0])
	for i := 1; i < n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := new(big.Rat)
		for j := 1; j <= i && j < len(a); j++ {
			s.Add(s, new(big.Rat).Mul(new(big.Rat).SetInt64(a[j]), b[i-j]))
		}
		b[i] = s.Quo(s, new(big.Rat).Neg(new(big.Rat).SetInt64(a[0])))
	}
	return b, nil
}
func stencil32RatOutput(ctx context.Context, a []*big.Rat) (any, error) {
	out := []any{}
	for _, v := range a {
		out = append(out, inferenceRat(v))
	}
	return inferenceFinish(ctx, out)
}
func stencil32Reciprocal(ctx context.Context, in al.Inputs) (any, error) {
	a, n, e := stencil32Series(ctx, in)
	if e != nil {
		return nil, e
	}
	b, e := stencil32Inv(ctx, a, n)
	if e != nil {
		return nil, e
	}
	return stencil32RatOutput(ctx, b)
}
func stencil32Reversion(ctx context.Context, in al.Inputs) (any, error) {
	a, n, e := stencil32Series(ctx, in)
	if e != nil {
		return nil, e
	}
	if len(a) < 2 || a[0] != 0 || a[1] == 0 {
		return nil, al.Reject(al.Invalid)
	}
	h, e := stencil32Inv(ctx, a[1:], n)
	if e != nil {
		return nil, e
	}
	out := make([]*big.Rat, n)
	out[0] = new(big.Rat)
	// Lagrange inversion: [x^k]g(x)=[t^(k-1)](t/f(t))^k / k.
	power := make([]*big.Rat, n)
	for j := range power {
		power[j] = new(big.Rat)
	}
	power[0].SetInt64(1)
	for k := 1; k < n; k++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := make([]*big.Rat, n)
		for j := range next {
			next[j] = new(big.Rat)
			for i := 0; i <= j; i++ {
				next[j].Add(next[j], new(big.Rat).Mul(power[i], h[j-i]))
			}
		}
		power = next
		out[k] = new(big.Rat).Quo(power[k-1], big.NewRat(int64(k), 1))
	}
	return stencil32RatOutput(ctx, out)
}
func stencil32Blocks(ctx context.Context, in al.Inputs) ([][]int64, error) {
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	a, e := algebraMatrix(ctx, in["blocks"], 128)
	if e != nil {
		return nil, e
	}
	if len(a) < 2 || len(a[0]) < 3 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a[0]) > 16 {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func stencil32Cochran(ctx context.Context, in al.Inputs) (any, error) {
	a, e := stencil32Blocks(ctx, in)
	if e != nil {
		return nil, e
	}
	k := int64(len(a[0]))
	cols := make([]int64, k)
	var total, rowsSq int64
	for _, row := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var s int64
		for j, x := range row {
			if x != 0 && x != 1 {
				return nil, al.Reject(al.Invalid)
			}
			cols[j] += x
			s += x
		}
		total += s
		rowsSq += s * s
	}
	var colsSq int64
	for _, c := range cols {
		colsSq += c * c
	}
	den := k*total - rowsSq
	var q any
	if den != 0 {
		q = inferenceRat(big.NewRat((k-1)*(k*colsSq-total*total), den))
	}
	out := []any{}
	for _, v := range cols {
		out = append(out, v)
	}
	return inferenceFinish(ctx, al.Inputs{"blocks": int64(len(a)), "treatments": k, "success_counts": out, "degrees_freedom": k - 1, "statistic": q})
}
func stencil32Friedman(ctx context.Context, in al.Inputs) (any, error) {
	a, e := stencil32Blocks(ctx, in)
	if e != nil {
		return nil, e
	}
	n, k := int64(len(a)), int64(len(a[0]))
	rank2 := make([]int64, k)
	var ties int64
	for _, row := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		idx := make([]int, len(row))
		for i := range idx {
			idx[i] = i
		}
		sort.Slice(idx, func(i, j int) bool { return row[idx[i]] < row[idx[j]] })
		for i := 0; i < len(idx); {
			j := i + 1
			for j < len(idx) && row[idx[j]] == row[idx[i]] {
				j++
			}
			t := int64(j - i)
			ties += t*t*t - t
			for _, col := range idx[i:j] {
				rank2[col] += int64(i + 1 + j)
			}
			i = j
		}
	}
	var colsSq int64
	out := []any{}
	for _, v := range rank2 {
		colsSq += v * v
		out = append(out, inferenceRat(big.NewRat(v, 2)))
	}
	correction := big.NewRat(n*(k*k*k-k)-ties, n*(k*k*k-k))
	var q any
	if correction.Sign() != 0 {
		raw := new(big.Rat).Sub(big.NewRat(3*colsSq, n*k*(k+1)), big.NewRat(3*n*(k+1), 1))
		q = inferenceRat(new(big.Rat).Quo(raw, correction))
	}
	return inferenceFinish(ctx, al.Inputs{"blocks": n, "treatments": k, "rank_sums": out, "degrees_freedom": k - 1, "tie_correction": inferenceRat(correction), "statistic": q})
}
func stencil32CMH(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["strata"], 128)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	score, variance := new(big.Rat), new(big.Rat)
	var informative int64
	for _, row := range rows {
		v, e := inferenceRow(ctx, row, "a", "b", "c", "d")
		if e != nil {
			return nil, e
		}
		for _, x := range v {
			if x < 0 {
				return nil, al.Reject(al.Invalid)
			}
		}
		a, b, c, d := big.NewInt(v[0]), big.NewInt(v[1]), big.NewInt(v[2]), big.NewInt(v[3])
		r1, r2 := new(big.Int).Add(a, b), new(big.Int).Add(c, d)
		c1, c2 := new(big.Int).Add(a, c), new(big.Int).Add(b, d)
		n := new(big.Int).Add(r1, r2)
		if n.Sign() == 0 {
			return nil, al.Reject(al.Invalid)
		}
		expected := new(big.Rat).SetFrac(new(big.Int).Mul(r1, c1), n)
		score.Add(score, new(big.Rat).Sub(new(big.Rat).SetInt(a), expected))
		if n.Cmp(big.NewInt(1)) > 0 {
			numerator := new(big.Int).Mul(new(big.Int).Mul(r1, r2), new(big.Int).Mul(c1, c2))
			denominator := new(big.Int).Mul(new(big.Int).Mul(n, n), new(big.Int).Sub(n, big.NewInt(1)))
			v := new(big.Rat).SetFrac(numerator, denominator)
			variance.Add(variance, v)
			if v.Sign() > 0 {
				informative++
			}
		}
	}
	var q any
	if variance.Sign() > 0 {
		q = inferenceRat(new(big.Rat).Quo(new(big.Rat).Mul(score, score), variance))
	}
	return inferenceFinish(ctx, al.Inputs{"score": inferenceRat(score), "variance": inferenceRat(variance), "informative_strata": informative, "statistic": q})
}

package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
)

func registerExactInverseDesign(r *al.Registry) error {
	for _, s := range []al.Func{
		{Descriptor: al.Spec{Name: "math.matrix_moore_penrose_pseudoinverse_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: design37Pseudo},
		{Descriptor: al.Spec{Name: "math.monic_orthogonal_polynomial_coefficients_int", Version: "1.0.0", Inputs: al.Ports{"moments": al.Array, "degree": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: design37Orthogonal},
		{Descriptor: al.Spec{Name: "math.multicombination_rank_int", Version: "1.0.0", Inputs: al.Ports{"alphabet_size": al.Int, "selection": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: design37Rank},
		{Descriptor: al.Spec{Name: "math.multicombination_unrank_int", Version: "1.0.0", Inputs: al.Ports{"alphabet_size": al.Int, "size": al.Int, "rank": al.String}, Output: al.Array, Effect: al.Pure}, Apply: design37Unrank},
		{Descriptor: al.Spec{Name: "metrics.variance_inflation_factors_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: design37VIF},
		{Descriptor: al.Spec{Name: "optimization.minimum_cost_exact_cover_int", Version: "1.0.0", Inputs: al.Ports{"universe_size": al.Int, "options": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: design37Cover},
	} {
		if e := r.Register(s); e != nil {
			return e
		}
	}
	return nil
}
func design37Zero(m, n int) [][]*big.Rat {
	a := make([][]*big.Rat, m)
	for i := range a {
		a[i] = prob15Zeros(n)
	}
	return a
}
func design37Transpose(a [][]*big.Rat) [][]*big.Rat {
	b := design37Zero(len(a[0]), len(a))
	for i, row := range a {
		for j, x := range row {
			b[j][i].Set(x)
		}
	}
	return b
}
func design37Mul(a, b [][]*big.Rat) [][]*big.Rat {
	c := design37Zero(len(a), len(b[0]))
	for i, row := range a {
		for j := range c[i] {
			for k, x := range row {
				c[i][j].Add(c[i][j], new(big.Rat).Mul(x, b[k][j]))
			}
		}
	}
	return c
}
func design37Inverse(ctx context.Context, a [][]*big.Rat) ([][]*big.Rat, error) {
	n := len(a)
	q := design37Zero(n, 2*n)
	for i, row := range a {
		for j, v := range row {
			q[i][j].Set(v)
		}
		q[i][n+i].SetInt64(1)
	}
	pivots, _, e := algebraReduce(ctx, q, n)
	if e != nil {
		return nil, e
	}
	if len(pivots) != n {
		return nil, al.Reject(al.Failed)
	}
	out := make([][]*big.Rat, n)
	for i := range out {
		out[i] = q[i][n:]
	}
	return out, nil
}
func design37Pseudo(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["matrix"], 8)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	q := algebraRational(a, nil)
	p, _, e := algebraReduce(ctx, q, len(a[0]))
	if e != nil {
		return nil, e
	}
	rank := len(p)
	out := design37Zero(len(a[0]), len(a))
	if rank > 0 {
		r := q[:rank]
		c := design37Zero(len(a), rank)
		for i := range a {
			for j, k := range p {
				c[i][j].SetInt64(a[i][k])
			}
		}
		ct, rt := design37Transpose(c), design37Transpose(r)
		gi, e := design37Inverse(ctx, design37Mul(ct, c))
		if e != nil {
			return nil, e
		}
		hi, e := design37Inverse(ctx, design37Mul(r, rt))
		if e != nil {
			return nil, e
		}
		out = design37Mul(design37Mul(design37Mul(rt, hi), gi), ct)
	}
	rows := []any{}
	for _, r := range out {
		row := []any{}
		for _, v := range r {
			row = append(row, inferenceRat(v))
		}
		rows = append(rows, row)
	}
	return inferenceFinish(ctx, al.Inputs{"rank": int64(rank), "pseudoinverse": rows})
}
func design37Orthogonal(ctx context.Context, in al.Inputs) (any, error) {
	m, e := algebraInts(ctx, in["moments"], 13)
	if e != nil {
		return nil, e
	}
	d, ok := in["degree"].(int64)
	if len(in) != 2 || !ok || d < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if d > 6 {
		return nil, al.Reject(al.Limit)
	}
	if len(m) != int(2*d+1) {
		return nil, al.Reject(al.Invalid)
	}
	inner := func(a, b []*big.Rat) *big.Rat {
		out := new(big.Rat)
		for i, x := range a {
			for j, y := range b {
				out.Add(out, new(big.Rat).Mul(new(big.Rat).Mul(x, y), new(big.Rat).SetInt64(m[i+j])))
			}
		}
		return out
	}
	polynomials := [][]*big.Rat{}
	norms := []*big.Rat{}
	out := []any{}
	for k := 0; k <= int(d); k++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := prob15Zeros(k + 1)
		p[k].SetInt64(1)
		for j, q := range polynomials {
			f := new(big.Rat).Quo(inner(p, q), norms[j])
			for i, x := range q {
				p[i].Sub(p[i], new(big.Rat).Mul(f, x))
			}
		}
		norm := inner(p, p)
		if norm.Sign() <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		polynomials = append(polynomials, p)
		norms = append(norms, norm)
		coeff := []any{}
		for _, c := range p {
			coeff = append(coeff, inferenceRat(c))
		}
		out = append(out, al.Inputs{"degree": int64(k), "coefficients": coeff, "squared_norm": inferenceRat(norm)})
	}
	return inferenceFinish(ctx, out)
}
func design37Count(n, k int64) *big.Int { return new(big.Int).Binomial(n+k-1, k) }
func design37Rank(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraInts(ctx, in["selection"], 64)
	if e != nil {
		return nil, e
	}
	n, ok := in["alphabet_size"].(int64)
	if len(in) != 2 || !ok || n < 1 {
		return nil, al.Reject(al.Invalid)
	}
	if n > 128 {
		return nil, al.Reject(al.Limit)
	}
	rank := new(big.Int)
	start := int64(0)
	for i, v := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if v < start || v >= n {
			return nil, al.Reject(al.Invalid)
		}
		for j := start; j < v; j++ {
			rank.Add(rank, design37Count(n-j, int64(len(a)-i-1)))
		}
		start = v
	}
	return inferenceFinish(ctx, al.Inputs{"rank": rank.String(), "selection_count": design37Count(n, int64(len(a))).String()})
}
func design37Unrank(ctx context.Context, in al.Inputs) (any, error) {
	n, ok := in["alphabet_size"].(int64)
	k, ok2 := in["size"].(int64)
	s, ok3 := in["rank"].(string)
	if len(in) != 3 || !ok || !ok2 || !ok3 || n < 1 || k < 1 || len(s) == 0 || len(s) > 64 || len(s) > 1 && s[0] == '0' {
		return nil, al.Reject(al.Invalid)
	}
	if n > 128 || k > 64 {
		return nil, al.Reject(al.Limit)
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return nil, al.Reject(al.Invalid)
		}
	}
	rank, ok := new(big.Int).SetString(s, 10)
	if !ok || rank.Cmp(design37Count(n, k)) >= 0 {
		return nil, al.Reject(al.Invalid)
	}
	out := []any{}
	start := int64(0)
	for i := int64(0); i < k; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := start; j < n; j++ {
			block := design37Count(n-j, k-i-1)
			if rank.Cmp(block) < 0 {
				out = append(out, j)
				start = j
				break
			}
			rank.Sub(rank, block)
		}
	}
	return inferenceFinish(ctx, out)
}
func design37VIF(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["matrix"], 64)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(a) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	n, k := len(a), len(a[0])
	if k > 8 {
		return nil, al.Reject(al.Limit)
	}
	// Centered Gram times n, integral and wider than int64.
	sums := make([]*big.Int, k)
	for j := range sums {
		sums[j] = new(big.Int)
		for _, r := range a {
			sums[j].Add(sums[j], big.NewInt(r[j]))
		}
	}
	gram := design37Zero(k, k)
	for i := 0; i < k; i++ {
		for j := 0; j < k; j++ {
			s := new(big.Int)
			for _, r := range a {
				s.Add(s, new(big.Int).Mul(big.NewInt(r[i]), big.NewInt(r[j])))
			}
			s.Mul(s, big.NewInt(int64(n)))
			s.Sub(s, new(big.Int).Mul(sums[i], sums[j]))
			gram[i][j].SetInt(s)
		}
	}
	out := []any{}
	for j := 0; j < k; j++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var vif, rsquared any
		reason := "constant"
		if gram[j][j].Sign() > 0 {
			others := []int{}
			for t := 0; t < k; t++ {
				if t != j {
					others = append(others, t)
				}
			}
			m := len(others)
			explained := new(big.Rat)
			if m > 0 {
				q := design37Zero(m, m+1)
				for i, x := range others {
					for l, y := range others {
						q[i][l].Set(gram[x][y])
					}
					q[i][m].Set(gram[x][j])
				}
				p, _, e := algebraReduce(ctx, q, m)
				if e != nil {
					return nil, e
				}
				for i, col := range p {
					explained.Add(explained, new(big.Rat).Mul(gram[j][others[col]], q[i][m]))
				}
			}
			r2 := new(big.Rat).Quo(explained, gram[j][j])
			rsquared = inferenceRat(r2)
			res := new(big.Rat).Sub(big.NewRat(1, 1), r2)
			if res.Sign() == 0 {
				reason = "perfect_collinearity"
			} else {
				reason = "defined"
				vif = inferenceRat(new(big.Rat).Inv(res))
			}
		}
		out = append(out, al.Inputs{"column": int64(j), "status": reason, "r_squared": rsquared, "vif": vif})
	}
	return inferenceFinish(ctx, out)
}

type design37CoverState struct {
	cost   *big.Int
	chosen []int64
}

func design37Lex(a, b []int64) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) < len(b)
}
func design37Cover(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["options"], 32)
	if e != nil {
		return nil, e
	}
	n, ok := in["universe_size"].(int64)
	if len(in) != 2 || !ok || n < 1 {
		return nil, al.Reject(al.Invalid)
	}
	if n > 12 {
		return nil, al.Reject(al.Limit)
	}
	masks := make([]int, len(rows))
	costs := make([]int64, len(rows))
	for i, raw := range rows {
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		cost, ok := r["cost"].(int64)
		if !ok || cost < 0 {
			return nil, al.Reject(al.Invalid)
		}
		items, e := algebraInts(ctx, r["items"], int(n))
		if e != nil {
			return nil, e
		}
		for _, x := range items {
			if x < 0 || x >= n || masks[i]&(1<<x) != 0 {
				return nil, al.Reject(al.Invalid)
			}
			masks[i] |= 1 << x
		}
		costs[i] = cost
	}
	// Process options in reverse ordinal order so lex tie ordering is stable even for prefix lists.
	dp := make([]*design37CoverState, 1<<n)
	dp[0] = &design37CoverState{cost: new(big.Int)}
	for i := len(rows) - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for mask, state := range dp {
			if state == nil || mask&masks[i] != 0 {
				continue
			}
			target := mask | masks[i]
			cost := new(big.Int).Add(state.cost, big.NewInt(costs[i]))
			chosen := append([]int64{int64(i)}, state.chosen...)
			old := dp[target]
			if old == nil || cost.Cmp(old.cost) < 0 || cost.Cmp(old.cost) == 0 && design37Lex(chosen, old.chosen) {
				dp[target] = &design37CoverState{cost, chosen}
			}
		}
	}
	best := dp[len(dp)-1]
	out := []any{}
	var cost any
	if best != nil {
		cost = best.cost.String()
		for _, v := range best.chosen {
			out = append(out, v)
		}
	}
	return inferenceFinish(ctx, al.Inputs{"possible": best != nil, "cost": cost, "chosen": out})
}

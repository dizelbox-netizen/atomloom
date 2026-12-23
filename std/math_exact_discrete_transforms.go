package std

import (
	"context"
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactDiscreteTransforms(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "math.subset_zeta_transform_int", Version: "1.0.0", Inputs: al.Ports{"values": al.Array, "inverse": al.Bool}, Output: al.Array, Effect: al.Pure}, Apply: discrete29Subset},
		{Descriptor: al.Spec{Name: "math.divisor_zeta_transform_int", Version: "1.0.0", Inputs: al.Ports{"values": al.Array, "inverse": al.Bool}, Output: al.Array, Effect: al.Pure}, Apply: discrete29Divisor},
		{Descriptor: al.Spec{Name: "math.polynomial_chebyshev_coefficients_int", Version: "1.0.0", Inputs: al.Ports{"coefficients": al.Array}, Output: al.Array, Effect: al.Pure}, Apply: discrete29Chebyshev},
		{Descriptor: al.Spec{Name: "math.matrix_smith_invariants_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: discrete29Smith},
		{Descriptor: al.Spec{Name: "math.modular_linear_system_prime_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array, "rhs": al.Array, "prime": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: discrete29Modular},
		{Descriptor: al.Spec{Name: "math.finite_difference_table_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: discrete29Difference},
	} {
		if err := r.Register(spec); err != nil {
			return err
		}
	}
	return nil
}
func discrete29BigArray(ctx context.Context, raw any, cap int) ([]*big.Int, error) {
	rows, e := inferenceArray(ctx, raw, cap)
	if e != nil {
		return nil, e
	}
	out := make([]*big.Int, len(rows))
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		switch x := v.(type) {
		case int64:
			out[i] = big.NewInt(x)
		case string:
			if len(x) == 0 {
				return nil, al.Reject(al.Invalid)
			}
			digits := x
			if x[0] == '-' {
				digits = x[1:]
			}
			if len(digits) > 128 {
				return nil, al.Reject(al.Limit)
			}
			if len(digits) == 0 || len(digits) > 1 && digits[0] == '0' || x == "-0" {
				return nil, al.Reject(al.Invalid)
			}
			for _, r := range digits {
				if r < '0' || r > '9' {
					return nil, al.Reject(al.Invalid)
				}
			}
			n, ok := new(big.Int).SetString(x, 10)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			out[i] = n
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	return out, nil
}
func discrete29Strings(ctx context.Context, a []*big.Int) (any, error) {
	out := make([]any, len(a))
	for i, v := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := v.String()
		digits := len(s)
		if s[0] == '-' {
			digits--
		}
		if digits > 128 {
			return nil, al.Reject(al.Limit)
		}
		out[i] = s
	}
	return inferenceFinish(ctx, out)
}
func discrete29Subset(ctx context.Context, in al.Inputs) (any, error) {
	a, e := discrete29BigArray(ctx, in["values"], 4096)
	if e != nil {
		return nil, e
	}
	inverse, ok := in["inverse"].(bool)
	n := len(a)
	if len(in) != 2 || !ok || n&(n-1) != 0 {
		return nil, al.Reject(al.Invalid)
	}
	for bit := 1; bit < n; bit *= 2 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for mask := 0; mask < n; mask++ {
			if mask&bit != 0 {
				if inverse {
					a[mask].Sub(a[mask], a[mask^bit])
				} else {
					a[mask].Add(a[mask], a[mask^bit])
				}
			}
		}
	}
	return discrete29Strings(ctx, a)
}
func discrete29Divisor(ctx context.Context, in al.Inputs) (any, error) {
	a, e := discrete29BigArray(ctx, in["values"], 4096)
	if e != nil {
		return nil, e
	}
	inverse, ok := in["inverse"].(bool)
	if len(in) != 2 || !ok {
		return nil, al.Reject(al.Invalid)
	}
	n := len(a)
	if inverse {
		for d := 1; d <= n; d++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			for k := 2 * d; k <= n; k += d {
				a[k-1].Sub(a[k-1], a[d-1])
			}
		}
	} else {
		// Descending d preserves original a[d] until used, because
		// every proper multiple has index greater than d.
		for d := n; d >= 1; d-- {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			for k := 2 * d; k <= n; k += d {
				a[k-1].Add(a[k-1], a[d-1])
			}
		}
	}
	return discrete29Strings(ctx, a)
}
func discrete29Chebyshev(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraInts(ctx, in["coefficients"], 65)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	// Horner in Chebyshev basis; x T_0=T_1, x T_k=(T_{k+1}+T_{k-1})/2.
	p := []*big.Rat{new(big.Rat).SetInt64(a[len(a)-1])}
	for i := len(a) - 2; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := make([]*big.Rat, len(p)+1)
		for j := range next {
			next[j] = new(big.Rat)
		}
		next[1].Add(next[1], p[0])
		for j := 1; j < len(p); j++ {
			v := new(big.Rat).Quo(p[j], big.NewRat(2, 1))
			next[j-1].Add(next[j-1], v)
			next[j+1].Add(next[j+1], v)
		}
		next[0].Add(next[0], new(big.Rat).SetInt64(a[i]))
		p = next
	}
	out := make([]any, len(p))
	for i, v := range p {
		out[i] = inferenceRat(v)
	}
	return inferenceFinish(ctx, out)
}
func discrete29Combinations(n, k int) [][]int {
	out := [][]int{}
	choice := make([]int, k)
	var visit func(int, int)
	visit = func(i, start int) {
		if i == k {
			out = append(out, append([]int(nil), choice...))
			return
		}
		for j := start; j <= n-(k-i); j++ {
			choice[i] = j
			visit(i+1, j+1)
		}
	}
	visit(0, 0)
	return out
}
func discrete29Smith(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["matrix"], 4)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	m, n := len(a), len(a[0])
	prev := big.NewInt(1)
	out := []any{}
	for k := 1; k <= min(m, n); k++ {
		gcd := new(big.Int)
		rs, cs := discrete29Combinations(m, k), discrete29Combinations(n, k)
		for _, ri := range rs {
			for _, ci := range cs {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				sub := make([][]int64, k)
				for i, r := range ri {
					sub[i] = make([]int64, k)
					for j, c := range ci {
						sub[i][j] = a[r][c]
					}
				}
				piv, det, e := algebraReduce(ctx, algebraRational(sub, nil), k)
				if e != nil {
					return nil, e
				}
				if len(piv) < k {
					continue
				}
				if !det.IsInt() {
					return nil, al.Reject(al.Failed)
				}
				gcd.GCD(nil, nil, gcd, det.Num())
			}
		}
		if gcd.Sign() == 0 {
			break
		}
		q, r := new(big.Int), new(big.Int)
		q.QuoRem(gcd, prev, r)
		if r.Sign() != 0 {
			return nil, al.Reject(al.Failed)
		}
		out = append(out, q.String())
		prev = gcd
	}
	return inferenceFinish(ctx, al.Inputs{"rank": int64(len(out)), "invariant_factors": out})
}
func discrete29Residue(a, p int64) int64 {
	r := a % p
	if r < 0 {
		r += p
	}
	return r
}
func discrete29Prime(ctx context.Context, p int64) (bool, error) {
	if p < 2 {
		return false, nil
	}
	if p == 2 {
		return true, nil
	}
	if p%2 == 0 {
		return false, nil
	}
	for d := int64(3); d*d <= p; d += 2 {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if p%d == 0 {
			return false, nil
		}
	}
	return true, nil
}
func discrete29Modular(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["matrix"], 16)
	if e != nil {
		return nil, e
	}
	b, e := algebraInts(ctx, in["rhs"], 16)
	if e != nil {
		return nil, e
	}
	p, ok := in["prime"].(int64)
	if len(in) != 3 || !ok || p < 2 || len(b) != len(a) {
		return nil, al.Reject(al.Invalid)
	}
	if p > 2147483647 {
		return nil, al.Reject(al.Limit)
	}
	prime, e := discrete29Prime(ctx, p)
	if e != nil {
		return nil, e
	}
	if !prime {
		return nil, al.Reject(al.Invalid)
	}
	m, n := len(a), len(a[0])
	r := make([][]int64, m)
	for i, row := range a {
		r[i] = make([]int64, n+1)
		for j, v := range row {
			r[i][j] = discrete29Residue(v, p)
		}
		r[i][n] = discrete29Residue(b[i], p)
	}
	piv := []int{}
	k := 0
	for j := 0; j < n && k < m; j++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		i := k
		for i < m && r[i][j] == 0 {
			i++
		}
		if i == m {
			continue
		}
		r[i], r[k] = r[k], r[i]
		inverse := new(big.Int).ModInverse(big.NewInt(r[k][j]), big.NewInt(p))
		if inverse == nil {
			return nil, al.Reject(al.Failed)
		}
		inv := inverse.Int64()
		for l := j; l <= n; l++ {
			r[k][l] = discrete29Residue(r[k][l]*inv, p)
		}
		for i := 0; i < m; i++ {
			if i == k || r[i][j] == 0 {
				continue
			}
			coef := r[i][j]
			for l := j; l <= n; l++ {
				r[i][l] = discrete29Residue(r[i][l]-coef*r[k][l], p)
			}
		}
		piv = append(piv, j)
		k++
	}
	isPivot := make([]bool, n)
	for _, j := range piv {
		isPivot[j] = true
	}
	free := []any{}
	for j, v := range isPivot {
		if !v {
			free = append(free, int64(j))
		}
	}
	for i := k; i < m; i++ {
		if r[i][n] != 0 {
			return inferenceFinish(ctx, al.Inputs{"status": "inconsistent", "rank": int64(k), "free_columns": free, "particular": nil, "solution_count": "0"})
		}
	}
	out := make([]any, n)
	for i := range out {
		out[i] = int64(0)
	}
	for i, j := range piv {
		out[j] = r[i][n]
	}
	status := "underdetermined"
	if k == n {
		status = "unique"
	}
	count := new(big.Int).Exp(big.NewInt(p), big.NewInt(int64(n-k)), nil)
	return inferenceFinish(ctx, al.Inputs{"status": status, "rank": int64(k), "free_columns": free, "particular": out, "solution_count": count.String()})
}
func discrete29Difference(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraInts(ctx, in["samples"], 64)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	p := make([]*big.Int, len(a))
	for i, v := range a {
		p[i] = big.NewInt(v)
	}
	table := []any{}
	prev, next := new(big.Int), new(big.Int)
	plus := true
	for len(p) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := make([]any, len(p))
		for i, v := range p {
			row[i] = v.String()
		}
		table = append(table, row)
		next.Add(next, p[len(p)-1])
		if plus {
			prev.Add(prev, p[0])
		} else {
			prev.Sub(prev, p[0])
		}
		plus = !plus
		diff := make([]*big.Int, len(p)-1)
		for i := range diff {
			diff[i] = new(big.Int).Sub(p[i+1], p[i])
		}
		p = diff
	}
	return inferenceFinish(ctx, al.Inputs{"levels": table, "previous": prev.String(), "next": next.String()})
}

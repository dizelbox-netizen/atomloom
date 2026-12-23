package std

import (
	"context"
	"math/big"
	"slices"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactSequenceComputation(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "math.linear_recurrence_mod_int", Version: "1.0.0", Inputs: al.Ports{"initial": al.Array, "coefficients": al.Array, "index": al.Int, "modulus": al.Int}, Output: al.Int, Effect: al.Pure}, Apply: sequenceRecurrence},
		{Descriptor: al.Spec{Name: "math.polynomial_gcd_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array}, Output: al.Array, Effect: al.Pure}, Apply: sequencePolynomialGCD},
		{Descriptor: al.Spec{Name: "sequence.longest_increasing_subsequence_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: sequenceLIS},
		{Descriptor: al.Spec{Name: "sequence.global_alignment_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array, "insert_cost": al.Int, "delete_cost": al.Int, "substitute_cost": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: sequenceAlignment},
		{Descriptor: al.Spec{Name: "optimization.balanced_partition_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: sequenceBalance},
		{Descriptor: al.Spec{Name: "sequence.minimum_cyclic_rotation_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: sequenceRotation},
	} {
		if e := r.Register(spec); e != nil {
			return e
		}
	}
	return nil
}
func sequenceExactInts(ctx context.Context, raw any, cap int, empty bool) ([]int64, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := raw.([]any)
	if !ok || (!empty && len(a) == 0) {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	x := make([]int64, len(a))
	for i, v := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, ok := v.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		x[i] = n
	}
	return x, nil
}
func sequenceExactFinish(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func sequenceExactRatio(v *big.Rat) al.Inputs {
	return al.Inputs{"numerator": v.Num().String(), "denominator": v.Denom().String()}
}
func sequenceRecurrence(ctx context.Context, in al.Inputs) (any, error) {
	a, e := sequenceExactInts(ctx, in["initial"], 16, false)
	if e != nil {
		return nil, e
	}
	c, e := sequenceExactInts(ctx, in["coefficients"], 16, false)
	if e != nil {
		return nil, e
	}
	index, iok := in["index"].(int64)
	mod, mok := in["modulus"].(int64)
	if len(in) != 4 || !iok || !mok || index < 0 || mod <= 0 || len(c) != len(a) {
		return nil, al.Reject(al.Invalid)
	}
	k := len(a)
	m := big.NewInt(mod)
	norm := func(v int64) *big.Int { return new(big.Int).Mod(big.NewInt(v), m) }
	if index < int64(k) {
		return sequenceExactFinish(ctx, norm(a[index]).Int64())
	}
	coefficients := make([]*big.Int, k)
	for i, v := range c {
		coefficients[i] = norm(v)
	}
	zero := func(n int) []*big.Int {
		x := make([]*big.Int, n)
		for i := range x {
			x[i] = new(big.Int)
		}
		return x
	}
	mul := func(x, y []*big.Int) ([]*big.Int, error) {
		p := zero(2*k - 1)
		for i, v := range x {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			for j, w := range y {
				p[i+j].Add(p[i+j], new(big.Int).Mul(v, w))
				p[i+j].Mod(p[i+j], m)
			}
		}
		for d := len(p) - 1; d >= k; d-- {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			for j, v := range coefficients {
				p[d-j-1].Add(p[d-j-1], new(big.Int).Mul(p[d], v))
				p[d-j-1].Mod(p[d-j-1], m)
			}
		}
		return p[:k], nil
	}
	result, base := zero(k), zero(k)
	result[0] = norm(1)
	if k == 1 {
		base[0] = coefficients[0]
	} else {
		base[1] = norm(1)
	}
	for n := index; n > 0; n >>= 1 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if n&1 != 0 {
			result, e = mul(result, base)
			if e != nil {
				return nil, e
			}
		}
		if n > 1 {
			base, e = mul(base, base)
			if e != nil {
				return nil, e
			}
		}
	}
	sum := new(big.Int)
	for i, v := range result {
		sum.Add(sum, new(big.Int).Mul(v, norm(a[i])))
		sum.Mod(sum, m)
	}
	return sequenceExactFinish(ctx, sum.Int64())
}
func sequencePolynomialGCD(ctx context.Context, in al.Inputs) (any, error) {
	x, e := sequenceExactInts(ctx, in["left"], 32, false)
	if e != nil {
		return nil, e
	}
	y, e := sequenceExactInts(ctx, in["right"], 32, false)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	trim := func(p []*big.Rat) []*big.Rat {
		for len(p) > 0 && p[len(p)-1].Sign() == 0 {
			p = p[:len(p)-1]
		}
		return p
	}
	convert := func(x []int64) []*big.Rat {
		r := make([]*big.Rat, len(x))
		for i, v := range x {
			r[i] = new(big.Rat).SetInt64(v)
		}
		return trim(r)
	}
	monic := func(p []*big.Rat) []*big.Rat {
		if len(p) == 0 {
			return p
		}
		lead := new(big.Rat).Set(p[len(p)-1])
		for _, v := range p {
			v.Quo(v, lead)
		}
		return p
	}
	a, b := monic(convert(x)), monic(convert(y))
	if len(a) == 0 && len(b) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	for len(b) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := a
		for len(r) >= len(b) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			k := len(r) - len(b)
			factor := new(big.Rat).Set(r[len(r)-1])
			for j, v := range b {
				r[k+j].Sub(r[k+j], new(big.Rat).Mul(factor, v))
			}
			r = trim(r)
		}
		a, b = b, monic(r)
	}
	out := make([]any, len(a))
	for i, v := range a {
		out[i] = sequenceExactRatio(v)
	}
	return sequenceExactFinish(ctx, out)
}
func sequenceLIS(ctx context.Context, in al.Inputs) (any, error) {
	x, e := sequenceExactInts(ctx, in["samples"], 4096, true)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	tails := []int{}
	prev := make([]int, len(x))
	for i, v := range x {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		j := sort.Search(len(tails), func(j int) bool { return x[tails[j]] >= v })
		prev[i] = -1
		if j > 0 {
			prev[i] = tails[j-1]
		}
		if j == len(tails) {
			tails = append(tails, i)
		} else if v < x[tails[j]] {
			tails[j] = i
		}
	}
	ord := []any{}
	if len(tails) > 0 {
		for i := tails[len(tails)-1]; i >= 0; i = prev[i] {
			ord = append(ord, int64(i))
		}
		slices.Reverse(ord)
	}
	return sequenceExactFinish(ctx, al.Inputs{"length": int64(len(ord)), "ordinals": ord})
}
func sequenceAlignment(ctx context.Context, in al.Inputs) (any, error) {
	a, e := sequenceExactInts(ctx, in["left"], 256, true)
	if e != nil {
		return nil, e
	}
	b, e := sequenceExactInts(ctx, in["right"], 256, true)
	if e != nil {
		return nil, e
	}
	ins, iok := in["insert_cost"].(int64)
	del, dok := in["delete_cost"].(int64)
	sub, sok := in["substitute_cost"].(int64)
	if len(in) != 5 || !iok || !dok || !sok || ins < 0 || del < 0 || sub < 0 {
		return nil, al.Reject(al.Invalid)
	}
	n, m := len(a), len(b)
	dp := make([][]big.Int, n+1)
	move := make([][]byte, n+1)
	for i := range dp {
		dp[i] = make([]big.Int, m+1)
		move[i] = make([]byte, m+1)
	}
	for i := 1; i <= n; i++ {
		dp[i][0].Add(&dp[i-1][0], big.NewInt(del))
		move[i][0] = 'd'
	}
	for j := 1; j <= m; j++ {
		dp[0][j].Add(&dp[0][j-1], big.NewInt(ins))
		move[0][j] = 'i'
	}
	for i := 1; i <= n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := 1; j <= m; j++ {
			cost := sub
			if a[i-1] == b[j-1] {
				cost = 0
			}
			dp[i][j].Add(&dp[i-1][j-1], big.NewInt(cost))
			move[i][j] = 'm'
			d := new(big.Int).Add(&dp[i-1][j], big.NewInt(del))
			if d.Cmp(&dp[i][j]) < 0 {
				dp[i][j].Set(d)
				move[i][j] = 'd'
			}
			t := new(big.Int).Add(&dp[i][j-1], big.NewInt(ins))
			if t.Cmp(&dp[i][j]) < 0 {
				dp[i][j].Set(t)
				move[i][j] = 'i'
			}
		}
	}
	out := []any{}
	for i, j := n, m; i > 0 || j > 0; {
		switch move[i][j] {
		case 'm':
			kind := "match"
			if a[i-1] != b[j-1] {
				kind = "substitute"
			}
			out = append(out, al.Inputs{"kind": kind, "left_ordinal": int64(i - 1), "right_ordinal": int64(j - 1)})
			i--
			j--
		case 'd':
			out = append(out, al.Inputs{"kind": "delete", "left_ordinal": int64(i - 1), "right_ordinal": nil})
			i--
		case 'i':
			out = append(out, al.Inputs{"kind": "insert", "left_ordinal": nil, "right_ordinal": int64(j - 1)})
			j--
		default:
			return nil, al.Reject(al.Failed)
		}
	}
	slices.Reverse(out)
	return sequenceExactFinish(ctx, al.Inputs{"total_cost": dp[n][m].String(), "alignment": out})
}

type sequenceSubset struct {
	sum  *big.Int
	mask uint64
}

func sequenceBalance(ctx context.Context, in al.Inputs) (any, error) {
	x, e := sequenceExactInts(ctx, in["samples"], 24, false)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	total := new(big.Int)
	for _, v := range x {
		if v < 0 {
			return nil, al.Reject(al.Invalid)
		}
		total.Add(total, big.NewInt(v))
	}
	enum := func(a []int64) ([]sequenceSubset, error) {
		out := make([]sequenceSubset, 1<<len(a))
		out[0] = sequenceSubset{new(big.Int), 0}
		for i, v := range a {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			size := 1 << i
			for j := 0; j < size; j++ {
				out[size+j] = sequenceSubset{new(big.Int).Add(out[j].sum, big.NewInt(v)), uint64(size + j)}
			}
		}
		return out, nil
	}
	split := len(x) / 2
	left, e := enum(x[:split])
	if e != nil {
		return nil, e
	}
	right, e := enum(x[split:])
	if e != nil {
		return nil, e
	}
	sort.Slice(right, func(i, j int) bool {
		c := right[i].sum.Cmp(right[j].sum)
		if c != 0 {
			return c < 0
		}
		return right[i].mask < right[j].mask
	})
	unique := right[:0]
	for _, v := range right {
		if len(unique) == 0 || unique[len(unique)-1].sum.Cmp(v.sum) != 0 {
			unique = append(unique, v)
		}
	}
	right = unique
	var best, bestSum *big.Int
	var bestMask uint64
	for _, a := range left {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		j := sort.Search(len(right), func(i int) bool { return new(big.Int).Lsh(new(big.Int).Add(a.sum, right[i].sum), 1).Cmp(total) >= 0 })
		for _, k := range []int{j - 1, j} {
			if k < 0 || k >= len(right) {
				continue
			}
			sum := new(big.Int).Add(a.sum, right[k].sum)
			diff := new(big.Int).Sub(new(big.Int).Lsh(new(big.Int).Set(sum), 1), total)
			diff.Abs(diff)
			mask := a.mask | (right[k].mask << uint(split))
			if best == nil || diff.Cmp(best) < 0 || diff.Cmp(best) == 0 && mask < bestMask {
				best, bestSum, bestMask = diff, sum, mask
			}
		}
	}
	a, b := []any{}, []any{}
	for i := range x {
		if bestMask&(uint64(1)<<uint(i)) != 0 {
			a = append(a, int64(i))
		} else {
			b = append(b, int64(i))
		}
	}
	return sequenceExactFinish(ctx, al.Inputs{"difference": best.String(), "left_sum": bestSum.String(), "right_sum": new(big.Int).Sub(total, bestSum).String(), "left_ordinals": a, "right_ordinals": b})
}
func sequenceRotation(ctx context.Context, in al.Inputs) (any, error) {
	x, e := sequenceExactInts(ctx, in["samples"], 2048, false)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	n, best := len(x), 0
	for i := 1; i < n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := 0; j < n; j++ {
			a, b := x[(i+j)%n], x[(best+j)%n]
			if a < b {
				best = i
				break
			}
			if a > b {
				break
			}
		}
	}
	out := make([]any, n)
	for i := range out {
		out[i] = x[(best+i)%n]
	}
	return sequenceExactFinish(ctx, al.Inputs{"start_ordinal": int64(best), "rotation": out})
}

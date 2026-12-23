package std

import (
	"context"
	"math/big"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactComputationExtended(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "math.convolve_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array}, Output: al.Array, Effect: al.Pure}, Apply: continuedConvolution},
		{Descriptor: al.Spec{Name: "math.polynomial_divmod_int", Version: "1.0.0", Inputs: al.Ports{"dividend": al.Array, "divisor": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: continuedPolynomialDivide},
		{Descriptor: al.Spec{Name: "math.matrix_inverse_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: continuedInverse},
		{Descriptor: al.Spec{Name: "math.extended_gcd_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Int, "right": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: continuedGCD},
		{Descriptor: al.Spec{Name: "optimization.minimum_coin_change_int", Version: "1.0.0", Inputs: al.Ports{"denominations": al.Array, "target": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: continuedCoins},
		{Descriptor: al.Spec{Name: "optimization.minimax_contiguous_partition_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "partition_count": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: continuedPartition},
	} {
		if e := r.Register(spec); e != nil {
			return e
		}
	}
	return nil
}
func continuedArray(ctx context.Context, raw any, cap int) ([]any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := raw.([]any)
	if !ok || len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func continuedInts(ctx context.Context, raw any, cap int) ([]int64, error) {
	a, e := continuedArray(ctx, raw, cap)
	if e != nil {
		return nil, e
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
func continuedFinish(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func continuedRatio(v *big.Rat) al.Inputs {
	return al.Inputs{"numerator": v.Num().String(), "denominator": v.Denom().String()}
}
func continuedConvolution(ctx context.Context, in al.Inputs) (any, error) {
	a, e := continuedInts(ctx, in["left"], 512)
	if e != nil {
		return nil, e
	}
	b, e := continuedInts(ctx, in["right"], 512)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	c := make([]big.Int, len(a)+len(b)-1)
	for i, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j, y := range b {
			c[i+j].Add(&c[i+j], new(big.Int).Mul(big.NewInt(x), big.NewInt(y)))
		}
	}
	out := make([]any, len(c))
	for i := range c {
		out[i] = c[i].String()
	}
	return continuedFinish(ctx, out)
}
func continuedPolynomialDivide(ctx context.Context, in al.Inputs) (any, error) {
	a, e := continuedInts(ctx, in["dividend"], 64)
	if e != nil {
		return nil, e
	}
	b, e := continuedInts(ctx, in["divisor"], 64)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	trim := func(x []int64) []int64 {
		for len(x) > 1 && x[len(x)-1] == 0 {
			x = x[:len(x)-1]
		}
		return x
	}
	a, b = trim(a), trim(b)
	if len(b) == 1 && b[0] == 0 {
		return nil, al.Reject(al.Invalid)
	}
	rem := make([]*big.Rat, len(a))
	for i, v := range a {
		rem[i] = new(big.Rat).SetInt64(v)
	}
	q := make([]*big.Rat, max(1, len(a)-len(b)+1))
	for i := range q {
		q[i] = new(big.Rat)
	}
	for k := len(a) - len(b); k >= 0; k-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		q[k].Quo(rem[k+len(b)-1], new(big.Rat).SetInt64(b[len(b)-1]))
		for j, v := range b {
			rem[k+j].Sub(rem[k+j], new(big.Rat).Mul(q[k], new(big.Rat).SetInt64(v)))
		}
	}
	encode := func(x []*big.Rat) []any {
		for len(x) > 1 && x[len(x)-1].Sign() == 0 {
			x = x[:len(x)-1]
		}
		out := make([]any, len(x))
		for i, v := range x {
			out[i] = continuedRatio(v)
		}
		return out
	}
	return continuedFinish(ctx, al.Inputs{"quotient": encode(q), "remainder": encode(rem)})
}
func continuedInverse(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := continuedArray(ctx, in["matrix"], 16)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	n := len(raw)
	a := make([][]*big.Rat, n)
	for i, row := range raw {
		x, e := continuedInts(ctx, row, 16)
		if e != nil {
			return nil, e
		}
		if len(x) != n {
			return nil, al.Reject(al.Invalid)
		}
		a[i] = make([]*big.Rat, 2*n)
		for j := 0; j < 2*n; j++ {
			a[i][j] = new(big.Rat)
			if j < n {
				a[i][j].SetInt64(x[j])
			} else if j-n == i {
				a[i][j].SetInt64(1)
			}
		}
	}
	for c := 0; c < n; c++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := c
		for p < n && a[p][c].Sign() == 0 {
			p++
		}
		if p == n {
			return continuedFinish(ctx, al.Inputs{"invertible": false, "inverse": nil})
		}
		a[c], a[p] = a[p], a[c]
		pivot := new(big.Rat).Set(a[c][c])
		for j := 0; j < 2*n; j++ {
			a[c][j].Quo(a[c][j], pivot)
		}
		for i := 0; i < n; i++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if i == c || a[i][c].Sign() == 0 {
				continue
			}
			v := new(big.Rat).Set(a[i][c])
			for j := 0; j < 2*n; j++ {
				a[i][j].Sub(a[i][j], new(big.Rat).Mul(v, a[c][j]))
			}
		}
	}
	out := make([]any, n)
	for i := range a {
		row := make([]any, n)
		for j := range row {
			row[j] = continuedRatio(a[i][j+n])
		}
		out[i] = row
	}
	return continuedFinish(ctx, al.Inputs{"invertible": true, "inverse": out})
}
func continuedGCD(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, aok := in["left"].(int64)
	b, bok := in["right"].(int64)
	if len(in) != 2 || !aok || !bok {
		return nil, al.Reject(al.Invalid)
	}
	x, y := new(big.Int), new(big.Int)
	g := new(big.Int)
	if a != 0 || b != 0 {
		g.GCD(x, y, big.NewInt(a), big.NewInt(b))
	}
	return continuedFinish(ctx, al.Inputs{"gcd": g.String(), "left_coefficient": x.String(), "right_coefficient": y.String()})
}
func continuedCoins(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := continuedInts(ctx, in["denominations"], 64)
	if e != nil {
		return nil, e
	}
	target, ok := in["target"].(int64)
	if len(in) != 2 || !ok || target < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if target > 65536 {
		return nil, al.Reject(al.Limit)
	}
	type coin struct {
		value   int64
		ordinal int
	}
	coins := make([]coin, len(raw))
	seen := map[int64]bool{}
	for i, v := range raw {
		if v <= 0 || seen[v] {
			return nil, al.Reject(al.Invalid)
		}
		seen[v] = true
		coins[i] = coin{v, i}
	}
	slices.SortFunc(coins, func(a, b coin) int {
		if a.value < b.value {
			return -1
		}
		if a.value > b.value {
			return 1
		}
		return 0
	})
	n := int(target)
	dp := make([]int, n+1)
	pick := make([]int, n+1)
	for i := 1; i <= n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		dp[i] = n + 1
		pick[i] = -1
		for j, c := range coins {
			if c.value > int64(i) {
				break
			}
			prev := i - int(c.value)
			if dp[prev]+1 < dp[i] {
				dp[i] = dp[prev] + 1
				pick[i] = j
			}
		}
	}
	out := al.Inputs{"feasible": dp[n] <= n, "minimum_count": nil, "selection": []any{}}
	if dp[n] <= n {
		counts := make([]int64, len(raw))
		for i := n; i > 0; {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			c := coins[pick[i]]
			counts[c.ordinal]++
			i -= int(c.value)
		}
		selection := []any{}
		for i, c := range counts {
			if c > 0 {
				selection = append(selection, al.Inputs{"ordinal": int64(i), "count": c})
			}
		}
		out["minimum_count"] = int64(dp[n])
		out["selection"] = selection
	}
	return continuedFinish(ctx, out)
}
func continuedPartition(ctx context.Context, in al.Inputs) (any, error) {
	x, e := continuedInts(ctx, in["samples"], 4096)
	if e != nil {
		return nil, e
	}
	k, ok := in["partition_count"].(int64)
	if len(in) != 2 || !ok || k < 1 || k > int64(len(x)) {
		return nil, al.Reject(al.Invalid)
	}
	lo, hi := new(big.Int), new(big.Int)
	for _, v := range x {
		if v < 0 {
			return nil, al.Reject(al.Invalid)
		}
		z := big.NewInt(v)
		if z.Cmp(lo) > 0 {
			lo.Set(z)
		}
		hi.Add(hi, z)
	}
	feasible := func(capacity *big.Int) (bool, error) {
		parts := int64(1)
		sum := new(big.Int)
		for _, v := range x {
			if ctx.Err() != nil {
				return false, al.Reject(al.Canceled)
			}
			z := big.NewInt(v)
			sum.Add(sum, z)
			if sum.Cmp(capacity) > 0 {
				parts++
				sum.Set(z)
				if parts > k {
					return false, nil
				}
			}
		}
		return true, nil
	}
	for lo.Cmp(hi) < 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		mid := new(big.Int).Rsh(new(big.Int).Add(lo, hi), 1)
		ok, e := feasible(mid)
		if e != nil {
			return nil, e
		}
		if ok {
			hi.Set(mid)
		} else {
			lo.Add(mid, big.NewInt(1))
		}
	}
	// Greedily take the longest suffix within the optimum, leaving one item per earlier group.
	parts := []any{}
	end := len(x)
	for left := int(k); left > 0; left-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		start := end
		sum := new(big.Int)
		for start > left-1 {
			candidate := new(big.Int).Add(sum, big.NewInt(x[start-1]))
			if candidate.Cmp(lo) > 0 {
				break
			}
			sum.Set(candidate)
			start--
		}
		if start == end {
			return nil, al.Reject(al.Failed)
		}
		parts = append(parts, al.Inputs{"start": int64(start), "end": int64(end), "sum": sum.String()})
		end = start
	}
	if end != 0 {
		return nil, al.Reject(al.Failed)
	}
	slices.Reverse(parts)
	return continuedFinish(ctx, al.Inputs{"minimum_max_sum": lo.String(), "partitions": parts})
}

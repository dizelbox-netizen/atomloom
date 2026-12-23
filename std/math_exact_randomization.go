package std

import (
	"context"
	"math/big"
	"math/bits"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactRandomizationOptimization(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.mann_whitney_exact_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: rand16MannWhitney},
		{Descriptor: al.Spec{Name: "metrics.ks_two_sample_exact_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: rand16KS},
		{Descriptor: al.Spec{Name: "metrics.permutation_mean_difference_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: rand16Mean},
		{Descriptor: al.Spec{Name: "metrics.binary_runs_test_exact_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: rand16Runs},
		{Descriptor: al.Spec{Name: "optimization.minimum_cost_assignment_int", Version: "1.0.0", Inputs: al.Ports{"costs": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: rand16Assignment},
		{Descriptor: al.Spec{Name: "optimization.maximum_weight_independent_path_int", Version: "1.0.0", Inputs: al.Ports{"weights": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: rand16Independent},
	} {
		if err := r.Register(spec); err != nil {
			return err
		}
	}
	return nil
}
func rand16Pool(ctx context.Context, in al.Inputs) ([]int64, int, error) {
	a, e := algebraInts(ctx, in["left"], 18)
	if e != nil {
		return nil, 0, e
	}
	b, e := algebraInts(ctx, in["right"], 18)
	if e != nil {
		return nil, 0, e
	}
	if len(in) != 2 {
		return nil, 0, al.Reject(al.Invalid)
	}
	if len(a)+len(b) > 18 {
		return nil, 0, al.Reject(al.Limit)
	}
	return append(a, b...), len(a), nil
}

// Exhaustively enumerate each labeling once, treating equal values as distinct ordinal observations.
func rand16Labelings(ctx context.Context, n, k int, extreme func(uint32) bool) (int64, int64, error) {
	var total, tail int64
	// Gosper combination successor, all masks with exactly k bits; k>=1, k<n<=18.
	limit := uint32(1) << n
	for mask := (uint32(1) << k) - 1; mask < limit; {
		if ctx.Err() != nil {
			return 0, 0, al.Reject(al.Canceled)
		}
		total++
		if extreme(mask) {
			tail++
		}
		low := mask & (-mask)
		r := mask + low
		mask = (((r ^ mask) >> 2) / low) | r
	}
	return tail, total, nil
}
func rand16Abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
func rand16Order(p []int64) []int {
	ix := make([]int, len(p))
	for i := range ix {
		ix[i] = i
	}
	sort.SliceStable(ix, func(i, j int) bool { return p[ix[i]] < p[ix[j]] })
	return ix
}
func rand16MannWhitney(ctx context.Context, in al.Inputs) (any, error) {
	p, k, e := rand16Pool(ctx, in)
	if e != nil {
		return nil, e
	}
	n, m := len(p), len(p)-k
	ix := rand16Order(p)
	rank2 := make([]int64, n)
	for i := 0; i < n; {
		j := i + 1
		for j < n && p[ix[j]] == p[ix[i]] {
			j++
		}
		// average of one-based i+1 through j; double it exactly.
		for t := i; t < j; t++ {
			rank2[ix[t]] = int64(i + 1 + j)
		}
		i = j
	}
	twiceU := func(mask uint32) int64 {
		var s int64
		for i, v := range rank2 {
			if mask&(1<<i) != 0 {
				s += v
			}
		}
		return s - int64(k*(k+1))
	}
	obs := twiceU((1 << k) - 1)
	center := int64(k * m)
	distance := rand16Abs(obs - center)
	tail, total, e := rand16Labelings(ctx, n, k, func(mask uint32) bool { return rand16Abs(twiceU(mask)-center) >= distance })
	if e != nil {
		return nil, e
	}
	return inferenceFinish(ctx, al.Inputs{"u_left": inferenceRat(big.NewRat(obs, 2)), "extreme_labelings": tail, "labelings": total, "p_value": inferenceRat(big.NewRat(tail, total))})
}
func rand16KS(ctx context.Context, in al.Inputs) (any, error) {
	p, k, e := rand16Pool(ctx, in)
	if e != nil {
		return nil, e
	}
	n, m := len(p), len(p)-k
	ix := rand16Order(p)
	groups := []uint32{}
	for i := 0; i < n; {
		j := i + 1
		mask := uint32(1) << ix[i]
		for j < n && p[ix[j]] == p[ix[i]] {
			mask |= uint32(1) << ix[j]
			j++
		}
		groups = append(groups, mask)
		i = j
	}
	scaled := func(mask uint32) int64 {
		a, b := 0, 0
		var largest int64
		for _, g := range groups {
			u := bits.OnesCount32(mask & g)
			a += u
			b += bits.OnesCount32(g) - u
			largest = max(largest, rand16Abs(int64(a*m-b*k)))
		}
		return largest
	}
	obs := scaled((1 << k) - 1)
	tail, total, e := rand16Labelings(ctx, n, k, func(mask uint32) bool { return scaled(mask) >= obs })
	if e != nil {
		return nil, e
	}
	return inferenceFinish(ctx, al.Inputs{"distance": inferenceRat(big.NewRat(obs, int64(k*m))), "extreme_labelings": tail, "labelings": total, "p_value": inferenceRat(big.NewRat(tail, total))})
}
func rand16Mean(ctx context.Context, in al.Inputs) (any, error) {
	p, k, e := rand16Pool(ctx, in)
	if e != nil {
		return nil, e
	}
	n, m := len(p), len(p)-k
	values := make([]*big.Int, n)
	all := new(big.Int)
	for i, v := range p {
		values[i] = big.NewInt(v)
		all.Add(all, values[i])
	}
	kn, nn := big.NewInt(int64(k)), big.NewInt(int64(n))
	allK := new(big.Int).Mul(all, kn)
	differenceNumerator := func(mask uint32) *big.Int {
		sum := new(big.Int)
		for i, v := range values {
			if mask&(1<<i) != 0 {
				sum.Add(sum, v)
			}
		}
		return sum.Sub(sum.Mul(sum, nn), allK)
	}
	obs := differenceNumerator((1 << k) - 1)
	d := new(big.Int).Abs(obs)
	tail, total, e := rand16Labelings(ctx, n, k, func(mask uint32) bool {
		v := differenceNumerator(mask)
		return v.Abs(v).Cmp(d) >= 0
	})
	if e != nil {
		return nil, e
	}
	return inferenceFinish(ctx, al.Inputs{"mean_difference": inferenceRatio(obs, big.NewInt(int64(k*m))), "extreme_labelings": tail, "labelings": total, "p_value": inferenceRat(big.NewRat(tail, total))})
}
func rand16Binomial(n, k int64) *big.Int {
	if n < 0 || k < 0 || k > n {
		return new(big.Int)
	}
	return new(big.Int).Binomial(n, k)
}
func rand16Runs(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraInts(ctx, in["samples"], 128)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	var zeros, ones int64
	observed := int64(1)
	for i, v := range a {
		if v == 0 {
			zeros++
		} else if v == 1 {
			ones++
		} else {
			return nil, al.Reject(al.Invalid)
		}
		if i > 0 && v != a[i-1] {
			observed++
		}
	}
	if zeros == 0 || ones == 0 {
		return inferenceFinish(ctx, al.Inputs{"runs": observed, "zeros": zeros, "ones": ones, "extreme_labelings": "1", "labelings": "1", "p_value": inferenceRat(big.NewRat(1, 1))})
	}
	counts := make([]*big.Int, len(a)+1)
	for r := int64(1); r <= int64(len(a)); r++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k := r / 2
		if r%2 == 0 {
			counts[r] = new(big.Int).Mul(rand16Binomial(zeros-1, k-1), rand16Binomial(ones-1, k-1))
			counts[r].Lsh(counts[r], 1)
		} else {
			x := new(big.Int).Mul(rand16Binomial(zeros-1, k), rand16Binomial(ones-1, k-1))
			y := new(big.Int).Mul(rand16Binomial(zeros-1, k-1), rand16Binomial(ones-1, k))
			counts[r] = x.Add(x, y)
		}
	}
	tail := new(big.Int)
	for r := 1; r < len(counts); r++ {
		if counts[r].Cmp(counts[observed]) <= 0 {
			tail.Add(tail, counts[r])
		}
	}
	total := rand16Binomial(int64(len(a)), ones)
	return inferenceFinish(ctx, al.Inputs{"runs": observed, "zeros": zeros, "ones": ones, "extreme_labelings": tail.String(), "labelings": total.String(), "p_value": inferenceRatio(tail, total)})
}
func rand16Assignment(ctx context.Context, in al.Inputs) (any, error) {
	matrix, e := algebraMatrix(ctx, in["costs"], 14)
	if e != nil {
		return nil, e
	}
	n := len(matrix)
	if len(in) != 1 || len(matrix[0]) != n {
		return nil, al.Reject(al.Invalid)
	}
	size := 1 << n
	dp := make([]*big.Int, size)
	choice := make([]int, size)
	dp[size-1] = new(big.Int)
	for mask := size - 2; mask >= 0; mask-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := bits.OnesCount(uint(mask))
		for col, cost := range matrix[row] {
			if mask&(1<<col) != 0 {
				continue
			}
			next := mask | (1 << col)
			candidate := new(big.Int).Add(dp[next], big.NewInt(cost))
			if dp[mask] == nil || candidate.Cmp(dp[mask]) < 0 {
				dp[mask] = candidate
				choice[mask] = col
			}
		}
	}
	cols := make([]any, n)
	mask := 0
	for i := range cols {
		col := choice[mask]
		cols[i] = int64(col)
		mask |= 1 << col
	}
	return inferenceFinish(ctx, al.Inputs{"cost": dp[0].String(), "columns": cols})
}
func rand16Independent(ctx context.Context, in al.Inputs) (any, error) {
	w, e := algebraInts(ctx, in["weights"], 4096)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	n := len(w)
	dp := make([]*big.Int, n+2)
	take := make([]bool, n)
	dp[n], dp[n+1] = new(big.Int), new(big.Int)
	for i := n - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		cand := new(big.Int).Add(big.NewInt(w[i]), dp[i+2])
		if cand.Cmp(dp[i+1]) > 0 {
			dp[i] = cand
			take[i] = true
		} else {
			dp[i] = dp[i+1]
		}
	}
	ordinals := []any{}
	for i := 0; i < n; {
		if take[i] {
			ordinals = append(ordinals, int64(i))
			i += 2
		} else {
			i++
		}
	}
	return inferenceFinish(ctx, al.Inputs{"weight": dp[0].String(), "ordinals": ordinals})
}

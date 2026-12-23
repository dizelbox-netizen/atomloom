package std

import (
	"context"
	"math/big"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactSignalSegmentation(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "math.walsh_hadamard_transform_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array}, Output: al.Array, Effect: al.Pure}, Apply: signal21Walsh},
		{Descriptor: al.Spec{Name: "metrics.haar_multiscale_energy_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: signal21Haar},
		{Descriptor: al.Spec{Name: "metrics.overlapping_allan_variance_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "block_size": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: signal21Allan},
		{Descriptor: al.Spec{Name: "metrics.sample_template_match_counts_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "template_size": al.Int, "tolerance": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: signal21Templates},
		{Descriptor: al.Spec{Name: "metrics.ordinal_pattern_distribution_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "window": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: signal21Ordinal},
		{Descriptor: al.Spec{Name: "optimization.segment_least_absolute_deviation_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "segment_count": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: signal21L1},
	} {
		if err := r.Register(spec); err != nil {
			return err
		}
	}
	return nil
}
func signal21Dyadic(ctx context.Context, in al.Inputs) ([]int64, error) {
	a, e := algebraInts(ctx, in["samples"], 4096)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(a)&(len(a)-1) != 0 {
		return nil, al.Reject(al.Invalid)
	}
	return a, nil
}
func signal21Walsh(ctx context.Context, in al.Inputs) (any, error) {
	a, e := signal21Dyadic(ctx, in)
	if e != nil {
		return nil, e
	}
	z := make([]*big.Int, len(a))
	for i, v := range a {
		z[i] = big.NewInt(v)
	}
	for d := 1; d < len(z); d *= 2 {
		for start := 0; start < len(z); start += 2 * d {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			for j := 0; j < d; j++ {
				x, y := z[start+j], z[start+j+d]
				z[start+j] = new(big.Int).Add(x, y)
				z[start+j+d] = new(big.Int).Sub(x, y)
			}
		}
	}
	out := make([]any, len(z))
	for i, v := range z {
		out[i] = v.String()
	}
	return inferenceFinish(ctx, out)
}
func signal21Haar(ctx context.Context, in al.Inputs) (any, error) {
	a, e := signal21Dyadic(ctx, in)
	if e != nil {
		return nil, e
	}
	z := make([]*big.Int, len(a))
	total := new(big.Int)
	for i, v := range a {
		z[i] = big.NewInt(v)
		total.Add(total, new(big.Int).Mul(z[i], z[i]))
	}
	levels := []any{}
	for size := int64(2); len(z) > 1; size *= 2 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := make([]*big.Int, len(z)/2)
		sum := new(big.Int)
		for j := range next {
			d := new(big.Int).Sub(z[2*j], z[2*j+1])
			sum.Add(sum, d.Mul(d, d))
			next[j] = new(big.Int).Add(z[2*j], z[2*j+1])
		}
		levels = append(levels, al.Inputs{"block_size": size, "energy": inferenceRatio(sum, big.NewInt(size))})
		z = next
	}
	return inferenceFinish(ctx, al.Inputs{"total_energy": total.String(), "dc_energy": inferenceRatio(new(big.Int).Mul(z[0], z[0]), big.NewInt(int64(len(a)))), "levels": levels})
}
func signal21Allan(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraInts(ctx, in["samples"], 4096)
	if e != nil {
		return nil, e
	}
	m, ok := in["block_size"].(int64)
	if len(in) != 2 || !ok || m < 1 || m > int64(len(a)/2) {
		return nil, al.Reject(al.Invalid)
	}
	prefix := make([]*big.Int, len(a)+1)
	prefix[0] = new(big.Int)
	for j, x := range a {
		prefix[j+1] = new(big.Int).Add(prefix[j], big.NewInt(x))
	}
	count := len(a) - 2*int(m) + 1
	sum := new(big.Int)
	for j := 0; j < count; j++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		left := new(big.Int).Sub(prefix[j+int(m)], prefix[j])
		right := new(big.Int).Sub(prefix[j+2*int(m)], prefix[j+int(m)])
		d := right.Sub(right, left)
		sum.Add(sum, d.Mul(d, d))
	}
	denom := big.NewInt(2 * m * m * int64(count))
	return inferenceFinish(ctx, al.Inputs{"pair_count": int64(count), "variance": inferenceRatio(sum, denom)})
}
func signal21Magnitude(a, b int64) uint64 {
	if a >= b {
		return uint64(a) - uint64(b)
	}
	return uint64(b) - uint64(a)
}
func signal21Templates(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraInts(ctx, in["samples"], 1024)
	if e != nil {
		return nil, e
	}
	m, mok := in["template_size"].(int64)
	tol, tok := in["tolerance"].(int64)
	if len(in) != 3 || !mok || !tok || tol < 0 || m < 1 || m >= int64(len(a)) {
		return nil, al.Reject(al.Invalid)
	}
	if m > 32 {
		return nil, al.Reject(al.Limit)
	}
	starts := len(a) - int(m)
	var short, long int64
	for i := 0; i < starts; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := i + 1; j < starts; j++ {
			matched := true
			for k := 0; k < int(m); k++ {
				if signal21Magnitude(a[i+k], a[j+k]) > uint64(tol) {
					matched = false
					break
				}
			}
			if matched {
				short++
				if signal21Magnitude(a[i+int(m)], a[j+int(m)]) <= uint64(tol) {
					long++
				}
			}
		}
	}
	var ratio any
	if short > 0 {
		ratio = inferenceRat(big.NewRat(long, short))
	}
	return inferenceFinish(ctx, al.Inputs{"candidate_pairs": int64(starts * (starts - 1) / 2), "template_matches": short, "extended_matches": long, "conditional_fraction": ratio})
}
func signal21Ordinal(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraInts(ctx, in["samples"], 4096)
	if e != nil {
		return nil, e
	}
	w, ok := in["window"].(int64)
	if len(in) != 2 || !ok || w < 2 || w > int64(len(a)) {
		return nil, al.Reject(al.Invalid)
	}
	if w > 8 {
		return nil, al.Reject(al.Limit)
	}
	count := len(a) - int(w) + 1
	freq := map[string]int64{}
	idx := make([]int, int(w))
	for j := 0; j < count; j++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for k := range idx {
			idx[k] = k
		}
		sort.SliceStable(idx, func(i, k int) bool { return a[j+idx[i]] < a[j+idx[k]] })
		key := make([]byte, len(idx))
		for k, v := range idx {
			key[k] = byte(v)
		}
		freq[string(key)]++
	}
	keys := make([]string, 0, len(freq))
	for k := range freq {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]any, len(keys))
	for i, key := range keys {
		p := make([]any, len(key))
		for j, v := range []byte(key) {
			p[j] = int64(v)
		}
		out[i] = al.Inputs{"pattern": p, "count": freq[key], "fraction": inferenceRat(big.NewRat(freq[key], int64(count)))}
	}
	return inferenceFinish(ctx, out)
}

type signal21Segment struct {
	median int64
	cost   *big.Int
}

func signal21L1(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraInts(ctx, in["samples"], 64)
	if e != nil {
		return nil, e
	}
	k, ok := in["segment_count"].(int64)
	n := len(a)
	if len(in) != 2 || !ok || k < 1 || k > int64(n) {
		return nil, al.Reject(al.Invalid)
	}
	seg := make([][]signal21Segment, n)
	for i := 0; i < n; i++ {
		seg[i] = make([]signal21Segment, n+1)
		for end := i + 1; end <= n; end++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v := append([]int64(nil), a[i:end]...)
			sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
			median := v[(len(v)-1)/2]
			cost := new(big.Int)
			for _, x := range v {
				cost.Add(cost, new(big.Int).SetUint64(signal21Magnitude(x, median)))
			}
			seg[i][end] = signal21Segment{median, cost}
		}
	}
	dp := make([][]*big.Int, int(k)+1)
	choice := make([][]int, int(k)+1)
	for i := range dp {
		dp[i] = make([]*big.Int, n+1)
		choice[i] = make([]int, n+1)
	}
	dp[0][n] = new(big.Int)
	for remaining := 1; remaining <= int(k); remaining++ {
		for start := n - remaining; start >= 0; start-- {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			for end := start + 1; end <= n-(remaining-1); end++ {
				if dp[remaining-1][end] == nil {
					continue
				}
				v := new(big.Int).Add(seg[start][end].cost, dp[remaining-1][end])
				if dp[remaining][start] == nil || v.Cmp(dp[remaining][start]) < 0 {
					dp[remaining][start] = v
					choice[remaining][start] = end
				}
			}
		}
	}
	start := 0
	out := make([]any, 0, k)
	for remaining := int(k); remaining > 0; remaining-- {
		end := choice[remaining][start]
		s := seg[start][end]
		out = append(out, al.Inputs{"start": int64(start), "end": int64(end), "median": s.median, "cost": s.cost.String()})
		start = end
	}
	return inferenceFinish(ctx, al.Inputs{"cost": dp[k][0].String(), "segments": out})
}

package std

import (
	"context"
	"math/big"
	"math/bits"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactResearchWave49(r *al.Registry) error {
	for _, f := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.siegel_repeated_median_regression_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: research49Siegel},
		{Descriptor: al.Spec{Name: "metrics.replacement_contamination_quantile_bounds_int", Version: "1.0.0", Inputs: al.Ports{"values": al.Array, "replacements": al.Int, "numerator": al.Int, "denominator": al.Int, "support_lower": al.Int, "support_upper": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: research49Replacement},
		{Descriptor: al.Spec{Name: "metrics.cluster_randomization_pooled_mean_exact_int", Version: "1.0.0", Inputs: al.Ports{"clusters": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: research49Cluster},
		{Descriptor: al.Spec{Name: "metrics.cuped_covariate_adjusted_contrast_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: research49Cuped},
	} {
		if e := r.Register(f); e != nil {
			return e
		}
	}
	return nil
}

func research49Median(a []*big.Rat) *big.Rat {
	sort.Slice(a, func(i, j int) bool { return a[i].Cmp(a[j]) < 0 })
	n := len(a)
	if n%2 == 1 {
		return new(big.Rat).Set(a[n/2])
	}
	return research45Div(research45Add(a[n/2-1], a[n/2]), research45R(2))
}

// Repeated median: take the median of slopes incident to each point, then
// the median across points. Parallel-x pairs are excluded explicitly.
func research49Siegel(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["rows"], 128)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(rows) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	x, y := make([]*big.Rat, 0, len(rows)), make([]*big.Rat, 0, len(rows))
	for _, r := range rows {
		v, e := inferenceRow(ctx, r, "x", "y")
		if e != nil {
			return nil, e
		}
		x = append(x, research45R(v[0]))
		y = append(y, research45R(v[1]))
	}
	pointMedians := make([]*big.Rat, 0, len(x))
	var pairs int64
	for i := range x {
		slopes := make([]*big.Rat, 0, len(x)-1)
		for j := range x {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if j == i || x[i].Cmp(x[j]) == 0 {
				continue
			}
			slopes = append(slopes, research45Div(research45Sub(y[j], y[i]), research45Sub(x[j], x[i])))
			if j > i {
				pairs++
			}
		}
		if len(slopes) == 0 {
			return nil, al.Reject(al.Invalid)
		}
		pointMedians = append(pointMedians, research49Median(slopes))
	}
	slope := research49Median(pointMedians)
	offsets := make([]*big.Rat, len(x))
	for i := range offsets {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		offsets[i] = research45Sub(y[i], research45Mul(slope, x[i]))
	}
	intercept := research49Median(offsets)
	return inferenceFinish(ctx, al.Inputs{"sample_count": int64(len(x)), "usable_unordered_pairs": pairs, "slope": inferenceRat(slope), "intercept": inferenceRat(intercept)})
}

// Replacing the largest k by the lower support endpoint and the smallest
// k by the upper endpoint attains the two rank extrema.
func research49Replacement(ctx context.Context, in al.Inputs) (any, error) {
	values, e := research47Ints(ctx, in["values"], 4096)
	if e != nil {
		return nil, e
	}
	k, a := in["replacements"].(int64)
	num, b := in["numerator"].(int64)
	den, c := in["denominator"].(int64)
	lo, d := in["support_lower"].(int64)
	hi, f := in["support_upper"].(int64)
	n := int64(len(values))
	if len(in) != 6 || !a || !b || !c || !d || !f || k < 0 || k > n || num <= 0 || den < num || lo > hi {
		return nil, al.Reject(al.Invalid)
	}
	for _, v := range values {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if v < lo || v > hi {
			return nil, al.Reject(al.Invalid)
		}
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	rank := new(big.Int).Mul(big.NewInt(n), big.NewInt(num))
	rank.Add(rank, big.NewInt(den-1))
	rank.Quo(rank, big.NewInt(den))
	r := rank.Int64()
	lower, upper := lo, hi
	if r > k {
		lower = values[r-k-1]
	}
	if r+k <= n {
		upper = values[r+k-1]
	}
	return inferenceFinish(ctx, al.Inputs{"sample_count": n, "replacements": k, "rank": r, "observed": values[r-1], "lower": lower, "upper": upper})
}

type research49Group struct {
	sum     *big.Int
	size    int64
	treated bool
}

func research49Gap(s, t *big.Int, n, m int64) *big.Rat {
	return research45Sub(new(big.Rat).SetFrac(s, big.NewInt(n)), new(big.Rat).SetFrac(t, big.NewInt(m)))
}

// Conditional uniform randomization of whole cluster labels, preserving the
// observed number of treated clusters and the pooled individual estimand.
func research49Cluster(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["clusters"], 16)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(raw) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	groups := make([]research49Group, 0, len(raw))
	var size, treatedSize int64
	treatedCount := 0
	total, treated := new(big.Int), new(big.Int)
	for _, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		t, ok := row["treated"].(bool)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		values, e := research47Ints(ctx, row["values"], 256)
		if e != nil {
			return nil, e
		}
		g := research49Group{sum: new(big.Int), size: int64(len(values)), treated: t}
		size += g.size
		if size > 1024 {
			return nil, al.Reject(al.Limit)
		}
		for _, v := range values {
			g.sum.Add(g.sum, big.NewInt(v))
		}
		total.Add(total, g.sum)
		if t {
			treatedCount++
			treatedSize += g.size
			treated.Add(treated, g.sum)
		}
		groups = append(groups, g)
	}
	if treatedCount == 0 || treatedCount == len(groups) {
		return nil, al.Reject(al.Invalid)
	}
	observed := research49Gap(treated, new(big.Int).Sub(total, treated), treatedSize, size-treatedSize)
	absObserved := new(big.Rat).Abs(observed)
	var assignments, extreme int64
	for mask := uint(0); mask < uint(1)<<len(groups); mask++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if bits.OnesCount(mask) != treatedCount {
			continue
		}
		current := new(big.Int)
		var count int64
		for j, g := range groups {
			if mask&(uint(1)<<j) != 0 {
				current.Add(current, g.sum)
				count += g.size
			}
		}
		gap := research49Gap(current, new(big.Int).Sub(total, current), count, size-count)
		assignments++
		if new(big.Rat).Abs(gap).Cmp(absObserved) >= 0 {
			extreme++
		}
	}
	return inferenceFinish(ctx, al.Inputs{"cluster_count": int64(len(groups)), "treated_cluster_count": int64(treatedCount), "sample_count": size, "treated_sample_count": treatedSize, "control_sample_count": size - treatedSize, "observed_treated_minus_control_mean": inferenceRat(observed), "assignment_count": assignments, "two_sided_extreme_count": extreme, "conditional_randomization_p": inferenceRat(big.NewRat(extreme, assignments))})
}

type research49Pair struct {
	x, y    *big.Rat
	treated bool
}

func research49MeanVar(a []*big.Rat) (*big.Rat, *big.Rat) {
	n := research45R(int64(len(a)))
	total := new(big.Rat)
	for _, v := range a {
		total.Add(total, v)
	}
	mean := research45Div(total, n)
	ss := new(big.Rat)
	for _, v := range a {
		ss.Add(ss, inferenceSquare(research45Sub(v, mean)))
	}
	return mean, research45Div(ss, research45R(int64(len(a)-1)))
}

// Pooled pre/post covariance slope gives a common covariate adjustment,
// leaving arm membership and observed outcomes intact.
func research49Cuped(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["rows"], 512)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(rows) < 4 {
		return nil, al.Reject(al.Invalid)
	}
	pairs := make([]research49Pair, 0, len(rows))
	var nt int64
	sx, sy := new(big.Rat), new(big.Rat)
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		x, a := r["pre"].(int64)
		y, b := r["post"].(int64)
		t, c := r["treated"].(bool)
		if !a || !b || !c {
			return nil, al.Reject(al.Invalid)
		}
		p := research49Pair{x: research45R(x), y: research45R(y), treated: t}
		pairs = append(pairs, p)
		if t {
			nt++
		}
		sx.Add(sx, p.x)
		sy.Add(sy, p.y)
	}
	n := int64(len(rows))
	if nt < 2 || n-nt < 2 {
		return nil, al.Reject(al.Invalid)
	}
	xm, ym := research45Div(sx, research45R(n)), research45Div(sy, research45R(n))
	sxx, sxy := new(big.Rat), new(big.Rat)
	for _, p := range pairs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		dx := research45Sub(p.x, xm)
		sxx.Add(sxx, inferenceSquare(dx))
		sxy.Add(sxy, research45Mul(dx, research45Sub(p.y, ym)))
	}
	if sxx.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	theta := research45Div(sxy, sxx)
	before, after := [2][]*big.Rat{}, [2][]*big.Rat{}
	for _, p := range pairs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		i := 0
		if p.treated {
			i = 1
		}
		before[i] = append(before[i], p.y)
		after[i] = append(after[i], research45Sub(p.y, research45Mul(theta, research45Sub(p.x, xm))))
	}
	out := make([]any, 2)
	rawMeans, adjMeans := [2]*big.Rat{}, [2]*big.Rat{}
	for i := 0; i < 2; i++ {
		var rv, av *big.Rat
		rawMeans[i], rv = research49MeanVar(before[i])
		adjMeans[i], av = research49MeanVar(after[i])
		out[i] = al.Inputs{"treated": i == 1, "sample_count": int64(len(before[i])), "raw_mean": inferenceRat(rawMeans[i]), "adjusted_mean": inferenceRat(adjMeans[i]), "raw_sample_variance": inferenceRat(rv), "adjusted_sample_variance": inferenceRat(av)}
	}
	return inferenceFinish(ctx, al.Inputs{"sample_count": n, "pooled_pre_mean": inferenceRat(xm), "theta": inferenceRat(theta), "raw_treated_minus_control_mean": inferenceRat(research45Sub(rawMeans[1], rawMeans[0])), "adjusted_treated_minus_control_mean": inferenceRat(research45Sub(adjMeans[1], adjMeans[0])), "arms": out})
}

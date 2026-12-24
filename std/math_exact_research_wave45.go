package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerExactResearchWave45(r *al.Registry) error {
	for _, s := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.chao1_bias_corrected_richness_int", Version: "1.0.0", Inputs: al.Ports{"counts": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: research45Chao},
		{Descriptor: al.Spec{Name: "metrics.moran_spatial_autocorrelation_int", Version: "1.0.0", Inputs: al.Ports{"values": al.Array, "edges": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: research45Moran},
		{Descriptor: al.Spec{Name: "metrics.linear_lack_of_fit_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: research45Lack},
		{Descriptor: al.Spec{Name: "metrics.blomqvist_median_quadrant_int", Version: "1.0.0", Inputs: al.Ports{"pairs": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: research45Blom},
		{Descriptor: al.Spec{Name: "probability.negative_binomial_failure_pmf_int", Version: "1.0.0", Inputs: al.Ports{"successes": al.Int, "failures": al.Int, "p_numerator": al.Int, "p_denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: research45NegBin},
		{Descriptor: al.Spec{Name: "metrics.fano_dispersion_index_int", Version: "1.0.0", Inputs: al.Ports{"counts": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: research45Fano},
	} {
		if e := r.Register(s); e != nil {
			return e
		}
	}
	return nil
}
func research45R(x int64) *big.Rat         { return new(big.Rat).SetInt64(x) }
func research45Add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func research45Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func research45Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func research45Div(a, b *big.Rat) *big.Rat { return new(big.Rat).Quo(a, b) }
func research45Ints(ctx context.Context, raw any, cap int) ([]int64, error) {
	a, e := inferenceArray(ctx, raw, cap)
	if e != nil {
		return nil, e
	}
	out := make([]int64, len(a))
	for i, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, ok := x.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = v
	}
	return out, nil
}
func research45Chao(ctx context.Context, in al.Inputs) (any, error) {
	a, e := research45Ints(ctx, in["counts"], 1024)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	var f1, f2 int64
	total := new(big.Int)
	for _, v := range a {
		if v <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		total.Add(total, big.NewInt(v))
		if v == 1 {
			f1++
		}
		if v == 2 {
			f2++
		}
	}
	correction := big.NewRat(f1*(f1-1), 2*(f2+1))
	return inferenceFinish(ctx, al.Inputs{"observed_richness": int64(len(a)), "total_observations": total.String(), "singletons": f1, "doubletons": f2, "estimated_unseen": inferenceRat(correction), "estimated_richness": inferenceRat(research45Add(research45R(int64(len(a))), correction))})
}
func research45Moran(ctx context.Context, in al.Inputs) (any, error) {
	a, e := research45Ints(ctx, in["values"], 256)
	if e != nil {
		return nil, e
	}
	edges, e := inferenceArray(ctx, in["edges"], 2048)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 || len(a) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	n := int64(len(a))
	sum := new(big.Rat)
	for _, x := range a {
		sum.Add(sum, research45R(x))
	}
	mean := research45Div(sum, research45R(n))
	z := make([]*big.Rat, len(a))
	den := new(big.Rat)
	for i, x := range a {
		z[i] = research45Sub(research45R(x), mean)
		den.Add(den, inferenceSquare(z[i]))
	}
	if den.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	weights, products := new(big.Rat), new(big.Rat)
	seen := map[[2]int64]bool{}
	for _, raw := range edges {
		v, e := inferenceRow(ctx, raw, "from", "to", "weight")
		if e != nil {
			return nil, e
		}
		i, j, w := v[0], v[1], v[2]
		if i < 0 || j <= i || j >= n || w <= 0 || seen[[2]int64{i, j}] {
			return nil, al.Reject(al.Invalid)
		}
		seen[[2]int64{i, j}] = true
		weights.Add(weights, research45R(w))
		products.Add(products, research45Mul(research45R(w), research45Mul(z[i], z[j])))
	}
	stat := research45Div(research45Mul(research45R(n), products), research45Mul(weights, den))
	return inferenceFinish(ctx, al.Inputs{"node_count": n, "edge_count": int64(len(edges)), "undirected_weight_sum": weights.Num().String(), "moran_i": inferenceRat(stat), "randomization_expectation": inferenceRat(big.NewRat(-1, n-1))})
}
func research45Lack(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["rows"], 256)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	type pair struct{ x, y int64 }
	rows := []pair{}
	groups := map[int64][]int64{}
	sx, sy := new(big.Rat), new(big.Rat)
	for _, r := range raw {
		v, e := inferenceRow(ctx, r, "x", "y")
		if e != nil {
			return nil, e
		}
		rows = append(rows, pair{v[0], v[1]})
		groups[v[0]] = append(groups[v[0]], v[1])
		sx.Add(sx, research45R(v[0]))
		sy.Add(sy, research45R(v[1]))
	}
	n, g := int64(len(rows)), int64(len(groups))
	if g < 3 || n <= g {
		return nil, al.Reject(al.Invalid)
	}
	xm, ym := research45Div(sx, research45R(n)), research45Div(sy, research45R(n))
	xx, xy := new(big.Rat), new(big.Rat)
	for _, r := range rows {
		x := research45Sub(research45R(r.x), xm)
		y := research45Sub(research45R(r.y), ym)
		xx.Add(xx, inferenceSquare(x))
		xy.Add(xy, research45Mul(x, y))
	}
	slope := research45Div(xy, xx)
	intercept := research45Sub(ym, research45Mul(slope, xm))
	pe, lof := new(big.Rat), new(big.Rat)
	for x, ys := range groups {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		sum := new(big.Rat)
		for _, y := range ys {
			sum.Add(sum, research45R(y))
		}
		m := research45Div(sum, research45R(int64(len(ys))))
		for _, y := range ys {
			pe.Add(pe, inferenceSquare(research45Sub(research45R(y), m)))
		}
		predicted := research45Add(intercept, research45Mul(slope, research45R(x)))
		lof.Add(lof, research45Mul(research45R(int64(len(ys))), inferenceSquare(research45Sub(m, predicted))))
	}
	if pe.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	df1, df2 := g-2, n-g
	return inferenceFinish(ctx, al.Inputs{"row_count": n, "distinct_x_count": g, "slope": inferenceRat(slope), "intercept": inferenceRat(intercept), "pure_error_ss": inferenceRat(pe), "lack_of_fit_ss": inferenceRat(lof), "residual_ss": inferenceRat(research45Add(pe, lof)), "lack_of_fit_df": df1, "pure_error_df": df2, "f_statistic": inferenceRat(research45Div(research45Mul(lof, research45R(df2)), research45Mul(pe, research45R(df1))))})
}
func research45Median(a []int64) *big.Rat {
	sort.Slice(a, func(i, j int) bool { return a[i] < a[j] })
	n := len(a)
	if n%2 == 1 {
		return research45R(a[n/2])
	}
	return research45Div(research45Add(research45R(a[n/2-1]), research45R(a[n/2])), research45R(2))
}
func research45Blom(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["pairs"], 1024)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(raw) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	xs, ys := []int64{}, []int64{}
	pairs := [][2]int64{}
	for _, r := range raw {
		v, e := inferenceRow(ctx, r, "x", "y")
		if e != nil {
			return nil, e
		}
		pairs = append(pairs, [2]int64{v[0], v[1]})
		xs = append(xs, v[0])
		ys = append(ys, v[1])
	}
	xm, ym := research45Median(xs), research45Median(ys)
	var concord, discord, ties int64
	for _, p := range pairs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a, b := research45R(p[0]).Cmp(xm), research45R(p[1]).Cmp(ym)
		if a == 0 || b == 0 {
			ties++
		} else if a == b {
			concord++
		} else {
			discord++
		}
	}
	if concord+discord == 0 {
		return nil, al.Reject(al.Invalid)
	}
	return inferenceFinish(ctx, al.Inputs{"count": int64(len(raw)), "median_x": inferenceRat(xm), "median_y": inferenceRat(ym), "concordant_quadrants": concord, "discordant_quadrants": discord, "median_ties_excluded": ties, "beta": inferenceRat(big.NewRat(concord-discord, concord+discord))})
}
func research45NegBin(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	r, o1 := in["successes"].(int64)
	k, o2 := in["failures"].(int64)
	p, o3 := in["p_numerator"].(int64)
	d, o4 := in["p_denominator"].(int64)
	if len(in) != 4 || !o1 || !o2 || !o3 || !o4 || r < 1 || k < 0 || p < 1 || d < p {
		return nil, al.Reject(al.Invalid)
	}
	if r > 256 || k > 256 || r+k > 256 {
		return nil, al.Reject(al.Limit)
	}
	power := func(b, e int64) *big.Int { return new(big.Int).Exp(big.NewInt(b), big.NewInt(e), nil) }
	num := new(big.Int).Binomial(r+k-1, k)
	num.Mul(num, power(p, r))
	num.Mul(num, power(d-p, k))
	prob := new(big.Rat).SetFrac(num, power(d, r+k))
	return inferenceFinish(ctx, al.Inputs{"probability": inferenceRat(prob), "mean_failures": inferenceRat(research45Div(research45Mul(research45R(r), research45R(d-p)), research45R(p))), "failure_variance": inferenceRat(research45Div(research45Mul(research45R(r), research45Mul(research45R(d-p), research45R(d))), inferenceSquare(research45R(p))))})
}
func research45Fano(ctx context.Context, in al.Inputs) (any, error) {
	a, e := research45Ints(ctx, in["counts"], 1024)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(a) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	sum := new(big.Rat)
	n := int64(len(a))
	for _, x := range a {
		if x < 0 {
			return nil, al.Reject(al.Invalid)
		}
		sum.Add(sum, research45R(x))
	}
	if sum.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	mean := research45Div(sum, research45R(n))
	ss := new(big.Rat)
	for _, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		ss.Add(ss, inferenceSquare(research45Sub(research45R(x), mean)))
	}
	variance := research45Div(ss, research45R(n-1))
	return inferenceFinish(ctx, al.Inputs{"count": n, "mean": inferenceRat(mean), "sample_variance": inferenceRat(variance), "dispersion_index": inferenceRat(research45Div(variance, mean))})
}

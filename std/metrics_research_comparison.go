package std

import (
	"context"
	"math/big"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const researchComparisonCap = 4096

func registerResearchComparison(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.binary_average_precision_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: compareAveragePrecision},
		{Descriptor: al.Spec{Name: "metrics.ensemble_crps_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: compareEnsembleCRPS},
		{Descriptor: al.Spec{Name: "metrics.energy_distance_squared_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: compareEnergyDistance},
		{Descriptor: al.Spec{Name: "metrics.hodges_lehmann_shift_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: compareMedianShift},
		{Descriptor: al.Spec{Name: "metrics.concordance_correlation_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: compareConcordance},
		{Descriptor: al.Spec{Name: "metrics.squared_error_skill_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: compareBaselineSkill},
		{Descriptor: al.Spec{Name: "metrics.cohen_kappa_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "class_count": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: compareCohenKappa},
	} {
		if e := r.Register(spec); e != nil {
			return e
		}
	}
	return nil
}
func comparisonRat(r *big.Rat) al.Inputs {
	return al.Inputs{"numerator": r.Num().String(), "denominator": r.Denom().String()}
}
func comparisonRatio(n, d *big.Int) al.Inputs { return comparisonRat(new(big.Rat).SetFrac(n, d)) }
func comparisonArray(ctx context.Context, raw any, cap int) ([]any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	x, ok := raw.([]any)
	if !ok || len(x) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(x) > cap {
		return nil, al.Reject(al.Limit)
	}
	return x, nil
}
func comparisonInts(ctx context.Context, raw any, cap int) ([]int64, error) {
	a, e := comparisonArray(ctx, raw, cap)
	if e != nil {
		return nil, e
	}
	out := make([]int64, len(a))
	for i, v := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, ok := v.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = n
	}
	return out, nil
}
func comparisonRow(ctx context.Context, raw any, names ...string) ([]int64, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	r, ok := raw.(al.Inputs)
	if !ok || len(r) != len(names) {
		return nil, al.Reject(al.Invalid)
	}
	x := make([]int64, len(names))
	for i, k := range names {
		n, ok := r[k].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		x[i] = n
	}
	return x, nil
}
func comparisonFinish(ctx context.Context, out any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
func compareAveragePrecision(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := comparisonArray(ctx, in["rows"], binaryScoreMaxRows)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	for _, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if _, ok := v.(al.Inputs); !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	buckets, p, n, e := collectBinaryScoreBuckets(ctx, raw)
	if e != nil {
		return nil, e
	}
	var ap any
	if p > 0 {
		sum := new(big.Rat)
		var tp, fp int64
		for _, b := range buckets {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			tp += b.positives
			fp += b.negatives
			sum.Add(sum, big.NewRat(b.positives*tp, tp+fp))
		}
		ap = comparisonRat(sum.Quo(sum, big.NewRat(p, 1)))
	}
	return comparisonFinish(ctx, al.Inputs{"positives": p, "negatives": n, "average_precision": ap})
}

// Sort the caller-owned copy, then compute unordered sum of pair distances.
func comparisonPairSum(ctx context.Context, x []int64) (*big.Int, error) {
	slices.Sort(x)
	n := int64(len(x))
	sum := new(big.Int)
	for i, v := range x {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		sum.Add(sum, new(big.Int).Mul(big.NewInt(v), big.NewInt(2*int64(i)-n+1)))
	}
	return sum, nil
}
func compareEnsembleCRPS(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := comparisonArray(ctx, in["rows"], 1024)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	sum := new(big.Rat)
	cells := 0
	for _, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		actual, ok := row["actual"].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		x, e := comparisonInts(ctx, row["ensemble"], 256)
		if e != nil {
			return nil, e
		}
		cells += len(x)
		if cells > 65536 {
			return nil, al.Reject(al.Limit)
		}
		abs := new(big.Int)
		for _, v := range x {
			d := new(big.Int).Sub(big.NewInt(v), big.NewInt(actual))
			abs.Add(abs, d.Abs(d))
		}
		pairs, e := comparisonPairSum(ctx, x)
		if e != nil {
			return nil, e
		}
		n := big.NewInt(int64(len(x)))
		numerator := new(big.Int).Sub(new(big.Int).Mul(abs, n), pairs)
		sum.Add(sum, new(big.Rat).SetFrac(numerator, new(big.Int).Mul(n, n)))
	}
	return comparisonFinish(ctx, al.Inputs{"count": int64(len(raw)), "ensemble_members": int64(cells), "mean_crps": comparisonRat(sum.Quo(sum, big.NewRat(int64(len(raw)), 1)))})
}
func compareEnergyDistance(ctx context.Context, in al.Inputs) (any, error) {
	x, e := comparisonInts(ctx, in["left"], 2048)
	if e != nil {
		return nil, e
	}
	y, e := comparisonInts(ctx, in["right"], 2048)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	px, e := comparisonPairSum(ctx, x)
	if e != nil {
		return nil, e
	}
	py, e := comparisonPairSum(ctx, y)
	if e != nil {
		return nil, e
	}
	// Sorted prefix sums compute Σ|x-y| by partitioning y <= x.
	sy, below, cross := new(big.Int), new(big.Int), new(big.Int)
	for _, v := range y {
		sy.Add(sy, big.NewInt(v))
	}
	j := 0
	for _, v := range x {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j < len(y) && y[j] <= v {
			below.Add(below, big.NewInt(y[j]))
			j++
		}
		a := new(big.Int).Sub(new(big.Int).Mul(big.NewInt(v), big.NewInt(int64(j))), below)
		b := new(big.Int).Sub(new(big.Int).Sub(sy, below), new(big.Int).Mul(big.NewInt(v), big.NewInt(int64(len(y)-j))))
		cross.Add(cross, a.Add(a, b))
	}
	n, m := int64(len(x)), int64(len(y))
	energy := new(big.Rat).SetFrac(cross.Lsh(cross, 1), big.NewInt(n*m))
	energy.Sub(energy, new(big.Rat).SetFrac(px.Lsh(px, 1), big.NewInt(n*n)))
	energy.Sub(energy, new(big.Rat).SetFrac(py.Lsh(py, 1), big.NewInt(m*m)))
	return comparisonFinish(ctx, al.Inputs{"left_count": n, "right_count": m, "energy_distance_squared": comparisonRat(energy)})
}
func compareMedianShift(ctx context.Context, in al.Inputs) (any, error) {
	x, e := comparisonInts(ctx, in["left"], 256)
	if e != nil {
		return nil, e
	}
	y, e := comparisonInts(ctx, in["right"], 256)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	if len(x)*len(y) > 16384 {
		return nil, al.Reject(al.Limit)
	}
	diffs := make([]*big.Int, 0, len(x)*len(y))
	for _, a := range x {
		for _, b := range y {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			diffs = append(diffs, new(big.Int).Sub(big.NewInt(b), big.NewInt(a)))
		}
	}
	slices.SortFunc(diffs, func(a, b *big.Int) int { return a.Cmp(b) })
	m := len(diffs)
	result := new(big.Rat).SetInt(diffs[m/2])
	if m%2 == 0 {
		result.SetFrac(new(big.Int).Add(diffs[m/2-1], diffs[m/2]), big.NewInt(2))
	}
	return comparisonFinish(ctx, al.Inputs{"left_count": int64(len(x)), "right_count": int64(len(y)), "pairs": int64(m), "median_shift": comparisonRat(result)})
}
func compareConcordance(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := comparisonArray(ctx, in["rows"], researchComparisonCap)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(raw) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	sx, sy, sxx, syy, sxy := new(big.Int), new(big.Int), new(big.Int), new(big.Int), new(big.Int)
	for _, row := range raw {
		v, e := comparisonRow(ctx, row, "x", "y")
		if e != nil {
			return nil, e
		}
		a, b := big.NewInt(v[0]), big.NewInt(v[1])
		sx.Add(sx, a)
		sy.Add(sy, b)
		sxx.Add(sxx, new(big.Int).Mul(a, a))
		syy.Add(syy, new(big.Int).Mul(b, b))
		sxy.Add(sxy, new(big.Int).Mul(a, b))
	}
	n := big.NewInt(int64(len(raw)))
	both := new(big.Int).Mul(sx, sy)
	num := new(big.Int).Sub(new(big.Int).Mul(n, sxy), both)
	num.Lsh(num, 1)
	den := new(big.Int).Sub(new(big.Int).Mul(n, new(big.Int).Add(sxx, syy)), new(big.Int).Lsh(both, 1))
	var c any
	if den.Sign() > 0 {
		c = comparisonRatio(num, den)
	}
	return comparisonFinish(ctx, al.Inputs{"count": n.Int64(), "concordance_correlation": c})
}
func compareBaselineSkill(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := comparisonArray(ctx, in["rows"], researchComparisonCap)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	model, baseline := new(big.Int), new(big.Int)
	for _, row := range raw {
		v, e := comparisonRow(ctx, row, "actual", "prediction", "baseline")
		if e != nil {
			return nil, e
		}
		a, b := new(big.Int).Sub(big.NewInt(v[1]), big.NewInt(v[0])), new(big.Int).Sub(big.NewInt(v[2]), big.NewInt(v[0]))
		model.Add(model, a.Mul(a, a))
		baseline.Add(baseline, b.Mul(b, b))
	}
	n := big.NewInt(int64(len(raw)))
	var skill any
	if baseline.Sign() > 0 {
		skill = comparisonRatio(new(big.Int).Sub(baseline, model), baseline)
	}
	return comparisonFinish(ctx, al.Inputs{"count": n.Int64(), "model_mse": comparisonRatio(model, n), "baseline_mse": comparisonRatio(baseline, n), "skill": skill})
}
func compareCohenKappa(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := comparisonArray(ctx, in["rows"], researchComparisonCap)
	if e != nil {
		return nil, e
	}
	k, ok := in["class_count"].(int64)
	if len(in) != 2 || !ok || k < 2 || k > 64 {
		return nil, al.Reject(al.Invalid)
	}
	left, right := make([]int64, k), make([]int64, k)
	correct := int64(0)
	for _, row := range raw {
		v, e := comparisonRow(ctx, row, "left", "right")
		if e != nil {
			return nil, e
		}
		a, b := v[0], v[1]
		if a < 0 || a >= k || b < 0 || b >= k {
			return nil, al.Reject(al.Invalid)
		}
		left[a]++
		right[b]++
		if a == b {
			correct++
		}
	}
	n := int64(len(raw))
	expected := int64(0)
	for i := range left {
		expected += left[i] * right[i]
	}
	var kappa any
	if n*n > expected {
		kappa = comparisonRatio(big.NewInt(correct*n-expected), big.NewInt(n*n-expected))
	}
	return comparisonFinish(ctx, al.Inputs{"count": n, "agreements": correct, "observed_agreement": comparisonRatio(big.NewInt(correct), big.NewInt(n)), "expected_agreement": comparisonRatio(big.NewInt(expected), big.NewInt(n*n)), "kappa": kappa})
}

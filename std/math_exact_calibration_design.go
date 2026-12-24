package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerExactCalibrationDesign(r *al.Registry) error {
	for _, s := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.ratio_of_means_delta_variance_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: cal42Ratio},
		{Descriptor: al.Spec{Name: "metrics.stratified_finite_population_mean_int", Version: "1.0.0", Inputs: al.Ports{"strata": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: cal42Stratified},
		{Descriptor: al.Spec{Name: "design.minimum_variance_stratified_allocation_int", Version: "1.0.0", Inputs: al.Ports{"strata": al.Records, "budget": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: cal42Allocation},
		{Descriptor: al.Spec{Name: "metrics.split_conformal_symmetric_interval_int", Version: "1.0.0", Inputs: al.Ports{"calibration": al.Records, "prediction": al.Int, "alpha_numerator": al.Int, "alpha_denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: cal42Conformal},
		{Descriptor: al.Spec{Name: "design.audit_balanced_incomplete_block_int", Version: "1.0.0", Inputs: al.Ports{"treatments": al.Int, "blocks": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: cal42BIBD},
		{Descriptor: al.Spec{Name: "design.audit_weighted_contrast_orthogonality_int", Version: "1.0.0", Inputs: al.Ports{"contrasts": al.Array, "weights": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: cal42Contrasts},
	} {
		if e := r.Register(s); e != nil {
			return e
		}
	}
	return nil
}
func cal42R(x int64) *big.Rat { return new(big.Rat).SetInt64(x) }
func cal42Ratio(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["rows"], 256)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(raw) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	n := int64(len(raw))
	a, b := new(big.Int), new(big.Int)
	rows := make([][]int64, len(raw))
	for i, row := range raw {
		rows[i], e = inferenceRow(ctx, row, "numerator", "denominator")
		if e != nil {
			return nil, e
		}
		a.Add(a, big.NewInt(rows[i][0]))
		b.Add(b, big.NewInt(rows[i][1]))
	}
	ma, mb := new(big.Rat).SetFrac(a, big.NewInt(n)), new(big.Rat).SetFrac(b, big.NewInt(n))
	var ratio, residualVariance, variance any
	if b.Sign() != 0 {
		r := new(big.Rat).SetFrac(a, b)
		ss := new(big.Rat)
		for _, v := range rows {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			z := new(big.Rat).Sub(cal42R(v[0]), new(big.Rat).Mul(r, cal42R(v[1])))
			ss.Add(ss, new(big.Rat).Mul(z, z))
		}
		s := new(big.Rat).Quo(ss, cal42R(n-1))
		ratio = inferenceRat(r)
		residualVariance = inferenceRat(s)
		variance = inferenceRat(new(big.Rat).Quo(s, new(big.Rat).Mul(cal42R(n), new(big.Rat).Mul(mb, mb))))
	}
	return inferenceFinish(ctx, al.Inputs{"count": n, "mean_numerator": inferenceRat(ma), "mean_denominator": inferenceRat(mb), "defined": b.Sign() != 0, "ratio": ratio, "residual_sample_variance": residualVariance, "delta_variance": variance})
}
func cal42Stratified(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["strata"], 16)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	total := new(big.Int)
	weighted, varSum := new(big.Rat), new(big.Rat)
	out := []any{}
	defined := true
	for _, r := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := r.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		N, ok := row["population"].(int64)
		if !ok || N < 1 {
			return nil, al.Reject(al.Invalid)
		}
		a, e := algebraInts(ctx, row["samples"], 64)
		if e != nil {
			return nil, e
		}
		n := int64(len(a))
		if n > N {
			return nil, al.Reject(al.Invalid)
		}
		total.Add(total, big.NewInt(N))
		sum := new(big.Int)
		for _, v := range a {
			sum.Add(sum, big.NewInt(v))
		}
		mean := new(big.Rat).SetFrac(sum, big.NewInt(n))
		weighted.Add(weighted, new(big.Rat).Mul(mean, cal42R(N)))
		var sampleVariance, component any
		if n >= 2 {
			ss := new(big.Rat)
			for _, v := range a {
				d := new(big.Rat).Sub(cal42R(v), mean)
				ss.Add(ss, new(big.Rat).Mul(d, d))
			}
			s := new(big.Rat).Quo(ss, cal42R(n-1))
			sampleVariance = inferenceRat(s)
			c := new(big.Rat).Mul(s, new(big.Rat).Mul(cal42R(N), big.NewRat(N-n, n)))
			component = inferenceRat(c)
			varSum.Add(varSum, c)
		} else if n == N {
			component = inferenceRat(new(big.Rat))
		} else {
			defined = false
		}
		out = append(out, al.Inputs{"population": N, "sample_count": n, "mean": inferenceRat(mean), "sample_variance": sampleVariance, "variance_numerator_component": component})
	}
	N := new(big.Rat).SetInt(total)
	var variance any
	if defined {
		variance = inferenceRat(new(big.Rat).Quo(varSum, new(big.Rat).Mul(N, N)))
	}
	return inferenceFinish(ctx, al.Inputs{"total_population": total.String(), "mean": inferenceRat(new(big.Rat).Quo(weighted, N)), "variance": variance, "variance_defined": defined, "strata": out})
}

type cal42AllocationState struct {
	cost *big.Rat
	ns   []int64
}

func cal42Lex(a, b []int64) bool {
	for i, v := range a {
		if v != b[i] {
			return v < b[i]
		}
	}
	return false
}
func cal42Allocation(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["strata"], 16)
	if e != nil {
		return nil, e
	}
	budget, ok := in["budget"].(int64)
	if len(in) != 2 || !ok || budget < 1 {
		return nil, al.Reject(al.Invalid)
	}
	if budget > 128 {
		return nil, al.Reject(al.Limit)
	}
	rows := make([][]int64, len(raw))
	N := new(big.Int)
	for i, row := range raw {
		v, e := inferenceRow(ctx, row, "population", "variance_numerator", "variance_denominator", "min_sample", "max_sample")
		if e != nil {
			return nil, e
		}
		if v[0] < 1 || v[1] < 0 || v[2] <= 0 || v[3] < 1 || v[4] < v[3] || v[4] > v[0] || v[4] > 128 {
			return nil, al.Reject(al.Invalid)
		}
		rows[i] = v
		N.Add(N, big.NewInt(v[0]))
	}
	dp := make([]*cal42AllocationState, budget+1)
	dp[0] = &cal42AllocationState{cost: new(big.Rat)}
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := make([]*cal42AllocationState, budget+1)
		for used, old := range dp {
			if old == nil {
				continue
			}
			for j := v[3]; j <= v[4] && int64(used)+j <= budget; j++ {
				cost := new(big.Rat).Mul(big.NewRat(v[1], v[2]), new(big.Rat).Mul(cal42R(v[0]), big.NewRat(v[0]-j, j)))
				cost.Add(cost, old.cost)
				ns := append(append([]int64{}, old.ns...), j)
				k := int64(used) + j
				best := next[k]
				if best == nil || cost.Cmp(best.cost) < 0 || cost.Cmp(best.cost) == 0 && cal42Lex(ns, best.ns) {
					next[k] = &cal42AllocationState{cost, ns}
				}
			}
		}
		dp = next
	}
	best := dp[budget]
	out := []any{}
	var variance any
	if best != nil {
		for _, j := range best.ns {
			out = append(out, j)
		}
		totalSquare := new(big.Int).Mul(N, N)
		variance = inferenceRat(new(big.Rat).Quo(best.cost, new(big.Rat).SetInt(totalSquare)))
	}
	return inferenceFinish(ctx, al.Inputs{"possible": best != nil, "allocation": out, "modeled_variance": variance})
}
func cal42Conformal(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["calibration"], 256)
	if e != nil {
		return nil, e
	}
	prediction, ok := in["prediction"].(int64)
	a, ok2 := in["alpha_numerator"].(int64)
	b, ok3 := in["alpha_denominator"].(int64)
	if len(in) != 4 || !ok || !ok2 || !ok3 || a <= 0 || b <= a {
		return nil, al.Reject(al.Invalid)
	}
	scores := make([]*big.Int, len(raw))
	for i, row := range raw {
		v, e := inferenceRow(ctx, row, "observed", "predicted")
		if e != nil {
			return nil, e
		}
		scores[i] = new(big.Int).Abs(new(big.Int).Sub(big.NewInt(v[0]), big.NewInt(v[1])))
	}
	// ceil((n+1)*(1-alpha)) with exact widened multiplication.
	num := new(big.Int).Mul(big.NewInt(int64(len(raw)+1)), big.NewInt(b-a))
	rank, rem := new(big.Int), new(big.Int)
	rank.QuoRem(num, big.NewInt(b), rem)
	if rem.Sign() > 0 {
		rank.Add(rank, big.NewInt(1))
	}
	k := rank.Int64()
	var radius, lower, upper any
	if k <= int64(len(raw)) {
		sort.Slice(scores, func(i, j int) bool { return scores[i].Cmp(scores[j]) < 0 })
		q := scores[k-1]
		radius = q.String()
		lower = new(big.Int).Sub(big.NewInt(prediction), q).String()
		upper = new(big.Int).Add(big.NewInt(prediction), q).String()
	}
	return inferenceFinish(ctx, al.Inputs{"calibration_count": int64(len(raw)), "rank": k, "finite": radius != nil, "radius": radius, "lower": lower, "upper": upper})
}
func cal42BIBD(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["blocks"], 128)
	if e != nil {
		return nil, e
	}
	v, ok := in["treatments"].(int64)
	if len(in) != 2 || !ok || v < 2 {
		return nil, al.Reject(al.Invalid)
	}
	if v > 32 {
		return nil, al.Reject(al.Limit)
	}
	reps := make([]int64, v)
	pairs := make([][]int64, v)
	for i := range pairs {
		pairs[i] = make([]int64, v)
	}
	sizes := []any{}
	var size int64
	uniform := true
	for i, row := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a, e := algebraInts(ctx, row, int(v))
		if e != nil {
			return nil, e
		}
		seen := map[int64]bool{}
		for _, j := range a {
			if j < 0 || j >= v || seen[j] {
				return nil, al.Reject(al.Invalid)
			}
			seen[j] = true
			reps[j]++
		}
		for p, j := range a {
			for _, l := range a[p+1:] {
				pairs[j][l]++
				pairs[l][j]++
			}
		}
		k := int64(len(a))
		if i == 0 {
			size = k
		} else if k != size {
			uniform = false
		}
		sizes = append(sizes, k)
	}
	uniformRep, uniformPairs := true, true
	rep := []any{}
	matrix := []any{}
	lambda := pairs[0][1]
	for i, r := range reps {
		rep = append(rep, r)
		if r != reps[0] {
			uniformRep = false
		}
		row := []any{}
		for j, c := range pairs[i] {
			row = append(row, c)
			if j != i && c != lambda {
				uniformPairs = false
			}
		}
		matrix = append(matrix, row)
	}
	return inferenceFinish(ctx, al.Inputs{"block_sizes": sizes, "replications": rep, "pair_counts": matrix, "uniform_block_size": uniform, "uniform_replication": uniformRep, "uniform_pair_count": uniformPairs, "balanced_incomplete": uniform && uniformRep && uniformPairs && size >= 2 && size < v && lambda > 0})
}
func cal42Contrasts(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["contrasts"], 32)
	if e != nil {
		return nil, e
	}
	w, e := algebraInts(ctx, in["weights"], 32)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 || len(w) != len(a[0]) {
		return nil, al.Reject(al.Invalid)
	}
	for _, v := range w {
		if v <= 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	sums, gram := []any{}, []any{}
	centered, orthogonal, nonzero := true, true, true
	for i, r := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := new(big.Int)
		for k, v := range r {
			s.Add(s, new(big.Int).Mul(big.NewInt(v), big.NewInt(w[k])))
		}
		if s.Sign() != 0 {
			centered = false
		}
		sums = append(sums, s.String())
		row := []any{}
		for j, q := range a {
			v := new(big.Int)
			for k, x := range r {
				v.Add(v, new(big.Int).Mul(new(big.Int).Mul(big.NewInt(x), big.NewInt(q[k])), big.NewInt(w[k])))
			}
			if i == j && v.Sign() == 0 {
				nonzero = false
			}
			if i != j && v.Sign() != 0 {
				orthogonal = false
			}
			row = append(row, v.String())
		}
		gram = append(gram, row)
	}
	return inferenceFinish(ctx, al.Inputs{"weighted_sums": sums, "weighted_gram": gram, "centered": centered, "pairwise_orthogonal": orthogonal, "nonzero": nonzero, "valid_orthogonal_contrasts": centered && orthogonal && nonzero})
}

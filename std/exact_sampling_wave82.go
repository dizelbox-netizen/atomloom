package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
)

func registerSamplingWave82(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "design.product_weight_fixed_size_inclusion_int", Version: "1.0.0", Inputs: al.Ports{"weights": al.Array, "count": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: s82Rejective},
		{Descriptor: al.Spec{Name: "design.systematic_pps_inclusion_int", Version: "1.0.0", Inputs: al.Ports{"sizes": al.Array, "count": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: s82PPS},
		{Descriptor: al.Spec{Name: "design.two_stage_srs_total_int", Version: "1.0.0", Inputs: al.Ports{"population": al.Array, "draws": al.Array, "units_per_cluster": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: s82TwoStage},
		{Descriptor: al.Spec{Name: "metrics.hansen_hurwitz_total_int", Version: "1.0.0", Inputs: al.Ports{"values": al.Array, "weights": al.Array, "draws": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: s82HH},
		{Descriptor: al.Spec{Name: "metrics.srs_difference_total_int", Version: "1.0.0", Inputs: al.Ports{"sample": al.Records, "population_size": al.Int, "auxiliary_total": al.Int, "coefficient_numerator": al.Int, "coefficient_denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: s82Difference},
		{Descriptor: al.Spec{Name: "design.linear_chi_square_calibration_int", Version: "1.0.0", Inputs: al.Ports{"features": al.Array, "base_weights": al.Array, "target": al.Array, "allow_negative": al.Bool}, Output: al.Object, Effect: al.Pure}, Apply: s82Calibration},
		{Descriptor: al.Spec{Name: "metrics.binary_randomized_response_prevalence_int", Version: "1.0.0", Inputs: al.Ports{"positive_count": al.Int, "sample_count": al.Int, "yes_if_true": al.Int, "yes_if_false": al.Int, "scale": al.Int, "true_prevalence": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: s82RR},
		{Descriptor: al.Spec{Name: "design.a_optimal_subset_int", Version: "1.0.0", Inputs: al.Ports{"candidates": al.Array, "count": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: s82AOptimal},
		{Descriptor: al.Spec{Name: "design.c_optimal_subset_int", Version: "1.0.0", Inputs: al.Ports{"candidates": al.Array, "count": al.Int, "contrast": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: s82COptimal},
		{Descriptor: al.Spec{Name: "design.latin_hypercube_centered_discrepancy_int", Version: "1.0.0", Inputs: al.Ports{"ranks": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: s82LHS},
		{Descriptor: al.Spec{Name: "design.orthogonal_array_strength_audit_int", Version: "1.0.0", Inputs: al.Ports{"runs": al.Array, "levels": al.Int, "strength": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: s82OA},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func s82Int(in al.Inputs, k string) (int64, bool) { v, ok := in[k].(int64); return v, ok }
func s82Rows(ctx context.Context, v any, min, max, intmin, intmax int, rect bool) ([][]int64, error) {
	a, e := inferenceArray(ctx, v, max)
	if e != nil {
		return nil, e
	}
	if len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	z := [][]int64{}
	for _, v := range a {
		x, e := r80Ints(ctx, v, intmin, intmax)
		if e != nil {
			return nil, e
		}
		if rect && len(z) > 0 && len(x) != len(z[0]) {
			return nil, al.Reject(al.Invalid)
		}
		z = append(z, x)
	}
	return z, nil
}
func s82Sum(x []int64) *big.Rat {
	s := r80R(0)
	for _, v := range x {
		s.Add(s, r80R(v))
	}
	return s
}
func s82Dot(a, b []*big.Rat) *big.Rat {
	s := r80R(0)
	for i := range a {
		s.Add(s, r80Mul(a[i], b[i]))
	}
	return s
}
func s82Positive(x []int64) bool {
	for _, v := range x {
		if v <= 0 {
			return false
		}
	}
	return true
}
func s82Rats(x []int64) []*big.Rat {
	z := []*big.Rat{}
	for _, v := range x {
		z = append(z, r80R(v))
	}
	return z
}
func s82Inclusion(ctx context.Context, n int, den *big.Int, m [][]*big.Int) (any, error) {
	first := []any{}
	joint := []any{}
	for i := 0; i < n; i++ {
		first = append(first, new(big.Rat).SetFrac(m[i][i], den).RatString())
		row := []any{}
		for j := 0; j < n; j++ {
			row = append(row, new(big.Rat).SetFrac(m[i][j], den).RatString())
		}
		joint = append(joint, row)
	}
	return wave12Finish(ctx, map[string]any{"first": first, "joint": joint})
}
func s82CountMatrix(n int) [][]*big.Int {
	z := make([][]*big.Int, n)
	for i := range z {
		z[i] = make([]*big.Int, n)
		for j := range z[i] {
			z[i][j] = new(big.Int)
		}
	}
	return z
}
func s82Rejective(ctx context.Context, in al.Inputs) (any, error) {
	w, e := r80Ints(ctx, in["weights"], 1, 16)
	if e != nil {
		return nil, e
	}
	k, ok := s82Int(in, "count")
	if !ok || k < 1 || k > int64(len(w)) || !s82Positive(w) {
		return r80Err(al.Invalid)
	}
	m := s82CountMatrix(len(w))
	den := new(big.Int)
	e = r80Combinations(ctx, len(w), int(k), func(ids []int) error {
		p := big.NewInt(1)
		for _, i := range ids {
			p.Mul(p, r80I(w[i]))
		}
		den.Add(den, p)
		for _, i := range ids {
			for _, j := range ids {
				m[i][j].Add(m[i][j], p)
			}
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return s82Inclusion(ctx, len(w), den, m)
}
func s82PPS(ctx context.Context, in al.Inputs) (any, error) {
	w, e := r80Ints(ctx, in["sizes"], 1, 64)
	if e != nil {
		return nil, e
	}
	k, ok := s82Int(in, "count")
	if !ok || k < 1 || k > int64(len(w)) || !s82Positive(w) {
		return r80Err(al.Invalid)
	}
	q := s82Sum(w)
	if !q.IsInt() || !q.Num().IsInt64() || q.Num().Int64() > 65536 {
		return r80Err(al.Limit)
	}
	total := q.Num().Int64()
	if total*k*k > 4194304 {
		return r80Err(al.Limit)
	}
	// Scale every interval by k. Integer start u in [0,total) and positions u+j*total.
	for _, v := range w {
		if v > total/k {
			return r80Err(al.Invalid)
		}
	}
	m := s82CountMatrix(len(w))
	one := big.NewInt(1)
	for u := int64(0); u < total; u++ {
		if u%64 == 0 && ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		ids := []int{}
		i := 0
		end := w[0] * k
		for j := int64(0); j < k; j++ {
			p := u + j*total
			for p >= end {
				i++
				end += w[i] * k
			}
			ids = append(ids, i)
		}
		for _, i := range ids {
			for _, j := range ids {
				m[i][j].Add(m[i][j], one)
			}
		}
	}
	return s82Inclusion(ctx, len(w), r80I(total), m)
}
func s82TwoStage(ctx context.Context, in al.Inputs) (any, error) {
	pop, e := s82Rows(ctx, in["population"], 2, 12, 2, 32, false)
	if e != nil {
		return nil, e
	}
	draws, e := s82Rows(ctx, in["draws"], 1, 12, 2, 33, false)
	if e != nil {
		return nil, e
	}
	m, ok := s82Int(in, "units_per_cluster")
	N, k := int64(len(pop)), int64(len(draws))
	if !ok || m < 1 || k > N {
		return r80Err(al.Invalid)
	}
	totals := []*big.Rat{}
	within := r80R(0)
	population := r80R(0)
	for _, row := range pop {
		M := int64(len(row))
		if m > M {
			return r80Err(al.Invalid)
		}
		t := s82Sum(row)
		population.Add(population, t)
		totals = append(totals, t)
		within.Add(within, r80Mul(r80R(M*(M-m)), r80Div(r80IntVar(row), r80R(m))))
	}
	estimate := r80R(0)
	seen := map[int64]bool{}
	for _, d := range draws {
		if int64(len(d)) != m+1 || d[0] < 0 || d[0] >= N || seen[d[0]] {
			return r80Err(al.Invalid)
		}
		seen[d[0]] = true
		row := pop[d[0]]
		seenUnits := map[int64]bool{}
		sum := r80R(0)
		for _, i := range d[1:] {
			if i < 0 || i >= int64(len(row)) || seenUnits[i] {
				return r80Err(al.Invalid)
			}
			seenUnits[i] = true
			sum.Add(sum, r80R(row[i]))
		}
		estimate.Add(estimate, r80Mul(r80R(int64(len(row))), r80Div(sum, r80R(m))))
	}
	estimate.Mul(estimate, new(big.Rat).SetFrac64(N, k))
	variance := r80Add(r80Mul(new(big.Rat).SetFrac64(N*(N-k), k), r80Var(totals)), r80Mul(new(big.Rat).SetFrac64(N, k), within))
	return wave12Finish(ctx, map[string]any{"population_total": population.RatString(), "estimated_total": estimate.RatString(), "design_variance": variance.RatString()})
}
func s82HH(ctx context.Context, in al.Inputs) (any, error) {
	y, e := r80Ints(ctx, in["values"], 1, 64)
	if e != nil {
		return nil, e
	}
	w, e := r80Ints(ctx, in["weights"], 1, 64)
	if e != nil {
		return nil, e
	}
	ids, e := r80Ints(ctx, in["draws"], 2, 256)
	if e != nil {
		return nil, e
	}
	if len(y) != len(w) || !s82Positive(w) {
		return r80Err(al.Invalid)
	}
	W := s82Sum(w)
	z := []*big.Rat{}
	for _, i := range ids {
		if i < 0 || i >= int64(len(y)) {
			return r80Err(al.Invalid)
		}
		z = append(z, r80Div(r80Mul(r80R(y[i]), W), r80R(w[i])))
	}
	return wave12Finish(ctx, map[string]any{"estimated_total": r80Mean(z).RatString(), "estimated_variance": r80Div(r80Var(z), r80R(int64(len(z)))).RatString()})
}
func s82Difference(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := r80Pairs(ctx, in["sample"], 2, 256, "y", "x")
	if e != nil {
		return nil, e
	}
	N, a := s82Int(in, "population_size")
	T, b := s82Int(in, "auxiliary_total")
	cn, c := s82Int(in, "coefficient_numerator")
	cd, d := s82Int(in, "coefficient_denominator")
	n := int64(len(rows))
	if !a || !b || !c || !d || N < n || cd <= 0 {
		return r80Err(al.Invalid)
	}
	coef := new(big.Rat).SetFrac64(cn, cd)
	res := []*big.Rat{}
	for _, row := range rows {
		res = append(res, r80Sub(r80R(row[0]), r80Mul(coef, r80R(row[1]))))
	}
	est := r80Add(r80Mul(r80R(N), r80Mean(res)), r80Mul(coef, r80R(T)))
	vr := r80Mul(r80Div(r80Mul(r80R(N), r80R(N-n)), r80R(n)), r80Var(res))
	return wave12Finish(ctx, map[string]any{"estimated_total": est.RatString(), "estimated_variance": vr.RatString()})
}
func s82Gram(x [][]int64, ids []int, w []int64) [][]*big.Rat {
	p := len(x[0])
	g := t68Matrix(p)
	for _, i := range ids {
		a := s82Rats(x[i])
		weight := r80R(1)
		if w != nil {
			weight = r80R(w[i])
		}
		for j := 0; j < p; j++ {
			for l := 0; l < p; l++ {
				g[j][l].Add(g[j][l], r80Mul(weight, r80Mul(a[j], a[l])))
			}
		}
	}
	return g
}
func s82Calibration(ctx context.Context, in al.Inputs) (any, error) {
	x, e := s82Rows(ctx, in["features"], 1, 64, 1, 8, true)
	if e != nil {
		return nil, e
	}
	w, e := r80Ints(ctx, in["base_weights"], 1, 64)
	if e != nil {
		return nil, e
	}
	t, e := r80Ints(ctx, in["target"], 1, 8)
	if e != nil {
		return nil, e
	}
	allow, ok := in["allow_negative"].(bool)
	if !ok || len(x) != len(w) || len(t) != len(x[0]) || !s82Positive(w) {
		return r80Err(al.Invalid)
	}
	ids := []int{}
	b := s82Rats(t)
	for i, row := range x {
		ids = append(ids, i)
		for j, v := range row {
			b[j].Sub(b[j], r80Mul(r80R(w[i]), r80R(v)))
		}
	}
	g := s82Gram(x, ids, w)
	sol, e := t68Solve(ctx, g, b)
	if e != nil {
		return nil, e
	}
	weights := []*big.Rat{}
	distance := r80R(0)
	for i, row := range x {
		a := r80Mul(r80R(w[i]), r80Add(r80R(1), s82Dot(s82Rats(row), sol)))
		if !allow && a.Sign() < 0 {
			return r80Err(al.Invalid)
		}
		weights = append(weights, a)
		distance.Add(distance, r80Div(r80Sq(r80Sub(a, r80R(w[i]))), r80R(w[i])))
	}
	return wave12Finish(ctx, map[string]any{"weights": r80Wire(weights), "chi_square_distance": distance.RatString()})
}
func s82RR(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return r80Err(al.Canceled)
	}
	pos, a := s82Int(in, "positive_count")
	n, b := s82Int(in, "sample_count")
	t, c := s82Int(in, "yes_if_true")
	f, d := s82Int(in, "yes_if_false")
	S, e := s82Int(in, "scale")
	p, g := s82Int(in, "true_prevalence")
	if !a || !b || !c || !d || !e || !g || S < 1 || n < 1 || pos < 0 || pos > n || t < 0 || t > S || f < 0 || f > S || t == f || p < 0 || p > S {
		return r80Err(al.Invalid)
	}
	trueP := new(big.Rat).SetFrac64(p, S)
	ft := new(big.Rat).SetFrac64(f, S)
	delta := new(big.Rat).SetFrac64(t-f, S)
	q := r80Add(ft, r80Mul(delta, trueP))
	est := r80Div(r80Sub(new(big.Rat).SetFrac64(pos, n), ft), delta)
	vr := r80Div(r80Mul(q, r80Sub(r80R(1), q)), r80Mul(r80R(n), r80Sq(delta)))
	return wave12Finish(ctx, map[string]any{"corrected_prevalence": est.RatString(), "model_yes_probability": q.RatString(), "model_variance": vr.RatString()})
}
func s82SolveCopy(ctx context.Context, g [][]*big.Rat, b []*big.Rat) ([]*big.Rat, error) {
	z := t68Matrix(len(g))
	rhs := []*big.Rat{}
	for i := range g {
		rhs = append(rhs, new(big.Rat).Set(b[i]))
		for j := range g[i] {
			z[i][j].Set(g[i][j])
		}
	}
	return t68Solve(ctx, z, rhs)
}
func s82Optimal(ctx context.Context, in al.Inputs, cMode bool) (any, error) {
	x, e := s82Rows(ctx, in["candidates"], 1, 14, 1, 6, true)
	if e != nil {
		return nil, e
	}
	k, ok := s82Int(in, "count")
	p := len(x[0])
	if !ok || k < int64(p) || k > int64(len(x)) {
		return r80Err(al.Invalid)
	}
	var contrast []*big.Rat
	if cMode {
		c, e := r80Ints(ctx, in["contrast"], p, p)
		if e != nil {
			return nil, e
		}
		contrast = s82Rats(c)
	}
	var best *big.Rat
	var chosen []int
	e = r80Combinations(ctx, len(x), int(k), func(ids []int) error {
		g := s82Gram(x, ids, nil)
		det, e := r80Det(ctx, g)
		if e != nil {
			return e
		}
		if det.Sign() == 0 {
			return nil
		}
		score := r80R(0)
		if cMode {
			sol, e := s82SolveCopy(ctx, g, contrast)
			if e != nil {
				return e
			}
			score = s82Dot(contrast, sol)
		} else {
			for j := 0; j < p; j++ {
				b := make([]*big.Rat, p)
				for i := range b {
					b[i] = r80R(0)
				}
				b[j] = r80R(1)
				sol, e := s82SolveCopy(ctx, g, b)
				if e != nil {
					return e
				}
				score.Add(score, sol[j])
			}
		}
		score.Mul(score, r80R(k))
		if best == nil || score.Cmp(best) < 0 {
			best = score
			chosen = append([]int(nil), ids...)
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	if best == nil {
		return r80Err(al.Invalid)
	}
	return wave12Finish(ctx, map[string]any{"selected": r80Ord(chosen), "objective": best.RatString()})
}
func s82AOptimal(ctx context.Context, in al.Inputs) (any, error) { return s82Optimal(ctx, in, false) }
func s82COptimal(ctx context.Context, in al.Inputs) (any, error) { return s82Optimal(ctx, in, true) }
func s82Abs(a *big.Rat) *big.Rat                                 { return new(big.Rat).Abs(a) }
func s82LHS(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := s82Rows(ctx, in["ranks"], 1, 64, 1, 8, true)
	if e != nil {
		return nil, e
	}
	n, p := len(rows), len(rows[0])
	seen := make([]map[int64]bool, p)
	for j := range seen {
		seen[j] = map[int64]bool{}
	}
	x := [][]*big.Rat{}
	for _, row := range rows {
		z := []*big.Rat{}
		for j, v := range row {
			if v < 0 || v >= int64(n) || seen[j][v] {
				return r80Err(al.Invalid)
			}
			seen[j][v] = true
			z = append(z, new(big.Rat).SetFrac64(2*v+1, int64(2*n)))
		}
		x = append(x, z)
	}
	half := new(big.Rat).SetFrac64(1, 2)
	base := r80R(1)
	for j := 0; j < p; j++ {
		base.Mul(base, new(big.Rat).SetFrac64(13, 12))
	}
	s1, s2 := r80R(0), r80R(0)
	for _, a := range x {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		prod := r80R(1)
		for _, v := range a {
			d := s82Abs(r80Sub(v, half))
			prod.Mul(prod, r80Sub(r80Add(r80R(1), r80Mul(half, d)), r80Mul(half, r80Sq(d))))
		}
		s1.Add(s1, prod)
		for _, b := range x {
			prod := r80R(1)
			for j, v := range a {
				z := r80Add(r80R(1), r80Mul(half, r80Add(s82Abs(r80Sub(v, half)), s82Abs(r80Sub(b[j], half)))))
				prod.Mul(prod, r80Sub(z, r80Mul(half, s82Abs(r80Sub(v, b[j])))))
			}
			s2.Add(s2, prod)
		}
	}
	result := r80Add(r80Sub(base, r80Mul(new(big.Rat).SetFrac64(2, int64(n)), s1)), r80Mul(new(big.Rat).SetFrac64(1, int64(n*n)), s2))
	return wave12Finish(ctx, map[string]any{"rows": int64(n), "dimensions": int64(p), "centered_l2_discrepancy_squared": result.RatString()})
}
func s82OA(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := s82Rows(ctx, in["runs"], 1, 256, 1, 10, true)
	if e != nil {
		return nil, e
	}
	l, a := s82Int(in, "levels")
	t, b := s82Int(in, "strength")
	p := len(rows[0])
	if !a || !b || l < 2 || l > 8 || t < 1 || t > int64(p) {
		return r80Err(al.Invalid)
	}
	cells := int64(1)
	for j := int64(0); j < t; j++ {
		cells *= l
		if cells > 256 {
			return r80Err(al.Limit)
		}
	}
	for _, r := range rows {
		for _, v := range r {
			if v < 0 || v >= l {
				return r80Err(al.Invalid)
			}
		}
	}
	out := []any{}
	balanced := true
	expected := new(big.Rat).SetFrac64(int64(len(rows)), cells)
	e = r80Combinations(ctx, p, int(t), func(ids []int) error {
		if (len(out)+1)*int(cells) > 16384 {
			return al.Reject(al.Limit)
		}
		count := make([]int64, cells)
		for _, r := range rows {
			idx := int64(0)
			for _, j := range ids {
				idx = idx*l + r[j]
			}
			count[idx]++
		}
		maxDiff := r80R(0)
		for _, v := range count {
			diff := s82Abs(r80Sub(r80R(v), expected))
			if diff.Cmp(maxDiff) > 0 {
				maxDiff = diff
			}
		}
		if maxDiff.Sign() != 0 {
			balanced = false
		}
		out = append(out, map[string]any{"columns": r80Ord(ids), "counts": r80IntWire(count), "max_absolute_imbalance": maxDiff.RatString()})
		return nil
	})
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, map[string]any{"balanced": balanced, "expected_count": expected.RatString(), "projections": out})
}

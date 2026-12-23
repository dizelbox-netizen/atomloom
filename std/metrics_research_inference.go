package std

import (
	"context"
	"math/big"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerResearchInference(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.binary_brier_decomposition_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "scale": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: inferenceBrier},
		{Descriptor: al.Spec{Name: "metrics.paired_swap_test_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: inferenceSwap},
		{Descriptor: al.Spec{Name: "metrics.wilcoxon_signed_rank_exact_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: inferenceWilcoxon},
		{Descriptor: al.Spec{Name: "metrics.fisher_exact_2x2", Version: "1.0.0", Inputs: al.Ports{"table": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: inferenceFisher},
		{Descriptor: al.Spec{Name: "metrics.mantel_haenszel_odds_ratio_int", Version: "1.0.0", Inputs: al.Ports{"strata": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: inferenceMH},
		{Descriptor: al.Spec{Name: "metrics.rank_prefix_overlap", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array, "depth": al.Int, "persistence": al.Int, "scale": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: inferencePrefix},
		{Descriptor: al.Spec{Name: "metrics.nominal_alpha_int", Version: "1.0.0", Inputs: al.Ports{"units": al.Records, "class_count": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: inferenceAlpha},
	} {
		if e := r.Register(spec); e != nil {
			return e
		}
	}
	return nil
}
func inferenceRat(v *big.Rat) al.Inputs {
	return al.Inputs{"numerator": v.Num().String(), "denominator": v.Denom().String()}
}
func inferenceRatio(n, d *big.Int) al.Inputs { return inferenceRat(new(big.Rat).SetFrac(n, d)) }
func inferenceArray(ctx context.Context, v any, cap int) ([]any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := v.([]any)
	if !ok || len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > cap {
		return nil, al.Reject(al.Limit)
	}
	return rows, nil
}
func inferenceRow(ctx context.Context, row any, names ...string) ([]int64, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	r, ok := row.(al.Inputs)
	if !ok || len(r) != len(names) {
		return nil, al.Reject(al.Invalid)
	}
	x := make([]int64, len(names))
	for i, k := range names {
		v, ok := r[k].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		x[i] = v
	}
	return x, nil
}
func inferenceFinish(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func inferenceSquare(r *big.Rat) *big.Rat { return new(big.Rat).Mul(r, r) }
func inferenceBrier(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["rows"], 1024)
	if e != nil {
		return nil, e
	}
	scale, ok := in["scale"].(int64)
	if len(in) != 2 || !ok || scale <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	type bucket struct{ count, pos int64 }
	groups := map[int64]bucket{}
	positive := int64(0)
	sse := new(big.Int)
	for _, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, rok := v.(al.Inputs)
		s, sok := row["score"].(int64)
		a, aok := row["actual"].(bool)
		if !rok || len(row) != 2 || !sok || !aok || s < 0 || s > scale {
			return nil, al.Reject(al.Invalid)
		}
		b := groups[s]
		b.count++
		d := big.NewInt(s)
		if a {
			b.pos++
			positive++
			d.Sub(d, big.NewInt(scale))
		}
		groups[s] = b
		sse.Add(sse, d.Mul(d, d))
	}
	n := int64(len(raw))
	global := big.NewRat(positive, n)
	reliability, resolution := new(big.Rat), new(big.Rat)
	for s, b := range groups {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		weight, obs := big.NewRat(b.count, n), big.NewRat(b.pos, b.count)
		reliability.Add(reliability, new(big.Rat).Mul(weight, inferenceSquare(new(big.Rat).Sub(big.NewRat(s, scale), obs))))
		resolution.Add(resolution, new(big.Rat).Mul(weight, inferenceSquare(new(big.Rat).Sub(obs, global))))
	}
	unc := new(big.Rat).Mul(global, new(big.Rat).Sub(big.NewRat(1, 1), global))
	den := new(big.Int).Mul(big.NewInt(scale), big.NewInt(scale))
	den.Mul(den, big.NewInt(n))
	return inferenceFinish(ctx, al.Inputs{"count": n, "groups": int64(len(groups)), "positive_count": positive, "brier": inferenceRatio(sse, den), "reliability": inferenceRat(reliability), "resolution": inferenceRat(resolution), "uncertainty": inferenceRat(unc)})
}

type inferenceDifference struct {
	magnitude *big.Int
	positive  bool
}

func inferenceDifferences(ctx context.Context, in al.Inputs, cap int) ([]inferenceDifference, int64, error) {
	raw, e := inferenceArray(ctx, in["rows"], cap)
	if e != nil {
		return nil, 0, e
	}
	if len(in) != 1 {
		return nil, 0, al.Reject(al.Invalid)
	}
	d := make([]inferenceDifference, 0, len(raw))
	var zeros int64
	for _, v := range raw {
		p, e := inferenceRow(ctx, v, "left", "right")
		if e != nil {
			return nil, 0, e
		}
		z := new(big.Int).Sub(big.NewInt(p[1]), big.NewInt(p[0]))
		sgn := z.Sign()
		if sgn == 0 {
			zeros++
			continue
		}
		d = append(d, inferenceDifference{z.Abs(z), sgn > 0})
	}
	return d, zeros, nil
}
func inferenceSwap(ctx context.Context, in al.Inputs) (any, error) {
	d, zeros, e := inferenceDifferences(ctx, in, 16)
	if e != nil {
		return nil, e
	}
	observed, total := new(big.Int), new(big.Int)
	for _, v := range d {
		total.Add(total, v.magnitude)
		if v.positive {
			observed.Add(observed, v.magnitude)
		} else {
			observed.Sub(observed, v.magnitude)
		}
	}
	threshold := new(big.Int).Abs(observed)
	extreme := int64(0)
	assignments := int64(1) << len(d)
	// Enumerate all sign assignments by a depth-first walk, one mutable sum.
	var visit func(int, *big.Int) error
	visit = func(i int, sum *big.Int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if i == len(d) {
			if new(big.Int).Abs(sum).Cmp(threshold) >= 0 {
				extreme++
			}
			return nil
		}
		sum.Add(sum, d[i].magnitude)
		if e := visit(i+1, sum); e != nil {
			return e
		}
		sum.Sub(sum, d[i].magnitude)
		sum.Sub(sum, d[i].magnitude)
		if e := visit(i+1, sum); e != nil {
			return e
		}
		sum.Add(sum, d[i].magnitude)
		return nil
	}
	if e := visit(0, new(big.Int)); e != nil {
		return nil, e
	}
	return inferenceFinish(ctx, al.Inputs{"nonzero": int64(len(d)), "zeros": zeros, "observed_sum": observed.String(), "assignments": assignments, "extreme_assignments": extreme, "two_sided_p": inferenceRatio(big.NewInt(extreme), big.NewInt(assignments))})
}
func inferenceWilcoxon(ctx context.Context, in al.Inputs) (any, error) {
	d, zeros, e := inferenceDifferences(ctx, in, 64)
	if e != nil {
		return nil, e
	}
	slices.SortFunc(d, func(a, b inferenceDifference) int { return a.magnitude.Cmp(b.magnitude) })
	weights := make([]int, len(d))
	positive, total := 0, 0
	for i := 0; i < len(d); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		j := i + 1
		for j < len(d) && d[j].magnitude.Cmp(d[i].magnitude) == 0 {
			j++
		}
		rank := i + j + 1
		for k := i; k < j; k++ {
			weights[k] = rank
			total += rank
			if d[k].positive {
				positive += rank
			}
		}
		i = j
	}
	dp := make([]big.Int, total+1)
	dp[0].SetInt64(1)
	reach := 0
	for _, w := range weights {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for s := reach; s >= 0; s-- {
			dp[s+w].Add(&dp[s+w], &dp[s])
		}
		reach += w
	}
	abs := func(v int) int {
		if v < 0 {
			return -v
		}
		return v
	}
	threshold := abs(2*positive - total)
	extreme := new(big.Int)
	for s := 0; s <= total; s++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if abs(2*s-total) >= threshold {
			extreme.Add(extreme, &dp[s])
		}
	}
	assignments := new(big.Int).Lsh(big.NewInt(1), uint(len(d)))
	return inferenceFinish(ctx, al.Inputs{"nonzero": int64(len(d)), "zeros": zeros, "positive_rank_twice": int64(positive), "negative_rank_twice": int64(total - positive), "assignments": assignments.String(), "extreme_assignments": extreme.String(), "two_sided_p": inferenceRatio(extreme, assignments)})
}
func inferenceFisher(ctx context.Context, in al.Inputs) (any, error) {
	v, e := inferenceRow(ctx, in["table"], "a", "b", "c", "d")
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	var n int64
	for _, x := range v {
		if x < 0 {
			return nil, al.Reject(al.Invalid)
		}
		if x > 512-n {
			return nil, al.Reject(al.Limit)
		}
		n += x
	}
	if n == 0 {
		return nil, al.Reject(al.Invalid)
	}
	r1, r2, c1 := v[0]+v[1], v[2]+v[3], v[0]+v[2]
	weight := func(a int64) *big.Int {
		return new(big.Int).Mul(new(big.Int).Binomial(r1, a), new(big.Int).Binomial(r2, c1-a))
	}
	obs := weight(v[0])
	sum := new(big.Int)
	lower, upper := max(int64(0), c1-r2), min(r1, c1)
	for a := lower; a <= upper; a++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		w := weight(a)
		if w.Cmp(obs) <= 0 {
			sum.Add(sum, w)
		}
	}
	den := new(big.Int).Binomial(n, c1)
	return inferenceFinish(ctx, al.Inputs{"total": n, "possible_tables": upper - lower + 1, "observed_probability": inferenceRatio(obs, den), "two_sided_p": inferenceRatio(sum, den)})
}
func inferenceMH(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["strata"], 128)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	num, den := new(big.Rat), new(big.Rat)
	for _, r := range raw {
		v, e := inferenceRow(ctx, r, "a", "b", "c", "d")
		if e != nil {
			return nil, e
		}
		n := new(big.Int)
		for _, x := range v {
			if x < 0 {
				return nil, al.Reject(al.Invalid)
			}
			n.Add(n, big.NewInt(x))
		}
		if n.Sign() == 0 {
			return nil, al.Reject(al.Invalid)
		}
		num.Add(num, new(big.Rat).SetFrac(new(big.Int).Mul(big.NewInt(v[0]), big.NewInt(v[3])), n))
		den.Add(den, new(big.Rat).SetFrac(new(big.Int).Mul(big.NewInt(v[1]), big.NewInt(v[2])), n))
	}
	var odds any
	if den.Sign() > 0 {
		odds = inferenceRat(new(big.Rat).Quo(num, den))
	}
	return inferenceFinish(ctx, al.Inputs{"strata": int64(len(raw)), "weighted_cross_ad": inferenceRat(num), "weighted_cross_bc": inferenceRat(den), "odds_ratio": odds})
}
func inferenceKeys(ctx context.Context, raw any) ([]string, error) {
	rows, e := inferenceArray(ctx, raw, 256)
	if e != nil {
		return nil, e
	}
	keys := make([]string, len(rows))
	seen := map[string]bool{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, ok := v.(string)
		if !ok || s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') || strings.IndexFunc(s, unicode.IsControl) >= 0 || seen[s] {
			return nil, al.Reject(al.Invalid)
		}
		if len(s) > 256 {
			return nil, al.Reject(al.Limit)
		}
		seen[s] = true
		keys[i] = s
	}
	return keys, nil
}
func inferencePrefix(ctx context.Context, in al.Inputs) (any, error) {
	x, e := inferenceKeys(ctx, in["left"])
	if e != nil {
		return nil, e
	}
	y, e := inferenceKeys(ctx, in["right"])
	if e != nil {
		return nil, e
	}
	k, kok := in["depth"].(int64)
	p, pok := in["persistence"].(int64)
	scale, sok := in["scale"].(int64)
	if len(in) != 5 || !kok || !pok || !sok || k < 1 || k > int64(min(len(x), len(y))) || p < 1 || scale <= p {
		return nil, al.Reject(al.Invalid)
	}
	if scale > 1000000 {
		return nil, al.Reject(al.Limit)
	}
	a, b := map[string]bool{}, map[string]bool{}
	overlap := int64(0)
	score, weights, weight, persist := new(big.Rat), new(big.Rat), big.NewRat(1, 1), big.NewRat(p, scale)
	for i := int64(0); i < k; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a[x[i]] = true
		if b[x[i]] {
			overlap++
		}
		b[y[i]] = true
		if a[y[i]] {
			overlap++
		}
		score.Add(score, new(big.Rat).Mul(weight, big.NewRat(overlap, i+1)))
		weights.Add(weights, weight)
		weight.Mul(weight, persist)
	}
	return inferenceFinish(ctx, al.Inputs{"depth": k, "shared_at_depth": overlap, "weighted_prefix_overlap": inferenceRat(score.Quo(score, weights))})
}
func inferenceAlpha(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["units"], 512)
	if e != nil {
		return nil, e
	}
	k, ok := in["class_count"].(int64)
	if len(in) != 2 || !ok || k < 2 || k > 64 {
		return nil, al.Reject(al.Invalid)
	}
	marginal := make([]int64, k)
	var used, total int64
	disagree := new(big.Rat)
	for _, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		if !ok || len(row) != 1 {
			return nil, al.Reject(al.Invalid)
		}
		rs, ok := row["ratings"].([]any)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(rs) > 64 {
			return nil, al.Reject(al.Limit)
		}
		freq := make([]int64, k)
		m := int64(0)
		for _, r := range rs {
			if r == nil {
				continue
			}
			n, ok := r.(int64)
			if !ok || n < 0 || n >= k {
				return nil, al.Reject(al.Invalid)
			}
			freq[n]++
			m++
		}
		if m < 2 {
			continue
		}
		used++
		total += m
		d := m * m
		for j, c := range freq {
			d -= c * c
			marginal[j] += c
		}
		disagree.Add(disagree, big.NewRat(d, m-1))
	}
	var observed, expected, alpha any
	if total > 0 {
		do := new(big.Rat).Quo(disagree, big.NewRat(total, 1))
		n := total * total
		for _, c := range marginal {
			n -= c * c
		}
		de := big.NewRat(n, total*(total-1))
		observed = inferenceRat(do)
		expected = inferenceRat(de)
		if de.Sign() > 0 {
			alpha = inferenceRat(new(big.Rat).Sub(big.NewRat(1, 1), new(big.Rat).Quo(do, de)))
		}
	}
	return inferenceFinish(ctx, al.Inputs{"units": int64(len(raw)), "used_units": used, "usable_ratings": total, "observed_disagreement": observed, "expected_disagreement": expected, "alpha": alpha})
}

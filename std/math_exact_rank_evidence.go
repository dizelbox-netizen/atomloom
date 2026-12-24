package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerExactRankEvidence(r *al.Registry) error {
	for _, s := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.brunner_munzel_statistic_squared_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: rank41Brunner},
		{Descriptor: al.Spec{Name: "metrics.kruskal_wallis_rank_statistic_int", Version: "1.0.0", Inputs: al.Ports{"groups": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: rank41Kruskal},
		{Descriptor: al.Spec{Name: "metrics.fleiss_kappa_int", Version: "1.0.0", Inputs: al.Ports{"counts": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: rank41Fleiss},
		{Descriptor: al.Spec{Name: "metrics.page_ordered_rank_statistic_int", Version: "1.0.0", Inputs: al.Ports{"blocks": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: rank41Page},
		{Descriptor: al.Spec{Name: "metrics.jonckheere_terpstra_ordered_int", Version: "1.0.0", Inputs: al.Ports{"groups": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: rank41Jonckheere},
		{Descriptor: al.Spec{Name: "metrics.quade_matched_rank_statistic_int", Version: "1.0.0", Inputs: al.Ports{"blocks": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: rank41Quade},
	} {
		if e := r.Register(s); e != nil {
			return e
		}
	}
	return nil
}
func rank41R(x int64) *big.Rat { return new(big.Rat).SetInt64(x) }
func rank41Mean(a []*big.Rat) *big.Rat {
	s := new(big.Rat)
	for _, v := range a {
		s.Add(s, v)
	}
	return s.Quo(s, rank41R(int64(len(a))))
}
func rank41Variance(a []*big.Rat, m *big.Rat) *big.Rat {
	s := new(big.Rat)
	for _, v := range a {
		d := new(big.Rat).Sub(v, m)
		s.Add(s, new(big.Rat).Mul(d, d))
	}
	return s.Quo(s, rank41R(int64(len(a)-1)))
}
func rank41Brunner(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraInts(ctx, in["left"], 256)
	if e != nil {
		return nil, e
	}
	b, e := algebraInts(ctx, in["right"], 256)
	if e != nil {
		return nil, e
	}
	m, n := len(a), len(b)
	if len(in) != 2 || m < 2 || n < 2 {
		return nil, al.Reject(al.Invalid)
	}
	ax, by := make([]int64, m), make([]int64, n)
	for i, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j, y := range b {
			var v int64
			if y > x {
				v = 2
			} else if y == x {
				v = 1
			}
			ax[i] += v
			by[j] += v
		}
	}
	p, q := make([]*big.Rat, m), make([]*big.Rat, n)
	for i, v := range ax {
		p[i] = big.NewRat(v, 2*int64(n))
	}
	for i, v := range by {
		q[i] = big.NewRat(v, 2*int64(m))
	}
	effect := rank41Mean(p)
	v1, v2 := rank41Variance(p, effect), rank41Variance(q, effect)
	s1, s2 := new(big.Rat).Quo(v1, rank41R(int64(m))), new(big.Rat).Quo(v2, rank41R(int64(n)))
	se2 := new(big.Rat).Add(s1, s2)
	var stat, df any
	delta := new(big.Rat).Sub(effect, big.NewRat(1, 2))
	if se2.Sign() > 0 {
		stat = inferenceRat(new(big.Rat).Quo(new(big.Rat).Mul(delta, delta), se2))
		den := new(big.Rat).Add(new(big.Rat).Quo(new(big.Rat).Mul(s1, s1), rank41R(int64(m-1))), new(big.Rat).Quo(new(big.Rat).Mul(s2, s2), rank41R(int64(n-1))))
		df = inferenceRat(new(big.Rat).Quo(new(big.Rat).Mul(se2, se2), den))
	}
	return inferenceFinish(ctx, al.Inputs{"effect": inferenceRat(effect), "direction": int64(delta.Sign()), "left_placement_variance": inferenceRat(v1), "right_placement_variance": inferenceRat(v2), "standard_error_squared": inferenceRat(se2), "statistic_squared": stat, "degrees_freedom": df})
}
func rank41Groups(ctx context.Context, in al.Inputs) ([][]int64, error) {
	raw, e := inferenceArray(ctx, in["groups"], 16)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(raw) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	a := make([][]int64, len(raw))
	for i, v := range raw {
		a[i], e = algebraInts(ctx, v, 64)
		if e != nil {
			return nil, e
		}
	}
	return a, nil
}
func rank41Ranks(values []*big.Int) ([]int64, int64) {
	idx := make([]int, len(values))
	for i := range idx {
		idx[i] = i
	}
	sort.Slice(idx, func(i, j int) bool { return values[idx[i]].Cmp(values[idx[j]]) < 0 })
	out := make([]int64, len(idx))
	var ties int64
	for i := 0; i < len(idx); {
		j := i + 1
		for j < len(idx) && values[idx[i]].Cmp(values[idx[j]]) == 0 {
			j++
		}
		t := int64(j - i)
		ties += t*t*t - t
		for _, k := range idx[i:j] {
			out[k] = int64(i + j + 1)
		}
		i = j
	}
	return out, ties
}
func rank41Kruskal(ctx context.Context, in al.Inputs) (any, error) {
	a, e := rank41Groups(ctx, in)
	if e != nil {
		return nil, e
	}
	values := []*big.Int{}
	for _, r := range a {
		for _, v := range r {
			values = append(values, big.NewInt(v))
		}
	}
	ranks, ties := rank41Ranks(values)
	n := int64(len(values))
	sum := new(big.Rat)
	groups := []any{}
	offset := 0
	for _, r := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var s int64
		for _, v := range ranks[offset : offset+len(r)] {
			s += v
		}
		offset += len(r)
		count := int64(len(r))
		sum.Add(sum, big.NewRat(s*s, 4*count))
		groups = append(groups, al.Inputs{"count": count, "rank_sum": inferenceRat(big.NewRat(s, 2))})
	}
	correction := big.NewRat(n*n*n-n-ties, n*n*n-n)
	var stat any
	if correction.Sign() > 0 {
		h := new(big.Rat).Sub(new(big.Rat).Mul(sum, big.NewRat(12, n*(n+1))), rank41R(3*(n+1)))
		stat = inferenceRat(new(big.Rat).Quo(h, correction))
	}
	return inferenceFinish(ctx, al.Inputs{"degrees_freedom": int64(len(a) - 1), "tie_correction": inferenceRat(correction), "statistic": stat, "groups": groups})
}
func rank41Fleiss(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["counts"], 128)
	if e != nil {
		return nil, e
	}
	n, k := len(a), len(a[0])
	if len(in) != 1 || n < 2 || k < 2 {
		return nil, al.Reject(al.Invalid)
	}
	if k > 16 {
		return nil, al.Reject(al.Limit)
	}
	totals := make([]*big.Int, k)
	for j := range totals {
		totals[j] = new(big.Int)
	}
	var raterCount *big.Int
	pairSum := new(big.Int)
	items := []any{}
	for i, row := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, s := new(big.Int), new(big.Int)
		for j, v := range row {
			if v < 0 {
				return nil, al.Reject(al.Invalid)
			}
			x := big.NewInt(v)
			r.Add(r, x)
			totals[j].Add(totals[j], x)
			s.Add(s, new(big.Int).Mul(x, new(big.Int).Sub(x, big.NewInt(1))))
		}
		if i == 0 {
			if r.Cmp(big.NewInt(2)) < 0 {
				return nil, al.Reject(al.Invalid)
			}
			raterCount = r
		} else if r.Cmp(raterCount) != 0 {
			return nil, al.Reject(al.Invalid)
		}
		pairSum.Add(pairSum, s)
		items = append(items, inferenceRatio(s, new(big.Int).Mul(r, new(big.Int).Sub(r, big.NewInt(1)))))
	}
	total := new(big.Int).Mul(raterCount, big.NewInt(int64(n)))
	observed := new(big.Rat).SetFrac(pairSum, new(big.Int).Mul(total, new(big.Int).Sub(raterCount, big.NewInt(1))))
	expected := new(big.Rat)
	props := []any{}
	for _, t := range totals {
		p := new(big.Rat).SetFrac(t, total)
		props = append(props, inferenceRat(p))
		expected.Add(expected, new(big.Rat).Mul(p, p))
	}
	var kappa any
	if expected.Cmp(big.NewRat(1, 1)) < 0 {
		kappa = inferenceRat(new(big.Rat).Quo(new(big.Rat).Sub(observed, expected), new(big.Rat).Sub(big.NewRat(1, 1), expected)))
	}
	return inferenceFinish(ctx, al.Inputs{"raters_per_item": raterCount.String(), "item_agreements": items, "category_proportions": props, "observed_agreement": inferenceRat(observed), "expected_agreement": inferenceRat(expected), "kappa": kappa})
}
func rank41Blocks(ctx context.Context, in al.Inputs) ([][]int64, error) {
	a, e := algebraMatrix(ctx, in["blocks"], 128)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(a) < 2 || len(a[0]) < 3 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a[0]) > 16 {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func rank41RowRanks(row []int64) []int64 {
	v := make([]*big.Int, len(row))
	for i, x := range row {
		v[i] = big.NewInt(x)
	}
	r, _ := rank41Ranks(v)
	return r
}
func rank41Page(ctx context.Context, in al.Inputs) (any, error) {
	a, e := rank41Blocks(ctx, in)
	if e != nil {
		return nil, e
	}
	n, k := int64(len(a)), int64(len(a[0]))
	sums := make([]int64, k)
	for _, r := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j, v := range rank41RowRanks(r) {
			sums[j] += v
		}
	}
	var s int64
	cols := []any{}
	for j, v := range sums {
		s += int64(j+1) * v
		cols = append(cols, inferenceRat(big.NewRat(v, 2)))
	}
	return inferenceFinish(ctx, al.Inputs{"blocks": n, "treatments": k, "rank_sums": cols, "statistic": inferenceRat(big.NewRat(s, 2)), "null_expected": inferenceRat(big.NewRat(n*k*(k+1)*(k+1), 4))})
}
func rank41Jonckheere(ctx context.Context, in al.Inputs) (any, error) {
	a, e := rank41Groups(ctx, in)
	if e != nil {
		return nil, e
	}
	var greater, equal, less int64
	for i, r := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, q := range a[i+1:] {
			for _, x := range r {
				for _, y := range q {
					if y > x {
						greater++
					} else if y == x {
						equal++
					} else {
						less++
					}
				}
			}
		}
	}
	total := greater + equal + less
	return inferenceFinish(ctx, al.Inputs{"concordant": greater, "tied": equal, "discordant": less, "pairs": total, "statistic": inferenceRat(big.NewRat(2*greater+equal, 2)), "null_expected": inferenceRat(big.NewRat(total, 2))})
}
func rank41Quade(ctx context.Context, in al.Inputs) (any, error) {
	a, e := rank41Blocks(ctx, in)
	if e != nil {
		return nil, e
	}
	n, k := int64(len(a)), int64(len(a[0]))
	ranges := make([]*big.Int, len(a))
	for i, r := range a {
		lo, hi := r[0], r[0]
		for _, x := range r {
			if x < lo {
				lo = x
			}
			if x > hi {
				hi = x
			}
		}
		ranges[i] = new(big.Int).Sub(big.NewInt(hi), big.NewInt(lo))
	}
	rangeRanks, _ := rank41Ranks(ranges)
	sums := make([]int64, k)
	var squares int64
	// Scaled score = 4 * actual Q_ij = twice block range rank * centered twice within-rank.
	for i, r := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j, v := range rank41RowRanks(r) {
			q := rangeRanks[i] * (v - (k + 1))
			sums[j] += q
			squares += q * q
		}
	}
	var colSquares int64
	out := []any{}
	for _, v := range sums {
		colSquares += v * v
		out = append(out, inferenceRat(big.NewRat(v, 4)))
	}
	total := big.NewRat(squares, 16)
	between := big.NewRat(colSquares, 16*n)
	within := new(big.Rat).Sub(total, between)
	var f any
	if within.Sign() > 0 {
		f = inferenceRat(new(big.Rat).Quo(new(big.Rat).Mul(between, rank41R(n-1)), within))
	}
	return inferenceFinish(ctx, al.Inputs{"weighted_rank_sums": out, "ss_total": inferenceRat(total), "ss_treatments": inferenceRat(between), "ss_error": inferenceRat(within), "df_treatment": k - 1, "df_error": (n - 1) * (k - 1), "statistic": f})
}

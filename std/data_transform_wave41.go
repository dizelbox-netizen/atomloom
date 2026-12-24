package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerDataTransformWave41(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.build_poststratification_weights_int", Version: "1.0.0", Inputs: al.Ports{"sample": al.Records, "target": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: buildPoststratificationWeights},
		{Descriptor: al.Spec{Name: "records.standardize_stratum_group_means_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "target": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: standardizeStratumGroupMeans},
		{Descriptor: al.Spec{Name: "records.decompose_stratum_group_mean_gap_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: decomposeStratumGroupMeanGap},
		{Descriptor: al.Spec{Name: "records.compute_weighted_effective_sample_size_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: computeWeightedEffectiveSampleSize},
		{Descriptor: al.Spec{Name: "records.compare_weighted_category_balance_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: compareWeightedCategoryBalance},
		{Descriptor: al.Spec{Name: "records.allocate_poststratified_integer_weights_int", Version: "1.0.0", Inputs: al.Ports{"sample": al.Records, "target": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: allocatePoststratifiedIntegerWeights},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave41Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}
func wave41Wire(v *big.Rat) al.Inputs {
	return al.Inputs{"numerator": v.Num().String(), "denominator": v.Denom().String()}
}
func wave41Rat(a, b int64) *big.Rat { return new(big.Rat).SetFrac64(a, b) }
func wave41Target(ctx context.Context, v any) (map[string]int64, []string, *big.Int, error) {
	rows, e := wave12Rows(v)
	if e != nil {
		return nil, nil, nil, e
	}
	if len(rows) == 0 || len(rows) > 128 {
		return nil, nil, nil, al.Reject(al.Invalid)
	}
	p := map[string]int64{}
	keys := make([]string, 0, len(rows))
	total := new(big.Int)
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, nil, nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		k, e := wave12Text(r["stratum"])
		if e != nil {
			return nil, nil, nil, e
		}
		n, ok := r["population"].(int64)
		if len(r) != 2 || !ok || n <= 0 || p[k] > 0 {
			return nil, nil, nil, al.Reject(al.Invalid)
		}
		p[k] = n
		keys = append(keys, k)
		total.Add(total, big.NewInt(n))
	}
	return p, keys, total, nil
}
func buildPoststratificationWeights(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave41Start(ctx, in, 2); e != nil {
		return nil, e
	}
	p, keys, _, e := wave41Target(ctx, in["target"])
	if e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["sample"])
	if e != nil {
		return nil, e
	}
	counts := map[string]int64{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		k, e := wave12Text(r["stratum"])
		if e != nil {
			return nil, e
		}
		if len(r) != 1 || p[k] == 0 {
			return nil, al.Reject(al.Invalid)
		}
		counts[k]++
	}
	out := make([]any, 0, len(keys))
	for _, k := range keys {
		var w any
		status := "uncovered"
		if counts[k] > 0 {
			w = wave41Wire(wave41Rat(p[k], counts[k]))
			status = "covered"
		}
		out = append(out, al.Inputs{"stratum": k, "population": p[k], "sample_count": counts[k], "weight": w, "status": status})
	}
	return wave12Finish(ctx, out)
}

type wave41Mean struct {
	n   int64
	sum *big.Int
}

func wave41Add(m wave41Mean, v int64) wave41Mean {
	if m.sum == nil {
		m.sum = new(big.Int)
	}
	m.n++
	m.sum.Add(m.sum, big.NewInt(v))
	return m
}
func (m wave41Mean) mean() *big.Rat { return new(big.Rat).SetFrac(m.sum, big.NewInt(m.n)) }
func standardizeStratumGroupMeans(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave41Start(ctx, in, 2); e != nil {
		return nil, e
	}
	p, keys, total, e := wave41Target(ctx, in["target"])
	if e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	groups := map[string]map[string]wave41Mean{}
	order := make([]string, 0)
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		k, e := wave12Text(r["stratum"])
		if e != nil {
			return nil, e
		}
		g, e := wave12Text(r["group"])
		if e != nil {
			return nil, e
		}
		v, ok := r["value"].(int64)
		if len(r) != 3 || !ok || p[k] == 0 {
			return nil, al.Reject(al.Invalid)
		}
		if groups[g] == nil {
			groups[g] = map[string]wave41Mean{}
			order = append(order, g)
		}
		groups[g][k] = wave41Add(groups[g][k], v)
	}
	if len(order)*len(keys) > 32768 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(order))
	for _, g := range order {
		sum := new(big.Rat)
		missing := make([]any, 0)
		for _, k := range keys {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			m := groups[g][k]
			if m.n == 0 {
				missing = append(missing, k)
				continue
			}
			term := new(big.Rat).Mul(m.mean(), new(big.Rat).SetFrac(big.NewInt(p[k]), total))
			sum.Add(sum, term)
		}
		var mean any
		if len(missing) == 0 {
			mean = wave41Wire(sum)
		}
		out = append(out, al.Inputs{"group": g, "mean": mean, "missing_strata": missing})
	}
	return wave12Finish(ctx, out)
}
func wave41Means(ctx context.Context, raw any) (map[string]wave41Mean, []string, int64, error) {
	rows, e := wave12Rows(raw)
	if e != nil {
		return nil, nil, 0, e
	}
	if len(rows) == 0 {
		return nil, nil, 0, al.Reject(al.Invalid)
	}
	m := map[string]wave41Mean{}
	keys := make([]string, 0)
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, nil, 0, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		k, e := wave12Text(r["stratum"])
		if e != nil {
			return nil, nil, 0, e
		}
		v, ok := r["value"].(int64)
		if len(r) != 2 || !ok {
			return nil, nil, 0, al.Reject(al.Invalid)
		}
		if m[k].n == 0 {
			keys = append(keys, k)
		}
		m[k] = wave41Add(m[k], v)
	}
	if len(keys) > 128 {
		return nil, nil, 0, al.Reject(al.Limit)
	}
	return m, keys, int64(len(rows)), nil
}
func decomposeStratumGroupMeanGap(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave41Start(ctx, in, 2); e != nil {
		return nil, e
	}
	l, keys, ln, e := wave41Means(ctx, in["left"])
	if e != nil {
		return nil, e
	}
	r, _, rn, e := wave41Means(ctx, in["right"])
	if e != nil {
		return nil, e
	}
	if len(l) != len(r) {
		return nil, al.Reject(al.Invalid)
	}
	comp, within, lmean, rmean := new(big.Rat), new(big.Rat), new(big.Rat), new(big.Rat)
	out := make([]any, 0, len(keys))
	half := wave41Rat(1, 2)
	for _, k := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a, b := l[k], r[k]
		if b.n == 0 {
			return nil, al.Reject(al.Invalid)
		}
		pl, pr := wave41Rat(a.n, ln), wave41Rat(b.n, rn)
		ml, mr := a.mean(), b.mean()
		c := new(big.Rat).Mul(new(big.Rat).Sub(pr, pl), new(big.Rat).Mul(new(big.Rat).Add(mr, ml), half))
		w := new(big.Rat).Mul(new(big.Rat).Mul(new(big.Rat).Add(pr, pl), half), new(big.Rat).Sub(mr, ml))
		comp.Add(comp, c)
		within.Add(within, w)
		lmean.Add(lmean, new(big.Rat).Mul(pl, ml))
		rmean.Add(rmean, new(big.Rat).Mul(pr, mr))
		out = append(out, al.Inputs{"stratum": k, "left_share": wave41Wire(pl), "right_share": wave41Wire(pr), "left_mean": wave41Wire(ml), "right_mean": wave41Wire(mr), "composition": wave41Wire(c), "within": wave41Wire(w)})
	}
	return wave12Finish(ctx, al.Inputs{"left_mean": wave41Wire(lmean), "right_mean": wave41Wire(rmean), "gap": wave41Wire(new(big.Rat).Sub(rmean, lmean)), "composition": wave41Wire(comp), "within": wave41Wire(within), "strata": out})
}
func wave41WeightRows(ctx context.Context, v any, field string) ([]string, []int64, error) {
	rows, e := wave12Rows(v)
	if e != nil {
		return nil, nil, e
	}
	ks := make([]string, 0, len(rows))
	ws := make([]int64, 0, len(rows))
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		k, e := wave12Text(r[field])
		if e != nil {
			return nil, nil, e
		}
		w, ok := r["weight"].(int64)
		if len(r) != 2 || !ok || w < 0 {
			return nil, nil, al.Reject(al.Invalid)
		}
		ks = append(ks, k)
		ws = append(ws, w)
	}
	return ks, ws, nil
}
func computeWeightedEffectiveSampleSize(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave41Start(ctx, in, 1); e != nil {
		return nil, e
	}
	ks, ws, e := wave41WeightRows(ctx, in["rows"], "key")
	if e != nil {
		return nil, e
	}
	type grp struct {
		count   int64
		sum, sq *big.Int
	}
	groups := map[string]grp{}
	keys := make([]string, 0)
	for i, k := range ks {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		g := groups[k]
		if g.sum == nil {
			keys = append(keys, k)
			g = grp{0, new(big.Int), new(big.Int)}
		}
		w := big.NewInt(ws[i])
		g.count++
		g.sum.Add(g.sum, w)
		g.sq.Add(g.sq, new(big.Int).Mul(w, w))
		groups[k] = g
	}
	out := make([]any, 0, len(keys))
	for _, k := range keys {
		g := groups[k]
		var ess any
		if g.sq.Sign() > 0 {
			ess = wave41Wire(new(big.Rat).SetFrac(new(big.Int).Mul(g.sum, g.sum), g.sq))
		}
		out = append(out, al.Inputs{"key": k, "count": g.count, "weight_sum": g.sum.String(), "weight_square_sum": g.sq.String(), "effective_size": ess})
	}
	return wave12Finish(ctx, out)
}
func compareWeightedCategoryBalance(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave41Start(ctx, in, 2); e != nil {
		return nil, e
	}
	lk, lw, e := wave41WeightRows(ctx, in["left"], "category")
	if e != nil {
		return nil, e
	}
	rk, rw, e := wave41WeightRows(ctx, in["right"], "category")
	if e != nil {
		return nil, e
	}
	l, r := map[string]*big.Int{}, map[string]*big.Int{}
	keys := make([]string, 0)
	seen := map[string]bool{}
	aggregate := func(ks []string, ws []int64, dst map[string]*big.Int) *big.Int {
		total := new(big.Int)
		for i, k := range ks {
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
			if dst[k] == nil {
				dst[k] = new(big.Int)
			}
			w := big.NewInt(ws[i])
			dst[k].Add(dst[k], w)
			total.Add(total, w)
		}
		return total
	}
	lt, rt := aggregate(lk, lw, l), aggregate(rk, rw, r)
	if lt.Sign() == 0 || rt.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(keys) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(keys))
	for _, k := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a, b := l[k], r[k]
		lp, rp := new(big.Rat), new(big.Rat)
		if a != nil {
			lp.SetFrac(a, lt)
		}
		if b != nil {
			rp.SetFrac(b, rt)
		}
		out = append(out, al.Inputs{"category": k, "left_present": a != nil, "right_present": b != nil, "left_share": wave41Wire(lp), "right_share": wave41Wire(rp), "difference": wave41Wire(new(big.Rat).Sub(rp, lp))})
	}
	return wave12Finish(ctx, out)
}
func allocatePoststratifiedIntegerWeights(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave41Start(ctx, in, 2); e != nil {
		return nil, e
	}
	p, keys, _, e := wave41Target(ctx, in["target"])
	if e != nil {
		return nil, e
	}
	ks, ws, e := wave41WeightRows(ctx, in["sample"], "stratum")
	if e != nil {
		return nil, e
	}
	groups := map[string][]int{}
	for i, k := range ks {
		if p[k] == 0 {
			return nil, al.Reject(al.Invalid)
		}
		groups[k] = append(groups[k], i)
	}
	alloc := make([]int64, len(ks))
	for _, k := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		is := groups[k]
		total := new(big.Int)
		for _, i := range is {
			total.Add(total, big.NewInt(ws[i]))
		}
		if total.Sign() == 0 {
			return nil, al.Reject(al.Invalid)
		}
		type rank struct {
			i   int
			rem *big.Int
		}
		ranked := make([]rank, 0, len(is))
		left := p[k]
		for _, i := range is {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			q, rem := new(big.Int), new(big.Int)
			q.QuoRem(new(big.Int).Mul(big.NewInt(p[k]), big.NewInt(ws[i])), total, rem)
			alloc[i] = q.Int64()
			left -= alloc[i]
			ranked = append(ranked, rank{i, rem})
		}
		sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].rem.Cmp(ranked[j].rem) > 0 })
		if left < 0 || left >= int64(len(ranked)) {
			return nil, al.Reject(al.Invalid)
		}
		for i := int64(0); i < left; i++ {
			alloc[ranked[i].i]++
		}
	}
	out := make([]any, 0, len(ks))
	for i, k := range ks {
		out = append(out, al.Inputs{"ordinal": int64(i), "stratum": k, "allocated": alloc[i]})
	}
	return wave12Finish(ctx, out)
}

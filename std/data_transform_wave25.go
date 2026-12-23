package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerDataTransformWave25(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.score_explicit_linear_models_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "models": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: scoreExplicitLinearModels},
		{Descriptor: al.Spec{Name: "records.match_weighted_numeric_neighbors_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records, "fields": al.Records, "limit": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: matchWeightedNumericNeighbors},
		{Descriptor: al.Spec{Name: "records.fit_empirical_cdf_table_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "field": al.String}, Output: al.Object, Effect: al.Pure}, Apply: fitEmpiricalCDFTable},
		{Descriptor: al.Spec{Name: "records.apply_empirical_cdf_table_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "field": al.String, "reference": al.Object}, Output: al.Records, Effect: al.Pure}, Apply: applyEmpiricalCDFTable},
		{Descriptor: al.Spec{Name: "records.materialize_pairwise_complete_samples_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "pairs": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: materializePairwiseCompleteSamples},
		{Descriptor: al.Spec{Name: "records.build_group_cross_moment_states_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: buildGroupCrossMomentStates},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave25Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}

type wave25Weight struct {
	f string
	w int64
}

func wave25Weights(raw any, weight string, positive bool, limit int) ([]wave25Weight, error) {
	rows, e := wave12Rows(raw)
	if e != nil {
		return nil, e
	}
	if len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > limit {
		return nil, al.Reject(al.Limit)
	}
	out := make([]wave25Weight, 0, len(rows))
	seen := map[string]bool{}
	for _, raw := range rows {
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		f, e := wave12Text(r["field"])
		if e != nil {
			return nil, e
		}
		w, ok := r[weight].(int64)
		if !ok || seen[f] || positive && w < 1 {
			return nil, al.Reject(al.Invalid)
		}
		seen[f] = true
		out = append(out, wave25Weight{f, w})
	}
	return out, nil
}
func scoreExplicitLinearModels(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave25Start(ctx, in, 2); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	models, e := wave12Rows(in["models"])
	if e != nil {
		return nil, e
	}
	if len(models) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(models) > 16 || len(rows)*len(models) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	type model struct {
		name      string
		intercept int64
		terms     []wave25Weight
	}
	ms := make([]model, 0, len(models))
	seen := map[string]bool{}
	terms := 0
	for _, raw := range models {
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		name, e := wave12Text(r["name"])
		if e != nil {
			return nil, e
		}
		intercept, ok := r["intercept"].(int64)
		if !ok || seen[name] {
			return nil, al.Reject(al.Invalid)
		}
		ws, e := wave25Weights(r["terms"], "coefficient", false, 32)
		if e != nil {
			return nil, e
		}
		seen[name] = true
		terms += len(ws)
		ms = append(ms, model{name, intercept, ws})
	}
	if len(rows)*terms > 32768 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(rows)*len(models))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		for _, m := range ms {
			s := big.NewInt(m.intercept)
			for _, w := range m.terms {
				v, ok := r[w.f].(int64)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				s.Add(s, new(big.Int).Mul(big.NewInt(v), big.NewInt(w.w)))
			}
			out = append(out, al.Inputs{"ordinal": int64(i), "model": m.name, "score": s.String()})
		}
	}
	return wave12Finish(ctx, out)
}
func matchWeightedNumericNeighbors(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave25Start(ctx, in, 4); e != nil {
		return nil, e
	}
	a, e := wave12Rows(in["left"])
	if e != nil {
		return nil, e
	}
	b, e := wave12Rows(in["right"])
	if e != nil {
		return nil, e
	}
	ws, e := wave25Weights(in["fields"], "weight", true, 16)
	if e != nil {
		return nil, e
	}
	limit, ok := in["limit"].(int64)
	if !ok || limit < 1 || limit > 32 {
		return nil, al.Reject(al.Invalid)
	}
	if int64(len(a))*int64(len(b))*int64(len(ws)) > 1<<20 || len(a)*min(int(limit), len(b)) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	parse := func(rows []any) ([][]int64, error) {
		out := make([][]int64, len(rows))
		for i, raw := range rows {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			r := raw.(al.Inputs)
			out[i] = make([]int64, len(ws))
			for j, w := range ws {
				v, ok := r[w.f].(int64)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				out[i][j] = v
			}
		}
		return out, nil
	}
	l, e := parse(a)
	if e != nil {
		return nil, e
	}
	r, e := parse(b)
	if e != nil {
		return nil, e
	}
	type candidate struct {
		j        int
		distance *big.Int
	}
	out := make([]any, 0)
	for i, x := range l {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		scores := make([]candidate, 0, len(r))
		for j, y := range r {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			d := new(big.Int)
			for k, w := range ws {
				z := new(big.Int).Sub(big.NewInt(x[k]), big.NewInt(y[k]))
				z.Mul(z, z)
				z.Mul(z, big.NewInt(w.w))
				d.Add(d, z)
			}
			scores = append(scores, candidate{j, d})
		}
		sort.Slice(scores, func(a, b int) bool {
			c := scores[a].distance.Cmp(scores[b].distance)
			if c != 0 {
				return c < 0
			}
			return scores[a].j < scores[b].j
		})
		for rank, s := range scores[:min(int(limit), len(scores))] {
			out = append(out, al.Inputs{"left_ordinal": int64(i), "right_ordinal": int64(s.j), "rank": int64(rank), "distance_squared": s.distance.String()})
		}
	}
	return wave12Finish(ctx, out)
}
func fitEmpiricalCDFTable(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave25Start(ctx, in, 2); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	f, e := wave12Text(in["field"])
	if e != nil {
		return nil, e
	}
	if len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	counts := map[int64]int64{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, ok := raw.(al.Inputs)[f].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		counts[v]++
	}
	values := make([]int64, 0, len(counts))
	for v := range counts {
		values = append(values, v)
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	bins := make([]any, 0, len(values))
	for _, v := range values {
		bins = append(bins, al.Inputs{"value": v, "count": counts[v]})
	}
	return wave12Finish(ctx, al.Inputs{"total": int64(len(rows)), "bins": bins})
}
func applyEmpiricalCDFTable(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave25Start(ctx, in, 3); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	f, e := wave12Text(in["field"])
	if e != nil {
		return nil, e
	}
	ref, ok := in["reference"].(al.Inputs)
	if !ok || len(ref) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	total, p := ref["total"].(int64)
	if !p || total < 1 || total > 1000000000 {
		return nil, al.Reject(al.Invalid)
	}
	bins, e := wave12Rows(ref["bins"])
	if e != nil {
		return nil, e
	}
	values := make([]int64, 0, len(bins))
	prefix := []int64{0}
	for _, raw := range bins {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		v, p := r["value"].(int64)
		n, q := r["count"].(int64)
		if !p || !q || n < 1 || n > total-prefix[len(prefix)-1] || len(values) > 0 && v <= values[len(values)-1] {
			return nil, al.Reject(al.Invalid)
		}
		values = append(values, v)
		prefix = append(prefix, prefix[len(prefix)-1]+n)
	}
	if prefix[len(prefix)-1] != total {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, p := raw.(al.Inputs)[f].(int64)
		if !p {
			return nil, al.Reject(al.Invalid)
		}
		j := sort.Search(len(values), func(i int) bool { return values[i] >= v })
		eq := int64(0)
		if j < len(values) && values[j] == v {
			eq = prefix[j+1] - prefix[j]
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "less": prefix[j], "equal": eq, "total": total})
	}
	return wave12Finish(ctx, out)
}
func materializePairwiseCompleteSamples(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave25Start(ctx, in, 2); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	pairs, e := wave12Rows(in["pairs"])
	if e != nil {
		return nil, e
	}
	if len(pairs) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(pairs) > 32 || len(rows)*len(pairs) > 32768 {
		return nil, al.Reject(al.Limit)
	}
	type pair struct{ l, r string }
	ps := make([]pair, 0, len(pairs))
	seen := map[pair]bool{}
	for _, raw := range pairs {
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		l, e := wave12Text(r["left_field"])
		if e != nil {
			return nil, e
		}
		rr, e := wave12Text(r["right_field"])
		if e != nil {
			return nil, e
		}
		p := pair{l, rr}
		if l == rr || seen[p] {
			return nil, al.Reject(al.Invalid)
		}
		seen[p] = true
		ps = append(ps, p)
	}
	out := make([]any, 0, len(ps))
	for _, p := range ps {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		samples := make([]any, 0)
		excluded := int64(0)
		for i, raw := range rows {
			r := raw.(al.Inputs)
			a, b := r[p.l], r[p.r]
			l, lp := a.(int64)
			rr, rp := b.(int64)
			if a != nil && !lp || b != nil && !rp {
				return nil, al.Reject(al.Invalid)
			}
			if !lp || !rp {
				excluded++
				continue
			}
			samples = append(samples, al.Inputs{"ordinal": int64(i), "left": l, "right": rr})
		}
		out = append(out, al.Inputs{"left_field": p.l, "right_field": p.r, "samples": samples, "excluded_count": excluded})
	}
	return wave12Finish(ctx, out)
}
func buildGroupCrossMomentStates(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave25Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	type group struct {
		n                int64
		x, y, xx, yy, xy *big.Int
	}
	groups := map[string]*group{}
	order := make([]string, 0)
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave12Text(r["key"])
		if e != nil {
			return nil, e
		}
		x, p := r["left"].(int64)
		y, q := r["right"].(int64)
		if !p || !q {
			return nil, al.Reject(al.Invalid)
		}
		g := groups[k]
		if g == nil {
			g = &group{0, new(big.Int), new(big.Int), new(big.Int), new(big.Int), new(big.Int)}
			groups[k] = g
			order = append(order, k)
		}
		g.n++
		a, b := big.NewInt(x), big.NewInt(y)
		g.x.Add(g.x, a)
		g.y.Add(g.y, b)
		g.xx.Add(g.xx, new(big.Int).Mul(a, a))
		g.yy.Add(g.yy, new(big.Int).Mul(b, b))
		g.xy.Add(g.xy, new(big.Int).Mul(a, b))
	}
	out := make([]any, 0, len(order))
	for _, k := range order {
		g := groups[k]
		out = append(out, al.Inputs{"key": k, "count": g.n, "sum_left": g.x.String(), "sum_right": g.y.String(), "sum_left_squares": g.xx.String(), "sum_right_squares": g.yy.String(), "sum_cross": g.xy.String()})
	}
	return wave12Finish(ctx, out)
}

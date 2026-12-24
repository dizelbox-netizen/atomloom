package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerDecisionWave74(r *al.Registry) error {
	fronts := al.Ports{"approximation": al.Array, "reference": al.Array}
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.dominated_hypervolume_contributions_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Array, "reference_point": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: d74HV},
		{Descriptor: al.Spec{Name: "metrics.directed_additive_epsilon_indicator_int", Version: "1.0.0", Inputs: fronts, Output: al.Object, Effect: al.Pure}, Apply: d74Epsilon},
		{Descriptor: al.Spec{Name: "metrics.inverted_generational_distance_squared_int", Version: "1.0.0", Inputs: fronts, Output: al.Object, Effect: al.Pure}, Apply: d74IGD},
		{Descriptor: al.Spec{Name: "metrics.empirical_attainment_query_int", Version: "1.0.0", Inputs: al.Ports{"runs": al.Array, "queries": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: d74Attainment},
		{Descriptor: al.Spec{Name: "decision.weighted_chebyshev_compromise_int", Version: "1.0.0", Inputs: al.Ports{"costs": al.Array, "weights": al.Array, "ideal": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: d74Cheb},
		{Descriptor: al.Spec{Name: "decision.topsis_vector_normalized_int", Version: "1.0.0", Inputs: al.Ports{"costs": al.Array, "weights": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: d74TOPSIS},
		{Descriptor: al.Spec{Name: "decision.promethee_linear_net_flows_int", Version: "1.0.0", Inputs: al.Ports{"costs": al.Array, "weights": al.Array, "indifference": al.Array, "preference": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: d74Prom},
		{Descriptor: al.Spec{Name: "decision.electre_concordance_veto_int", Version: "1.0.0", Inputs: al.Ports{"costs": al.Array, "weights": al.Array, "veto": al.Array, "concordance_numerator": al.Int, "concordance_denominator": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: d74Electre},
		{Descriptor: al.Spec{Name: "decision.finite_weight_grid_winner_robustness_int", Version: "1.0.0", Inputs: al.Ports{"costs": al.Array, "units": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: d74Grid},
		{Descriptor: al.Spec{Name: "decision.expected_value_sample_information_int", Version: "1.0.0", Inputs: al.Ports{"payoffs": al.Array, "prior_weights": al.Array, "signal_weights": al.Array, "scale": al.Int, "information_cost": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: d74EVSI},
		{Descriptor: al.Spec{Name: "metrics.dolan_more_performance_profiles_int", Version: "1.0.0", Inputs: al.Ports{"costs": al.Array, "thresholds": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: d74Profiles},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func d74Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func d74I(x int64) *big.Int         { return big.NewInt(x) }
func d74R(x int64) *big.Rat         { return new(big.Rat).SetInt64(x) }
func d74Add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func d74Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func d74Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func d74Div(a, b *big.Rat) *big.Rat { return new(big.Rat).Quo(a, b) }
func d74Diff(a, b int64) *big.Int   { return new(big.Int).Sub(d74I(a), d74I(b)) }
func d74Ints(ctx context.Context, v any, min, max int) ([]int64, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	out := make([]int64, len(a))
	for i, v := range a {
		x, ok := v.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = x
	}
	return out, nil
}
func d74Matrix(ctx context.Context, v any, min, max, dim int) ([][]int64, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	out := make([][]int64, len(a))
	for i, v := range a {
		x, e := d74Ints(ctx, v, 1, dim)
		if e != nil {
			return nil, e
		}
		if i > 0 && len(x) != len(out[0]) {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = x
	}
	return out, nil
}
func d74Dominates(a, b []int64) bool {
	for i, v := range a {
		if v > b[i] {
			return false
		}
	}
	return true
}
func d74HV(ctx context.Context, in al.Inputs) (any, error) {
	p, e := d74Matrix(ctx, in["points"], 1, 24, 3)
	if e != nil {
		return nil, e
	}
	dim := len(p[0])
	if dim < 2 {
		return d74Err(al.Invalid)
	}
	ref, e := d74Ints(ctx, in["reference_point"], dim, dim)
	if e != nil {
		return nil, e
	}
	axes := make([][]int64, dim)
	for i, v := range ref {
		seen := map[int64]bool{v: true}
		for _, row := range p {
			if row[i] > v {
				return d74Err(al.Invalid)
			}
			seen[row[i]] = true
		}
		for x := range seen {
			axes[i] = append(axes[i], x)
		}
		sort.Slice(axes[i], func(a, b int) bool { return axes[i][a] < axes[i][b] })
	}
	total := new(big.Int)
	exclusive := make([]*big.Int, len(p))
	for i := range exclusive {
		exclusive[i] = new(big.Int)
	}
	corner := make([]int64, dim)
	var walk func(int, *big.Int) error
	walk = func(k int, vol *big.Int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if k == dim {
			owner := -1
			for i, row := range p {
				if d74Dominates(row, corner) {
					if owner >= 0 {
						owner = -2
						break
					}
					owner = i
				}
			}
			if owner != -1 {
				total.Add(total, vol)
			}
			if owner >= 0 {
				exclusive[owner].Add(exclusive[owner], vol)
			}
			return nil
		}
		for i := 0; i+1 < len(axes[k]); i++ {
			corner[k] = axes[k][i]
			v := new(big.Int).Mul(vol, d74Diff(axes[k][i+1], axes[k][i]))
			if e := walk(k+1, v); e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk(0, d74I(1)); e != nil {
		return nil, e
	}
	out := []any{}
	for i, v := range exclusive {
		out = append(out, al.Inputs{"ordinal": int64(i), "exclusive_volume": v.String()})
	}
	return wave12Finish(ctx, al.Inputs{"hypervolume": total.String(), "contributions": out})
}
func d74Fronts(ctx context.Context, in al.Inputs) ([][]int64, [][]int64, error) {
	a, e := d74Matrix(ctx, in["approximation"], 1, 128, 8)
	if e != nil {
		return nil, nil, e
	}
	b, e := d74Matrix(ctx, in["reference"], 1, 128, 8)
	if e != nil {
		return nil, nil, e
	}
	if len(a[0]) != len(b[0]) {
		return nil, nil, al.Reject(al.Invalid)
	}
	return a, b, nil
}
func d74Epsilon(ctx context.Context, in al.Inputs) (any, error) {
	a, b, e := d74Fronts(ctx, in)
	if e != nil {
		return nil, e
	}
	var worst *big.Int
	var ri, ai int
	for i, r := range b {
		if ctx.Err() != nil {
			return d74Err(al.Canceled)
		}
		var best *big.Int
		win := 0
		for j, p := range a {
			var max *big.Int
			for k, v := range p {
				d := d74Diff(v, r[k])
				if max == nil || d.Cmp(max) > 0 {
					max = d
				}
			}
			if best == nil || max.Cmp(best) < 0 {
				best = max
				win = j
			}
		}
		if worst == nil || best.Cmp(worst) > 0 {
			worst = best
			ri = i
			ai = win
		}
	}
	return wave12Finish(ctx, al.Inputs{"additive_epsilon": worst.String(), "reference_ordinal": int64(ri), "approximation_ordinal": int64(ai)})
}
func d74IGD(ctx context.Context, in al.Inputs) (any, error) {
	a, b, e := d74Fronts(ctx, in)
	if e != nil {
		return nil, e
	}
	sum := new(big.Int)
	out := []any{}
	for i, r := range b {
		if ctx.Err() != nil {
			return d74Err(al.Canceled)
		}
		var best *big.Int
		win := 0
		for j, p := range a {
			s := new(big.Int)
			for k, v := range p {
				d := d74Diff(v, r[k])
				s.Add(s, new(big.Int).Mul(d, d))
			}
			if best == nil || s.Cmp(best) < 0 {
				best = s
				win = j
			}
		}
		sum.Add(sum, best)
		out = append(out, al.Inputs{"reference_ordinal": int64(i), "approximation_ordinal": int64(win), "distance_squared": best.String()})
	}
	return wave12Finish(ctx, al.Inputs{"mean_nearest_squared_distance": new(big.Rat).SetFrac(sum, d74I(int64(len(b)))).RatString(), "matches": out})
}
func d74Attainment(ctx context.Context, in al.Inputs) (any, error) {
	q, e := d74Matrix(ctx, in["queries"], 1, 128, 8)
	if e != nil {
		return nil, e
	}
	raw, ok := in["runs"].([]any)
	if !ok || len(raw) < 1 || len(raw) > 32 {
		return d74Err(al.Invalid)
	}
	runs := [][][]int64{}
	for _, r := range raw {
		x, e := d74Matrix(ctx, r, 0, 64, 8)
		if e != nil {
			return nil, e
		}
		if len(x) > 0 && len(x[0]) != len(q[0]) {
			return d74Err(al.Invalid)
		}
		runs = append(runs, x)
	}
	out := []any{}
	for i, v := range q {
		if ctx.Err() != nil {
			return d74Err(al.Canceled)
		}
		ids := []any{}
		for j, r := range runs {
			for _, p := range r {
				if d74Dominates(p, v) {
					ids = append(ids, int64(j))
					break
				}
			}
		}
		out = append(out, al.Inputs{"query_ordinal": int64(i), "attaining_runs": ids, "attainment_fraction": big.NewRat(int64(len(ids)), int64(len(runs))).RatString()})
	}
	return wave12Finish(ctx, out)
}
func d74Weights(ctx context.Context, v any, n int) ([]*big.Rat, error) {
	w, e := d74Ints(ctx, v, n, n)
	if e != nil {
		return nil, e
	}
	s := new(big.Int)
	for _, x := range w {
		if x < 0 {
			return nil, al.Reject(al.Invalid)
		}
		s.Add(s, d74I(x))
	}
	if s.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]*big.Rat, n)
	for i, v := range w {
		out[i] = new(big.Rat).SetFrac(d74I(v), s)
	}
	return out, nil
}
func d74Cheb(ctx context.Context, in al.Inputs) (any, error) {
	p, e := d74Matrix(ctx, in["costs"], 1, 128, 8)
	if e != nil {
		return nil, e
	}
	dim := len(p[0])
	w, e := d74Weights(ctx, in["weights"], dim)
	if e != nil {
		return nil, e
	}
	ideal, e := d74Ints(ctx, in["ideal"], dim, dim)
	if e != nil {
		return nil, e
	}
	var best *big.Rat
	ids, out := []any{}, []any{}
	for i, row := range p {
		if ctx.Err() != nil {
			return d74Err(al.Canceled)
		}
		max := new(big.Rat)
		for j, v := range row {
			if v < ideal[j] {
				return d74Err(al.Invalid)
			}
			d := d74Mul(w[j], new(big.Rat).SetInt(d74Diff(v, ideal[j])))
			if d.Cmp(max) > 0 {
				max = d
			}
		}
		if best == nil || max.Cmp(best) < 0 {
			best = max
			ids = []any{int64(i)}
		} else if max.Cmp(best) == 0 {
			ids = append(ids, int64(i))
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "score": max.RatString()})
	}
	return wave12Finish(ctx, al.Inputs{"best_score": best.RatString(), "best_ordinals": ids, "scores": out})
}
func d74TOPSIS(ctx context.Context, in al.Inputs) (any, error) {
	p, e := d74Matrix(ctx, in["costs"], 2, 128, 8)
	if e != nil {
		return nil, e
	}
	dim := len(p[0])
	w, e := d74Weights(ctx, in["weights"], dim)
	if e != nil {
		return nil, e
	}
	lo, hi := append([]int64(nil), p[0]...), append([]int64(nil), p[0]...)
	ss := make([]*big.Int, dim)
	for j := range ss {
		ss[j] = new(big.Int)
	}
	for _, r := range p {
		for j, v := range r {
			if v < lo[j] {
				lo[j] = v
			}
			if v > hi[j] {
				hi[j] = v
			}
			ss[j].Add(ss[j], new(big.Int).Mul(d74I(v), d74I(v)))
		}
	}
	plus, minus, scores := make([]*big.Rat, len(p)), make([]*big.Rat, len(p)), make([]*big.Rat, len(p))
	for i, r := range p {
		if ctx.Err() != nil {
			return d74Err(al.Canceled)
		}
		a, b := new(big.Rat), new(big.Rat)
		for j, v := range r {
			if ss[j].Sign() == 0 {
				continue
			}
			weight := d74Div(d74Mul(w[j], w[j]), new(big.Rat).SetInt(ss[j]))
			x, y := d74Diff(v, lo[j]), d74Diff(v, hi[j])
			a.Add(a, d74Mul(weight, new(big.Rat).SetInt(new(big.Int).Mul(x, x))))
			b.Add(b, d74Mul(weight, new(big.Rat).SetInt(new(big.Int).Mul(y, y))))
		}
		plus[i], minus[i] = a, b
		sum := d74Add(a, b)
		if sum.Sign() > 0 {
			scores[i] = d74Div(b, sum)
		}
	}
	// b/(a+b) strictly orders conventional TOPSIS closeness
	// sqrt(b)/(sqrt(a)+sqrt(b)) without square-root rounding.
	ranks := d74Ranks(scores)
	out := []any{}
	for i, s := range scores {
		var v any
		if s != nil {
			v = s.RatString()
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "ideal_distance_squared": plus[i].RatString(), "nadir_distance_squared": minus[i].RatString(), "ranking_ratio": v, "dense_rank": ranks[i]})
	}
	return wave12Finish(ctx, out)
}
func d74Ranks(s []*big.Rat) []any {
	ids := []int{}
	out := make([]any, len(s))
	for i, v := range s {
		if v != nil {
			ids = append(ids, i)
		}
	}
	sort.SliceStable(ids, func(i, j int) bool { return s[ids[i]].Cmp(s[ids[j]]) > 0 })
	rank := int64(0)
	var prev *big.Rat
	for _, i := range ids {
		if prev == nil || s[i].Cmp(prev) != 0 {
			rank++
		}
		out[i] = rank
		prev = s[i]
	}
	return out
}
func d74Prom(ctx context.Context, in al.Inputs) (any, error) {
	p, e := d74Matrix(ctx, in["costs"], 2, 64, 8)
	if e != nil {
		return nil, e
	}
	dim := len(p[0])
	w, e := d74Weights(ctx, in["weights"], dim)
	if e != nil {
		return nil, e
	}
	q, e := d74Ints(ctx, in["indifference"], dim, dim)
	if e != nil {
		return nil, e
	}
	r, e := d74Ints(ctx, in["preference"], dim, dim)
	if e != nil {
		return nil, e
	}
	for i, v := range q {
		if v < 0 || r[i] <= v {
			return d74Err(al.Invalid)
		}
	}
	n := len(p)
	pos, neg, net := make([]*big.Rat, n), make([]*big.Rat, n), make([]*big.Rat, n)
	for i := range pos {
		pos[i] = new(big.Rat)
		neg[i] = new(big.Rat)
	}
	for i, a := range p {
		for j, b := range p {
			if ctx.Err() != nil {
				return d74Err(al.Canceled)
			}
			if i == j {
				continue
			}
			score := new(big.Rat)
			for k, v := range a {
				d := d74Diff(b[k], v)
				if d.Cmp(d74I(q[k])) <= 0 {
					continue
				}
				f := d74R(1)
				if d.Cmp(d74I(r[k])) < 0 {
					f = new(big.Rat).SetFrac(new(big.Int).Sub(d, d74I(q[k])), d74I(r[k]-q[k]))
				}
				score.Add(score, d74Mul(w[k], f))
			}
			pos[i].Add(pos[i], score)
			neg[j].Add(neg[j], score)
		}
	}
	for i := range pos {
		pos[i].Quo(pos[i], d74R(int64(n-1)))
		neg[i].Quo(neg[i], d74R(int64(n-1)))
		net[i] = d74Sub(pos[i], neg[i])
	}
	ranks := d74Ranks(net)
	out := []any{}
	for i, v := range net {
		out = append(out, al.Inputs{"ordinal": int64(i), "positive_flow": pos[i].RatString(), "negative_flow": neg[i].RatString(), "net_flow": v.RatString(), "dense_rank": ranks[i]})
	}
	return wave12Finish(ctx, out)
}
func d74Electre(ctx context.Context, in al.Inputs) (any, error) {
	p, e := d74Matrix(ctx, in["costs"], 2, 32, 8)
	if e != nil {
		return nil, e
	}
	dim := len(p[0])
	w, e := d74Weights(ctx, in["weights"], dim)
	if e != nil {
		return nil, e
	}
	v, e := d74Ints(ctx, in["veto"], dim, dim)
	if e != nil {
		return nil, e
	}
	for _, x := range v {
		if x < 0 {
			return d74Err(al.Invalid)
		}
	}
	a, ok := in["concordance_numerator"].(int64)
	b, bok := in["concordance_denominator"].(int64)
	if !ok || !bok || b <= 0 || a < 0 || a > b {
		return d74Err(al.Invalid)
	}
	cut := big.NewRat(a, b)
	out := []any{}
	for i, x := range p {
		for j, y := range p {
			if ctx.Err() != nil {
				return d74Err(al.Canceled)
			}
			if i == j {
				continue
			}
			c := new(big.Rat)
			veto := []any{}
			for k, u := range x {
				if u <= y[k] {
					c.Add(c, w[k])
				}
				if d74Diff(u, y[k]).Cmp(d74I(v[k])) > 0 {
					veto = append(veto, int64(k))
				}
			}
			out = append(out, al.Inputs{"from": int64(i), "to": int64(j), "concordance": c.RatString(), "veto_criteria": veto, "outranks": len(veto) == 0 && c.Cmp(cut) >= 0})
		}
	}
	return wave12Finish(ctx, out)
}
func d74Grid(ctx context.Context, in al.Inputs) (any, error) {
	p, e := d74Matrix(ctx, in["costs"], 2, 32, 6)
	if e != nil {
		return nil, e
	}
	u, ok := in["units"].(int64)
	if !ok || u < 1 || u > 16 || len(p[0]) < 2 {
		return d74Err(al.Invalid)
	}
	dim := len(p[0])
	chosen := make([]int64, dim)
	strict, possible := make([]int64, len(p)), make([]int64, len(p))
	mass := make([]*big.Rat, len(p))
	for i := range mass {
		mass[i] = new(big.Rat)
	}
	var count int64
	var visit func(int, int64) error
	visit = func(i int, left int64) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if i == dim-1 {
			chosen[i] = left
			count++
			var best *big.Int
			ids := []int{}
			for j, row := range p {
				s := new(big.Int)
				for k, v := range row {
					s.Add(s, new(big.Int).Mul(d74I(v), d74I(chosen[k])))
				}
				if best == nil || s.Cmp(best) < 0 {
					best = s
					ids = []int{j}
				} else if s.Cmp(best) == 0 {
					ids = append(ids, j)
				}
			}
			if len(ids) == 1 {
				strict[ids[0]]++
			}
			for _, j := range ids {
				possible[j]++
				mass[j].Add(mass[j], big.NewRat(1, int64(len(ids))))
			}
			return nil
		}
		for w := int64(0); w <= left; w++ {
			chosen[i] = w
			if e := visit(i+1, left-w); e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(0, u); e != nil {
		return nil, e
	}
	out := []any{}
	for i, v := range mass {
		out = append(out, al.Inputs{"ordinal": int64(i), "strict_wins": strict[i], "possible_wins": possible[i], "tie_split_win_fraction": d74Div(v, d74R(count)).RatString()})
	}
	return wave12Finish(ctx, al.Inputs{"weight_vectors": count, "alternatives": out})
}
func d74EVSI(ctx context.Context, in al.Inputs) (any, error) {
	p, e := d74Matrix(ctx, in["payoffs"], 1, 64, 16)
	if e != nil {
		return nil, e
	}
	states := len(p[0])
	prior, e := d74Ints(ctx, in["prior_weights"], states, states)
	if e != nil {
		return nil, e
	}
	signals, e := d74Matrix(ctx, in["signal_weights"], states, states, 16)
	if e != nil {
		return nil, e
	}
	scale, ok := in["scale"].(int64)
	cost, cok := in["information_cost"].(int64)
	if !ok || !cok || scale <= 0 || cost < 0 {
		return d74Err(al.Invalid)
	}
	sum := new(big.Int)
	for i, v := range prior {
		if v < 0 {
			return d74Err(al.Invalid)
		}
		sum.Add(sum, d74I(v))
		left := scale
		for _, w := range signals[i] {
			if w < 0 || w > left {
				return d74Err(al.Invalid)
			}
			left -= w
		}
		if left != 0 {
			return d74Err(al.Invalid)
		}
	}
	if sum.Sign() == 0 {
		return d74Err(al.Invalid)
	}
	var base *big.Int
	var win int64
	for i, r := range p {
		if ctx.Err() != nil {
			return d74Err(al.Canceled)
		}
		v := new(big.Int)
		for j, x := range r {
			v.Add(v, new(big.Int).Mul(d74I(x), d74I(prior[j])))
		}
		if base == nil || v.Cmp(base) > 0 {
			base = v
			win = int64(i)
		}
	}
	baseValue := new(big.Rat).SetFrac(base, sum)
	totalMass := new(big.Int).Mul(sum, d74I(scale))
	post := new(big.Rat)
	out := []any{}
	for s := range signals[0] {
		if ctx.Err() != nil {
			return d74Err(al.Canceled)
		}
		joint := make([]*big.Int, states)
		mass := new(big.Int)
		for j, v := range prior {
			joint[j] = new(big.Int).Mul(d74I(v), d74I(signals[j][s]))
			mass.Add(mass, joint[j])
		}
		prob := new(big.Rat).SetFrac(mass, totalMass)
		var action, value any
		if mass.Sign() > 0 {
			var best *big.Int
			var winner int64
			for i, r := range p {
				v := new(big.Int)
				for j, x := range r {
					v.Add(v, new(big.Int).Mul(d74I(x), joint[j]))
				}
				if best == nil || v.Cmp(best) > 0 {
					best = v
					winner = int64(i)
				}
			}
			action = winner
			value = new(big.Rat).SetFrac(best, mass).RatString()
			post.Add(post, new(big.Rat).SetFrac(best, totalMass))
		}
		out = append(out, al.Inputs{"signal_ordinal": int64(s), "probability": prob.RatString(), "best_action": action, "conditional_value": value})
	}
	evsi := d74Sub(post, baseValue)
	return wave12Finish(ctx, al.Inputs{"baseline_action": win, "baseline_value": baseValue.RatString(), "value_with_sample_information": post.RatString(), "evsi": evsi.RatString(), "net_evsi": d74Sub(evsi, d74R(cost)).RatString(), "signals": out})
}
func d74Profiles(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return d74Err(al.Canceled)
	}
	raw, ok := in["costs"].([]any)
	if !ok || len(raw) < 1 || len(raw) > 256 {
		return d74Err(al.Invalid)
	}
	n := len(raw)
	dim := 0
	ratios := [][]*big.Rat{}
	var failures int64
	for _, r := range raw {
		if ctx.Err() != nil {
			return d74Err(al.Canceled)
		}
		a, ok := r.([]any)
		if !ok || len(a) < 2 || len(a) > 32 || dim > 0 && len(a) != dim {
			return d74Err(al.Invalid)
		}
		dim = len(a)
		var min int64
		values := make([]int64, dim)
		for j, v := range a {
			if v == nil {
				continue
			}
			x, ok := v.(int64)
			if !ok || x <= 0 {
				return d74Err(al.Invalid)
			}
			values[j] = x
			if min == 0 || x < min {
				min = x
			}
		}
		if min == 0 {
			failures++
		}
		z := make([]*big.Rat, dim)
		for j, v := range values {
			if v > 0 {
				z[j] = big.NewRat(v, min)
			}
		}
		ratios = append(ratios, z)
	}
	rows, e := inferenceArray(ctx, in["thresholds"], 64)
	if e != nil {
		return nil, e
	}
	out := []any{}
	var prev *big.Rat
	for i, r := range rows {
		x, e := inferenceRow(ctx, r, "numerator", "denominator")
		if e != nil {
			return nil, e
		}
		if x[1] <= 0 || x[0] < x[1] {
			return d74Err(al.Invalid)
		}
		cut := big.NewRat(x[0], x[1])
		if prev != nil && cut.Cmp(prev) <= 0 {
			return d74Err(al.Invalid)
		}
		prev = cut
		profiles := []any{}
		for j := 0; j < dim; j++ {
			if ctx.Err() != nil {
				return d74Err(al.Canceled)
			}
			var hits int64
			for _, z := range ratios {
				if z[j] != nil && z[j].Cmp(cut) <= 0 {
					hits++
				}
			}
			profiles = append(profiles, al.Inputs{"algorithm_ordinal": int64(j), "problem_count": hits, "fraction": big.NewRat(hits, int64(n)).RatString()})
		}
		out = append(out, al.Inputs{"threshold_ordinal": int64(i), "threshold": cut.RatString(), "algorithms": profiles})
	}
	return wave12Finish(ctx, al.Inputs{"problem_count": int64(n), "all_failed_problems": failures, "profiles": out})
}

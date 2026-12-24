package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerResearchWave121(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"quality.aggregate_complete_ohlc_intervals_int", al.Ports{"rows": al.Records, "start": al.Int, "end": al.Int, "step": al.Int, "width": al.Int}, r121OHLC},
		{"metrics.ohlc_extremum_order_drawdown_envelope_int", al.Ports{"bars": al.Records}, r121Drawdown},
		{"metrics.interval_average_inverse_concurrency_int", al.Ports{"intervals": al.Records}, r121Uniqueness},
		{"research.combinatorial_purged_group_fold_plan_int", al.Ports{"rows": al.Records, "groups": al.Int, "test_groups": al.Int, "embargo": al.Int}, r121Folds},
		{"metrics.finite_moving_block_mean_distribution_int", al.Ports{"samples": al.Array, "width": al.Int, "blocks": al.Int}, r121Block},
		{"metrics.bartlett_hac_mean_variance_int", al.Ports{"samples": al.Array, "lag": al.Int}, r121HAC},
		{"metrics.block_sign_flip_absolute_sum_exact_int", al.Ports{"blocks": al.Array}, r121Sign},
		{"metrics.binary_likelihood_ratio_capital_path_int", al.Ports{"outcomes": al.Array, "null_probability": al.Int, "alternative_probability": al.Int, "scale": al.Int}, r121LR},
		{"metrics.optimal_convex_two_prediction_squared_mix_int", al.Ports{"rows": al.Records}, r121Mix},
		{"metrics.binary_discrete_threshold_loss_dominance_int", al.Ports{"rows": al.Records, "scale": al.Int}, r121Threshold},
		{"metrics.ordered_categorical_ranked_probability_score_int", al.Ports{"rows": al.Records, "classes": al.Int, "scale": al.Int}, r121RPS},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func r121Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func r121Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func r121N(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func r121Array(v any, min, max int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func r121Ints(v any, min, max int, lo, hi int64) ([]int64, error) {
	a, e := r121Array(v, min, max)
	if e != nil {
		return nil, e
	}
	o := make([]int64, len(a))
	for i, x := range a {
		o[i], e = r121N(x, lo, hi)
		if e != nil {
			return nil, e
		}
	}
	return o, nil
}
func r121Row(v any, keys ...string) (al.Inputs, error) {
	m, ok := v.(al.Inputs)
	if !ok || len(m) != len(keys) {
		return nil, al.Reject(al.Invalid)
	}
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return m, nil
}
func r121Fields(v any, keys ...string) ([]int64, error) {
	m, e := r121Row(v, keys...)
	if e != nil {
		return nil, e
	}
	o := make([]int64, len(keys))
	for i, k := range keys {
		o[i], e = r121N(m[k], -1000000000000000, 1000000000000000)
		if e != nil {
			return nil, e
		}
	}
	return o, nil
}
func r121R(x int64) *big.Rat         { return new(big.Rat).SetInt64(x) }
func r121Q(n, d int64) *big.Rat      { return new(big.Rat).SetFrac64(n, d) }
func r121Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func r121Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func r121Sq(a *big.Rat) *big.Rat     { return r121Mul(a, a) }
func r121OHLC(ctx context.Context, in al.Inputs) (any, error) {
	if e := r121Start(ctx, in, 5); e != nil {
		return nil, e
	}
	a, e := r121Array(in["rows"], 0, 512)
	if e != nil {
		return nil, e
	}
	start, e := r121N(in["start"], -1000000000000000, 1000000000000000)
	if e != nil {
		return nil, e
	}
	end, e := r121N(in["end"], -1000000000000000, 1000000000000000)
	if e != nil {
		return nil, e
	}
	step, e := r121N(in["step"], 1, 1000000000000000)
	if e != nil {
		return nil, e
	}
	width, e := r121N(in["width"], 1, 1000000000000000)
	if e != nil {
		return nil, e
	}
	if end <= start || width%step != 0 || (end-start)%width != 0 {
		return r121Err(al.Invalid)
	}
	if (end-start)/step > 512 || (end-start)/width > 128 {
		return r121Err(al.Limit)
	}
	type bar struct{ count, o, h, l, c int64 }
	bins := make([]bar, (end-start)/width)
	prev := start
	for _, x := range a {
		if ctx.Err() != nil {
			return r121Err(al.Canceled)
		}
		v, e := r121Fields(x, "start", "end", "open", "high", "low", "close")
		if e != nil {
			return nil, e
		}
		s, t, o, h, l, c := v[0], v[1], v[2], v[3], v[4], v[5]
		if s < prev || s < start || t > end || t-s != step || (s-start)%step != 0 || l > o || l > c || h < o || h < c {
			return r121Err(al.Invalid)
		}
		prev = t
		b := &bins[(s-start)/width]
		if b.count == 0 {
			b.o, b.h, b.l = o, h, l
		} else {
			b.h = max(b.h, h)
			b.l = min(b.l, l)
		}
		b.c = c
		b.count++
	}
	rows := []any{}
	for i, b := range bins {
		s := start + int64(i)*width
		row := al.Inputs{"start": s, "end": s + width, "observed": b.count, "expected": width / step, "complete": b.count == width/step, "ohlc": nil}
		if b.count == width/step {
			row["ohlc"] = al.Inputs{"open": b.o, "high": b.h, "low": b.l, "close": b.c}
		}
		rows = append(rows, row)
	}
	return al.Inputs{"rows": rows}, nil
}
func r121Drawdown(ctx context.Context, in al.Inputs) (any, error) {
	if e := r121Start(ctx, in, 1); e != nil {
		return nil, e
	}
	a, e := r121Array(in["bars"], 1, 128)
	if e != nil {
		return nil, e
	}
	var peak, lo, hi int64
	rows := []any{}
	for i, x := range a {
		if ctx.Err() != nil {
			return r121Err(al.Canceled)
		}
		v, e := r121Fields(x, "open", "high", "low", "close")
		if e != nil {
			return nil, e
		}
		o, h, l, c := v[0], v[1], v[2], v[3]
		if l > o || l > c || h < o || h < c {
			return r121Err(al.Invalid)
		}
		if i == 0 {
			peak = o
		}
		calc := func(p int64, path []int64) int64 {
			var dd int64
			for _, y := range path {
				p = max(p, y)
				dd = max(dd, p-y)
			}
			return dd
		}
		a := calc(peak, []int64{o, h, l, c})
		b := calc(peak, []int64{o, l, h, c})
		lo = max(lo, min(a, b))
		hi = max(hi, max(a, b))
		peak = max(peak, h)
		rows = append(rows, al.Inputs{"high_first": a, "low_first": b})
	}
	return al.Inputs{"minimum_max_drawdown": lo, "maximum_max_drawdown": hi, "per_bar": rows}, nil
}
func r121Uniqueness(ctx context.Context, in al.Inputs) (any, error) {
	if e := r121Start(ctx, in, 1); e != nil {
		return nil, e
	}
	a, e := r121Array(in["intervals"], 1, 128)
	if e != nil {
		return nil, e
	}
	iv := make([][]int64, len(a))
	ticks := []int64{}
	for i, x := range a {
		v, e := r121Fields(x, "start", "end")
		if e != nil {
			return nil, e
		}
		if v[1] <= v[0] {
			return r121Err(al.Invalid)
		}
		iv[i] = v
		ticks = append(ticks, v...)
	}
	sort.Slice(ticks, func(i, j int) bool { return ticks[i] < ticks[j] })
	w := make([]*big.Rat, len(a))
	for i := range w {
		w[i] = r121R(0)
	}
	for j := 1; j < len(ticks); j++ {
		if ctx.Err() != nil {
			return r121Err(al.Canceled)
		}
		s, t := ticks[j-1], ticks[j]
		if t == s {
			continue
		}
		n := int64(0)
		for _, v := range iv {
			if v[0] <= s && t <= v[1] {
				n++
			}
		}
		if n == 0 {
			continue
		}
		share := r121Q(t-s, n)
		for i, v := range iv {
			if v[0] <= s && t <= v[1] {
				w[i].Add(w[i], share)
			}
		}
	}
	rows := []any{}
	for i, v := range iv {
		rows = append(rows, al.Inputs{"ordinal": int64(i), "weight": new(big.Rat).Quo(w[i], r121R(v[1]-v[0])).RatString()})
	}
	return al.Inputs{"rows": rows}, nil
}
func r121Folds(ctx context.Context, in al.Inputs) (any, error) {
	if e := r121Start(ctx, in, 4); e != nil {
		return nil, e
	}
	a, e := r121Array(in["rows"], 1, 128)
	if e != nil {
		return nil, e
	}
	g, e := r121N(in["groups"], 2, 10)
	if e != nil {
		return nil, e
	}
	k, e := r121N(in["test_groups"], 1, g-1)
	if e != nil {
		return nil, e
	}
	emb, e := r121N(in["embargo"], 0, 1000000000000000)
	if e != nil {
		return nil, e
	}
	rows := [][]int64{}
	seen := make([]bool, g)
	for _, x := range a {
		v, e := r121Fields(x, "group", "start", "end")
		if e != nil {
			return nil, e
		}
		if v[0] < 0 || v[0] >= g || v[2] <= v[1] {
			return r121Err(al.Invalid)
		}
		seen[v[0]] = true
		rows = append(rows, v)
	}
	for _, ok := range seen {
		if !ok {
			return r121Err(al.Invalid)
		}
	}
	out := []any{}
	for mask := int64(1); mask < 1<<g; mask++ {
		if ctx.Err() != nil {
			return r121Err(al.Canceled)
		}
		testGroups := []any{}
		for j := int64(0); j < g; j++ {
			if mask&(1<<j) != 0 {
				testGroups = append(testGroups, j)
			}
		}
		if int64(len(testGroups)) != k {
			continue
		}
		test, train, purged := []any{}, []any{}, []any{}
		for i, v := range rows {
			if mask&(1<<v[0]) != 0 {
				test = append(test, int64(i))
				continue
			}
			bad := false
			for _, w := range rows {
				if mask&(1<<w[0]) != 0 && v[1] < w[2]+emb && w[1] < v[2] {
					bad = true
					break
				}
			}
			if bad {
				purged = append(purged, int64(i))
			} else {
				train = append(train, int64(i))
			}
		}
		out = append(out, al.Inputs{"test_groups": testGroups, "test": test, "train": train, "purged": purged})
	}
	return al.Inputs{"folds": out}, nil
}
func r121Block(ctx context.Context, in al.Inputs) (any, error) {
	if e := r121Start(ctx, in, 3); e != nil {
		return nil, e
	}
	s, e := r121Ints(in["samples"], 1, 128, -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	width, e := r121N(in["width"], 1, int64(len(s)))
	if e != nil {
		return nil, e
	}
	blocks, e := r121N(in["blocks"], 1, 16)
	if e != nil {
		return nil, e
	}
	sums := []int64{}
	for i := 0; i+int(width) <= len(s); i++ {
		var n int64
		for _, v := range s[i : i+int(width)] {
			n += v
		}
		sums = append(sums, n)
	}
	total := int64(1)
	for j := int64(0); j < blocks; j++ {
		if total > 65536/int64(len(sums)) {
			return r121Err(al.Limit)
		}
		total *= int64(len(sums))
	}
	counts := map[int64]int64{}
	for z := int64(0); z < total; z++ {
		if ctx.Err() != nil {
			return r121Err(al.Canceled)
		}
		var n int64
		q := z
		for j := int64(0); j < blocks; j++ {
			n += sums[q%int64(len(sums))]
			q /= int64(len(sums))
		}
		counts[n]++
		if len(counts) > 4096 {
			return r121Err(al.Limit)
		}
	}
	ks := []int64{}
	for n := range counts {
		ks = append(ks, n)
	}
	sort.Slice(ks, func(i, j int) bool { return ks[i] < ks[j] })
	rows := []any{}
	for _, n := range ks {
		rows = append(rows, al.Inputs{"mean": r121Q(n, width*blocks).RatString(), "count": counts[n], "mass": r121Q(counts[n], total).RatString()})
	}
	return al.Inputs{"total": total, "distribution": rows}, nil
}
func r121HAC(ctx context.Context, in al.Inputs) (any, error) {
	if e := r121Start(ctx, in, 2); e != nil {
		return nil, e
	}
	s, e := r121Ints(in["samples"], 2, 128, -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	lag, e := r121N(in["lag"], 0, int64(len(s)-1))
	if e != nil {
		return nil, e
	}
	var sum int64
	for _, v := range s {
		sum += v
	}
	n := int64(len(s))
	mean := r121Q(sum, n)
	gamma := []any{}
	v := r121R(0)
	for k := int64(0); k <= lag; k++ {
		if ctx.Err() != nil {
			return r121Err(al.Canceled)
		}
		g := r121R(0)
		for i := k; i < n; i++ {
			g.Add(g, r121Mul(r121Sub(r121R(s[i]), mean), r121Sub(r121R(s[i-k]), mean)))
		}
		g.Quo(g, r121R(n))
		gamma = append(gamma, g.RatString())
		if k == 0 {
			v.Set(g)
		} else {
			v.Add(v, r121Mul(g, r121Q(2*(lag+1-k), lag+1)))
		}
	}
	return al.Inputs{"mean": mean.RatString(), "autocovariances": gamma, "long_run_variance": v.RatString(), "mean_variance": new(big.Rat).Quo(v, r121R(n)).RatString()}, nil
}
func r121Sign(ctx context.Context, in al.Inputs) (any, error) {
	if e := r121Start(ctx, in, 1); e != nil {
		return nil, e
	}
	a, e := r121Array(in["blocks"], 1, 16)
	if e != nil {
		return nil, e
	}
	sums := []int64{}
	var obs int64
	for _, x := range a {
		s, e := r121Ints(x, 1, 128, -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		var n int64
		for _, v := range s {
			n += v
		}
		sums = append(sums, n)
		obs += n
	}
	abs := func(x int64) int64 {
		if x < 0 {
			return -x
		}
		return x
	}
	total := int64(1) << len(sums)
	extreme := int64(0)
	for mask := int64(0); mask < total; mask++ {
		if ctx.Err() != nil {
			return r121Err(al.Canceled)
		}
		var n int64
		for i, v := range sums {
			if mask&(1<<i) != 0 {
				n += v
			} else {
				n -= v
			}
		}
		if abs(n) >= abs(obs) {
			extreme++
		}
	}
	return al.Inputs{"observed_sum": obs, "total": total, "extreme": extreme, "two_sided_mass": r121Q(extreme, total).RatString()}, nil
}
func r121LR(ctx context.Context, in al.Inputs) (any, error) {
	if e := r121Start(ctx, in, 4); e != nil {
		return nil, e
	}
	s, e := r121Ints(in["outcomes"], 1, 128, 0, 1)
	if e != nil {
		return nil, e
	}
	scale, e := r121N(in["scale"], 2, 1000000)
	if e != nil {
		return nil, e
	}
	p, e := r121N(in["null_probability"], 1, scale-1)
	if e != nil {
		return nil, e
	}
	q, e := r121N(in["alternative_probability"], 0, scale)
	if e != nil {
		return nil, e
	}
	capital, peak := r121R(1), r121R(1)
	rows := []any{}
	for _, x := range s {
		if ctx.Err() != nil {
			return r121Err(al.Canceled)
		}
		if x == 1 {
			capital.Mul(capital, r121Q(q, p))
		} else {
			capital.Mul(capital, r121Q(scale-q, scale-p))
		}
		if capital.Cmp(peak) > 0 {
			peak.Set(capital)
		}
		rows = append(rows, capital.RatString())
	}
	return al.Inputs{"capital": rows, "peak": peak.RatString()}, nil
}
func r121Mix(ctx context.Context, in al.Inputs) (any, error) {
	if e := r121Start(ctx, in, 1); e != nil {
		return nil, e
	}
	a, e := r121Array(in["rows"], 1, 128)
	if e != nil {
		return nil, e
	}
	aa, ab := r121R(0), r121R(0)
	data := [][]int64{}
	for _, x := range a {
		if ctx.Err() != nil {
			return r121Err(al.Canceled)
		}
		v, e := r121Fields(x, "actual", "left", "right")
		if e != nil {
			return nil, e
		}
		d := r121R(v[1] - v[2])
		aa.Add(aa, r121Sq(d))
		ab.Add(ab, r121Mul(d, r121R(v[0]-v[2])))
		data = append(data, v)
	}
	w := r121R(0)
	unique := aa.Sign() != 0
	if unique {
		w.Quo(ab, aa)
		if w.Sign() < 0 {
			w.SetInt64(0)
		}
		if w.Cmp(r121R(1)) > 0 {
			w.SetInt64(1)
		}
	}
	sse := r121R(0)
	for _, v := range data {
		p := r121R(v[2])
		p.Add(p, r121Mul(w, r121R(v[1]-v[2])))
		sse.Add(sse, r121Sq(r121Sub(p, r121R(v[0]))))
	}
	var weight any
	if unique {
		weight = w.RatString()
	}
	return al.Inputs{"unique": unique, "left_weight": weight, "sse": sse.RatString()}, nil
}
func r121Threshold(ctx context.Context, in al.Inputs) (any, error) {
	if e := r121Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := r121Array(in["rows"], 1, 128)
	if e != nil {
		return nil, e
	}
	scale, e := r121N(in["scale"], 1, 128)
	if e != nil {
		return nil, e
	}
	data := [][]int64{}
	for _, x := range a {
		v, e := r121Fields(x, "actual", "left", "right")
		if e != nil {
			return nil, e
		}
		if v[0] < 0 || v[0] > 1 || v[1] < 0 || v[1] > scale || v[2] < 0 || v[2] > scale {
			return r121Err(al.Invalid)
		}
		data = append(data, v)
	}
	rows := []any{}
	leftBetter, rightBetter := false, false
	for c := int64(1); c <= scale; c++ {
		if ctx.Err() != nil {
			return r121Err(al.Canceled)
		}
		loss := func(y, p int64) int64 {
			if y == 0 && p >= c {
				return c
			}
			if y == 1 && p < c {
				return scale - c
			}
			return 0
		}
		var l, r int64
		for _, v := range data {
			l += loss(v[0], v[1])
			r += loss(v[0], v[2])
		}
		leftBetter = leftBetter || l < r
		rightBetter = rightBetter || r < l
		den := scale * int64(len(data))
		rows = append(rows, al.Inputs{"threshold": c, "left_loss": r121Q(l, den).RatString(), "right_loss": r121Q(r, den).RatString()})
	}
	relation := "equal"
	if leftBetter && rightBetter {
		relation = "crossing"
	} else if leftBetter {
		relation = "left_dominates"
	} else if rightBetter {
		relation = "right_dominates"
	}
	return al.Inputs{"profile": rows, "relation": relation}, nil
}
func r121RPS(ctx context.Context, in al.Inputs) (any, error) {
	if e := r121Start(ctx, in, 3); e != nil {
		return nil, e
	}
	a, e := r121Array(in["rows"], 1, 128)
	if e != nil {
		return nil, e
	}
	classes, e := r121N(in["classes"], 2, 32)
	if e != nil {
		return nil, e
	}
	scale, e := r121N(in["scale"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	total := r121R(0)
	for _, x := range a {
		if ctx.Err() != nil {
			return r121Err(al.Canceled)
		}
		m, e := r121Row(x, "actual", "probabilities")
		if e != nil {
			return nil, e
		}
		y, e := r121N(m["actual"], 0, classes-1)
		if e != nil {
			return nil, e
		}
		p, e := r121Ints(m["probabilities"], int(classes), int(classes), 0, scale)
		if e != nil {
			return nil, e
		}
		var sum int64
		for _, v := range p {
			sum += v
		}
		if sum != scale {
			return r121Err(al.Invalid)
		}
		sum = 0
		score := r121R(0)
		for j := int64(0); j < classes-1; j++ {
			sum += p[j]
			target := int64(0)
			if y <= j {
				target = scale
			}
			score.Add(score, r121Sq(r121Q(sum-target, scale)))
		}
		score.Quo(score, r121R(classes-1))
		total.Add(total, score)
		rows = append(rows, score.RatString())
	}
	return al.Inputs{"scores": rows, "mean": new(big.Rat).Quo(total, r121R(int64(len(a)))).RatString()}, nil
}

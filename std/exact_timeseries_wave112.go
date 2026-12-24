package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerTimeseriesWave112(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"metrics.masked_local_quadratic_derivatives_int", al.Ports{"samples": al.Array, "centers": al.Array, "radius": al.Int}, t112Quadratic},
		{"metrics.training_phase_median_holdout_int", al.Ports{"samples": al.Array, "period": al.Int, "split": al.Int}, t112Season},
		{"metrics.missing_aware_holt_replay_int", al.Ports{"samples": al.Array, "initial_level": al.Int, "initial_trend": al.Int, "alpha": al.Int, "beta": al.Int, "scale": al.Int}, t112Holt},
		{"metrics.fixed_recursive_ar_holdout_int", al.Ports{"samples": al.Array, "split": al.Int, "intercept": al.Int, "coefficients": al.Array, "scale": al.Int}, t112AR},
		{"metrics.nested_lag_regression_holdout_int", al.Ports{"target": al.Array, "predictor": al.Array, "order": al.Int, "split": al.Int}, t112Nested},
		{"metrics.training_continuous_hinge_holdout_int", al.Ports{"samples": al.Array, "breakpoints": al.Array, "split": al.Int}, t112Hinge},
		{"metrics.training_analog_successor_int", al.Ports{"samples": al.Array, "pattern": al.Array, "split": al.Int, "neighbors": al.Int}, t112Analog},
		{"metrics.masked_grid_total_variation_l1_int", al.Ports{"samples": al.Array, "levels": al.Array, "penalty": al.Int}, t112TV},
		{"metrics.overlapping_held_interval_covariance_int", al.Ports{"left": al.Records, "right": al.Records}, t112Held},
		{"metrics.causal_clipped_innovation_replay_int", al.Ports{"samples": al.Array, "initial": al.Int, "clip": al.Int, "gain": al.Int, "scale": al.Int}, t112Clip},
		{"metrics.bounded_increment_missing_bridge_int", al.Ports{"samples": al.Array, "increment": al.Int}, t112Bridge},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func t112Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func t112Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func t112N(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func t112Series(ctx context.Context, v any, min, max int, missing bool) ([]*big.Rat, error) {
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	o := make([]*big.Rat, len(a))
	for i, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if x == nil && missing {
			continue
		}
		n, e := t112N(x, -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		o[i] = t112R(n)
	}
	return o, nil
}
func t112R(x int64) *big.Rat         { return new(big.Rat).SetInt64(x) }
func t112Add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func t112Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func t112Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func t112Abs(a *big.Rat) *big.Rat    { return new(big.Rat).Abs(a) }
func t112Sq(a *big.Rat) *big.Rat     { return t112Mul(a, a) }
func t112String(a *big.Rat) any {
	if a == nil {
		return nil
	}
	return a.RatString()
}
func t112Wire(a []*big.Rat) []any {
	o := make([]any, len(a))
	for i, x := range a {
		o[i] = t112String(x)
	}
	return o
}
func t112Median(a []*big.Rat) *big.Rat {
	if len(a) == 0 {
		return nil
	}
	b := append([]*big.Rat{}, a...)
	sort.Slice(b, func(i, j int) bool { return b[i].Cmp(b[j]) < 0 })
	return new(big.Rat).Quo(t112Add(b[(len(b)-1)/2], b[len(b)/2]), t112R(2))
}
func t112Split(in al.Inputs, n int) (int, error) {
	v, e := t112N(in["split"], 1, int64(n-1))
	return int(v), e
}
func t112Fit(ctx context.Context, x [][]*big.Rat, y []*big.Rat, p int) ([]*big.Rat, error) {
	if len(x) < p {
		return nil, nil
	}
	g := t68Matrix(p)
	b := make([]*big.Rat, p)
	for i := range b {
		b[i] = t112R(0)
	}
	for i, row := range x {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j, v := range row {
			b[j].Add(b[j], t112Mul(v, y[i]))
			for k, w := range row {
				g[j][k].Add(g[j][k], t112Mul(v, w))
			}
		}
	}
	v, e := t68Solve(ctx, g, b)
	if al.CodeOf(e) == al.Invalid {
		return nil, nil
	}
	return v, e
}
func t112Dot(a, b []*big.Rat) *big.Rat {
	o := t112R(0)
	for i, x := range a {
		o.Add(o, t112Mul(x, b[i]))
	}
	return o
}
func t112SSE(x [][]*big.Rat, y, b []*big.Rat) *big.Rat {
	o := t112R(0)
	for i, r := range x {
		o.Add(o, t112Sq(t112Sub(y[i], t112Dot(r, b))))
	}
	return o
}
func t112Quadratic(ctx context.Context, in al.Inputs) (any, error) {
	if e := t112Start(ctx, in, 3); e != nil {
		return nil, e
	}
	s, e := t112Series(ctx, in["samples"], 1, 128, true)
	if e != nil {
		return nil, e
	}
	c, e := r80Ints(ctx, in["centers"], 1, 128)
	if e != nil {
		return nil, e
	}
	rad, e := t112N(in["radius"], 1, 32)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	for _, center := range c {
		if center < 0 || center >= int64(len(s)) {
			return t112Err(al.Invalid)
		}
		x := [][]*big.Rat{}
		y := []*big.Rat{}
		for i, v := range s {
			n := int64(i) - center
			if n >= -rad && n <= rad && v != nil {
				x = append(x, []*big.Rat{t112R(1), t112R(n), t112R(n * n)})
				y = append(y, v)
			}
		}
		b, e := t112Fit(ctx, x, y, 3)
		if e != nil {
			return nil, e
		}
		r := al.Inputs{"center": center, "observations": len(y), "level": nil, "slope": nil, "curvature": nil}
		if b != nil {
			r["level"] = b[0].RatString()
			r["slope"] = b[1].RatString()
			r["curvature"] = t112Mul(b[2], t112R(2)).RatString()
		}
		rows = append(rows, r)
	}
	return wave12Finish(ctx, al.Inputs{"rows": rows})
}
func t112Season(ctx context.Context, in al.Inputs) (any, error) {
	if e := t112Start(ctx, in, 3); e != nil {
		return nil, e
	}
	s, e := t112Series(ctx, in["samples"], 2, 128, true)
	if e != nil {
		return nil, e
	}
	split, e := t112Split(in, len(s))
	if e != nil {
		return nil, e
	}
	per, e := t112N(in["period"], 1, 32)
	if e != nil {
		return nil, e
	}
	p := int(per)
	g := make([][]*big.Rat, p)
	for i, v := range s[:split] {
		if v != nil {
			g[i%p] = append(g[i%p], v)
		}
	}
	med := make([]*big.Rat, p)
	counts := make([]int, p)
	for i, v := range g {
		med[i] = t112Median(v)
		counts[i] = len(v)
	}
	rows := []any{}
	sum := t112R(0)
	n := 0
	for i := split; i < len(s); i++ {
		if ctx.Err() != nil {
			return t112Err(al.Canceled)
		}
		var err any
		if s[i] != nil && med[i%p] != nil {
			a := t112Abs(t112Sub(s[i], med[i%p]))
			sum.Add(sum, a)
			err = a.RatString()
			n++
		}
		rows = append(rows, al.Inputs{"index": i, "baseline": t112String(med[i%p]), "actual": t112String(s[i]), "absolute_error": err})
	}
	var mae any
	if n > 0 {
		mae = new(big.Rat).Quo(sum, t112R(int64(n))).RatString()
	}
	return wave12Finish(ctx, al.Inputs{"phase_medians": t112Wire(med), "training_counts": counts, "holdout": rows, "scored": n, "mae": mae})
}
func t112Weights(in al.Inputs, keys ...string) ([]*big.Rat, error) {
	sc, e := t112N(in["scale"], 1, 1000)
	if e != nil {
		return nil, e
	}
	out := []*big.Rat{}
	for _, k := range keys {
		n, e := t112N(in[k], 0, sc)
		if e != nil {
			return nil, e
		}
		out = append(out, new(big.Rat).SetFrac64(n, sc))
	}
	return out, nil
}
func t112Holt(ctx context.Context, in al.Inputs) (any, error) {
	if e := t112Start(ctx, in, 6); e != nil {
		return nil, e
	}
	s, e := t112Series(ctx, in["samples"], 1, 64, true)
	if e != nil {
		return nil, e
	}
	a, e := t112N(in["initial_level"], -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	b, e := t112N(in["initial_trend"], -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	w, e := t112Weights(in, "alpha", "beta")
	if e != nil {
		return nil, e
	}
	l, tr := t112R(a), t112R(b)
	rows := []any{}
	for i, v := range s {
		if ctx.Err() != nil {
			return t112Err(al.Canceled)
		}
		pred := t112Add(l, tr)
		var residual any
		if v != nil {
			res := t112Sub(v, pred)
			residual = res.RatString()
			next := t112Add(pred, t112Mul(w[0], res))
			tr = t112Add(tr, t112Mul(w[1], t112Sub(t112Sub(next, l), tr)))
			l = next
		} else {
			l = pred
		}
		rows = append(rows, al.Inputs{"index": i, "prior": pred.RatString(), "residual": residual, "level": l.RatString(), "trend": tr.RatString()})
	}
	return wave12Finish(ctx, al.Inputs{"rows": rows})
}
func t112AR(ctx context.Context, in al.Inputs) (any, error) {
	if e := t112Start(ctx, in, 5); e != nil {
		return nil, e
	}
	s, e := t112Series(ctx, in["samples"], 2, 64, true)
	if e != nil {
		return nil, e
	}
	sp, e := t112Split(in, len(s))
	if e != nil {
		return nil, e
	}
	c, e := t112Series(ctx, in["coefficients"], 1, 6, false)
	if e != nil {
		return nil, e
	}
	scale, e := t112N(in["scale"], 1, 1000)
	if e != nil {
		return nil, e
	}
	it, e := t112N(in["intercept"], -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	if sp < len(c) {
		return t112Err(al.Invalid)
	}
	h := append([]*big.Rat{}, s[:sp]...)
	for _, v := range h[sp-len(c):] {
		if v == nil {
			return t112Err(al.Invalid)
		}
	}
	rows := []any{}
	for i := sp; i < len(s); i++ {
		if ctx.Err() != nil {
			return t112Err(al.Canceled)
		}
		pred := t112R(it)
		for j, b := range c {
			pred.Add(pred, t112Mul(b, h[len(h)-1-j]))
		}
		pred.Quo(pred, t112R(scale))
		h = append(h, pred)
		var err any
		if s[i] != nil {
			err = t112Sub(s[i], pred).RatString()
		}
		rows = append(rows, al.Inputs{"index": i, "prediction": pred.RatString(), "residual": err})
	}
	return wave12Finish(ctx, al.Inputs{"rows": rows})
}
func t112LagRows(s, p []*big.Rat, order, lo, hi int) ([][]*big.Rat, [][]*big.Rat, []*big.Rat, []int) {
	x, z := [][]*big.Rat{}, [][]*big.Rat{}
	y := []*big.Rat{}
	idx := []int{}
	for i := lo; i < hi; i++ {
		if i < order || s[i] == nil {
			continue
		}
		a := []*big.Rat{t112R(1)}
		b := []*big.Rat{}
		ok := true
		for k := 1; k <= order; k++ {
			if s[i-k] == nil || p[i-k] == nil {
				ok = false
				break
			}
			a = append(a, s[i-k])
			b = append(b, p[i-k])
		}
		if ok {
			x = append(x, a)
			z = append(z, append(append([]*big.Rat{}, a...), b...))
			y = append(y, s[i])
			idx = append(idx, i)
		}
	}
	return x, z, y, idx
}
func t112Nested(ctx context.Context, in al.Inputs) (any, error) {
	if e := t112Start(ctx, in, 4); e != nil {
		return nil, e
	}
	s, e := t112Series(ctx, in["target"], 2, 128, true)
	if e != nil {
		return nil, e
	}
	p, e := t112Series(ctx, in["predictor"], len(s), len(s), true)
	if e != nil {
		return nil, e
	}
	o, e := t112N(in["order"], 1, 4)
	if e != nil {
		return nil, e
	}
	sp, e := t112Split(in, len(s))
	if e != nil {
		return nil, e
	}
	a, b, y, idx := t112LagRows(s, p, int(o), 0, sp)
	u, e := t112Fit(ctx, a, y, int(o)+1)
	if e != nil {
		return nil, e
	}
	v, e := t112Fit(ctx, b, y, int(2*o)+1)
	if e != nil {
		return nil, e
	}
	if u == nil || v == nil {
		return t112Err(al.Invalid)
	}
	ha, hb, hy, hidx := t112LagRows(s, p, int(o), sp, len(s))
	var us, vs any
	if len(hy) > 0 {
		us = t112SSE(ha, hy, u).RatString()
		vs = t112SSE(hb, hy, v).RatString()
	}
	return wave12Finish(ctx, al.Inputs{"training_indices": idx, "holdout_indices": hidx, "restricted": t112Wire(u), "augmented": t112Wire(v), "training_restricted_sse": t112SSE(a, y, u).RatString(), "training_augmented_sse": t112SSE(b, y, v).RatString(), "holdout_restricted_sse": us, "holdout_augmented_sse": vs})
}
func t112HingeRow(i, k int) []*big.Rat {
	v := i - k
	if v < 0 {
		v = 0
	}
	r := []*big.Rat{t112R(1), t112R(int64(i)), t112R(int64(v))}
	return r
}
func t112Hinge(ctx context.Context, in al.Inputs) (any, error) {
	if e := t112Start(ctx, in, 3); e != nil {
		return nil, e
	}
	s, e := t112Series(ctx, in["samples"], 4, 128, true)
	if e != nil {
		return nil, e
	}
	sp, e := t112Split(in, len(s))
	if e != nil {
		return nil, e
	}
	cs, e := r80Ints(ctx, in["breakpoints"], 1, 32)
	if e != nil {
		return nil, e
	}
	seen := map[int64]bool{}
	best := int64(-1)
	var bs *big.Rat
	var coef []*big.Rat
	for _, k := range cs {
		if k <= 0 || k >= int64(sp-1) || seen[k] {
			return t112Err(al.Invalid)
		}
		seen[k] = true
		x := [][]*big.Rat{}
		y := []*big.Rat{}
		for i, v := range s[:sp] {
			if v != nil {
				x = append(x, t112HingeRow(i, int(k)))
				y = append(y, v)
			}
		}
		b, e := t112Fit(ctx, x, y, 3)
		if e != nil {
			return nil, e
		}
		if b == nil {
			continue
		}
		cost := t112SSE(x, y, b)
		if bs == nil || cost.Cmp(bs) < 0 || cost.Cmp(bs) == 0 && k < best {
			bs = cost
			best = k
			coef = b
		}
	}
	if bs == nil {
		return t112Err(al.Invalid)
	}
	rows := []any{}
	for i := sp; i < len(s); i++ {
		pred := t112Dot(t112HingeRow(i, int(best)), coef)
		var err any
		if s[i] != nil {
			err = t112Sub(s[i], pred).RatString()
		}
		rows = append(rows, al.Inputs{"index": i, "prediction": pred.RatString(), "residual": err})
	}
	return wave12Finish(ctx, al.Inputs{"breakpoint": best, "coefficients": t112Wire(coef), "training_sse": bs.RatString(), "holdout": rows})
}
func t112Analog(ctx context.Context, in al.Inputs) (any, error) {
	if e := t112Start(ctx, in, 4); e != nil {
		return nil, e
	}
	s, e := t112Series(ctx, in["samples"], 2, 128, true)
	if e != nil {
		return nil, e
	}
	p, e := t112Series(ctx, in["pattern"], 1, 16, false)
	if e != nil {
		return nil, e
	}
	sp, e := t112Split(in, len(s))
	if e != nil {
		return nil, e
	}
	k, e := t112N(in["neighbors"], 1, 16)
	if e != nil {
		return nil, e
	}
	type cand struct {
		i int
		d *big.Rat
	}
	a := []cand{}
	for i := 0; i+len(p) < sp; i++ {
		if ctx.Err() != nil {
			return t112Err(al.Canceled)
		}
		if s[i+len(p)] == nil {
			continue
		}
		cost := t112R(0)
		ok := true
		for j, v := range p {
			if s[i+j] == nil {
				ok = false
				break
			}
			cost.Add(cost, t112Sq(t112Sub(s[i+j], v)))
		}
		if ok {
			a = append(a, cand{i, cost})
		}
	}
	sort.Slice(a, func(i, j int) bool { c := a[i].d.Cmp(a[j].d); return c < 0 || c == 0 && a[i].i < a[j].i })
	count := len(a)
	if int(k) < len(a) {
		a = a[:k]
	}
	rows := []any{}
	sum := t112R(0)
	for _, v := range a {
		z := s[v.i+len(p)]
		sum.Add(sum, z)
		rows = append(rows, al.Inputs{"start": v.i, "distance_squared": v.d.RatString(), "successor": z.RatString()})
	}
	var mean any
	if len(a) > 0 {
		mean = new(big.Rat).Quo(sum, t112R(int64(len(a)))).RatString()
	}
	return wave12Finish(ctx, al.Inputs{"eligible": count, "neighbors": rows, "mean_successor": mean})
}
func t112TV(ctx context.Context, in al.Inputs) (any, error) {
	if e := t112Start(ctx, in, 3); e != nil {
		return nil, e
	}
	s, e := t112Series(ctx, in["samples"], 1, 128, true)
	if e != nil {
		return nil, e
	}
	l, e := r80Ints(ctx, in["levels"], 1, 16)
	if e != nil {
		return nil, e
	}
	for i, v := range l {
		if v < -1000000 || v > 1000000 || i > 0 && l[i-1] >= v {
			return t112Err(al.Invalid)
		}
	}
	p, e := t112N(in["penalty"], 0, 1000000)
	if e != nil {
		return nil, e
	}
	abs := func(v int64) int64 {
		if v < 0 {
			return -v
		}
		return v
	}
	cost := make([][]int64, len(s))
	back := make([][]int, len(s))
	for i := len(s) - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return t112Err(al.Canceled)
		}
		cost[i] = make([]int64, len(l))
		back[i] = make([]int, len(l))
		for j, v := range l {
			loss := int64(0)
			if s[i] != nil {
				loss = abs(s[i].Num().Int64() - v)
			}
			if i == len(s)-1 {
				cost[i][j] = loss
				continue
			}
			best := int64(-1)
			for k, u := range l {
				z := p*abs(u-v) + cost[i+1][k]
				if best < 0 || z < best {
					best = z
					back[i][j] = k
				}
			}
			cost[i][j] = loss + best
		}
	}
	j := 0
	for k, v := range cost[0] {
		if v < cost[0][j] {
			j = k
		}
	}
	best := cost[0][j]
	path := make([]int64, len(s))
	for i := range s {
		path[i] = l[j]
		j = back[i][j]
	}
	return wave12Finish(ctx, al.Inputs{"objective": best, "levels": path})
}

type t112Interval struct{ a, b, v int64 }

func t112Intervals(ctx context.Context, v any) ([]t112Interval, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > 128 {
		return nil, al.Reject(al.Limit)
	}
	out := []t112Interval{}
	for _, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		s, e := t112N(m["start"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		b, e := t112N(m["end"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		w, e := t112N(m["value"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		if s >= b || len(out) > 0 && out[len(out)-1].b > s {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, t112Interval{s, b, w})
	}
	return out, nil
}
func t112Held(ctx context.Context, in al.Inputs) (any, error) {
	if e := t112Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := t112Intervals(ctx, in["left"])
	if e != nil {
		return nil, e
	}
	b, e := t112Intervals(ctx, in["right"])
	if e != nil {
		return nil, e
	}
	i, j := 0, 0
	w := int64(0)
	x, y, xy := t112R(0), t112R(0), t112R(0)
	for i < len(a) && j < len(b) {
		if ctx.Err() != nil {
			return t112Err(al.Canceled)
		}
		u, v := a[i], b[j]
		lo, hi := u.a, u.b
		if v.a > lo {
			lo = v.a
		}
		if v.b < hi {
			hi = v.b
		}
		if hi > lo {
			dt := hi - lo
			w += dt
			x.Add(x, t112Mul(t112R(dt), t112R(u.v)))
			y.Add(y, t112Mul(t112R(dt), t112R(v.v)))
			xy.Add(xy, t112Mul(t112R(dt), t112Mul(t112R(u.v), t112R(v.v))))
		}
		if u.b <= v.b {
			i++
		}
		if v.b <= u.b {
			j++
		}
	}
	var mx, my, cov any
	if w > 0 {
		p := t112R(w)
		x.Quo(x, p)
		y.Quo(y, p)
		xy.Quo(xy, p)
		mx = x.RatString()
		my = y.RatString()
		cov = t112Sub(xy, t112Mul(x, y)).RatString()
	}
	return wave12Finish(ctx, al.Inputs{"overlap_ticks": w, "left_mean": mx, "right_mean": my, "covariance": cov})
}
func t112Clip(ctx context.Context, in al.Inputs) (any, error) {
	if e := t112Start(ctx, in, 5); e != nil {
		return nil, e
	}
	s, e := t112Series(ctx, in["samples"], 1, 64, true)
	if e != nil {
		return nil, e
	}
	v, e := t112N(in["initial"], -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	c, e := t112N(in["clip"], 0, 1000000)
	if e != nil {
		return nil, e
	}
	g, e := t112Weights(in, "gain")
	if e != nil {
		return nil, e
	}
	cur := t112R(v)
	cap := t112R(c)
	neg := t112R(-c)
	count := 0
	rows := []any{}
	for i, x := range s {
		if ctx.Err() != nil {
			return t112Err(al.Canceled)
		}
		prior := cur.RatString()
		var residual, used any
		clipped := false
		if x != nil {
			r := t112Sub(x, cur)
			z := r
			if z.Cmp(cap) > 0 {
				z = cap
				clipped = true
			} else if z.Cmp(neg) < 0 {
				z = neg
				clipped = true
			}
			if clipped {
				count++
			}
			residual = r.RatString()
			used = z.RatString()
			cur = t112Add(cur, t112Mul(g[0], z))
		}
		rows = append(rows, al.Inputs{"index": i, "prior": prior, "residual": residual, "used": used, "clipped": clipped, "center": cur.RatString()})
	}
	return wave12Finish(ctx, al.Inputs{"clipped_count": count, "rows": rows})
}
func t112Bridge(ctx context.Context, in al.Inputs) (any, error) {
	if e := t112Start(ctx, in, 2); e != nil {
		return nil, e
	}
	s, e := t112Series(ctx, in["samples"], 1, 128, true)
	if e != nil {
		return nil, e
	}
	d, e := t112N(in["increment"], 0, 1000000)
	if e != nil {
		return nil, e
	}
	idx := []int{}
	for i, x := range s {
		if x != nil {
			idx = append(idx, i)
		}
	}
	for i := 1; i < len(idx); i++ {
		a, b := idx[i-1], idx[i]
		if t112Abs(t112Sub(s[b], s[a])).Cmp(t112R(d*int64(b-a))) > 0 {
			return t112Err(al.Conflict)
		}
	}
	rows := []any{}
	for i := range s {
		if ctx.Err() != nil {
			return t112Err(al.Canceled)
		}
		var lo, hi any
		if len(idx) > 0 {
			l, h := int64(-1<<62), int64(1<<62)
			for _, k := range idx {
				dist := i - k
				if dist < 0 {
					dist = -dist
				}
				v := s[k].Num().Int64()
				r := d * int64(dist)
				if v-r > l {
					l = v - r
				}
				if v+r < h {
					h = v + r
				}
			}
			lo, hi = l, h
		}
		rows = append(rows, al.Inputs{"index": i, "lower": lo, "upper": hi})
	}
	return wave12Finish(ctx, al.Inputs{"rows": rows})
}

package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
	"strconv"
	"strings"
)

func registerObservationalWave127(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"metrics.bounded_outcome_manski_ate_bounds_int", al.Ports{"rows": al.Records, "lower": al.Int, "upper": al.Int}, o127Manski},
		{"metrics.lee_monotone_selection_trim_bounds_int", al.Ports{"treated_selected": al.Array, "control_selected": al.Array, "treated_total": al.Int, "control_total": al.Int}, o127Lee},
		{"causal.binary_iv_response_type_ate_bounds_int", al.Ports{"table": al.Array}, o127IV},
		{"causal.monotone_binary_iv_principal_strata_int", al.Ports{"table": al.Array}, o127Monotone},
		{"causal.declared_mediation_g_formula_contrasts_int", al.Ports{"mediator_control": al.Array, "mediator_treated": al.Array, "outcome_control": al.Array, "outcome_treated": al.Array, "scale": al.Int}, o127Mediation},
		{"metrics.staggered_group_time_did_not_yet_controls_int", al.Ports{"units": al.Records}, o127DID},
		{"metrics.supplied_propensity_overlap_balance_int", al.Ports{"rows": al.Records, "scale": al.Int}, o127Balance},
		{"metrics.binary_potential_outcome_benefit_harm_bounds_int", al.Ports{"control_probability": al.Int, "treated_probability": al.Int, "scale": al.Int}, o127Benefit},
		{"metrics.finite_anderson_rubin_assignment_inversion_int", al.Ports{"outcomes": al.Array, "received": al.Array, "observed": al.Array, "assignments": al.Array, "effects": al.Array, "alpha_numerator": al.Int, "alpha_denominator": al.Int}, o127AR},
		{"metrics.supplied_placebo_pre_post_squared_error_rank_int", al.Ports{"units": al.Records, "target": al.Int}, o127Placebo},
		{"metrics.additive_binary_confounding_bias_interval_int", al.Ports{"observed_difference": al.Int, "treated_prevalence": al.Array, "control_prevalence": al.Array, "confounder_effect": al.Array, "scale": al.Int}, o127Bias},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func o127Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func o127Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func o127N(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func o127Array(v any, min, max int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func o127Ints(v any, min, max int, lo, hi int64) ([]int64, error) {
	a, e := o127Array(v, min, max)
	if e != nil {
		return nil, e
	}
	o := make([]int64, len(a))
	for i, x := range a {
		o[i], e = o127N(x, lo, hi)
		if e != nil {
			return nil, e
		}
	}
	return o, nil
}
func o127Row(v any, keys ...string) (al.Inputs, error) {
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
func o127R(x int64) *big.Rat         { return new(big.Rat).SetInt64(x) }
func o127Q(n, d int64) *big.Rat      { return new(big.Rat).SetFrac64(n, d) }
func o127Add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func o127Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func o127Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func o127Div(a, b *big.Rat) *big.Rat { return new(big.Rat).Quo(a, b) }
func o127Manski(ctx context.Context, in al.Inputs) (any, error) {
	if e := o127Start(ctx, in, 3); e != nil {
		return nil, e
	}
	a, e := o127Array(in["rows"], 1, 256)
	if e != nil {
		return nil, e
	}
	lo, e := o127N(in["lower"], -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	hi, e := o127N(in["upper"], -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	if hi < lo {
		return o127Err(al.Invalid)
	}
	var low, high, known int64
	for _, x := range a {
		if ctx.Err() != nil {
			return o127Err(al.Canceled)
		}
		m, e := o127Row(x, "treated", "outcome")
		if e != nil {
			return nil, e
		}
		t, e := o127N(m["treated"], 0, 1)
		if e != nil {
			return nil, e
		}
		if m["outcome"] == nil {
			low += lo - hi
			high += hi - lo
			continue
		}
		y, e := o127N(m["outcome"], lo, hi)
		if e != nil {
			return nil, e
		}
		known++
		if t == 1 {
			low += y - hi
			high += y - lo
		} else {
			low += lo - y
			high += hi - y
		}
	}
	n := int64(len(a))
	return al.Inputs{"lower": o127Q(low, n).RatString(), "upper": o127Q(high, n).RatString(), "observed_outcomes": known, "units": n}, nil
}
func o127Lee(ctx context.Context, in al.Inputs) (any, error) {
	if e := o127Start(ctx, in, 4); e != nil {
		return nil, e
	}
	a, e := o127Ints(in["treated_selected"], 1, 128, -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	b, e := o127Ints(in["control_selected"], 1, 128, -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	nt, e := o127N(in["treated_total"], int64(len(a)), 1000000)
	if e != nil {
		return nil, e
	}
	nc, e := o127N(in["control_total"], int64(len(b)), 1000000)
	if e != nil {
		return nil, e
	}
	if int64(len(a))*nc < int64(len(b))*nt {
		return o127Err(al.Invalid)
	}
	keep := o127Q(nt*int64(len(b)), nc)
	sort.Slice(a, func(i, j int) bool { return a[i] < a[j] })
	trim := func(reverse bool) *big.Rat {
		remaining := new(big.Rat).Set(keep)
		sum := o127R(0)
		for j := 0; j < len(a) && remaining.Sign() > 0; j++ {
			i := j
			if reverse {
				i = len(a) - 1 - j
			}
			take := o127R(1)
			if remaining.Cmp(take) < 0 {
				take.Set(remaining)
			}
			sum.Add(sum, o127Mul(take, o127R(a[i])))
			remaining.Sub(remaining, take)
		}
		return o127Div(sum, keep)
	}
	var sum int64
	for _, x := range b {
		sum += x
	}
	c := o127Q(sum, int64(len(b)))
	return al.Inputs{"retained_treated_mass": keep.RatString(), "control_mean": c.RatString(), "lower": o127Sub(trim(false), c).RatString(), "upper": o127Sub(trim(true), c).RatString()}, nil
}
func o127Table(v any) ([2][4]int64, [2]int64, error) {
	var t [2][4]int64
	var n [2]int64
	a, e := o127Array(v, 2, 2)
	if e != nil {
		return t, n, e
	}
	for i, x := range a {
		row, e := o127Ints(x, 4, 4, 0, 1000000)
		if e != nil {
			return t, n, e
		}
		for j, v := range row {
			t[i][j] = v
			n[i] += v
		}
		if n[i] == 0 {
			return t, n, al.Reject(al.Invalid)
		}
	}
	return t, n, nil
}

type o127FlowArc struct {
	to, rev int
	cap     int64
	cost    *big.Int
}

func o127IVFlow(ctx context.Context, t [2][4]int64, n [2]int64, sign int64) ([]int64, int64, error) {
	gcd := func(a, b int64) int64 {
		for b != 0 {
			a, b = b, a%b
		}
		return a
	}
	D := n[0] / gcd(n[0], n[1]) * n[1]
	g := make([][]o127FlowArc, 10)
	add := func(a, b int, cap int64, c *big.Int) int {
		j := len(g[a])
		k := len(g[b])
		g[a] = append(g[a], o127FlowArc{b, k, cap, new(big.Int).Set(c)})
		g[b] = append(g[b], o127FlowArc{a, j, 0, new(big.Int).Neg(c)})
		return j
	}
	for i := 0; i < 4; i++ {
		add(8, i, t[0][i]*(D/n[0]), big.NewInt(0))
		add(4+i, 9, t[1][i]*(D/n[1]), big.NewInt(0))
	}
	var loc [16][2]int
	radix := big.NewInt(D + 1)
	power := new(big.Int).Exp(radix, big.NewInt(16), nil)
	for k := 0; k < 16; k++ {
		d0, d1, y0, y1 := (k>>3)&1, (k>>2)&1, (k>>1)&1, k&1
		y := [2]int{y0, y1}
		a, b := 2*d0+y[d0], 4+2*d1+y[d1]
		c := new(big.Int).Mul(power, big.NewInt(sign*int64(y1-y0)))
		c.Add(c, new(big.Int).Exp(radix, big.NewInt(int64(15-k)), nil))
		loc[k] = [2]int{a, add(a, b, D, c)}
	}
	sent := int64(0)
	for step := 0; sent < D; step++ {
		if ctx.Err() != nil {
			return nil, D, al.Reject(al.Canceled)
		}
		if step >= 256 {
			return nil, D, al.Reject(al.Limit)
		}
		dist := make([]*big.Int, 10)
		prevNode, prevArc := make([]int, 10), make([]int, 10)
		for i := range prevNode {
			prevNode[i] = -1
		}
		dist[8] = big.NewInt(0)
		for iter := 0; iter < 9; iter++ {
			changed := false
			for a, row := range g {
				if dist[a] == nil {
					continue
				}
				for j, x := range row {
					if x.cap <= 0 {
						continue
					}
					z := new(big.Int).Add(dist[a], x.cost)
					if dist[x.to] == nil || z.Cmp(dist[x.to]) < 0 {
						dist[x.to] = z
						prevNode[x.to] = a
						prevArc[x.to] = j
						changed = true
					}
				}
			}
			if !changed {
				break
			}
		}
		if dist[9] == nil {
			return nil, D, nil
		}
		amount := D - sent
		steps := 0
		for v := 9; v != 8; {
			steps++
			if steps > 10 || prevNode[v] < 0 {
				return nil, D, al.Reject(al.Invalid)
			}
			a, j := prevNode[v], prevArc[v]
			amount = min(amount, g[a][j].cap)
			v = a
		}
		if amount <= 0 {
			return nil, D, al.Reject(al.Invalid)
		}
		for v := 9; v != 8; {
			a, j := prevNode[v], prevArc[v]
			rev := g[a][j].rev
			g[a][j].cap -= amount
			g[v][rev].cap += amount
			v = a
		}
		sent += amount
	}
	out := make([]int64, 16)
	for k, x := range loc {
		out[k] = D - g[x[0]][x[1]].cap
	}
	return out, D, nil
}
func o127IV(ctx context.Context, in al.Inputs) (any, error) {
	if e := o127Start(ctx, in, 1); e != nil {
		return nil, e
	}
	t, n, e := o127Table(in["table"])
	if e != nil {
		return nil, e
	}
	lo, D, e := o127IVFlow(ctx, t, n, 1)
	if e != nil {
		return nil, e
	}
	if lo == nil {
		return al.Inputs{"feasible": false, "lower": nil, "upper": nil, "lower_weights": nil, "upper_weights": nil}, nil
	}
	hi, _, e := o127IVFlow(ctx, t, n, -1)
	if e != nil {
		return nil, e
	}
	if hi == nil {
		return o127Err(al.Invalid)
	}
	unpack := func(a []int64) (string, []any) {
		var z int64
		w := []any{}
		for k, v := range a {
			z += v * int64((k&1)-((k>>1)&1))
			w = append(w, o127Q(v, D).RatString())
		}
		return o127Q(z, D).RatString(), w
	}
	a, aw := unpack(lo)
	b, bw := unpack(hi)
	return al.Inputs{"feasible": true, "lower": a, "upper": b, "lower_weights": aw, "upper_weights": bw}, nil
}
func o127Monotone(ctx context.Context, in al.Inputs) (any, error) {
	if e := o127Start(ctx, in, 1); e != nil {
		return nil, e
	}
	t, n, e := o127Table(in["table"])
	if e != nil {
		return nil, e
	}
	p := func(z, k int) *big.Rat { return o127Q(t[z][k], n[z]) }
	always := o127Add(p(0, 2), p(0, 3))
	never := o127Add(p(1, 0), p(1, 1))
	c0 := []*big.Rat{o127Sub(p(0, 0), p(1, 0)), o127Sub(p(0, 1), p(1, 1))}
	c1 := []*big.Rat{o127Sub(p(1, 2), p(0, 2)), o127Sub(p(1, 3), p(0, 3))}
	for _, v := range append(c0, c1...) {
		if v.Sign() < 0 {
			return al.Inputs{"feasible": false, "always": nil, "never": nil, "complier": nil, "late": nil}, nil
		}
	}
	c := o127Add(c0[0], c0[1])
	if c.Cmp(o127Add(c1[0], c1[1])) != 0 {
		return o127Err(al.Invalid)
	}
	var late any
	if c.Sign() > 0 {
		late = o127Div(o127Sub(c1[1], c0[1]), c).RatString()
	}
	return al.Inputs{"feasible": true, "always": always.RatString(), "never": never.RatString(), "complier": c.RatString(), "late": late}, nil
}
func o127Mediation(ctx context.Context, in al.Inputs) (any, error) {
	if e := o127Start(ctx, in, 5); e != nil {
		return nil, e
	}
	scale, e := o127N(in["scale"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	a, e := o127Ints(in["mediator_control"], 1, 32, 0, scale)
	if e != nil {
		return nil, e
	}
	b, e := o127Ints(in["mediator_treated"], len(a), len(a), 0, scale)
	if e != nil {
		return nil, e
	}
	y0, e := o127Ints(in["outcome_control"], len(a), len(a), -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	y1, e := o127Ints(in["outcome_treated"], len(a), len(a), -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	var sa, sb int64
	for i, v := range a {
		sa += v
		sb += b[i]
	}
	if sa != scale || sb != scale {
		return o127Err(al.Invalid)
	}
	mean := func(w, y []int64) *big.Rat {
		var z int64
		for i, v := range w {
			z += v * y[i]
		}
		return o127Q(z, scale)
	}
	m00, m10, m11 := mean(a, y0), mean(a, y1), mean(b, y1)
	return al.Inputs{"y00": m00.RatString(), "y10": m10.RatString(), "y11": m11.RatString(), "direct": o127Sub(m10, m00).RatString(), "indirect": o127Sub(m11, m10).RatString(), "total": o127Sub(m11, m00).RatString()}, nil
}
func o127DID(ctx context.Context, in al.Inputs) (any, error) {
	if e := o127Start(ctx, in, 1); e != nil {
		return nil, e
	}
	raw, e := o127Array(in["units"], 1, 128)
	if e != nil {
		return nil, e
	}
	type unit struct {
		g int64
		y []any
	}
	units := []unit{}
	T := 0
	groups := map[int64]bool{}
	for _, x := range raw {
		m, e := o127Row(x, "adopt", "outcomes")
		if e != nil {
			return nil, e
		}
		a, e := o127Array(m["outcomes"], 2, 32)
		if e != nil {
			return nil, e
		}
		if T == 0 {
			T = len(a)
		}
		if len(a) != T {
			return o127Err(al.Invalid)
		}
		g := int64(-1)
		if m["adopt"] != nil {
			g, e = o127N(m["adopt"], 1, int64(T-1))
			if e != nil {
				return nil, e
			}
			groups[g] = true
		}
		for _, v := range a {
			if v != nil {
				if _, e := o127N(v, -1000000000, 1000000000); e != nil {
					return nil, e
				}
			}
		}
		units = append(units, unit{g, a})
	}
	gs := []int64{}
	for g := range groups {
		gs = append(gs, g)
	}
	sort.Slice(gs, func(i, j int) bool { return gs[i] < gs[j] })
	rows := []any{}
	for _, g := range gs {
		for t := g; t < int64(T); t++ {
			if ctx.Err() != nil {
				return o127Err(al.Canceled)
			}
			var nt, nc, st, sc int64
			for _, u := range units {
				if u.y[g-1] == nil || u.y[t] == nil {
					continue
				}
				d := u.y[t].(int64) - u.y[g-1].(int64)
				if u.g == g {
					nt++
					st += d
				} else if u.g < 0 || u.g > t {
					nc++
					sc += d
				}
			}
			var mt, mc, d any
			if nt > 0 {
				mt = o127Q(st, nt).RatString()
			}
			if nc > 0 {
				mc = o127Q(sc, nc).RatString()
			}
			if nt > 0 && nc > 0 {
				d = o127Sub(o127Q(st, nt), o127Q(sc, nc)).RatString()
			}
			rows = append(rows, al.Inputs{"group": g, "time": t, "treated_count": nt, "control_count": nc, "treated_change": mt, "control_change": mc, "contrast": d})
		}
	}
	return al.Inputs{"rows": rows}, nil
}
func o127Balance(ctx context.Context, in al.Inputs) (any, error) {
	if e := o127Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := o127Array(in["rows"], 1, 256)
	if e != nil {
		return nil, e
	}
	scale, e := o127N(in["scale"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	dim := 0
	var w, sq [2]int64
	var sum [2][]int64
	for _, x := range a {
		if ctx.Err() != nil {
			return o127Err(al.Canceled)
		}
		m, e := o127Row(x, "treated", "propensity", "covariates")
		if e != nil {
			return nil, e
		}
		t, e := o127N(m["treated"], 0, 1)
		if e != nil {
			return nil, e
		}
		p, e := o127N(m["propensity"], 0, scale)
		if e != nil {
			return nil, e
		}
		v, e := o127Ints(m["covariates"], 1, 32, -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		if dim == 0 {
			dim = len(v)
			sum[0] = make([]int64, dim)
			sum[1] = make([]int64, dim)
		}
		if len(v) != dim {
			return o127Err(al.Invalid)
		}
		z := p
		if t == 1 {
			z = scale - p
		}
		w[t] += z
		sq[t] += z * z
		for i, k := range v {
			sum[t][i] += z * k
		}
	}
	groups := []any{}
	for j := range w {
		mean := []any{}
		var ess any
		for _, v := range sum[j] {
			if w[j] > 0 {
				mean = append(mean, o127Q(v, w[j]).RatString())
			} else {
				mean = append(mean, nil)
			}
		}
		if w[j] > 0 {
			ess = o127Q(w[j]*w[j], sq[j]).RatString()
		}
		groups = append(groups, al.Inputs{"treated": int64(j), "weight_sum": o127Q(w[j], scale).RatString(), "ess": ess, "means": mean})
	}
	diff := []any{}
	for i := 0; i < dim; i++ {
		var v any
		if w[0] > 0 && w[1] > 0 {
			v = o127Sub(o127Q(sum[1][i], w[1]), o127Q(sum[0][i], w[0])).RatString()
		}
		diff = append(diff, v)
	}
	return al.Inputs{"groups": groups, "treated_minus_control": diff}, nil
}
func o127Benefit(ctx context.Context, in al.Inputs) (any, error) {
	if e := o127Start(ctx, in, 3); e != nil {
		return nil, e
	}
	s, e := o127N(in["scale"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	a, e := o127N(in["control_probability"], 0, s)
	if e != nil {
		return nil, e
	}
	b, e := o127N(in["treated_probability"], 0, s)
	if e != nil {
		return nil, e
	}
	bounds := func(l, h int64) al.Inputs {
		return al.Inputs{"lower": o127Q(l, s).RatString(), "upper": o127Q(h, s).RatString()}
	}
	return al.Inputs{"benefit": bounds(max(int64(0), b-a), min(b, s-a)), "harm": bounds(max(int64(0), a-b), min(a, s-b)), "both_success": bounds(max(int64(0), a+b-s), min(a, b))}, nil
}
func o127AR(ctx context.Context, in al.Inputs) (any, error) {
	if e := o127Start(ctx, in, 7); e != nil {
		return nil, e
	}
	y, e := o127Ints(in["outcomes"], 2, 64, -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	d, e := o127Ints(in["received"], len(y), len(y), 0, 1)
	if e != nil {
		return nil, e
	}
	obs, e := o127Ints(in["observed"], len(y), len(y), 0, 1)
	if e != nil {
		return nil, e
	}
	effects, e := o127Ints(in["effects"], 1, 32, -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	den, e := o127N(in["alpha_denominator"], 2, 1000000)
	if e != nil {
		return nil, e
	}
	num, e := o127N(in["alpha_numerator"], 1, den-1)
	if e != nil {
		return nil, e
	}
	raw, e := o127Array(in["assignments"], 1, 512)
	if e != nil {
		return nil, e
	}
	count := func(a []int64) int64 {
		var n int64
		for _, v := range a {
			n += v
		}
		return n
	}
	n1 := count(obs)
	n := int64(len(y))
	if n1 == 0 || n1 == n {
		return o127Err(al.Invalid)
	}
	key := func(a []int64) string {
		var b strings.Builder
		for _, v := range a {
			b.WriteString(strconv.FormatInt(v, 10))
		}
		return b.String()
	}
	seen := map[string]bool{}
	assign := [][]int64{}
	for _, x := range raw {
		a, e := o127Ints(x, len(y), len(y), 0, 1)
		if e != nil {
			return nil, e
		}
		k := key(a)
		if seen[k] || count(a) != n1 {
			return o127Err(al.Invalid)
		}
		seen[k] = true
		assign = append(assign, a)
	}
	if !seen[key(obs)] {
		return o127Err(al.Invalid)
	}
	eff := map[int64]bool{}
	rows, accepted := []any{}, []any{}
	for _, tau := range effects {
		if ctx.Err() != nil {
			return o127Err(al.Canceled)
		}
		if eff[tau] {
			return o127Err(al.Invalid)
		}
		eff[tau] = true
		statistic := func(a []int64) int64 {
			var s, t int64
			for i, v := range y {
				z := v - tau*d[i]
				if a[i] == 1 {
					s += z
				} else {
					t += z
				}
			}
			v := s*(n-n1) - t*n1
			if v < 0 {
				return -v
			}
			return v
		}
		actual := statistic(obs)
		extreme := int64(0)
		for _, a := range assign {
			if statistic(a) >= actual {
				extreme++
			}
		}
		mass := o127Q(extreme, int64(len(assign)))
		ok := extreme*den >= num*int64(len(assign))
		rows = append(rows, al.Inputs{"effect": tau, "observed_absolute": o127Q(actual, n1*(n-n1)).RatString(), "extreme": extreme, "mass": mass.RatString(), "accepted": ok})
		if ok {
			accepted = append(accepted, tau)
		}
	}
	return al.Inputs{"assignments": int64(len(assign)), "rows": rows, "accepted_effects": accepted}, nil
}
func o127Placebo(ctx context.Context, in al.Inputs) (any, error) {
	if e := o127Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := o127Array(in["units"], 1, 128)
	if e != nil {
		return nil, e
	}
	target, e := o127N(in["target"], 0, int64(len(a)-1))
	if e != nil {
		return nil, e
	}
	ratios := make([]*big.Rat, len(a))
	wire := []any{}
	npre, npost := 0, 0
	meanSquare := func(x []int64) *big.Rat {
		z := o127R(0)
		for _, v := range x {
			z.Add(z, o127Mul(o127R(v), o127R(v)))
		}
		return o127Div(z, o127R(int64(len(x))))
	}
	for i, x := range a {
		if ctx.Err() != nil {
			return o127Err(al.Canceled)
		}
		m, e := o127Row(x, "pre_errors", "post_errors")
		if e != nil {
			return nil, e
		}
		p, e := o127Ints(m["pre_errors"], 1, 128, -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		q, e := o127Ints(m["post_errors"], 1, 128, -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		if npre == 0 {
			npre, npost = len(p), len(q)
		}
		if len(p) != npre || len(q) != npost {
			return o127Err(al.Invalid)
		}
		v := meanSquare(p)
		if v.Sign() == 0 {
			wire = append(wire, nil)
		} else {
			ratios[i] = o127Div(meanSquare(q), v)
			wire = append(wire, ratios[i].RatString())
		}
	}
	eligible, greater, equal := int64(0), int64(0), int64(0)
	for _, v := range ratios {
		if v == nil {
			continue
		}
		eligible++
		if ratios[target] != nil {
			c := v.Cmp(ratios[target])
			if c > 0 {
				greater++
			} else if c == 0 {
				equal++
			}
		}
	}
	if ratios[target] == nil {
		return al.Inputs{"ratios": wire, "eligible": eligible, "greater": nil, "equal": nil, "upper_rank_fraction": nil}, nil
	}
	return al.Inputs{"ratios": wire, "eligible": eligible, "greater": greater, "equal": equal, "upper_rank_fraction": o127Q(greater+equal, eligible).RatString()}, nil
}
func o127Bias(ctx context.Context, in al.Inputs) (any, error) {
	if e := o127Start(ctx, in, 5); e != nil {
		return nil, e
	}
	v, e := o127N(in["observed_difference"], -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	s, e := o127N(in["scale"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	a, e := o127Ints(in["treated_prevalence"], 2, 2, 0, s)
	if e != nil {
		return nil, e
	}
	b, e := o127Ints(in["control_prevalence"], 2, 2, 0, s)
	if e != nil {
		return nil, e
	}
	c, e := o127Ints(in["confounder_effect"], 2, 2, -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	if a[0] > a[1] || b[0] > b[1] || c[0] > c[1] {
		return o127Err(al.Invalid)
	}
	d := [2]int64{a[0] - b[1], a[1] - b[0]}
	lo, hi := d[0]*c[0], d[0]*c[0]
	for _, x := range d {
		for _, y := range c {
			lo = min(lo, x*y)
			hi = max(hi, x*y)
		}
	}
	return al.Inputs{"bias_lower": o127Q(lo, s).RatString(), "bias_upper": o127Q(hi, s).RatString(), "adjusted_lower": o127Sub(o127R(v), o127Q(hi, s)).RatString(), "adjusted_upper": o127Sub(o127R(v), o127Q(lo, s)).RatString()}, nil
}

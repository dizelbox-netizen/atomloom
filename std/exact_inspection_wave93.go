package std

import (
	"context"
	"encoding/json"
	"math/big"
	"math/bits"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerInspectionWave93(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		run   func(context.Context, al.Inputs) (any, error)
	}{
		{"inspection.single_lot_rectification_int", al.Ports{"population": al.Int, "defects": al.Int, "sample": al.Int, "accept_max": al.Int}, i93Single},
		{"inspection.grouped_sequential_lot_plan_int", al.Ports{"population": al.Int, "defects": al.Int, "stages": al.Records}, i93Sequential},
		{"inspection.invert_lot_count_equal_tails_int", al.Ports{"population": al.Int, "sample": al.Int, "observed": al.Int, "tail": al.Object}, i93Invert},
		{"inspection.minimum_two_risk_sampling_plan_int", al.Ports{"population": al.Int, "good_defects": al.Int, "bad_defects": al.Int, "max_good_reject": al.Object, "max_bad_accept": al.Object}, i93MinPlan},
		{"inspection.maximum_rectified_outgoing_defects_int", al.Ports{"population": al.Int, "sample": al.Int, "accept_max": al.Int}, i93AOQ},
		{"inspection.stratified_detection_probability_int", al.Ports{"strata": al.Records}, i93Strat},
		{"inspection.minimum_cost_stratified_detection_int", al.Ports{"strata": al.Records, "maximum_cost": al.Int, "minimum_detection": al.Object}, i93Alloc},
		{"inspection.repeat_screen_binary_decision_int", al.Ports{"trials": al.Int, "reject_min": al.Int, "defective_prior": al.Object, "true_positive": al.Object, "false_positive": al.Object}, i93Screen},
		{"inspection.binary_window_first_alarm_int", al.Ports{"window": al.Int, "minimum_ones": al.Int, "horizon": al.Int, "p": al.Object}, i93Alarm},
		{"inspection.ewma_limit_trace_int", al.Ports{"samples": al.Array, "initial": al.Int, "alpha": al.Object, "lower": al.Int, "upper": al.Int}, i93EWMA},
		{"inspection.optimal_finite_lot_stop_policy_int", al.Ports{"population": al.Int, "prior": al.Records, "good_max": al.Int, "max_draws": al.Int, "draw_cost": al.Int, "bad_accept_cost": al.Int, "good_reject_cost": al.Int}, i93Policy},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v, e := a.run(ctx, in)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if e != nil {
				return nil, e
			}
			b, e := json.Marshal(v)
			if e != nil {
				return nil, al.Reject(al.Invalid)
			}
			if len(b) > 1<<20 {
				return nil, al.Reject(al.Limit)
			}
			return v, nil
		}}); e != nil {
			return e
		}
	}
	return nil
}
func i93Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func i93I(v int64) *big.Rat         { return new(big.Rat).SetInt64(v) }
func i93S(v *big.Rat) string        { return v.RatString() }
func i93Copy(v *big.Rat) *big.Rat   { return new(big.Rat).Set(v) }
func i93Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func i93Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func i93Div(a, b *big.Rat) *big.Rat { return new(big.Rat).Quo(a, b) }
func i93Rat(v any) (*big.Rat, bool) {
	o, ok := v.(al.Inputs)
	if !ok || len(o) != 2 {
		return nil, false
	}
	n, N := o["numerator"].(int64)
	d, D := o["denominator"].(int64)
	if !N || !D || d <= 0 || n < 0 || n > d {
		return nil, false
	}
	return new(big.Rat).SetFrac64(n, d), true
}
func i93Int(o al.Inputs, k string, lo, hi int64) (int64, bool) {
	v, ok := o[k].(int64)
	return v, ok && v >= lo && v <= hi
}
func i93Rows(v any, lo, hi int) ([]any, error) {
	x, ok := v.([]any)
	if !ok || len(x) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(x) > hi {
		return nil, al.Reject(al.Limit)
	}
	return x, nil
}
func i93Choose(n, k int64) *big.Int {
	if n < 0 || k < 0 || k > n {
		return new(big.Int)
	}
	return new(big.Int).Binomial(n, k)
}
func i93HG(N, D, n, k int64) *big.Rat {
	if k < 0 || k > n || k > D || n-k > N-D || n > N {
		return i93I(0)
	}
	return new(big.Rat).SetFrac(new(big.Int).Mul(i93Choose(D, k), i93Choose(N-D, n-k)), i93Choose(N, n))
}
func i93Lot(in al.Inputs) (N, D, n, c int64, ok bool) {
	N, A := i93Int(in, "population", 1, 128)
	D, B := i93Int(in, "defects", 0, N)
	n, C := i93Int(in, "sample", 1, N)
	c, E := i93Int(in, "accept_max", 0, n)
	return N, D, n, c, A && B && C && E
}
func i93Acc(N, D, n, c int64) (*big.Rat, *big.Rat) {
	p, out := i93I(0), i93I(0)
	for k := int64(0); k <= c; k++ {
		m := i93HG(N, D, n, k)
		p.Add(p, m)
		out.Add(out, i93Mul(m, i93I(D-k)))
	}
	return p, out
}
func i93Single(ctx context.Context, in al.Inputs) (any, error) {
	N, D, n, c, ok := i93Lot(in)
	if !ok {
		return i93Err(al.Invalid)
	}
	p, o := i93Acc(N, D, n, c)
	reject := i93Sub(i93I(1), p)
	total := i93I(n)
	total.Add(total, i93Mul(reject, i93I(N-n)))
	return al.Inputs{"accept": i93S(p), "reject": i93S(reject), "expected_outgoing_defects": i93S(o), "expected_total_inspected": i93S(total), "outgoing_defect_fraction": i93S(i93Div(o, i93I(N)))}, nil
}
func i93Sequential(ctx context.Context, in al.Inputs) (any, error) {
	N, A := i93Int(in, "population", 1, 128)
	D, B := i93Int(in, "defects", 0, N)
	if !A || !B {
		return i93Err(al.Invalid)
	}
	rows, e := i93Rows(in["stages"], 1, 16)
	if e != nil {
		return nil, e
	}
	type stage struct{ add, accept, reject int64 }
	plan := []stage{}
	drawn := int64(0)
	for i, v := range rows {
		x, ok := v.(al.Inputs)
		if !ok || len(x) != 3 {
			return i93Err(al.Invalid)
		}
		n, C := i93Int(x, "draw", 1, N-drawn)
		drawn += n
		a, E := i93Int(x, "accept_max", -1, drawn)
		b, F := i93Int(x, "reject_min", 0, drawn+1)
		if !C || !E || !F || a >= b || i == len(rows)-1 && b != a+1 {
			return i93Err(al.Invalid)
		}
		plan = append(plan, stage{n, a, b})
	}
	state := map[int64]*big.Rat{0: i93I(1)}
	drawn = 0
	accept, reject, es, eo, et := i93I(0), i93I(0), i93I(0), i93I(0), i93I(0)
	out := []any{}
	for i, p := range plan {
		if ctx.Err() != nil {
			return i93Err(al.Canceled)
		}
		a, b, z := i93I(0), i93I(0), i93I(0)
		next := map[int64]*big.Rat{}
		for k, s := range state {
			for j := int64(0); j <= p.add; j++ {
				m := i93Mul(s, i93HG(N-drawn, D-k, p.add, j))
				if m.Sign() == 0 {
					continue
				}
				q := k + j
				if q <= p.accept {
					a.Add(a, m)
					eo.Add(eo, i93Mul(m, i93I(D-q)))
				} else if q >= p.reject {
					b.Add(b, m)
				} else {
					z.Add(z, m)
					if next[q] == nil {
						next[q] = i93I(0)
					}
					next[q].Add(next[q], m)
				}
			}
		}
		drawn += p.add
		stop := new(big.Rat).Add(a, b)
		accept.Add(accept, a)
		reject.Add(reject, b)
		es.Add(es, i93Mul(stop, i93I(drawn)))
		et.Add(et, i93Mul(a, i93I(drawn)))
		et.Add(et, i93Mul(b, i93I(N)))
		out = append(out, al.Inputs{"ordinal": int64(i), "drawn": drawn, "accepted_here": i93S(a), "rejected_here": i93S(b), "continues": i93S(z)})
		state = next
	}
	return al.Inputs{"stages": out, "accept": i93S(accept), "reject": i93S(reject), "expected_sample_draws": i93S(es), "expected_outgoing_defects": i93S(eo), "expected_total_inspected": i93S(et)}, nil
}
func i93Invert(ctx context.Context, in al.Inputs) (any, error) {
	N, A := i93Int(in, "population", 1, 128)
	n, B := i93Int(in, "sample", 1, N)
	k, C := i93Int(in, "observed", 0, n)
	t, T := i93Rat(in["tail"])
	if !A || !B || !C || !T || t.Sign() <= 0 || t.Cmp(new(big.Rat).SetFrac64(1, 2)) >= 0 {
		return i93Err(al.Invalid)
	}
	out := []any{}
	for D := int64(0); D <= N; D++ {
		if ctx.Err() != nil {
			return i93Err(al.Canceled)
		}
		lower, upper := i93I(0), i93I(0)
		for j := int64(0); j <= n; j++ {
			p := i93HG(N, D, n, j)
			if j <= k {
				lower.Add(lower, p)
			}
			if j >= k {
				upper.Add(upper, p)
			}
		}
		if lower.Cmp(t) >= 0 && upper.Cmp(t) >= 0 {
			out = append(out, al.Inputs{"defects": D, "lower_tail": i93S(lower), "upper_tail": i93S(upper)})
		}
	}
	return al.Inputs{"included": out, "tail_threshold": i93S(t)}, nil
}
func i93MinPlan(ctx context.Context, in al.Inputs) (any, error) {
	N, A := i93Int(in, "population", 1, 64)
	g, B := i93Int(in, "good_defects", 0, N)
	d, C := i93Int(in, "bad_defects", 0, N)
	a, E := i93Rat(in["max_good_reject"])
	b, F := i93Rat(in["max_bad_accept"])
	if !A || !B || !C || !E || !F || g >= d {
		return i93Err(al.Invalid)
	}
	for n := int64(1); n <= N; n++ {
		if ctx.Err() != nil {
			return i93Err(al.Canceled)
		}
		p, q := i93I(0), i93I(0)
		for c := int64(0); c <= n; c++ {
			p.Add(p, i93HG(N, g, n, c))
			q.Add(q, i93HG(N, d, n, c))
			r := i93Sub(i93I(1), p)
			if r.Cmp(a) <= 0 && q.Cmp(b) <= 0 {
				return al.Inputs{"feasible": true, "plan": al.Inputs{"sample": n, "accept_max": c, "good_reject": i93S(r), "bad_accept": i93S(q)}}, nil
			}
		}
	}
	return al.Inputs{"feasible": false, "plan": nil}, nil
}
func i93AOQ(ctx context.Context, in al.Inputs) (any, error) {
	N, A := i93Int(in, "population", 1, 128)
	n, B := i93Int(in, "sample", 1, N)
	c, C := i93Int(in, "accept_max", 0, n)
	if !A || !B || !C {
		return i93Err(al.Invalid)
	}
	out := []any{}
	var best *big.Rat
	at := int64(0)
	for d := int64(0); d <= N; d++ {
		if ctx.Err() != nil {
			return i93Err(al.Canceled)
		}
		_, q := i93Acc(N, d, n, c)
		q.Quo(q, i93I(N))
		out = append(out, al.Inputs{"defects": d, "outgoing_fraction": i93S(q)})
		if best == nil || q.Cmp(best) > 0 {
			best = q
			at = d
		}
	}
	return al.Inputs{"curve": out, "maximum_fraction": i93S(best), "first_maximizer_defects": at}, nil
}

type i93Stratum struct{ N, D, n, cost int64 }

func i93Strata(v any, alloc bool) ([]i93Stratum, error) {
	raw, e := i93Rows(v, 1, 8)
	if e != nil {
		return nil, e
	}
	out := []i93Stratum{}
	for _, r := range raw {
		x, ok := r.(al.Inputs)
		if !ok || len(x) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		N, A := i93Int(x, "population", 1, 128)
		D, B := i93Int(x, "defects", 0, N)
		if !A || !B {
			return nil, al.Reject(al.Invalid)
		}
		if alloc {
			if N > 32 {
				return nil, al.Reject(al.Limit)
			}
			c, C := i93Int(x, "unit_cost", 1, 256)
			if !C {
				return nil, al.Reject(al.Invalid)
			}
			out = append(out, i93Stratum{N: N, D: D, cost: c})
		} else {
			n, C := i93Int(x, "sample", 0, N)
			if !C {
				return nil, al.Reject(al.Invalid)
			}
			out = append(out, i93Stratum{N: N, D: D, n: n})
		}
	}
	return out, nil
}
func i93Strat(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := i93Strata(in["strata"], false)
	if e != nil {
		return nil, e
	}
	p := i93I(1)
	out := []any{}
	for i, r := range rows {
		q := i93HG(r.N, r.D, r.n, 0)
		p.Mul(p, q)
		out = append(out, al.Inputs{"ordinal": int64(i), "miss": i93S(q)})
	}
	return al.Inputs{"strata": out, "miss": i93S(p), "detect": i93S(i93Sub(i93I(1), p))}, nil
}
func i93Lex(a, b []int64) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}
func i93Alloc(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := i93Strata(in["strata"], true)
	if e != nil {
		return nil, e
	}
	cap, A := i93Int(in, "maximum_cost", 0, 256)
	d, B := i93Rat(in["minimum_detection"])
	if !A || !B {
		return i93Err(al.Invalid)
	}
	// For exact cost retain smallest miss probability, then lexicographic vector.
	// Multiplication by zero can collapse different earlier misses: for exact
	// tie-breaking keep also the lex-min feasible allocation at every cost.
	type cell struct {
		miss      *big.Rat
		path, lex []int64
	}
	dp := make([]*cell, cap+1)
	dp[0] = &cell{i93I(1), []int64{}, []int64{}}
	extend := func(a []int64, n int64) []int64 { return append(append([]int64{}, a...), n) }
	for _, r := range rows {
		if ctx.Err() != nil {
			return i93Err(al.Canceled)
		}
		next := make([]*cell, cap+1)
		for n := int64(0); n <= r.N; n++ {
			q := i93HG(r.N, r.D, n, 0)
			cost := r.cost * n
			for at, prev := range dp {
				if prev == nil || int64(at)+cost > cap {
					continue
				}
				k := int64(at) + cost
				m := i93Mul(prev.miss, q)
				path := extend(prev.path, n)
				lex := extend(prev.lex, n)
				if q.Sign() == 0 {
					path = lex
				}
				cur := next[k]
				if cur == nil {
					next[k] = &cell{m, path, lex}
					continue
				}
				if m.Cmp(cur.miss) < 0 || m.Cmp(cur.miss) == 0 && i93Lex(path, cur.path) {
					cur.miss = m
					cur.path = path
				}
				if i93Lex(lex, cur.lex) {
					cur.lex = lex
				}
			}
		}
		dp = next
	}
	for k, c := range dp {
		if c == nil {
			continue
		}
		p := i93Sub(i93I(1), c.miss)
		if p.Cmp(d) >= 0 {
			arr := []any{}
			for _, n := range c.path {
				arr = append(arr, n)
			}
			return al.Inputs{"feasible": true, "plan": al.Inputs{"cost": int64(k), "allocation": arr, "detect": i93S(p)}}, nil
		}
	}
	return al.Inputs{"feasible": false, "plan": nil}, nil
}
func i93Pow(x *big.Rat, n int64) *big.Rat {
	z := i93I(1)
	for i := int64(0); i < n; i++ {
		z.Mul(z, x)
	}
	return z
}
func i93BinTail(N, k int64, p *big.Rat) *big.Rat {
	z, q := i93I(0), i93Sub(i93I(1), p)
	for j := k; j <= N; j++ {
		t := new(big.Rat).SetInt(i93Choose(N, j))
		t.Mul(t, i93Pow(p, j))
		t.Mul(t, i93Pow(q, N-j))
		z.Add(z, t)
	}
	return z
}
func i93Screen(ctx context.Context, in al.Inputs) (any, error) {
	n, A := i93Int(in, "trials", 1, 64)
	k, B := i93Int(in, "reject_min", 1, n)
	p, C := i93Rat(in["defective_prior"])
	t, D := i93Rat(in["true_positive"])
	f, E := i93Rat(in["false_positive"])
	if !A || !B || !C || !D || !E {
		return i93Err(al.Invalid)
	}
	rejD, rejG := i93BinTail(n, k, t), i93BinTail(n, k, f)
	accD := i93Mul(p, i93Sub(i93I(1), rejD))
	accG := i93Mul(i93Sub(i93I(1), p), i93Sub(i93I(1), rejG))
	acc := new(big.Rat).Add(accD, accG)
	var risk any
	if acc.Sign() > 0 {
		risk = i93S(i93Div(accD, acc))
	}
	return al.Inputs{"conditional_bad_accept": i93S(i93Sub(i93I(1), rejD)), "conditional_good_reject": i93S(rejG), "accept": i93S(acc), "joint_bad_accept": i93S(accD), "defective_given_accept": risk}, nil
}
func i93Alarm(ctx context.Context, in al.Inputs) (any, error) {
	w, A := i93Int(in, "window", 1, 8)
	k, B := i93Int(in, "minimum_ones", 1, w)
	h, C := i93Int(in, "horizon", 0, 64)
	p, D := i93Rat(in["p"])
	if !A || !B || !C || !D {
		return i93Err(al.Invalid)
	}
	q := i93Sub(i93I(1), p)
	mask := (1 << uint(w)) - 1
	dp := map[int]*big.Rat{0: i93I(1)}
	out := []any{}
	cum, et := i93I(0), i93I(0)
	for t := int64(1); t <= h; t++ {
		if ctx.Err() != nil {
			return i93Err(al.Canceled)
		}
		next := map[int]*big.Rat{}
		hit := i93I(0)
		for state, m := range dp {
			for b, r := range []*big.Rat{q, p} {
				z := i93Mul(m, r)
				if z.Sign() == 0 {
					continue
				}
				s := (state<<1 | b) & mask
				if t >= w && int64(bits.OnesCount(uint(s))) >= k {
					hit.Add(hit, z)
				} else {
					if next[s] == nil {
						next[s] = i93I(0)
					}
					next[s].Add(next[s], z)
				}
			}
		}
		cum.Add(cum, hit)
		et.Add(et, i93Mul(hit, i93I(t)))
		out = append(out, al.Inputs{"tick": t, "first_alarm": i93S(hit), "cumulative": i93S(cum)})
		dp = next
	}
	survival := i93Sub(i93I(1), cum)
	et.Add(et, i93Mul(survival, i93I(h)))
	return al.Inputs{"trace": out, "never_by_horizon": i93S(survival), "expected_truncated_ticks": i93S(et)}, nil
}
func i93EWMA(ctx context.Context, in al.Inputs) (any, error) {
	init, A := in["initial"].(int64)
	l, B := in["lower"].(int64)
	h, C := in["upper"].(int64)
	a, D := i93Rat(in["alpha"])
	if !A || !B || !C || !D || a.Sign() == 0 || l > h {
		return i93Err(al.Invalid)
	}
	raw, e := i93Rows(in["samples"], 1, 128)
	if e != nil {
		return nil, e
	}
	v := i93I(init)
	q := i93Sub(i93I(1), a)
	out := []any{}
	var first any
	for i, r := range raw {
		if ctx.Err() != nil {
			return i93Err(al.Canceled)
		}
		x, ok := r.(int64)
		if !ok {
			return i93Err(al.Invalid)
		}
		v.Add(i93Mul(q, v), i93Mul(a, i93I(x)))
		side := "inside"
		if v.Cmp(i93I(l)) < 0 {
			side = "below"
		} else if v.Cmp(i93I(h)) > 0 {
			side = "above"
		}
		if side != "inside" && first == nil {
			first = int64(i)
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "value": i93S(v), "side": side})
	}
	return al.Inputs{"trace": out, "first_signal_ordinal": first}, nil
}
func i93Policy(ctx context.Context, in al.Inputs) (any, error) {
	N, A := i93Int(in, "population", 1, 32)
	g, B := i93Int(in, "good_max", 0, N)
	h, C := i93Int(in, "max_draws", 0, N)
	dc, D := i93Int(in, "draw_cost", 0, 1<<60)
	ba, E := i93Int(in, "bad_accept_cost", 0, 1<<60)
	gr, F := i93Int(in, "good_reject_cost", 0, 1<<60)
	if !A || !B || !C || !D || !E || !F {
		return i93Err(al.Invalid)
	}
	raw, e := i93Rows(in["prior"], 1, 33)
	if e != nil {
		return nil, e
	}
	prior := map[int64]int64{}
	total := new(big.Int)
	for _, v := range raw {
		x, ok := v.(al.Inputs)
		if !ok || len(x) != 2 {
			return i93Err(al.Invalid)
		}
		d, G := i93Int(x, "defects", 0, N)
		w, W := i93Int(x, "weight", 1, 1<<60)
		if !G || !W || prior[d] != 0 {
			return i93Err(al.Invalid)
		}
		prior[d] = w
		total.Add(total, big.NewInt(w))
	}
	type cell struct {
		mass, loss *big.Rat
		action     string
	}
	dp := make([][]cell, h+1)
	for n := h; n >= 0; n-- {
		if ctx.Err() != nil {
			return i93Err(al.Canceled)
		}
		dp[n] = make([]cell, n+1)
		for k := int64(0); k <= n; k++ {
			good, bad := i93I(0), i93I(0)
			// Hypergeometric count mass / choose(n,k) gives the mass of any
			// particular ordered sequence of n draws with k defects.
			for d, w := range prior {
				p := i93HG(N, d, n, k)
				p.Quo(p, new(big.Rat).SetInt(i93Choose(n, k)))
				p.Mul(p, new(big.Rat).SetFrac(big.NewInt(w), total))
				if d <= g {
					good.Add(good, p)
				} else {
					bad.Add(bad, p)
				}
			}
			mass := new(big.Rat).Add(good, bad)
			if mass.Sign() == 0 {
				continue
			}
			loss := i93Mul(bad, i93I(ba))
			action := "accept"
			r := i93Mul(good, i93I(gr))
			if r.Cmp(loss) < 0 {
				loss = r
				action = "reject"
			}
			if n < h {
				r = i93Mul(mass, i93I(dc))
				for _, j := range []int64{k, k + 1} {
					c := dp[n+1][j]
					if c.mass != nil {
						r.Add(r, c.loss)
					}
				}
				if r.Cmp(loss) < 0 {
					loss = r
					action = "inspect"
				}
			}
			dp[n][k] = cell{mass, loss, action}
		}
	}
	// Include only states reachable under the selected policy with positive mass.
	reach := map[[2]int64]bool{{0, 0}: true}
	out := []any{}
	for n := int64(0); n <= h; n++ {
		for k := int64(0); k <= n; k++ {
			if !reach[[2]int64{n, k}] {
				continue
			}
			c := dp[n][k]
			if c.mass == nil {
				continue
			}
			out = append(out, al.Inputs{"drawn": n, "observed": k, "action": c.action, "conditional_expected_loss": i93S(i93Div(c.loss, c.mass))})
			if c.action == "inspect" {
				reach[[2]int64{n + 1, k}] = true
				reach[[2]int64{n + 1, k + 1}] = true
			}
		}
	}
	root := dp[0][0]
	return al.Inputs{"initial_action": root.action, "expected_loss": i93S(root.loss), "reachable_policy": out}, nil
}

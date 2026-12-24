package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerReliabilityWave66(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.left_truncated_product_limit_int", Version: "1.0.0", Inputs: al.Ports{"observations": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: r66Truncated},
		{Descriptor: al.Spec{Name: "metrics.recurrent_event_mean_cumulative_int", Version: "1.0.0", Inputs: al.Ports{"subjects": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: r66MCF},
		{Descriptor: al.Spec{Name: "metrics.multistate_aalen_johansen_int", Version: "1.0.0", Inputs: al.Ports{"histories": al.Records, "state_count": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: r66AJ},
		{Descriptor: al.Spec{Name: "metrics.grouped_actuarial_life_table_int", Version: "1.0.0", Inputs: al.Ports{"initial": al.Int, "intervals": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: r66Life},
		{Descriptor: al.Spec{Name: "metrics.laplace_repair_event_trend_int", Version: "1.0.0", Inputs: al.Ports{"ticks": al.Array, "horizon": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: r66Laplace},
		{Descriptor: al.Spec{Name: "probability.discrete_renewal_count_pmf_int", Version: "1.0.0", Inputs: al.Ports{"lifetimes": al.Records, "horizon": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: r66Renewal},
		{Descriptor: al.Spec{Name: "optimization.minimum_age_replacement_cost_rate_int", Version: "1.0.0", Inputs: al.Ports{"lifetimes": al.Records, "ages": al.Array, "preventive_cost": al.Int, "failure_cost": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: r66Replace},
		{Descriptor: al.Spec{Name: "probability.common_cause_network_reliability_int", Version: "1.0.0", Inputs: al.Ports{"node_count": al.Int, "source": al.Int, "target": al.Int, "edges": al.Records, "common_causes": al.Records, "scale": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: r66Network},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func r66Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func r66Int(n int64) *big.Int       { return big.NewInt(n) }
func r66Rat(n, d int64) *big.Rat    { return big.NewRat(n, d) }
func r66Sorted(m map[int64]bool) []int64 {
	a := make([]int64, 0, len(m))
	for k := range m {
		a = append(a, k)
	}
	sort.Slice(a, func(i, j int) bool { return a[i] < a[j] })
	return a
}
func r66Ints(ctx context.Context, v any, min, max int) ([]int64, error) {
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
func r66Truncated(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["observations"], 256)
	if e != nil {
		return nil, e
	}
	type obs struct {
		start, end int64
		event      bool
	}
	z := []obs{}
	ticks := map[int64]bool{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return r66Err(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return r66Err(al.Invalid)
		}
		a, aok := r["entry"].(int64)
		b, bok := r["exit"].(int64)
		f, fok := r["event"].(bool)
		if !aok || !bok || !fok || a < 0 || b <= a {
			return r66Err(al.Invalid)
		}
		z = append(z, obs{a, b, f})
		ticks[b] = true
	}
	out := []any{}
	surv := r66Rat(1, 1)
	for _, t := range r66Sorted(ticks) {
		if ctx.Err() != nil {
			return r66Err(al.Canceled)
		}
		var risk, d, c int64
		for _, v := range z {
			if v.start < t && t <= v.end {
				risk++
			}
			if v.end == t {
				if v.event {
					d++
				} else {
					c++
				}
			}
		}
		surv.Mul(surv, r66Rat(risk-d, risk))
		out = append(out, al.Inputs{"tick": t, "at_risk": risk, "events": d, "censored": c, "survival": surv.RatString()})
	}
	return wave12Finish(ctx, out)
}
func r66MCF(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["subjects"], 128)
	if e != nil {
		return nil, e
	}
	type sub struct {
		end    int64
		events []int64
	}
	z := []sub{}
	ticks := map[int64]bool{}
	count := 0
	for _, raw := range rows {
		if ctx.Err() != nil {
			return r66Err(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return r66Err(al.Invalid)
		}
		end, ok := r["end"].(int64)
		if !ok || end < 0 {
			return r66Err(al.Invalid)
		}
		a, e := r66Ints(ctx, r["events"], 0, 1024)
		if e != nil {
			return nil, e
		}
		count += len(a)
		if count > 1024 {
			return r66Err(al.Limit)
		}
		for i, t := range a {
			if t < 0 || t > end || i > 0 && t < a[i-1] {
				return r66Err(al.Invalid)
			}
			ticks[t] = true
		}
		ticks[end] = true
		z = append(z, sub{end, a})
	}
	out := []any{}
	mcf := r66Rat(0, 1)
	for _, t := range r66Sorted(ticks) {
		if ctx.Err() != nil {
			return r66Err(al.Canceled)
		}
		var risk, d, c int64
		for _, s := range z {
			if s.end >= t {
				risk++
			}
			if s.end == t {
				c++
			}
			lo := sort.Search(len(s.events), func(i int) bool { return s.events[i] >= t })
			hi := sort.Search(len(s.events), func(i int) bool { return s.events[i] > t })
			d += int64(hi - lo)
		}
		mcf.Add(mcf, r66Rat(d, risk))
		out = append(out, al.Inputs{"tick": t, "at_risk": risk, "events": d, "censored": c, "mean_cumulative": mcf.RatString()})
	}
	return wave12Finish(ctx, out)
}

type r66Transition struct{ tick, to int64 }
type r66History struct {
	state, end int64
	events     []r66Transition
	cursor     int
}

func r66AJ(ctx context.Context, in al.Inputs) (any, error) {
	n, ok := in["state_count"].(int64)
	if ctx.Err() != nil {
		return r66Err(al.Canceled)
	}
	if !ok || n < 2 || n > 6 {
		return r66Err(al.Invalid)
	}
	rows, e := inferenceArray(ctx, in["histories"], 64)
	if e != nil {
		return nil, e
	}
	z := []r66History{}
	ticks := map[int64]bool{}
	events := 0
	for _, raw := range rows {
		if ctx.Err() != nil {
			return r66Err(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return r66Err(al.Invalid)
		}
		s, a := r["start_state"].(int64)
		end, b := r["end"].(int64)
		tr, c := r["transitions"].([]any)
		if !a || !b || !c || s < 0 || s >= n || end < 0 {
			return r66Err(al.Invalid)
		}
		events += len(tr)
		if events > 256 {
			return r66Err(al.Limit)
		}
		h := r66History{state: s, end: end}
		prev := int64(0)
		cur := s
		for _, raw := range tr {
			x, e := inferenceRow(ctx, raw, "tick", "to")
			if e != nil {
				return nil, e
			}
			if x[0] <= prev || x[0] > end || x[1] < 0 || x[1] >= n || x[1] == cur {
				return r66Err(al.Invalid)
			}
			h.events = append(h.events, r66Transition{x[0], x[1]})
			ticks[x[0]] = true
			prev = x[0]
			cur = x[1]
		}
		z = append(z, h)
	}
	// Product at transition ticks; end-tied censors are still in pre-tick risk.
	p := make([][]*big.Rat, n)
	for i := range p {
		p[i] = make([]*big.Rat, n)
		for j := range p[i] {
			p[i][j] = r66Rat(0, 1)
			if i == j {
				p[i][j] = r66Rat(1, 1)
			}
		}
	}
	out := []any{}
	for _, t := range r66Sorted(ticks) {
		if ctx.Err() != nil {
			return r66Err(al.Canceled)
		}
		risk := make([]int64, n)
		d := make([][]int64, n)
		for i := range d {
			d[i] = make([]int64, n)
		}
		for i := range z {
			h := &z[i]
			if h.end < t {
				continue
			}
			risk[h.state]++
			if h.cursor < len(h.events) && h.events[h.cursor].tick == t {
				to := h.events[h.cursor].to
				d[h.state][to]++
				h.state = to
				h.cursor++
			}
		}
		q := make([][]*big.Rat, n)
		for i := range q {
			q[i] = make([]*big.Rat, n)
			for j := range q[i] {
				q[i][j] = r66Rat(0, 1)
			}
			q[i][i] = r66Rat(1, 1)
			if risk[i] > 0 {
				for j := range q[i] {
					if i != j && d[i][j] > 0 {
						f := r66Rat(d[i][j], risk[i])
						q[i][j] = f
						q[i][i].Sub(q[i][i], f)
					}
				}
			}
		}
		next := make([][]*big.Rat, n)
		wire := []any{}
		for i := range next {
			next[i] = make([]*big.Rat, n)
			row := []any{}
			for j := range next[i] {
				v := new(big.Rat)
				for k := 0; k < int(n); k++ {
					v.Add(v, new(big.Rat).Mul(p[i][k], q[k][j]))
				}
				next[i][j] = v
				row = append(row, v.RatString())
			}
			wire = append(wire, row)
		}
		p = next
		risks, counts := []any{}, []any{}
		for i, v := range risk {
			risks = append(risks, v)
			row := []any{}
			for _, x := range d[i] {
				row = append(row, x)
			}
			counts = append(counts, row)
		}
		out = append(out, al.Inputs{"tick": t, "at_risk_by_state": risks, "transitions": counts, "product": wire})
		if e := wave12Cap(out); e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, out)
}
func r66Life(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["intervals"], 256)
	if e != nil {
		return nil, e
	}
	risk, ok := in["initial"].(int64)
	if !ok || risk <= 0 {
		return r66Err(al.Invalid)
	}
	surv := r66Rat(1, 1)
	out := []any{}
	last := int64(0)
	for _, raw := range rows {
		x, e := inferenceRow(ctx, raw, "end", "events", "censored")
		if e != nil {
			return nil, e
		}
		t, d, c := x[0], x[1], x[2]
		if t <= last || risk <= 0 || d < 0 || c < 0 || d > risk || c > risk-d {
			return r66Err(al.Invalid)
		}
		// Effective at-risk = N - C/2; at least N/2 so strictly positive.
		twice := new(big.Int).Sub(new(big.Int).Mul(r66Int(2), r66Int(risk)), r66Int(c))
		step := new(big.Rat).Sub(r66Rat(1, 1), new(big.Rat).SetFrac(new(big.Int).Mul(r66Int(2), r66Int(d)), twice))
		surv.Mul(surv, step)
		out = append(out, al.Inputs{"start": last, "end": t, "at_risk": risk, "effective_at_risk": new(big.Rat).SetFrac(twice, r66Int(2)).RatString(), "interval_survival": step.RatString(), "survival": surv.RatString()})
		risk -= d + c
		last = t
	}
	return wave12Finish(ctx, out)
}
func r66Laplace(ctx context.Context, in al.Inputs) (any, error) {
	ticks, e := r66Ints(ctx, in["ticks"], 1, 1024)
	if e != nil {
		return nil, e
	}
	h, ok := in["horizon"].(int64)
	if !ok || h <= 0 {
		return r66Err(al.Invalid)
	}
	sum := new(big.Int)
	for i, t := range ticks {
		if ctx.Err() != nil {
			return r66Err(al.Canceled)
		}
		if t < 0 || t > h || i > 0 && t < ticks[i-1] {
			return r66Err(al.Invalid)
		}
		sum.Add(sum, r66Int(t))
	}
	// L=(mean(t)-T/2)/(T/sqrt(12 n)); L² = 3(2Σt-nT)²/(n T²).
	n := int64(len(ticks))
	delta := new(big.Int).Sub(new(big.Int).Mul(r66Int(2), sum), new(big.Int).Mul(r66Int(n), r66Int(h)))
	num := new(big.Int).Mul(r66Int(3), new(big.Int).Mul(delta, delta))
	den := new(big.Int).Mul(r66Int(n), new(big.Int).Mul(r66Int(h), r66Int(h)))
	return wave12Finish(ctx, al.Inputs{"sign": int64(delta.Sign()), "statistic_squared": new(big.Rat).SetFrac(num, den).RatString(), "mean_tick": new(big.Rat).SetFrac(sum, r66Int(n)).RatString()})
}

type r66Lifetime struct{ duration, weight int64 }

func r66Lifetimes(ctx context.Context, v any) ([]r66Lifetime, *big.Int, error) {
	rows, e := inferenceArray(ctx, v, 64)
	if e != nil {
		return nil, nil, e
	}
	z := []r66Lifetime{}
	seen := map[int64]bool{}
	sum := new(big.Int)
	for _, r := range rows {
		x, e := inferenceRow(ctx, r, "duration", "weight")
		if e != nil {
			return nil, nil, e
		}
		if x[0] <= 0 || x[1] <= 0 || seen[x[0]] {
			return nil, nil, al.Reject(al.Invalid)
		}
		seen[x[0]] = true
		z = append(z, r66Lifetime{x[0], x[1]})
		sum.Add(sum, r66Int(x[1]))
	}
	sort.Slice(z, func(i, j int) bool { return z[i].duration < z[j].duration })
	return z, sum, nil
}
func r66Renewal(ctx context.Context, in al.Inputs) (any, error) {
	z, sum, e := r66Lifetimes(ctx, in["lifetimes"])
	if e != nil {
		return nil, e
	}
	h, ok := in["horizon"].(int64)
	if !ok || h < 0 || h > 128 {
		return r66Err(al.Invalid)
	}
	max := int(h / z[0].duration)
	// F_k=P(S_k≤h) computed by exact convolution of integer weights for sum≤h.
	prev := make([]*big.Int, h+1)
	for i := range prev {
		prev[i] = new(big.Int)
	}
	prev[0].SetInt64(1)
	den := r66Int(1)
	cdf := []*big.Rat{r66Rat(1, 1)}
	for k := 1; k <= max; k++ {
		if ctx.Err() != nil {
			return r66Err(al.Canceled)
		}
		next := make([]*big.Int, h+1)
		for i := range next {
			next[i] = new(big.Int)
		}
		for t, v := range prev {
			if ctx.Err() != nil {
				return r66Err(al.Canceled)
			}
			if v.Sign() == 0 {
				continue
			}
			for _, r := range z {
				if r.duration > h-int64(t) {
					break
				}
				j := int64(t) + r.duration
				next[j].Add(next[j], new(big.Int).Mul(v, r66Int(r.weight)))
			}
		}
		total := new(big.Int)
		for _, v := range next {
			total.Add(total, v)
		}
		den.Mul(den, sum)
		cdf = append(cdf, new(big.Rat).SetFrac(total, den))
		prev = next
	}
	cdf = append(cdf, r66Rat(0, 1))
	out := []any{}
	mean := new(big.Rat)
	for k := 0; k <= max; k++ {
		p := new(big.Rat).Sub(cdf[k], cdf[k+1])
		out = append(out, al.Inputs{"count": int64(k), "probability": p.RatString()})
		mean.Add(mean, new(big.Rat).Mul(p, r66Rat(int64(k), 1)))
	}
	return wave12Finish(ctx, al.Inputs{"pmf": out, "expected_count": mean.RatString()})
}
func r66Replace(ctx context.Context, in al.Inputs) (any, error) {
	z, sum, e := r66Lifetimes(ctx, in["lifetimes"])
	if e != nil {
		return nil, e
	}
	ages, e := r66Ints(ctx, in["ages"], 1, 128)
	if e != nil {
		return nil, e
	}
	pc, a := in["preventive_cost"].(int64)
	fc, b := in["failure_cost"].(int64)
	if !a || !b || pc < 0 || fc < 0 {
		return r66Err(al.Invalid)
	}
	seen := map[int64]bool{}
	for _, t := range ages {
		if t <= 0 || seen[t] {
			return r66Err(al.Invalid)
		}
		seen[t] = true
	}
	sort.Slice(ages, func(i, j int) bool { return ages[i] < ages[j] })
	var best *big.Rat
	var age int64
	out := []any{}
	for _, t := range ages {
		if ctx.Err() != nil {
			return r66Err(al.Canceled)
		}
		cost, time, fail := new(big.Int), new(big.Int), new(big.Int)
		for _, v := range z {
			dt, c := t, pc
			if v.duration <= t {
				dt, c = v.duration, fc
				fail.Add(fail, r66Int(v.weight))
			}
			cost.Add(cost, new(big.Int).Mul(r66Int(c), r66Int(v.weight)))
			time.Add(time, new(big.Int).Mul(r66Int(dt), r66Int(v.weight)))
		}
		rate := new(big.Rat).SetFrac(cost, time)
		if best == nil || rate.Cmp(best) < 0 {
			best = rate
			age = t
		}
		out = append(out, al.Inputs{"age": t, "failure_probability": new(big.Rat).SetFrac(fail, sum).RatString(), "expected_cycle_cost": new(big.Rat).SetFrac(cost, sum).RatString(), "expected_cycle_duration": new(big.Rat).SetFrac(time, sum).RatString(), "cost_rate": rate.RatString()})
	}
	return wave12Finish(ctx, al.Inputs{"best_age": age, "best_cost_rate": best.RatString(), "candidates": out})
}

type r66Link struct {
	a, b   int
	weight int64
}
type r66Shock struct {
	mask   uint
	weight int64
}

func r66Network(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return r66Err(al.Canceled)
	}
	n, a := in["node_count"].(int64)
	s, b := in["source"].(int64)
	t, c := in["target"].(int64)
	scale, d := in["scale"].(int64)
	if !a || !b || !c || !d || n < 2 || n > 12 || s < 0 || t < 0 || s >= n || t >= n || s == t || scale <= 0 || scale > 1000000 {
		return r66Err(al.Invalid)
	}
	raw, ok := in["edges"].([]any)
	causes, ok2 := in["common_causes"].([]any)
	if !ok || !ok2 || len(raw)+len(causes) > 16 {
		return r66Err(al.Invalid)
	}
	links := []r66Link{}
	seen := map[[2]int64]bool{}
	for _, r := range raw {
		x, e := inferenceRow(ctx, r, "from", "to", "up_weight")
		if e != nil {
			return nil, e
		}
		key := [2]int64{x[0], x[1]}
		if x[0] < 0 || x[1] <= x[0] || x[1] >= n || x[2] < 0 || x[2] > scale || seen[key] {
			return r66Err(al.Invalid)
		}
		seen[key] = true
		links = append(links, r66Link{int(x[0]), int(x[1]), x[2]})
	}
	shocks := []r66Shock{}
	for _, raw := range causes {
		if ctx.Err() != nil {
			return r66Err(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return r66Err(al.Invalid)
		}
		w, ok := r["failure_weight"].(int64)
		if !ok || w < 0 || w > scale {
			return r66Err(al.Invalid)
		}
		a, e := r66Ints(ctx, r["edges"], 1, len(links))
		if e != nil {
			return nil, e
		}
		var mask uint
		for _, i := range a {
			if i < 0 || i >= int64(len(links)) {
				return r66Err(al.Invalid)
			}
			bit := uint(1) << i
			if mask&bit != 0 {
				return r66Err(al.Invalid)
			}
			mask |= bit
		}
		shocks = append(shocks, r66Shock{mask, w})
	}
	vars := len(links) + len(shocks)
	states := uint(1) << vars
	den := new(big.Int).Exp(r66Int(scale), r66Int(int64(vars)), nil)
	num := new(big.Int)
	for m := uint(0); m < states; m++ {
		if ctx.Err() != nil {
			return r66Err(al.Canceled)
		}
		up := m & ((uint(1) << len(links)) - 1)
		w := r66Int(1)
		for i, l := range links {
			p := l.weight
			if up&(uint(1)<<i) == 0 {
				p = scale - p
			}
			w.Mul(w, r66Int(p))
		}
		for i, sh := range shocks {
			p := scale - sh.weight
			if m&(uint(1)<<(len(links)+i)) != 0 {
				p = sh.weight
				up &^= sh.mask
			}
			w.Mul(w, r66Int(p))
		}
		if w.Sign() == 0 {
			continue
		}
		reach := uint(1) << s
		for {
			prev := reach
			for i, l := range links {
				if up&(uint(1)<<i) != 0 {
					a, b := uint(1)<<l.a, uint(1)<<l.b
					if reach&(a|b) != 0 {
						reach |= a | b
					}
				}
			}
			if reach == prev {
				break
			}
		}
		if reach&(uint(1)<<t) != 0 {
			num.Add(num, w)
		}
	}
	return wave12Finish(ctx, al.Inputs{"reliability": new(big.Rat).SetFrac(num, den).RatString(), "enumerated_states": int64(states)})
}

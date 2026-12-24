package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerQueueModelWave111(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"queue.replay_multilevel_feedback_ticks_int", al.Ports{"jobs": al.Records, "quanta": al.Array, "horizon": al.Int}, q111MLF},
		{"queue.replay_shortest_remaining_ticks_int", al.Ports{"jobs": al.Records, "horizon": al.Int}, q111SRPT},
		{"queue.replay_fork_join_fifo_branches_int", al.Ports{"jobs": al.Records, "branches": al.Int}, q111Fork},
		{"queue.replay_gated_cyclic_polling_int", al.Ports{"jobs": al.Records, "queues": al.Int, "switch_ticks": al.Int, "horizon": al.Int}, q111Poll},
		{"queue.replay_bulk_service_timeout_int", al.Ports{"arrivals": al.Array, "capacity": al.Int, "timeout": al.Int, "service": al.Int, "horizon": al.Int}, q111Bulk},
		{"queue.replay_hedged_fifo_cancel_int", al.Ports{"jobs": al.Records, "horizon": al.Int}, q111Hedge},
		{"queue.delivered_age_sawtooth_integral_int", al.Ports{"deliveries": al.Records, "initial_generation": al.Int, "horizon": al.Int}, q111Age},
		{"queue.finite_batch_buffer_distribution_int", al.Ports{"arrivals": al.Array, "capacity": al.Int, "service": al.Int, "initial": al.Int, "steps": al.Int}, q111Buffer},
		{"probability.alternating_renewal_availability_int", al.Ports{"uptime": al.Array, "downtime": al.Array, "horizon": al.Int}, q111Renew},
		{"probability.shared_repair_pool_count_distribution_int", al.Ports{"components": al.Int, "repairers": al.Int, "initial_failed": al.Int, "failure_weight": al.Int, "repair_weight": al.Int, "scale": al.Int, "steps": al.Int}, q111Repair},
		{"probability.ordered_cold_spare_mission_int", al.Ports{"lifetimes": al.Array, "switch_weights": al.Array, "scale": al.Int, "horizon": al.Int}, q111Spare},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func q111Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func q111Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func q111N(v any, lo, hi int) (int, error) {
	x, ok := v.(int64)
	if !ok || x < int64(lo) {
		return 0, al.Reject(al.Invalid)
	}
	if x > int64(hi) {
		return 0, al.Reject(al.Limit)
	}
	return int(x), nil
}
func q111Arr(v any, lo, hi int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func q111Vec(ctx context.Context, v any, lo, hi, min, max int) ([]int, error) {
	a, e := q111Arr(v, lo, hi)
	if e != nil {
		return nil, e
	}
	o := make([]int, len(a))
	for i, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		o[i], e = q111N(x, min, max)
		if e != nil {
			return nil, e
		}
	}
	return o, nil
}
func q111Fields(v any, keys []string, mins, maxs []int) ([]int, error) {
	m, ok := v.(al.Inputs)
	if !ok || len(m) != len(keys) {
		return nil, al.Reject(al.Invalid)
	}
	o := make([]int, len(keys))
	for i, k := range keys {
		a, e := q111N(m[k], mins[i], maxs[i])
		if e != nil {
			return nil, e
		}
		o[i] = a
	}
	return o, nil
}
func q111Rows(ctx context.Context, v any, keys []string, mins, maxs []int) ([][]int, error) {
	a, e := q111Arr(v, 0, 64)
	if e != nil {
		return nil, e
	}
	o := make([][]int, len(a))
	for i, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		o[i], e = q111Fields(x, keys, mins, maxs)
		if e != nil {
			return nil, e
		}
	}
	return o, nil
}
func q111H(in al.Inputs) (int, error) { return q111N(in["horizon"], 1, 256) }
func q111Nullable(v int) any {
	if v < 0 {
		return nil
	}
	return v
}
func q111Min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
func q111Max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
func q111Jobs(ctx context.Context, v any, h int) ([][]int, error) {
	return q111Rows(ctx, v, []string{"arrival", "service"}, []int{0, 1}, []int{h, 256})
}
func q111Trace(ctx context.Context, j [][]int, trace []any, done []int, rem []int) (any, error) {
	rows := []any{}
	for i := range j {
		rows = append(rows, al.Inputs{"ordinal": i, "completion": q111Nullable(done[i]), "remaining": rem[i]})
	}
	return wave12Finish(ctx, al.Inputs{"timeline": trace, "jobs": rows})
}
func q111MLF(ctx context.Context, in al.Inputs) (any, error) {
	if e := q111Start(ctx, in, 3); e != nil {
		return nil, e
	}
	h, e := q111H(in)
	if e != nil {
		return nil, e
	}
	j, e := q111Jobs(ctx, in["jobs"], h)
	if e != nil {
		return nil, e
	}
	q, e := q111Vec(ctx, in["quanta"], 2, 8, 1, 256)
	if e != nil {
		return nil, e
	}
	rem := make([]int, len(j))
	done := make([]int, len(j))
	used := make([]int, len(j))
	level := make([]int, len(j))
	queues := make([][]int, len(q))
	for i, x := range j {
		rem[i] = x[1]
		done[i] = -1
	}
	trace := []any{}
	for t := 0; t < h; t++ {
		if ctx.Err() != nil {
			return q111Err(al.Canceled)
		}
		for i, x := range j {
			if x[0] == t {
				queues[0] = append(queues[0], i)
			}
		}
		l := -1
		for k, z := range queues {
			if len(z) > 0 {
				l = k
				break
			}
		}
		if l < 0 {
			trace = append(trace, nil)
			continue
		}
		i := queues[l][0]
		trace = append(trace, al.Inputs{"ordinal": i, "level": l})
		rem[i]--
		used[i]++
		if rem[i] == 0 {
			done[i] = t + 1
			queues[l] = queues[l][1:]
		} else if used[i] == q[l] {
			queues[l] = queues[l][1:]
			level[i] = q111Min(l+1, len(q)-1)
			used[i] = 0
			queues[level[i]] = append(queues[level[i]], i)
		}
	}
	return q111Trace(ctx, j, trace, done, rem)
}
func q111SRPT(ctx context.Context, in al.Inputs) (any, error) {
	if e := q111Start(ctx, in, 2); e != nil {
		return nil, e
	}
	h, e := q111H(in)
	if e != nil {
		return nil, e
	}
	j, e := q111Jobs(ctx, in["jobs"], h)
	if e != nil {
		return nil, e
	}
	rem := make([]int, len(j))
	done := make([]int, len(j))
	for i, x := range j {
		rem[i] = x[1]
		done[i] = -1
	}
	trace := []any{}
	for t := 0; t < h; t++ {
		if ctx.Err() != nil {
			return q111Err(al.Canceled)
		}
		best := -1
		for i, x := range j {
			if x[0] <= t && rem[i] > 0 && (best < 0 || rem[i] < rem[best] || rem[i] == rem[best] && (x[0] < j[best][0] || x[0] == j[best][0] && i < best)) {
				best = i
			}
		}
		trace = append(trace, q111Nullable(best))
		if best >= 0 {
			rem[best]--
			if rem[best] == 0 {
				done[best] = t + 1
			}
		}
	}
	return q111Trace(ctx, j, trace, done, rem)
}
func q111Fork(ctx context.Context, in al.Inputs) (any, error) {
	if e := q111Start(ctx, in, 2); e != nil {
		return nil, e
	}
	n, e := q111N(in["branches"], 2, 8)
	if e != nil {
		return nil, e
	}
	a, e := q111Arr(in["jobs"], 0, 64)
	if e != nil {
		return nil, e
	}
	arrival := make([]int, len(a))
	service := make([][]int, len(a))
	ord := make([]int, len(a))
	for i, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 2 {
			return q111Err(al.Invalid)
		}
		arrival[i], e = q111N(m["arrival"], 0, 256)
		if e != nil {
			return nil, e
		}
		service[i], e = q111Vec(ctx, m["services"], n, n, 1, 256)
		if e != nil {
			return nil, e
		}
		ord[i] = i
	}
	sort.SliceStable(ord, func(i, j int) bool { return arrival[ord[i]] < arrival[ord[j]] })
	free := make([]int, n)
	rows := make([]any, len(a))
	for _, i := range ord {
		if ctx.Err() != nil {
			return q111Err(al.Canceled)
		}
		s := make([]int, n)
		c := make([]int, n)
		end := 0
		for k, d := range service[i] {
			s[k] = q111Max(free[k], arrival[i])
			c[k] = s[k] + d
			free[k] = c[k]
			end = q111Max(end, c[k])
		}
		rows[i] = al.Inputs{"ordinal": i, "starts": s, "completions": c, "join": end}
	}
	return wave12Finish(ctx, al.Inputs{"jobs": rows})
}
func q111Poll(ctx context.Context, in al.Inputs) (any, error) {
	if e := q111Start(ctx, in, 4); e != nil {
		return nil, e
	}
	h, e := q111H(in)
	if e != nil {
		return nil, e
	}
	n, e := q111N(in["queues"], 2, 8)
	if e != nil {
		return nil, e
	}
	sw, e := q111N(in["switch_ticks"], 1, 256)
	if e != nil {
		return nil, e
	}
	j, e := q111Rows(ctx, in["jobs"], []string{"arrival", "service", "queue"}, []int{0, 1, 0}, []int{h, 256, n - 1})
	if e != nil {
		return nil, e
	}
	rem := make([]int, len(j))
	done := make([]int, len(j))
	for i, x := range j {
		rem[i] = x[1]
		done[i] = -1
	}
	pending := make([][]int, n)
	gate := []int{}
	q := 0
	switchLeft := 0
	open := true
	trace := []any{}
	for t := 0; t < h; t++ {
		if ctx.Err() != nil {
			return q111Err(al.Canceled)
		}
		for i, x := range j {
			if x[0] == t {
				pending[x[2]] = append(pending[x[2]], i)
			}
		}
		if open {
			gate = pending[q]
			pending[q] = nil
			open = false
		}
		if len(gate) > 0 {
			i := gate[0]
			trace = append(trace, al.Inputs{"queue": q, "ordinal": i})
			rem[i]--
			if rem[i] == 0 {
				done[i] = t + 1
				gate = gate[1:]
			}
			continue
		}
		if switchLeft == 0 {
			switchLeft = sw
		}
		trace = append(trace, nil)
		switchLeft--
		if switchLeft == 0 {
			q = (q + 1) % n
			open = true
		}
	}
	return q111Trace(ctx, j, trace, done, rem)
}
func q111Bulk(ctx context.Context, in al.Inputs) (any, error) {
	if e := q111Start(ctx, in, 5); e != nil {
		return nil, e
	}
	h, e := q111H(in)
	if e != nil {
		return nil, e
	}
	a, e := q111Vec(ctx, in["arrivals"], 0, 64, 0, h)
	if e != nil {
		return nil, e
	}
	cap, e := q111N(in["capacity"], 1, 64)
	if e != nil {
		return nil, e
	}
	timeout, e := q111N(in["timeout"], 0, 256)
	if e != nil {
		return nil, e
	}
	service, e := q111N(in["service"], 1, 256)
	if e != nil {
		return nil, e
	}
	pending := []int{}
	batches := []any{}
	done := make([]int, len(a))
	for i := range done {
		done[i] = -1
	}
	free := 0
	for t := 0; t < h; t++ {
		if ctx.Err() != nil {
			return q111Err(al.Canceled)
		}
		for i, v := range a {
			if v == t {
				pending = append(pending, i)
			}
		}
		if t >= free && len(pending) > 0 && (len(pending) >= cap || t-a[pending[0]] >= timeout) {
			n := q111Min(cap, len(pending))
			ids := append([]int{}, pending[:n]...)
			pending = pending[n:]
			free = t + service
			batches = append(batches, al.Inputs{"start": t, "end": free, "ordinals": ids})
			if free <= h {
				for _, i := range ids {
					done[i] = free
				}
			}
		}
	}
	rows := []any{}
	for i, d := range done {
		rows = append(rows, al.Inputs{"ordinal": i, "completion": q111Nullable(d)})
	}
	return wave12Finish(ctx, al.Inputs{"batches": batches, "jobs": rows})
}
func q111Hedge(ctx context.Context, in al.Inputs) (any, error) {
	if e := q111Start(ctx, in, 2); e != nil {
		return nil, e
	}
	h, e := q111H(in)
	if e != nil {
		return nil, e
	}
	j, e := q111Rows(ctx, in["jobs"], []string{"arrival", "primary", "secondary", "delay"}, []int{0, 1, 1, 0}, []int{h, 256, 256, 256})
	if e != nil {
		return nil, e
	}
	n := len(j)
	rem := make([][2]int, n)
	worked := make([][2]int, n)
	done := make([]int, n)
	winner := make([]int, n)
	for i, x := range j {
		rem[i] = [2]int{x[1], x[2]}
		done[i] = -1
		winner[i] = -1
	}
	queues := [2][]int{}
	trace := []any{}
	for t := 0; t < h; t++ {
		if ctx.Err() != nil {
			return q111Err(al.Canceled)
		}
		for i, x := range j {
			if x[0] == t {
				queues[0] = append(queues[0], i)
			}
			if x[0]+x[3] == t && done[i] < 0 {
				queues[1] = append(queues[1], i)
			}
		}
		selected := [2]int{-1, -1}
		for k := 0; k < 2; k++ {
			for len(queues[k]) > 0 && done[queues[k][0]] >= 0 {
				queues[k] = queues[k][1:]
			}
			if len(queues[k]) > 0 {
				i := queues[k][0]
				selected[k] = i
				rem[i][k]--
				worked[i][k]++
			}
		}
		trace = append(trace, []any{q111Nullable(selected[0]), q111Nullable(selected[1])})
		for k, i := range selected {
			if i >= 0 && rem[i][k] == 0 && done[i] < 0 {
				done[i] = t + 1
				winner[i] = k
			}
		}
	}
	rows := []any{}
	for i := range j {
		rows = append(rows, al.Inputs{"ordinal": i, "completion": q111Nullable(done[i]), "winner": q111Nullable(winner[i]), "work": worked[i]})
	}
	return wave12Finish(ctx, al.Inputs{"jobs": rows, "timeline": trace})
}
func q111Age(ctx context.Context, in al.Inputs) (any, error) {
	if e := q111Start(ctx, in, 3); e != nil {
		return nil, e
	}
	h, e := q111H(in)
	if e != nil {
		return nil, e
	}
	initial, e := q111N(in["initial_generation"], -256, 0)
	if e != nil {
		return nil, e
	}
	j, e := q111Rows(ctx, in["deliveries"], []string{"generation", "delivery"}, []int{-256, 0}, []int{h, h})
	if e != nil {
		return nil, e
	}
	for _, x := range j {
		if x[0] > x[1] {
			return q111Err(al.Invalid)
		}
	}
	last := initial
	area2 := 0
	fresh := []int{}
	stale := []int{}
	for t := 0; t <= h; t++ {
		if ctx.Err() != nil {
			return q111Err(al.Canceled)
		}
		for i, x := range j {
			if x[1] == t {
				if x[0] > last {
					last = x[0]
					fresh = append(fresh, i)
				} else {
					stale = append(stale, i)
				}
			}
		}
		if t < h {
			area2 += 2*(t-last) + 1
		}
	}
	return wave12Finish(ctx, al.Inputs{"area": new(big.Rat).SetFrac64(int64(area2), 2).RatString(), "mean": new(big.Rat).SetFrac64(int64(area2), int64(2*h)).RatString(), "end_age": h - last, "fresh": fresh, "stale": stale})
}
func q111Rat(n, d int) *big.Rat { return new(big.Rat).SetFrac64(int64(n), int64(d)) }
func q111Zeros(n int) []*big.Rat {
	o := make([]*big.Rat, n)
	for i := range o {
		o[i] = new(big.Rat)
	}
	return o
}
func q111Wire(a []*big.Rat) []string {
	o := make([]string, len(a))
	for i, v := range a {
		o[i] = v.RatString()
	}
	return o
}
func q111PMF(ctx context.Context, v any, min, max int) ([]*big.Rat, error) {
	w, e := q111Vec(ctx, v, min, max, 0, 1000)
	if e != nil {
		return nil, e
	}
	sum := 0
	for _, x := range w {
		sum += x
	}
	if sum == 0 {
		return nil, al.Reject(al.Invalid)
	}
	o := q111Zeros(len(w))
	for i, x := range w {
		o[i] = q111Rat(x, sum)
	}
	return o, nil
}
func q111Add(dst, a, b *big.Rat) { dst.Add(dst, new(big.Rat).Mul(a, b)) }
func q111Buffer(ctx context.Context, in al.Inputs) (any, error) {
	if e := q111Start(ctx, in, 5); e != nil {
		return nil, e
	}
	a, e := q111PMF(ctx, in["arrivals"], 1, 9)
	if e != nil {
		return nil, e
	}
	c, e := q111N(in["capacity"], 0, 16)
	if e != nil {
		return nil, e
	}
	s, e := q111N(in["service"], 0, 16)
	if e != nil {
		return nil, e
	}
	init, e := q111N(in["initial"], 0, c)
	if e != nil {
		return nil, e
	}
	steps, e := q111N(in["steps"], 0, 32)
	if e != nil {
		return nil, e
	}
	p := q111Zeros(c + 1)
	p[init].SetInt64(1)
	loss := new(big.Rat)
	rows := []any{al.Inputs{"tick": 0, "pmf": q111Wire(p), "total_expected_loss": "0"}}
	for t := 1; t <= steps; t++ {
		if ctx.Err() != nil {
			return q111Err(al.Canceled)
		}
		next := q111Zeros(c + 1)
		for i, x := range p {
			for j, y := range a {
				v := q111Max(0, i-s) + j
				weight := new(big.Rat).Mul(x, y)
				next[q111Min(c, v)].Add(next[q111Min(c, v)], weight)
				loss.Add(loss, new(big.Rat).Mul(weight, q111Rat(q111Max(0, v-c), 1)))
			}
		}
		p = next
		rows = append(rows, al.Inputs{"tick": t, "pmf": q111Wire(p), "total_expected_loss": loss.RatString()})
	}
	return wave12Finish(ctx, al.Inputs{"timeline": rows})
}
func q111Renew(ctx context.Context, in al.Inputs) (any, error) {
	if e := q111Start(ctx, in, 3); e != nil {
		return nil, e
	}
	h, e := q111N(in["horizon"], 1, 32)
	if e != nil {
		return nil, e
	}
	u, e := q111PMF(ctx, in["uptime"], 1, 8)
	if e != nil {
		return nil, e
	}
	d, e := q111PMF(ctx, in["downtime"], 1, 8)
	if e != nil {
		return nil, e
	}
	a := q111Zeros(h + 1)
	b := q111Zeros(h + 1)
	a[0].SetInt64(1)
	on := q111Zeros(h + 1)
	first := q111Zeros(h + 1)
	down := new(big.Rat)
	for t := 0; t <= h; t++ {
		if ctx.Err() != nil {
			return q111Err(al.Canceled)
		}
		for k, x := range u {
			end := t + k + 1
			for z := t; z <= h && z < end; z++ {
				q111Add(on[z], a[t], x)
			}
			if end <= h {
				q111Add(b[end], a[t], x)
			}
		}
		for k, x := range d {
			end := t + k + 1
			if end <= h {
				q111Add(a[end], b[t], x)
			}
		}
		for k, x := range u {
			if k+1 > t {
				first[t].Add(first[t], x)
			}
		}
	}
	for t := 0; t < h; t++ {
		down.Add(down, new(big.Rat).Sub(q111Rat(1, 1), on[t]))
	}
	return wave12Finish(ctx, al.Inputs{"up_probability": q111Wire(on), "first_failure_survival": q111Wire(first), "expected_down_ticks": down.RatString()})
}
func q111Bin(n, k, w, s int) *big.Rat {
	z := new(big.Int).Binomial(int64(n), int64(k))
	z.Mul(z, new(big.Int).Exp(big.NewInt(int64(w)), big.NewInt(int64(k)), nil))
	z.Mul(z, new(big.Int).Exp(big.NewInt(int64(s-w)), big.NewInt(int64(n-k)), nil))
	return new(big.Rat).SetFrac(z, new(big.Int).Exp(big.NewInt(int64(s)), big.NewInt(int64(n)), nil))
}
func q111Repair(ctx context.Context, in al.Inputs) (any, error) {
	if e := q111Start(ctx, in, 7); e != nil {
		return nil, e
	}
	n, e := q111N(in["components"], 1, 12)
	if e != nil {
		return nil, e
	}
	r, e := q111N(in["repairers"], 0, n)
	if e != nil {
		return nil, e
	}
	init, e := q111N(in["initial_failed"], 0, n)
	if e != nil {
		return nil, e
	}
	s, e := q111N(in["scale"], 1, 1000)
	if e != nil {
		return nil, e
	}
	f, e := q111N(in["failure_weight"], 0, s)
	if e != nil {
		return nil, e
	}
	g, e := q111N(in["repair_weight"], 0, s)
	if e != nil {
		return nil, e
	}
	steps, e := q111N(in["steps"], 0, 32)
	if e != nil {
		return nil, e
	}
	p := q111Zeros(n + 1)
	p[init].SetInt64(1)
	rows := []any{q111Wire(p)}
	kernel := make([][]*big.Rat, n+1)
	for i := 0; i <= n; i++ {
		kernel[i] = q111Zeros(n + 1)
		for a := 0; a <= n-i; a++ {
			for b := 0; b <= q111Min(r, i); b++ {
				q111Add(kernel[i][i+a-b], q111Bin(n-i, a, f, s), q111Bin(q111Min(r, i), b, g, s))
			}
		}
	}
	for t := 0; t < steps; t++ {
		if ctx.Err() != nil {
			return q111Err(al.Canceled)
		}
		next := q111Zeros(n + 1)
		for i, x := range p {
			for j, y := range kernel[i] {
				q111Add(next[j], x, y)
			}
		}
		p = next
		rows = append(rows, q111Wire(p))
	}
	return wave12Finish(ctx, al.Inputs{"failed_count_pmf": rows})
}
func q111Spare(ctx context.Context, in al.Inputs) (any, error) {
	if e := q111Start(ctx, in, 4); e != nil {
		return nil, e
	}
	h, e := q111N(in["horizon"], 1, 32)
	if e != nil {
		return nil, e
	}
	s, e := q111N(in["scale"], 1, 1000)
	if e != nil {
		return nil, e
	}
	a, e := q111Arr(in["lifetimes"], 1, 8)
	if e != nil {
		return nil, e
	}
	sw, e := q111Vec(ctx, in["switch_weights"], len(a)-1, len(a)-1, 0, s)
	if e != nil {
		return nil, e
	}
	start := q111Zeros(h + 1)
	start[0].SetInt64(1)
	survive := q111Zeros(h + 1)
	failed := q111Zeros(h + 1)
	for i, v := range a {
		p, e := q111PMF(ctx, v, 1, 8)
		if e != nil {
			return nil, e
		}
		next := q111Zeros(h + 1)
		for t, x := range start {
			if ctx.Err() != nil {
				return q111Err(al.Canceled)
			}
			for k, y := range p {
				end := t + k + 1
				m := new(big.Rat).Mul(x, y)
				for z := t; z <= h && z < end; z++ {
					survive[z].Add(survive[z], m)
				}
				if i < len(sw) && end <= h {
					q111Add(next[end], m, q111Rat(sw[i], s))
					q111Add(failed[end], m, q111Rat(s-sw[i], s))
				}
			}
		}
		start = next
	}
	for t := 1; t <= h; t++ {
		failed[t].Add(failed[t], failed[t-1])
	}
	return wave12Finish(ctx, al.Inputs{"survival": q111Wire(survive), "failed_switch_cdf": q111Wire(failed)})
}

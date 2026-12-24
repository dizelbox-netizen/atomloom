package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerQueueingWave87(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"queue.birth_death_stationary_int", al.Ports{"birth_rates": al.Array, "death_rates": al.Array}, q87Stationary},
		{"queue.birth_death_endpoint_absorption_int", al.Ports{"birth_rates": al.Array, "death_rates": al.Array}, q87Absorb},
		{"queue.engset_finite_source_blocking_int", al.Ports{"sources": al.Int, "servers": al.Int, "arrival_rate": al.Int, "service_rate": al.Int}, q87Engset},
		{"queue.mg1_pollaczek_khinchin_int", al.Ports{"service": al.Records, "arrival_numerator": al.Int, "arrival_denominator": al.Int}, q87MG1},
		{"queue.replay_fcfs_patience_int", al.Ports{"jobs": al.Records, "servers": al.Int, "waiting_capacity": al.Int}, q87FCFS},
		{"queue.replay_processor_sharing_int", al.Ports{"jobs": al.Records}, q87PS},
		{"network.empirical_arrival_envelope_int", al.Ports{"cumulative": al.Array}, q87Envelope},
		{"network.finite_min_plus_convolution_int", al.Ports{"left": al.Array, "right": al.Array}, q87Conv},
		{"network.finite_min_plus_deconvolution_int", al.Ports{"left": al.Array, "right": al.Array}, q87Deconv},
		{"network.finite_curve_deviations_int", al.Ports{"arrival": al.Array, "service": al.Array}, q87Deviation},
		{"queue.replay_deficit_round_robin_packets_int", al.Ports{"queues": al.Array, "quanta": al.Array}, q87DRR},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v, e := a.fn(ctx, in)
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

func q87Rates(ctx context.Context, in al.Inputs, max int) ([]int64, []int64, error) {
	a, e := r80Ints(ctx, in["birth_rates"], 1, max)
	if e != nil {
		return nil, nil, e
	}
	b, e := r80Ints(ctx, in["death_rates"], len(a), len(a))
	if e != nil {
		return nil, nil, e
	}
	if !s82Positive(a) || !s82Positive(b) {
		return nil, nil, al.Reject(al.Invalid)
	}
	return a, b, nil
}

// State i -> i+1 at a[i], i+1 -> i at b[i].
func q87Stationary(ctx context.Context, in al.Inputs) (any, error) {
	a, b, e := q87Rates(ctx, in, 32)
	if e != nil {
		return nil, e
	}
	p := []*big.Rat{r80R(1)}
	for i, x := range a {
		p = append(p, r80Mul(p[i], new(big.Rat).SetFrac64(x, b[i])))
	}
	total := r80R(0)
	for _, v := range p {
		total.Add(total, v)
	}
	mean := r80R(0)
	for i, v := range p {
		p[i] = r80Div(v, total)
		mean.Add(mean, r80Mul(r80R(int64(i)), p[i]))
	}
	return map[string]any{"probabilities": r80Wire(p), "mean_state": mean.RatString()}, nil
}

// Interior 1..n-1; endpoints 0 and n absorbing, endpoint outgoing rates ignored.
func q87Absorb(ctx context.Context, in al.Inputs) (any, error) {
	a, b, e := q87Rates(ctx, in, 17)
	if e != nil {
		return nil, e
	}
	n := len(a)
	if n < 2 {
		return r80Err(al.Invalid)
	}
	// Upper-hit probability from increments proportional to product death/birth.
	inc := []*big.Rat{r80R(1)}
	for i := 1; i < n; i++ {
		inc = append(inc, r80Mul(inc[i-1], new(big.Rat).SetFrac64(b[i-1], a[i])))
	}
	den := r80R(0)
	for _, v := range inc {
		den.Add(den, v)
	}
	p := []*big.Rat{r80R(0)}
	for i, v := range inc {
		p = append(p, r80Add(p[i], r80Div(v, den)))
	}
	// Tridiagonal mean residence-time equations: (lambda+mu)T_i-lambda*T_(i+1)-mu*T_(i-1)=1.
	mat := t68Matrix(n - 1)
	rhs := make([]*big.Rat, n-1)
	for i := 1; i < n; i++ {
		j := i - 1
		mat[j][j].Set(r80Add(r80R(a[i]), r80R(b[i-1])))
		if j > 0 {
			mat[j][j-1].Neg(r80R(b[i-1]))
		}
		if j+1 < n-1 {
			mat[j][j+1].Neg(r80R(a[i]))
		}
		rhs[j] = r80R(1)
	}
	sol, e := t68Solve(ctx, mat, rhs)
	if e != nil {
		return nil, e
	}
	times := append([]*big.Rat{r80R(0)}, sol...)
	times = append(times, r80R(0))
	return map[string]any{"hit_upper_probabilities": r80Wire(p), "mean_absorption_times": r80Wire(times)}, nil
}
func q87Engset(ctx context.Context, in al.Inputs) (any, error) {
	n, N := s82Int(in, "sources")
	c, C := s82Int(in, "servers")
	a, A := s82Int(in, "arrival_rate")
	b, B := s82Int(in, "service_rate")
	if !N || !C || !A || !B || n < 1 || n > 64 || c < 1 || c > n || a <= 0 || b <= 0 {
		return r80Err(al.Invalid)
	}
	// Arrival-conditioned distribution over other N-1 sources, truncated at c.
	w := r80R(1)
	den := r80R(1)
	last := r80R(0)
	for i := int64(1); i <= c && i < n; i++ {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		w = r80Mul(w, r80Mul(new(big.Rat).SetFrac64(n-i, i), new(big.Rat).SetFrac64(a, b)))
		den.Add(den, w)
		if i == c {
			last = new(big.Rat).Set(w)
		}
	}
	return map[string]any{"blocking_probability": r80Div(last, den).RatString()}, nil
}
func q87MG1(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := r80Pairs(ctx, in["service"], 1, 64, "duration", "weight")
	if e != nil {
		return nil, e
	}
	a, A := s82Int(in, "arrival_numerator")
	b, B := s82Int(in, "arrival_denominator")
	if !A || !B || a < 0 || b <= 0 {
		return r80Err(al.Invalid)
	}
	seen := map[int64]bool{}
	den, m1, m2 := r80R(0), r80R(0), r80R(0)
	for _, r := range rows {
		if r[0] < 0 || r[1] <= 0 || seen[r[0]] {
			return r80Err(al.Invalid)
		}
		seen[r[0]] = true
		w, x := r80R(r[1]), r80R(r[0])
		den.Add(den, w)
		m1.Add(m1, r80Mul(w, x))
		m2.Add(m2, r80Mul(w, r80Sq(x)))
	}
	m1 = r80Div(m1, den)
	m2 = r80Div(m2, den)
	lambda := new(big.Rat).SetFrac64(a, b)
	rho := r80Mul(lambda, m1)
	if rho.Cmp(r80R(1)) >= 0 {
		return r80Err(al.Invalid)
	}
	w := r80Div(r80Mul(lambda, m2), r80Mul(r80R(2), r80Sub(r80R(1), rho)))
	return map[string]any{"mean_service": m1.RatString(), "second_service_moment": m2.RatString(), "utilization": rho.RatString(), "mean_queue_wait": w.RatString(), "mean_sojourn": r80Add(w, m1).RatString(), "mean_queue_length": r80Mul(lambda, w).RatString()}, nil
}

type q87Job struct {
	ordinal                 int
	arrival, work, patience int64
}

func q87Jobs(ctx context.Context, v any, patient bool) ([]q87Job, error) {
	raw, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 128 {
		return nil, al.Reject(al.Limit)
	}
	jobs := []q87Job{}
	for i, row := range raw {
		fields := []string{"arrival", "work"}
		if patient {
			fields = append(fields, "patience")
		}
		a, e := inferenceRow(ctx, row, fields...)
		if e != nil {
			return nil, e
		}
		if a[0] < 0 || a[0] > 1000000000000 || a[1] <= 0 || a[1] > 1000000000000 {
			return nil, al.Reject(al.Invalid)
		}
		p := int64(0)
		if patient {
			p = a[2]
			if p < 0 || p > 1000000000000 {
				return nil, al.Reject(al.Invalid)
			}
		}
		jobs = append(jobs, q87Job{i, a[0], a[1], p})
	}
	sort.SliceStable(jobs, func(i, j int) bool { return jobs[i].arrival < jobs[j].arrival })
	return jobs, nil
}

// Pre-schedule each admitted customer's earliest FCFS slot; a customer
// abandoning before that slot cannot delay later customers.
func q87FCFS(ctx context.Context, in al.Inputs) (any, error) {
	jobs, e := q87Jobs(ctx, in["jobs"], true)
	if e != nil {
		return nil, e
	}
	c, C := s82Int(in, "servers")
	cap, K := s82Int(in, "waiting_capacity")
	if !C || !K || c < 1 || c > 16 || cap < 0 || cap > 128 {
		return r80Err(al.Invalid)
	}
	free := make([]int64, int(c))
	out := make([]any, len(jobs))
	waitingUntil := []int64{}
	for _, j := range jobs {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		active := []int64{}
		for _, t := range waitingUntil {
			if t > j.arrival {
				active = append(active, t)
			}
		}
		waitingUntil = active
		server := 0
		for s := 1; s < len(free); s++ {
			if free[s] < free[server] {
				server = s
			}
		}
		start := max(j.arrival, free[server])
		deadline := j.arrival + j.patience
		r := map[string]any{"ordinal": int64(j.ordinal), "arrival": j.arrival, "status": "dropped", "server": nil, "start": nil, "departure": j.arrival}
		if start == j.arrival || int64(len(waitingUntil)) < cap {
			if start > deadline {
				r["status"] = "abandoned"
				r["departure"] = deadline
				if deadline > j.arrival {
					waitingUntil = append(waitingUntil, deadline)
				}
			} else {
				r["status"] = "completed"
				r["server"] = int64(server)
				r["start"] = start
				r["departure"] = start + j.work
				free[server] = start + j.work
				if start > j.arrival {
					waitingUntil = append(waitingUntil, start)
				}
			}
		}
		out[j.ordinal] = r
	}
	return map[string]any{"jobs": out}, nil
}

// Unit speed processor sharing: every active job gets equal 1/active work rate.
func q87PS(ctx context.Context, in al.Inputs) (any, error) {
	jobs, e := q87Jobs(ctx, in["jobs"], false)
	if e != nil {
		return nil, e
	}
	rem := map[int]*big.Rat{}
	out := make([]any, len(jobs))
	now := r80R(0)
	i := 0
	for i < len(jobs) || len(rem) > 0 {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		if len(rem) == 0 {
			now = r80R(jobs[i].arrival)
		}
		for i < len(jobs) && now.Cmp(r80R(jobs[i].arrival)) == 0 {
			rem[i] = r80R(jobs[i].work)
			i++
		}
		if len(rem) == 0 {
			continue
		}
		var least *big.Rat
		for _, v := range rem {
			if least == nil || v.Cmp(least) < 0 {
				least = new(big.Rat).Set(v)
			}
		}
		active := r80R(int64(len(rem)))
		dt := r80Mul(least, active)
		if i < len(jobs) {
			arrivalDelta := r80Sub(r80R(jobs[i].arrival), now)
			if arrivalDelta.Cmp(dt) < 0 {
				dt = arrivalDelta
			}
		}
		now = r80Add(now, dt)
		work := r80Div(dt, active)
		for id, v := range rem {
			v.Sub(v, work)
			if v.Sign() == 0 {
				j := jobs[id]
				out[j.ordinal] = map[string]any{"ordinal": int64(j.ordinal), "arrival": j.arrival, "completion": now.RatString(), "sojourn": r80Sub(now, r80R(j.arrival)).RatString()}
				delete(rem, id)
			}
		}
	}
	return map[string]any{"jobs": out}, nil
}
func q87Curve(ctx context.Context, v any) ([]int64, error) {
	a, e := r80Ints(ctx, v, 1, 256)
	if e != nil {
		return nil, e
	}
	if a[0] != 0 {
		return nil, al.Reject(al.Invalid)
	}
	for i := 1; i < len(a); i++ {
		if a[i] < a[i-1] {
			return nil, al.Reject(al.Invalid)
		}
	}
	return a, nil
}
func q87Envelope(ctx context.Context, in al.Inputs) (any, error) {
	a, e := q87Curve(ctx, in["cumulative"])
	if e != nil {
		return nil, e
	}
	v := make([]int64, len(a))
	start := make([]int64, len(a))
	for t := range a {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		for i := 0; i+t < len(a); i++ {
			d := a[i+t] - a[i]
			if d > v[t] {
				v[t] = d
				start[t] = int64(i)
			}
		}
	}
	return map[string]any{"envelope": r80IntWire(v), "start_ordinals": r80IntWire(start)}, nil
}
func q87Curves(ctx context.Context, in al.Inputs, k, l string) ([]int64, []int64, error) {
	a, e := q87Curve(ctx, in[k])
	if e != nil {
		return nil, nil, e
	}
	b, e := q87Curve(ctx, in[l])
	if e != nil {
		return nil, nil, e
	}
	if len(a) != len(b) {
		return nil, nil, al.Reject(al.Invalid)
	}
	return a, b, nil
}
func q87Conv(ctx context.Context, in al.Inputs) (any, error) {
	a, b, e := q87Curves(ctx, in, "left", "right")
	if e != nil {
		return nil, e
	}
	v := make([]int64, len(a))
	arg := make([]int64, len(a))
	for t := range a {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		best := big.NewInt(b[t])
		for j := 1; j <= t; j++ {
			z := new(big.Int).Add(big.NewInt(a[j]), big.NewInt(b[t-j]))
			if z.Cmp(best) < 0 {
				best = z
				arg[t] = int64(j)
			}
		}
		v[t] = best.Int64()
	}
	return map[string]any{"values": r80IntWire(v), "split_ordinals": r80IntWire(arg)}, nil
}
func q87Deconv(ctx context.Context, in al.Inputs) (any, error) {
	a, b, e := q87Curves(ctx, in, "left", "right")
	if e != nil {
		return nil, e
	}
	v := make([]int64, len(a))
	arg := make([]int64, len(a))
	for t := range a {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		v[t] = a[t]
		for u := 1; u+t < len(a); u++ {
			z := a[t+u] - b[u]
			if z > v[t] {
				v[t] = z
				arg[t] = int64(u)
			}
		}
	}
	return map[string]any{"values": r80IntWire(v), "shift_ordinals": r80IntWire(arg)}, nil
}
func q87Deviation(ctx context.Context, in al.Inputs) (any, error) {
	a, b, e := q87Curves(ctx, in, "arrival", "service")
	if e != nil {
		return nil, e
	}
	v := int64(0)
	vat := int64(0)
	h := int64(0)
	hat := int64(0)
	rows := make([]any, len(a))
	all := true
	for t, x := range a {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		if d := x - b[t]; d > v {
			v = d
			vat = int64(t)
		}
		j := sort.Search(len(b), func(j int) bool { return b[j] >= x })
		j = max(j, t)
		if j == len(b) {
			rows[t] = nil
			all = false
		} else {
			d := int64(j - t)
			rows[t] = d
			if d > h {
				h = d
				hat = int64(t)
			}
		}
	}
	var hm, ha any
	if all {
		hm = h
		ha = hat
	}
	return map[string]any{"vertical_max": v, "vertical_ordinal": vat, "horizontal_delays": rows, "horizontal_max": hm, "horizontal_ordinal": ha}, nil
}
func q87DRR(ctx context.Context, in al.Inputs) (any, error) {
	queues, e := s82Rows(ctx, in["queues"], 1, 16, 0, 128, false)
	if e != nil {
		return nil, e
	}
	quanta, e := r80Ints(ctx, in["quanta"], len(queues), len(queues))
	if e != nil {
		return nil, e
	}
	count := 0
	for i, q := range queues {
		if quanta[i] <= 0 || quanta[i] > 1000000 {
			return r80Err(al.Invalid)
		}
		for _, x := range q {
			if x <= 0 || x > 1000000 {
				return r80Err(al.Invalid)
			}
			count++
		}
	}
	if count > 128 {
		return r80Err(al.Limit)
	}
	idx := make([]int, len(queues))
	def := make([]int64, len(queues))
	out := []any{}
	visits := 0
	for round := int64(0); len(out) < count; round++ {
		for i, q := range queues {
			if idx[i] == len(q) {
				continue
			}
			if ctx.Err() != nil {
				return r80Err(al.Canceled)
			}
			visits++
			if visits > 100000 {
				return r80Err(al.Limit)
			}
			def[i] += quanta[i]
			for idx[i] < len(q) && q[idx[i]] <= def[i] {
				size := q[idx[i]]
				def[i] -= size
				out = append(out, map[string]any{"flow": int64(i), "packet": int64(idx[i]), "size": size, "round": round, "deficit_after": def[i]})
				idx[i]++
			}
			if idx[i] == len(q) {
				def[i] = 0
			}
		}
	}
	return map[string]any{"transmissions": out}, nil
}

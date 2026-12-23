package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
)

const decisionRows = 256

func registerExactOperationalDecisions(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		kind  al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"metrics.censored_latency_slo_bounds_int", al.Ports{"rows": al.Records, "limit": al.Int}, al.Object, decisionCensored},
		{"metrics.simulate_priority_service_int", al.Ports{"jobs": al.Records}, al.Records, decisionPriority},
		{"metrics.shortest_rate_violation_int", al.Ports{"rows": al.Records, "failure_ceiling_basis_points": al.Int, "minimum_rows": al.Int}, al.Object, decisionShortest},
		{"metrics.cohort_activity_bounds_int", al.Ports{"cohort": al.Records, "max_age": al.Int}, al.Records, decisionCohort},
		{"metrics.capacity_normalized_jain_exact", al.Ports{"workers": al.Records}, al.Object, decisionJain},
		{"metrics.audit_histogram_refinement_int", al.Ports{"coarse": al.Records, "fine": al.Records}, al.Records, decisionRefinement},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.ports, Output: op.kind, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v, e := op.fn(ctx, in)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			return v, e
		}}); e != nil {
			return e
		}
	}
	return nil
}
func decisionI(n int64) *big.Int { return big.NewInt(n) }
func decisionNonNeg(r al.Inputs, k string) (int64, bool) {
	n, ok := r[k].(int64)
	return n, ok && n >= 0
}
func decisionFraction(q *big.Rat) al.Inputs {
	return al.Inputs{"numerator": q.Num().String(), "denominator": q.Denom().String()}
}
func decisionCensored(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	limit := in["limit"].(int64)
	if len(rows) > decisionRows {
		return nil, al.Reject(al.Limit)
	}
	if limit < 0 || len(rows) == 0 {
		return bad()
	}
	var yes, no, unknown int64
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		elapsed, a := decisionNonNeg(r, "elapsed")
		event, b := r["completed"].(bool)
		if len(r) != 2 || !a || !b {
			return bad()
		}
		if elapsed > limit {
			no++
		} else if event {
			yes++
		} else {
			unknown++
		}
	}
	return al.Inputs{"known_within": yes, "known_over": no, "unknown": unknown, "minimum_within": yes, "maximum_within": yes + unknown}, nil
}
func decisionPriority(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["jobs"].([]any)
	if len(rows) > decisionRows {
		return nil, al.Reject(al.Limit)
	}
	type job struct {
		arrival, duration, priority int64
		done                        bool
	}
	jobs := make([]job, 0, len(rows))
	for _, v := range rows {
		r := v.(al.Inputs)
		a, ok := r["arrival"].(int64)
		d, b := decisionNonNeg(r, "duration")
		p, c := r["priority"].(int64)
		if len(r) != 3 || !ok || !b || !c || d == 0 {
			return bad()
		}
		jobs = append(jobs, job{arrival: a, duration: d, priority: p})
	}
	out := []any{}
	var now *big.Int
	for step := range jobs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next, pick := -1, -1
		for i, j := range jobs {
			if j.done {
				continue
			}
			if next < 0 || j.arrival < jobs[next].arrival {
				next = i
			}
			if now != nil && now.Cmp(decisionI(j.arrival)) >= 0 && (pick < 0 || j.priority > jobs[pick].priority || j.priority == jobs[pick].priority && (j.arrival < jobs[pick].arrival || j.arrival == jobs[pick].arrival && i < pick)) {
				pick = i
			}
		}
		if pick < 0 {
			now = decisionI(jobs[next].arrival)
			for i, j := range jobs {
				if !j.done && j.arrival == jobs[next].arrival && (pick < 0 || j.priority > jobs[pick].priority) {
					pick = i
				}
			}
		}
		j := jobs[pick]
		done := new(big.Int).Add(now, decisionI(j.duration))
		out = append(out, al.Inputs{"dispatch_ordinal": int64(step), "input_ordinal": int64(pick), "start_decimal": now.String(), "finish_decimal": done.String(), "wait_ticks_decimal": new(big.Int).Sub(now, decisionI(j.arrival)).String()})
		jobs[pick].done = true
		now = done
	}
	return out, nil
}
func decisionShortest(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	ceiling := in["failure_ceiling_basis_points"].(int64)
	minimum := in["minimum_rows"].(int64)
	if len(rows) > decisionRows {
		return nil, al.Reject(al.Limit)
	}
	if ceiling < 0 || ceiling > 10000 || minimum < 1 || minimum > decisionRows {
		return bad()
	}
	type prefix struct{ total, failed, above *big.Int }
	p := []prefix{{new(big.Int), new(big.Int), new(big.Int)}}
	for _, v := range rows {
		r := v.(al.Inputs)
		n, a := decisionNonNeg(r, "total")
		f, b := decisionNonNeg(r, "failed")
		if len(r) != 2 || !a || !b || f > n {
			return bad()
		}
		previous := p[len(p)-1]
		tn := new(big.Int).Add(previous.total, decisionI(n))
		tf := new(big.Int).Add(previous.failed, decisionI(f))
		above := new(big.Int).Sub(new(big.Int).Mul(tf, decisionI(10000)), new(big.Int).Mul(tn, decisionI(ceiling)))
		p = append(p, prefix{tn, tf, above})
	}
	// Shortest span first; ties are broken by lowest input ordinal.
	for length := int(minimum); length <= len(rows); length++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for i := 0; i+length <= len(rows); i++ {
			j := i + length
			if p[j].above.Cmp(p[i].above) > 0 {
				return al.Inputs{"found": true, "range": al.Inputs{"start": int64(i), "end": int64(j), "total_decimal": new(big.Int).Sub(p[j].total, p[i].total).String(), "failed_decimal": new(big.Int).Sub(p[j].failed, p[i].failed).String()}}, nil
			}
		}
	}
	return al.Inputs{"found": false, "range": nil}, nil
}
func decisionCohort(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["cohort"].([]any)
	limit := in["max_age"].(int64)
	if len(rows) > decisionRows {
		return nil, al.Reject(al.Limit)
	}
	if limit < 0 || limit > 64 {
		return bad()
	}
	active := make([]int64, limit+1)
	observed := make([]int64, limit+1)
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		through, a := decisionNonNeg(r, "observed_through")
		ages, b := r["active_ages"].([]any)
		if len(r) != 2 || !a || !b || through > limit || int64(len(ages)) > through+1 {
			return bad()
		}
		for i := int64(0); i <= through; i++ {
			observed[i]++
		}
		var last int64 = -1
		for _, raw := range ages {
			age, ok := raw.(int64)
			if !ok || age <= last || age > through {
				return bad()
			}
			active[age]++
			last = age
		}
	}
	out := []any{}
	n := int64(len(rows))
	for i, count := range active {
		missing := n - observed[i]
		out = append(out, al.Inputs{"age": int64(i), "observed": observed[i], "known_active": count, "known_inactive": observed[i] - count, "unknown": missing, "maximum_active": count + missing})
	}
	return out, nil
}
func decisionJain(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["workers"].([]any)
	if len(rows) > 64 {
		return nil, al.Reject(al.Limit)
	}
	if len(rows) == 0 {
		return bad()
	}
	sum, squares := new(big.Rat), new(big.Rat)
	var nonzero int64
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		work, a := decisionNonNeg(r, "work")
		capacity, b := decisionNonNeg(r, "capacity")
		if len(r) != 2 || !a || !b || capacity == 0 {
			return bad()
		}
		q := new(big.Rat).SetFrac(decisionI(work), decisionI(capacity))
		sum.Add(sum, q)
		squares.Add(squares, new(big.Rat).Mul(q, q))
		if work != 0 {
			nonzero++
		}
	}
	var index any
	if nonzero > 0 {
		index = decisionFraction(new(big.Rat).Quo(new(big.Rat).Mul(sum, sum), new(big.Rat).Mul(squares, big.NewRat(int64(len(rows)), 1))))
	}
	return al.Inputs{"workers": int64(len(rows)), "nonzero_workers": nonzero, "balance": index}, nil
}

type decisionBand struct{ lo, hi, count int64 }

func decisionBands(rows []any) ([]decisionBand, bool) {
	out := make([]decisionBand, 0, len(rows))
	var last int64
	for i, v := range rows {
		r := v.(al.Inputs)
		lo, a := r["lower"].(int64)
		hi, b := r["upper"].(int64)
		count, c := decisionNonNeg(r, "count")
		if len(r) != 3 || !a || !b || !c || lo > hi || i > 0 && lo <= last {
			return nil, false
		}
		out = append(out, decisionBand{lo, hi, count})
		last = hi
	}
	return out, true
}
func decisionRefinement(ctx context.Context, in al.Inputs) (any, error) {
	c, f := in["coarse"].([]any), in["fine"].([]any)
	if len(c) > decisionRows || len(f) > decisionRows {
		return nil, al.Reject(al.Limit)
	}
	coarse, a := decisionBands(c)
	fine, b := decisionBands(f)
	if !a || !b {
		return bad()
	}
	out := []any{}
	j := 0
	for i, r := range coarse {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if j >= len(fine) || fine[j].lo != r.lo {
			return bad()
		}
		first := j
		sum := new(big.Int)
		for {
			if j >= len(fine) || fine[j].hi > r.hi {
				return bad()
			}
			band := fine[j]
			sum.Add(sum, decisionI(band.count))
			j++
			if band.hi == r.hi {
				break
			}
			if j == len(fine) || fine[j].lo != band.hi+1 {
				return bad()
			}
		}
		delta := new(big.Int).Sub(sum, decisionI(r.count))
		out = append(out, al.Inputs{"coarse_ordinal": int64(i), "fine_start": int64(first), "fine_end": int64(j), "fine_count_decimal": sum.String(), "fine_minus_coarse_decimal": delta.String(), "count_matches": delta.Sign() == 0})
	}
	if j != len(fine) {
		return bad()
	}
	return out, nil
}

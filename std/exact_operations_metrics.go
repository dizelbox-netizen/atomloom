package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"slices"
	"strings"
)

const exactOpsRows = 512

func registerExactOperationsMetrics(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		kind  al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"metrics.request_error_budget_exact", al.Ports{"total": al.Int, "failed": al.Int, "target_basis_points": al.Int}, al.Object, exactOpsBudget},
		{"metrics.apdex_exact_int", al.Ports{"samples": al.Array, "satisfied_max": al.Int, "tolerated_max": al.Int}, al.Object, exactOpsApdex},
		{"metrics.rank_bucket_bounds_int", al.Ports{"buckets": al.Records, "rank": al.Int}, al.Object, exactOpsBucket},
		{"metrics.weighted_concurrency_duration_histogram_int", al.Ports{"intervals": al.Records}, al.Records, exactOpsConcurrent},
		{"metrics.retry_amplification_exact", al.Ports{"attempts": al.Array}, al.Object, exactOpsRetries},
		{"metrics.audit_deadline_outcomes_int", al.Ports{"rows": al.Records, "as_of": al.Int}, al.Records, exactOpsDeadline},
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
func exactOpsInt(n int64) *big.Int { return big.NewInt(n) }
func exactOpsRatio(n, d *big.Int) al.Inputs {
	r := new(big.Rat).SetFrac(n, d)
	return al.Inputs{"numerator": r.Num().String(), "denominator": r.Denom().String()}
}
func exactOpsBudget(_ context.Context, in al.Inputs) (any, error) {
	total, failed, target := in["total"].(int64), in["failed"].(int64), in["target_basis_points"].(int64)
	if total <= 0 || failed < 0 || failed > total || target < 0 || target > 10000 {
		return bad()
	}
	budget := new(big.Int).Mul(exactOpsInt(total), exactOpsInt(10000-target))
	used := new(big.Int).Mul(exactOpsInt(failed), exactOpsInt(10000))
	balance := new(big.Int).Sub(budget, used)
	var burn any
	if budget.Sign() != 0 {
		burn = exactOpsRatio(used, budget)
	}
	return al.Inputs{"allowed_failures": exactOpsRatio(budget, exactOpsInt(10000)), "remaining_failures": exactOpsRatio(balance, exactOpsInt(10000)), "burn_ratio": burn, "budget_exceeded": balance.Sign() < 0}, nil
}
func exactOpsApdex(ctx context.Context, in al.Inputs) (any, error) {
	data := in["samples"].([]any)
	s, t := in["satisfied_max"].(int64), in["tolerated_max"].(int64)
	if len(data) > exactOpsRows {
		return nil, al.Reject(al.Limit)
	}
	if len(data) == 0 || s < 0 || t <= s {
		return bad()
	}
	var satisfied, tolerated, frustrated int64
	for _, v := range data {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, ok := v.(int64)
		if !ok || n < 0 {
			return bad()
		}
		switch {
		case n <= s:
			satisfied++
		case n <= t:
			tolerated++
		default:
			frustrated++
		}
	}
	score := exactOpsRatio(exactOpsInt(satisfied*2+tolerated), exactOpsInt(int64(len(data))*2))
	return al.Inputs{"satisfied": satisfied, "tolerated": tolerated, "frustrated": frustrated, "score": score}, nil
}
func exactOpsBucket(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["buckets"].([]any)
	rank := in["rank"].(int64)
	if len(rows) > exactOpsRows {
		return nil, al.Reject(al.Limit)
	}
	if rank <= 0 || len(rows) == 0 {
		return bad()
	}
	var last int64
	var picked al.Inputs
	total := new(big.Int)
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := raw.(al.Inputs)
		lo, a := row["lower"].(int64)
		hi, b := row["upper"].(int64)
		n, c := row["count"].(int64)
		if len(row) != 3 || !a || !b || !c || lo > hi || n < 0 || i > 0 && lo <= last {
			return bad()
		}
		last = hi
		total.Add(total, exactOpsInt(n))
		if picked == nil && total.Cmp(exactOpsInt(rank)) >= 0 {
			picked = al.Inputs{"ordinal": int64(i), "lower": lo, "upper": hi}
		}
	}
	if picked == nil {
		return bad()
	}
	picked["total_count_decimal"] = total.String()
	return picked, nil
}
func exactOpsConcurrent(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["intervals"].([]any)
	if len(rows) > exactOpsRows {
		return nil, al.Reject(al.Limit)
	}
	type event struct {
		jobs  int64
		units big.Int
	}
	events := map[int64]*event{}
	add := func(at, jobs, units int64) {
		e := events[at]
		if e == nil {
			e = &event{}
			events[at] = e
		}
		e.jobs += jobs
		e.units.Add(&e.units, exactOpsInt(units))
	}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := raw.(al.Inputs)
		s, a := row["start"].(int64)
		t, b := row["end"].(int64)
		units, c := row["units"].(int64)
		if len(row) != 3 || !a || !b || !c || s >= t || units <= 0 {
			return bad()
		}
		add(s, 1, units)
		add(t, -1, -units)
	}
	keys := make([]int64, 0, len(events))
	for k := range events {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	type state struct {
		jobs  int64
		units string
	}
	hist := map[state]*big.Int{}
	var activeJobs int64
	activeUnits := new(big.Int)
	for i, k := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if i > 0 {
			st := state{activeJobs, activeUnits.String()}
			if hist[st] == nil {
				hist[st] = new(big.Int)
			}
			hist[st].Add(hist[st], new(big.Int).Sub(exactOpsInt(k), exactOpsInt(keys[i-1])))
		}
		activeJobs += events[k].jobs
		activeUnits.Add(activeUnits, &events[k].units)
	}
	states := make([]state, 0, len(hist))
	for k := range hist {
		states = append(states, k)
	}
	slices.SortFunc(states, func(a, b state) int {
		if a.jobs < b.jobs {
			return -1
		}
		if a.jobs > b.jobs {
			return 1
		}
		if len(a.units) < len(b.units) {
			return -1
		}
		if len(a.units) > len(b.units) {
			return 1
		}
		return strings.Compare(a.units, b.units)
	})
	out := []any{}
	for _, k := range states {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		u, _ := new(big.Int).SetString(k.units, 10)
		area := new(big.Int).Mul(u, hist[k])
		out = append(out, al.Inputs{"active_jobs": k.jobs, "active_units_decimal": k.units, "duration_ticks_decimal": hist[k].String(), "unit_ticks_decimal": area.String()})
	}
	return out, nil
}
func exactOpsRetries(ctx context.Context, in al.Inputs) (any, error) {
	values := in["attempts"].([]any)
	if len(values) > exactOpsRows {
		return nil, al.Reject(al.Limit)
	}
	if len(values) == 0 {
		return bad()
	}
	var retried int64
	total := new(big.Int)
	for _, v := range values {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, ok := v.(int64)
		if !ok || n < 1 {
			return bad()
		}
		if n > 1 {
			retried++
		}
		total.Add(total, exactOpsInt(n))
	}
	jobs := exactOpsInt(int64(len(values)))
	return al.Inputs{"jobs": int64(len(values)), "jobs_retried": retried, "total_attempts_decimal": total.String(), "extra_attempts_decimal": new(big.Int).Sub(total, jobs).String(), "attempts_per_job": exactOpsRatio(total, jobs)}, nil
}
func exactOpsDeadline(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	if len(rows) > exactOpsRows {
		return nil, al.Reject(al.Limit)
	}
	asOf := in["as_of"].(int64)
	out := []any{}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := raw.(al.Inputs)
		due, ok := row["deadline"].(int64)
		done, has := row["finished"]
		if len(row) != 2 || !ok || !has {
			return bad()
		}
		status := "pending"
		comparison := asOf
		if done != nil {
			n, ok := done.(int64)
			if !ok || n > asOf {
				return bad()
			}
			comparison = n
			status = "on_time"
			if n > due {
				status = "late"
			}
		} else if asOf > due {
			status = "overdue"
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "status": status, "slack_ticks_decimal": new(big.Int).Sub(exactOpsInt(due), exactOpsInt(comparison)).String()})
	}
	return out, nil
}

package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
)

const monitoringRows = 512

func registerExactMonitoringEvidence(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		kind  al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"metrics.cumulative_histogram_delta_int", al.Ports{"rows": al.Records}, al.Records, monitorHistogramDelta},
		{"metrics.histogram_threshold_bounds_int", al.Ports{"buckets": al.Records, "threshold": al.Int}, al.Object, monitorThresholdBounds},
		{"metrics.audit_queue_conservation_int", al.Ports{"rows": al.Records}, al.Records, monitorQueueBalance},
		{"metrics.audit_token_bucket_schedule_int", al.Ports{"rows": al.Records, "capacity": al.Int, "initial": al.Int, "start": al.Int, "refill_per_tick": al.Int}, al.Records, monitorTokenBucket},
		{"metrics.reconcile_partitioned_sli_int", al.Ports{"rows": al.Records, "reported_total": al.Int, "reported_failed": al.Int}, al.Object, monitorSLIReconcile},
		{"metrics.decompose_latency_stages_int", al.Ports{"ticks": al.Array}, al.Records, monitorLatencyStages},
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
func monitorI(n int64) *big.Int { return big.NewInt(n) }
func monitorNonnegative(r al.Inputs, k string) (int64, bool) {
	n, ok := r[k].(int64)
	return n, ok && n >= 0
}
func monitorHistogramDelta(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	if len(rows) > monitoringRows {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	var prevUpper, prevBefore, prevAfter, prevDelta int64
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		upper, ok := r["upper"].(int64)
		before, a := monitorNonnegative(r, "before")
		after, b := monitorNonnegative(r, "after")
		if len(r) != 3 || !ok || !a || !b || after < before || i > 0 && (upper <= prevUpper || before < prevBefore || after < prevAfter) {
			return bad()
		}
		d := after - before
		if d < prevDelta {
			return bad()
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "upper": upper, "added_cumulative": d, "added_in_bucket": d - prevDelta})
		prevUpper, prevBefore, prevAfter, prevDelta = upper, before, after, d
	}
	return out, nil
}
func monitorThresholdBounds(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["buckets"].([]any)
	if len(rows) > monitoringRows {
		return nil, al.Reject(al.Limit)
	}
	threshold := in["threshold"].(int64)
	lower, upper, total := new(big.Int), new(big.Int), new(big.Int)
	var last int64
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		lo, a := r["lower"].(int64)
		hi, b := r["upper"].(int64)
		n, c := monitorNonnegative(r, "count")
		if len(r) != 3 || !a || !b || !c || lo > hi || i > 0 && lo <= last {
			return bad()
		}
		last = hi
		total.Add(total, monitorI(n))
		if hi <= threshold {
			lower.Add(lower, monitorI(n))
		}
		if lo <= threshold {
			upper.Add(upper, monitorI(n))
		}
	}
	return al.Inputs{"minimum_at_or_below_decimal": lower.String(), "maximum_at_or_below_decimal": upper.String(), "total_decimal": total.String(), "exact": lower.Cmp(upper) == 0}, nil
}
func monitorQueueBalance(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	if len(rows) > monitoringRows {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		s, a := monitorNonnegative(r, "opening")
		n, b := monitorNonnegative(r, "arrivals")
		d, c := monitorNonnegative(r, "departures")
		e, f := monitorNonnegative(r, "closing")
		if len(r) != 4 || !a || !b || !c || !f {
			return bad()
		}
		expected := new(big.Int).Add(monitorI(s), monitorI(n))
		expected.Sub(expected, monitorI(d))
		residual := new(big.Int).Sub(monitorI(e), expected)
		out = append(out, al.Inputs{"ordinal": int64(i), "expected_closing_decimal": expected.String(), "observed_minus_expected_decimal": residual.String(), "balanced": residual.Sign() == 0})
	}
	return out, nil
}
func monitorTokenBucket(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	if len(rows) > monitoringRows {
		return nil, al.Reject(al.Limit)
	}
	cap, initial, start, rate := in["capacity"].(int64), in["initial"].(int64), in["start"].(int64), in["refill_per_tick"].(int64)
	if cap <= 0 || initial < 0 || initial > cap || rate < 0 {
		return bad()
	}
	out := []any{}
	previous, balance := start, initial
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		at, a := r["at"].(int64)
		cost, b := monitorNonnegative(r, "cost")
		if len(r) != 2 || !a || !b || cost == 0 || at < previous {
			return bad()
		}
		delta := new(big.Int).Sub(monitorI(at), monitorI(previous))
		delta.Mul(delta, monitorI(rate))
		delta.Add(delta, monitorI(balance))
		balance = cap
		if delta.Cmp(monitorI(cap)) < 0 {
			balance = delta.Int64()
		}
		admit := cost <= balance
		if admit {
			balance -= cost
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "admitted": admit, "remaining": balance})
		previous = at
	}
	return out, nil
}
func monitorSLIReconcile(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	if len(rows) > monitoringRows {
		return nil, al.Reject(al.Limit)
	}
	reportedTotal, reportedFailed := in["reported_total"].(int64), in["reported_failed"].(int64)
	if reportedTotal < 0 || reportedFailed < 0 || reportedFailed > reportedTotal {
		return bad()
	}
	total, failed := new(big.Int), new(big.Int)
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		n, a := monitorNonnegative(r, "total")
		f, b := monitorNonnegative(r, "failed")
		if len(r) != 2 || !a || !b || f > n {
			return bad()
		}
		total.Add(total, monitorI(n))
		failed.Add(failed, monitorI(f))
	}
	good := new(big.Int).Sub(total, failed)
	var ratio any
	if total.Sign() != 0 {
		q := new(big.Rat).SetFrac(good, total)
		ratio = al.Inputs{"numerator": q.Num().String(), "denominator": q.Denom().String()}
	}
	dt := new(big.Int).Sub(total, monitorI(reportedTotal))
	df := new(big.Int).Sub(failed, monitorI(reportedFailed))
	return al.Inputs{"sum_total_decimal": total.String(), "sum_failed_decimal": failed.String(), "partition_minus_reported_total_decimal": dt.String(), "partition_minus_reported_failed_decimal": df.String(), "reconciles": dt.Sign() == 0 && df.Sign() == 0, "weighted_success": ratio}, nil
}
func monitorLatencyStages(ctx context.Context, in al.Inputs) (any, error) {
	ticks := in["ticks"].([]any)
	if len(ticks) > monitoringRows {
		return nil, al.Reject(al.Limit)
	}
	if len(ticks) < 2 {
		return bad()
	}
	out := []any{}
	var first, last int64
	for i, v := range ticks {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, ok := v.(int64)
		if !ok || i > 0 && n < last {
			return bad()
		}
		if i == 0 {
			first = n
		} else {
			out = append(out, al.Inputs{"ordinal": int64(i - 1), "stage_ticks_decimal": new(big.Int).Sub(monitorI(n), monitorI(last)).String(), "elapsed_ticks_decimal": new(big.Int).Sub(monitorI(n), monitorI(first)).String()})
		}
		last = n
	}
	return out, nil
}

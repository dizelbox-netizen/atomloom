package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"slices"
)

func registerExactOperationalCurves(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		kind  al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"metrics.empirical_service_envelope_int", al.Ports{"service": al.Array}, al.Records, opsCurveEnvelope},
		{"metrics.replay_reflected_queue_int", al.Ports{"rows": al.Records, "initial": al.Int}, al.Records, opsCurveQueue},
		{"metrics.interval_mean_identification_bounds_int", al.Ports{"rows": al.Records}, al.Object, opsCurveMean},
		{"metrics.transit_variation_int", al.Ports{"rows": al.Records}, al.Records, opsCurveTransit},
		{"metrics.lorenz_concentration_curve_int", al.Ports{"loads": al.Array}, al.Records, opsCurveLorenz},
		{"metrics.two_cause_cumulative_incidence_int", al.Ports{"observations": al.Records}, al.Records, opsCurveIncidence},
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
func curveI(n int64) *big.Int { return big.NewInt(n) }
func curveR(q *big.Rat) al.Inputs {
	return al.Inputs{"numerator": q.Num().String(), "denominator": q.Denom().String()}
}
func opsCurveEnvelope(ctx context.Context, in al.Inputs) (any, error) {
	values := in["service"].([]any)
	if len(values) > 256 {
		return nil, al.Reject(al.Limit)
	}
	p := []*big.Int{new(big.Int)}
	for _, v := range values {
		n, ok := v.(int64)
		if !ok || n < 0 {
			return bad()
		}
		p = append(p, new(big.Int).Add(p[len(p)-1], curveI(n)))
	}
	out := []any{}
	for length := 1; length <= len(values); length++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		first := 0
		best := new(big.Int).Set(p[length])
		for i := 1; i+length <= len(values); i++ {
			n := new(big.Int).Sub(p[i+length], p[i])
			if n.Cmp(best) < 0 {
				best = n
				first = i
			}
		}
		out = append(out, al.Inputs{"length_slots": int64(length), "minimum_service_decimal": best.String(), "first_start_ordinal": int64(first)})
	}
	return out, nil
}
func opsCurveQueue(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	initial := in["initial"].(int64)
	if len(rows) > 512 {
		return nil, al.Reject(al.Limit)
	}
	if initial < 0 {
		return bad()
	}
	backlog := curveI(initial)
	out := []any{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		a, ok := r["arrivals"].(int64)
		c, yes := r["service_capacity"].(int64)
		if len(r) != 2 || !ok || !yes || a < 0 || c < 0 {
			return bad()
		}
		backlog.Add(backlog, curveI(a))
		served := curveI(c)
		if backlog.Cmp(served) < 0 {
			served.Set(backlog)
		}
		backlog.Sub(backlog, served)
		out = append(out, al.Inputs{"ordinal": int64(i), "served": served.Int64(), "unused_capacity": c - served.Int64(), "backlog_decimal": backlog.String()})
	}
	return out, nil
}
func opsCurveMean(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	if len(rows) > 512 {
		return nil, al.Reject(al.Limit)
	}
	if len(rows) == 0 {
		return bad()
	}
	lower, upper := new(big.Int), new(big.Int)
	var unbounded int64
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		lo, a := r["lower"].(int64)
		u, b := r["upper"]
		if len(r) != 2 || !a || !b {
			return bad()
		}
		lower.Add(lower, curveI(lo))
		if u == nil {
			unbounded++
			continue
		}
		hi, ok := u.(int64)
		if !ok || hi < lo {
			return bad()
		}
		upper.Add(upper, curveI(hi))
	}
	n := curveI(int64(len(rows)))
	var max any
	if unbounded == 0 {
		max = curveR(new(big.Rat).SetFrac(upper, n))
	}
	return al.Inputs{"observations": int64(len(rows)), "unbounded_upper_rows": unbounded, "minimum_mean": curveR(new(big.Rat).SetFrac(lower, n)), "maximum_mean": max}, nil
}
func opsCurveTransit(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	if len(rows) > 512 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	var lastSend, lastReceive int64
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		s, a := r["sender_tick"].(int64)
		t, b := r["receiver_tick"].(int64)
		if len(r) != 2 || !a || !b || i > 0 && s < lastSend {
			return bad()
		}
		if i > 0 {
			send := new(big.Int).Sub(curveI(s), curveI(lastSend))
			recv := new(big.Int).Sub(curveI(t), curveI(lastReceive))
			d := new(big.Int).Sub(recv, send)
			out = append(out, al.Inputs{"from_ordinal": int64(i - 1), "to_ordinal": int64(i), "sender_spacing_decimal": send.String(), "receiver_spacing_decimal": recv.String(), "variation_decimal": d.String(), "receiver_went_backwards": recv.Sign() < 0})
		}
		lastSend, lastReceive = s, t
	}
	return out, nil
}
func opsCurveLorenz(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["loads"].([]any)
	if len(rows) > 512 {
		return nil, al.Reject(al.Limit)
	}
	data := []int64{}
	total := new(big.Int)
	for _, v := range rows {
		n, ok := v.(int64)
		if !ok || n < 0 {
			return bad()
		}
		data = append(data, n)
		total.Add(total, curveI(n))
	}
	if len(data) == 0 || total.Sign() == 0 {
		return bad()
	}
	slices.Sort(data)
	out := []any{}
	acc := new(big.Int)
	for start := 0; start < len(data); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		end := start + 1
		for end < len(data) && data[end] == data[start] {
			end++
		}
		acc.Add(acc, new(big.Int).Mul(curveI(data[start]), curveI(int64(end-start))))
		out = append(out, al.Inputs{"load": data[start], "ties": int64(end - start), "population_share": curveR(big.NewRat(int64(end), int64(len(data)))), "load_share": curveR(new(big.Rat).SetFrac(acc, total))})
		start = end
	}
	return out, nil
}
func opsCurveIncidence(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["observations"].([]any)
	if len(rows) > 128 {
		return nil, al.Reject(al.Limit)
	}
	type event struct {
		tick int64
		kind string
	}
	data := []event{}
	for _, v := range rows {
		r := v.(al.Inputs)
		t, a := r["tick"].(int64)
		k, b := r["outcome"].(string)
		if len(r) != 2 || !a || !b || t < 0 || k != "cause_a" && k != "cause_b" && k != "censored" {
			return bad()
		}
		data = append(data, event{t, k})
	}
	slices.SortFunc(data, func(a, b event) int {
		if a.tick < b.tick {
			return -1
		}
		if a.tick > b.tick {
			return 1
		}
		return 0
	})
	out := []any{}
	risk := int64(len(data))
	survival := big.NewRat(1, 1)
	a, b := new(big.Rat), new(big.Rat)
	for start := 0; start < len(data); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		end := start
		var na, nb, nc int64
		for end < len(data) && data[end].tick == data[start].tick {
			switch data[end].kind {
			case "cause_a":
				na++
			case "cause_b":
				nb++
			default:
				nc++
			}
			end++
		}
		a.Add(a, new(big.Rat).Mul(survival, big.NewRat(na, risk)))
		b.Add(b, new(big.Rat).Mul(survival, big.NewRat(nb, risk)))
		survival.Mul(survival, big.NewRat(risk-na-nb, risk))
		out = append(out, al.Inputs{"tick": data[start].tick, "at_risk": risk, "cause_a": na, "cause_b": nb, "censored": nc, "incidence_a": curveR(a), "incidence_b": curveR(b), "event_free": curveR(survival)})
		risk -= na + nb + nc
		start = end
	}
	return out, nil
}

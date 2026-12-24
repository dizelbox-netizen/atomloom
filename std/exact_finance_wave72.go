package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerFinanceWave72(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "finance.boundary_time_weighted_return_int", Version: "1.0.0", Inputs: al.Ports{"periods": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: f72TWR},
		{Descriptor: al.Spec{Name: "finance.modified_dietz_return_int", Version: "1.0.0", Inputs: al.Ports{"initial": al.Int, "final": al.Int, "horizon": al.Int, "flows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: f72Dietz},
		{Descriptor: al.Spec{Name: "finance.brinson_fachler_attribution_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "scale": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: f72Brinson},
		{Descriptor: al.Spec{Name: "finance.portfolio_variance_contributions_int", Version: "1.0.0", Inputs: al.Ports{"returns": al.Array, "weights": al.Array, "scale": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: f72Variance},
		{Descriptor: al.Spec{Name: "finance.scenario_shortfall_contributions_int", Version: "1.0.0", Inputs: al.Ports{"losses": al.Array, "weights": al.Array, "tail_numerator": al.Int, "tail_denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: f72ES},
		{Descriptor: al.Spec{Name: "finance.active_tracking_risk_int", Version: "1.0.0", Inputs: al.Ports{"portfolio": al.Array, "benchmark": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: f72Tracking},
		{Descriptor: al.Spec{Name: "finance.target_partial_moments_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "target": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: f72Moments},
		{Descriptor: al.Spec{Name: "finance.periodic_cashflow_duration_convexity_int", Version: "1.0.0", Inputs: al.Ports{"cashflows": al.Records, "yield_numerator": al.Int, "yield_denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: f72DCF},
		{Descriptor: al.Spec{Name: "finance.saved_execution_shortfall_int", Version: "1.0.0", Inputs: al.Ports{"side": al.String, "planned_quantity": al.Int, "decision_price": al.Int, "final_price": al.Int, "fills": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: f72Execution},
		{Descriptor: al.Spec{Name: "finance.hypothetical_drift_turnover_int", Version: "1.0.0", Inputs: al.Ports{"weights": al.Array, "gross_returns": al.Array, "target_weights": al.Array, "scale": al.Int, "cost_numerator": al.Int, "cost_denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: f72Turnover},
		{Descriptor: al.Spec{Name: "finance.minimum_variance_weight_grid_int", Version: "1.0.0", Inputs: al.Ports{"returns": al.Array, "units": al.Int, "minimum_mean": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: f72Grid},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func f72Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func f72I(x int64) *big.Int         { return big.NewInt(x) }
func f72R(x int64) *big.Rat         { return new(big.Rat).SetInt64(x) }
func f72Add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func f72Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func f72Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func f72Div(a, b *big.Rat) *big.Rat { return new(big.Rat).Quo(a, b) }
func f72Sq(a *big.Rat) *big.Rat     { return f72Mul(a, a) }
func f72Ints(ctx context.Context, v any, min, max int) ([]int64, error) {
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
func f72Matrix(ctx context.Context, v any, min, max, dim int) ([][]int64, error) {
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
	out := make([][]int64, len(a))
	for i, v := range a {
		x, e := f72Ints(ctx, v, 1, dim)
		if e != nil {
			return nil, e
		}
		if i > 0 && len(x) != len(out[0]) {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = x
	}
	return out, nil
}
func f72Rows(ctx context.Context, v any, max int, empty bool) ([]any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := v.([]any)
	if !ok || !empty && len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func f72TWR(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := f72Rows(ctx, in["periods"], 256, false)
	if e != nil {
		return nil, e
	}
	out := []any{}
	factor := f72R(1)
	var previous int64
	for i, r := range rows {
		x, e := inferenceRow(ctx, r, "begin", "end", "flow")
		if e != nil {
			return nil, e
		}
		a, b, c := x[0], x[1], x[2]
		pre := new(big.Int).Sub(f72I(b), f72I(c))
		if a <= 0 || b < 0 || pre.Sign() < 0 || i > 0 && a != previous {
			return f72Err(al.Invalid)
		}
		gross := new(big.Rat).SetFrac(pre, f72I(a))
		factor.Mul(factor, gross)
		out = append(out, al.Inputs{"ordinal": int64(i), "period_return": f72Sub(gross, f72R(1)).RatString(), "chained_factor": factor.RatString()})
		previous = b
	}
	return wave12Finish(ctx, al.Inputs{"time_weighted_return": f72Sub(factor, f72R(1)).RatString(), "periods": out})
}
func f72Dietz(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := f72Rows(ctx, in["flows"], 256, true)
	if e != nil {
		return nil, e
	}
	a, ok := in["initial"].(int64)
	b, bok := in["final"].(int64)
	h, hok := in["horizon"].(int64)
	if !ok || !bok || !hok || a <= 0 || b < 0 || h <= 0 {
		return f72Err(al.Invalid)
	}
	sum := new(big.Int)
	den := f72R(a)
	for _, r := range rows {
		x, e := inferenceRow(ctx, r, "tick", "amount")
		if e != nil {
			return nil, e
		}
		if x[0] < 0 || x[0] > h {
			return f72Err(al.Invalid)
		}
		sum.Add(sum, f72I(x[1]))
		den.Add(den, f72Mul(big.NewRat(h-x[0], h), f72R(x[1])))
	}
	if den.Sign() <= 0 {
		return f72Err(al.Invalid)
	}
	gain := new(big.Int).Sub(new(big.Int).Sub(f72I(b), f72I(a)), sum)
	return wave12Finish(ctx, al.Inputs{"net_gain": gain.String(), "weighted_capital": den.RatString(), "modified_dietz_return": f72Div(new(big.Rat).SetInt(gain), den).RatString()})
}
func f72Brinson(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := f72Rows(ctx, in["rows"], 256, false)
	if e != nil {
		return nil, e
	}
	scale, ok := in["scale"].(int64)
	if !ok || scale <= 0 {
		return f72Err(al.Invalid)
	}
	z := [][]int64{}
	pw, bw := scale, scale
	rp, rb := new(big.Rat), new(big.Rat)
	for _, r := range rows {
		x, e := inferenceRow(ctx, r, "portfolio_weight", "benchmark_weight", "portfolio_return", "benchmark_return")
		if e != nil {
			return nil, e
		}
		if x[0] < 0 || x[1] < 0 || x[0] > pw || x[1] > bw {
			return f72Err(al.Invalid)
		}
		pw -= x[0]
		bw -= x[1]
		rp.Add(rp, f72Mul(big.NewRat(x[0], scale), big.NewRat(x[2], scale)))
		rb.Add(rb, f72Mul(big.NewRat(x[1], scale), big.NewRat(x[3], scale)))
		z = append(z, x)
	}
	if pw != 0 || bw != 0 {
		return f72Err(al.Invalid)
	}
	out := []any{}
	ta, ts, ti := new(big.Rat), new(big.Rat), new(big.Rat)
	for i, x := range z {
		if ctx.Err() != nil {
			return f72Err(al.Canceled)
		}
		wp, wb, pr, br := big.NewRat(x[0], scale), big.NewRat(x[1], scale), big.NewRat(x[2], scale), big.NewRat(x[3], scale)
		dw, dr := f72Sub(wp, wb), f72Sub(pr, br)
		a := f72Mul(dw, f72Sub(br, rb))
		s := f72Mul(wb, dr)
		v := f72Mul(dw, dr)
		ta.Add(ta, a)
		ts.Add(ts, s)
		ti.Add(ti, v)
		out = append(out, al.Inputs{"ordinal": int64(i), "allocation": a.RatString(), "selection": s.RatString(), "interaction": v.RatString()})
	}
	return wave12Finish(ctx, al.Inputs{"portfolio_return": rp.RatString(), "benchmark_return": rb.RatString(), "active_return": f72Sub(rp, rb).RatString(), "allocation": ta.RatString(), "selection": ts.RatString(), "interaction": ti.RatString(), "groups": out})
}
func f72Weights(ctx context.Context, v any, n int, scale int64, signed bool) ([]int64, error) {
	x, e := f72Ints(ctx, v, n, n)
	if e != nil {
		return nil, e
	}
	s := new(big.Int)
	for _, w := range x {
		if !signed && w < 0 {
			return nil, al.Reject(al.Invalid)
		}
		s.Add(s, f72I(w))
	}
	if s.Cmp(f72I(scale)) != 0 {
		return nil, al.Reject(al.Invalid)
	}
	return x, nil
}
func f72Variance(ctx context.Context, in al.Inputs) (any, error) {
	p, e := f72Matrix(ctx, in["returns"], 2, 256, 16)
	if e != nil {
		return nil, e
	}
	scale, ok := in["scale"].(int64)
	if !ok || scale <= 0 {
		return f72Err(al.Invalid)
	}
	w, e := f72Weights(ctx, in["weights"], len(p[0]), scale, true)
	if e != nil {
		return nil, e
	}
	n, dim := len(p), len(w)
	means := make([]*big.Rat, dim)
	for j := range means {
		means[j] = new(big.Rat)
		for _, x := range p {
			means[j].Add(means[j], f72R(x[j]))
		}
		means[j].Quo(means[j], f72R(int64(n)))
	}
	portMean := new(big.Rat)
	for j, v := range means {
		portMean.Add(portMean, f72Mul(v, big.NewRat(w[j], scale)))
	}
	cov := make([]*big.Rat, dim)
	for j := range cov {
		cov[j] = new(big.Rat)
	}
	variance := new(big.Rat)
	for _, x := range p {
		if ctx.Err() != nil {
			return f72Err(al.Canceled)
		}
		d := make([]*big.Rat, dim)
		z := new(big.Rat)
		for j, v := range x {
			d[j] = f72Sub(f72R(v), means[j])
			z.Add(z, f72Mul(d[j], big.NewRat(w[j], scale)))
		}
		variance.Add(variance, f72Sq(z))
		for j, v := range d {
			cov[j].Add(cov[j], f72Mul(v, z))
		}
	}
	variance.Quo(variance, f72R(int64(n-1)))
	out := []any{}
	for j, v := range cov {
		v.Quo(v, f72R(int64(n-1)))
		con := f72Mul(v, big.NewRat(w[j], scale))
		var share any
		if variance.Sign() > 0 {
			share = f72Div(con, variance).RatString()
		}
		out = append(out, al.Inputs{"ordinal": int64(j), "asset_mean": means[j].RatString(), "covariance_with_portfolio": v.RatString(), "variance_contribution": con.RatString(), "variance_share": share})
	}
	return wave12Finish(ctx, al.Inputs{"portfolio_mean": portMean.RatString(), "sample_variance": variance.RatString(), "assets": out})
}
func f72ES(ctx context.Context, in al.Inputs) (any, error) {
	p, e := f72Matrix(ctx, in["losses"], 1, 256, 16)
	if e != nil {
		return nil, e
	}
	w, e := f72Ints(ctx, in["weights"], len(p), len(p))
	if e != nil {
		return nil, e
	}
	a, aok := in["tail_numerator"].(int64)
	b, bok := in["tail_denominator"].(int64)
	if !aok || !bok || a <= 0 || b < a {
		return f72Err(al.Invalid)
	}
	total := new(big.Int)
	type scenario struct {
		i    int
		loss *big.Int
	}
	z := []scenario{}
	for i, row := range p {
		if w[i] <= 0 {
			return f72Err(al.Invalid)
		}
		total.Add(total, f72I(w[i]))
		loss := new(big.Int)
		for _, v := range row {
			loss.Add(loss, f72I(v))
		}
		z = append(z, scenario{i, loss})
	}
	sort.Slice(z, func(i, j int) bool { return z[i].loss.Cmp(z[j].loss) > 0 })
	target := f72Mul(new(big.Rat).SetInt(total), big.NewRat(a, b))
	remaining := new(big.Rat).Set(target)
	parts := make([]*big.Rat, len(p[0]))
	for i := range parts {
		parts[i] = new(big.Rat)
	}
	var boundary *big.Int
	var boundaryFraction *big.Rat
	for i := 0; i < len(z) && remaining.Sign() > 0; {
		if ctx.Err() != nil {
			return f72Err(al.Canceled)
		}
		j := i + 1
		mass := f72I(w[z[i].i])
		for j < len(z) && z[j].loss.Cmp(z[i].loss) == 0 {
			mass.Add(mass, f72I(w[z[j].i]))
			j++
		}
		group := new(big.Rat).SetInt(mass)
		used := group
		if remaining.Cmp(group) < 0 {
			used = new(big.Rat).Set(remaining)
		}
		fraction := f72Div(used, group)
		for _, s := range z[i:j] {
			weight := f72Mul(f72R(w[s.i]), fraction)
			for k, v := range p[s.i] {
				parts[k].Add(parts[k], f72Mul(weight, f72R(v)))
			}
		}
		remaining.Sub(remaining, used)
		boundary = z[i].loss
		boundaryFraction = fraction
		i = j
	}
	out := []any{}
	sum := new(big.Rat)
	for i, v := range parts {
		v.Quo(v, target)
		sum.Add(sum, v)
		out = append(out, al.Inputs{"ordinal": int64(i), "expected_tail_loss_contribution": v.RatString()})
	}
	return wave12Finish(ctx, al.Inputs{"boundary_loss": boundary.String(), "boundary_group_fraction": boundaryFraction.RatString(), "expected_shortfall": sum.RatString(), "components": out})
}
func f72Tracking(ctx context.Context, in al.Inputs) (any, error) {
	a, e := f72Ints(ctx, in["portfolio"], 2, 1024)
	if e != nil {
		return nil, e
	}
	b, e := f72Ints(ctx, in["benchmark"], len(a), len(a))
	if e != nil {
		return nil, e
	}
	n := int64(len(a))
	d := make([]*big.Int, n)
	sum := new(big.Int)
	for i, v := range a {
		d[i] = new(big.Int).Sub(f72I(v), f72I(b[i]))
		sum.Add(sum, d[i])
	}
	mean := new(big.Rat).SetFrac(sum, f72I(n))
	v := new(big.Rat)
	for _, x := range d {
		if ctx.Err() != nil {
			return f72Err(al.Canceled)
		}
		v.Add(v, f72Sq(f72Sub(new(big.Rat).SetInt(x), mean)))
	}
	v.Quo(v, f72R(n-1))
	var ir, sign any
	if v.Sign() > 0 {
		ir = f72Div(f72Sq(mean), v).RatString()
		sign = int64(mean.Sign())
	}
	return wave12Finish(ctx, al.Inputs{"mean_active_return": mean.RatString(), "tracking_error_squared": v.RatString(), "information_ratio_squared": ir, "information_ratio_sign": sign})
}
func f72Moments(ctx context.Context, in al.Inputs) (any, error) {
	x, e := f72Ints(ctx, in["samples"], 1, 1024)
	if e != nil {
		return nil, e
	}
	t, ok := in["target"].(int64)
	if !ok {
		return f72Err(al.Invalid)
	}
	lo, hi, l2, h2 := new(big.Int), new(big.Int), new(big.Int), new(big.Int)
	var below, above, equal int64
	for _, v := range x {
		if ctx.Err() != nil {
			return f72Err(al.Canceled)
		}
		d := new(big.Int).Sub(f72I(v), f72I(t))
		if d.Sign() < 0 {
			below++
			d.Neg(d)
			lo.Add(lo, d)
			l2.Add(l2, new(big.Int).Mul(d, d))
		} else if d.Sign() > 0 {
			above++
			hi.Add(hi, d)
			h2.Add(h2, new(big.Int).Mul(d, d))
		} else {
			equal++
		}
	}
	n := f72I(int64(len(x)))
	var omega any
	if lo.Sign() > 0 {
		omega = new(big.Rat).SetFrac(hi, lo).RatString()
	}
	return wave12Finish(ctx, al.Inputs{"below": below, "equal": equal, "above": above, "lower_first": new(big.Rat).SetFrac(lo, n).RatString(), "lower_second": new(big.Rat).SetFrac(l2, n).RatString(), "upper_first": new(big.Rat).SetFrac(hi, n).RatString(), "upper_second": new(big.Rat).SetFrac(h2, n).RatString(), "omega": omega})
}
func f72DCF(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := f72Rows(ctx, in["cashflows"], 128, false)
	if e != nil {
		return nil, e
	}
	a, aok := in["yield_numerator"].(int64)
	b, bok := in["yield_denominator"].(int64)
	if !aok || !bok || b <= 0 || a <= -b {
		return f72Err(al.Invalid)
	}
	gross := f72Add(f72R(1), big.NewRat(a, b))
	pv, t1, t2 := new(big.Rat), new(big.Rat), new(big.Rat)
	for _, r := range rows {
		x, e := inferenceRow(ctx, r, "tick", "amount")
		if e != nil {
			return nil, e
		}
		t, amt := x[0], x[1]
		if t < 0 || t > 128 || amt < 0 {
			return f72Err(al.Invalid)
		}
		factor := new(big.Rat).SetFrac(new(big.Int).Exp(gross.Denom(), f72I(t), nil), new(big.Int).Exp(gross.Num(), f72I(t), nil))
		v := f72Mul(f72R(amt), factor)
		pv.Add(pv, v)
		t1.Add(t1, f72Mul(f72R(t), v))
		t2.Add(t2, f72Mul(f72R(t*(t+1)), v))
	}
	if pv.Sign() == 0 {
		return f72Err(al.Invalid)
	}
	mac := f72Div(t1, pv)
	return wave12Finish(ctx, al.Inputs{"present_value": pv.RatString(), "macaulay_duration": mac.RatString(), "modified_duration": f72Div(mac, gross).RatString(), "convexity": f72Div(t2, f72Mul(pv, f72Sq(gross))).RatString()})
}
func f72Execution(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := f72Rows(ctx, in["fills"], 1024, true)
	if e != nil {
		return nil, e
	}
	side, a := in["side"].(string)
	qty, b := in["planned_quantity"].(int64)
	price, c := in["decision_price"].(int64)
	final, d := in["final_price"].(int64)
	if !a || !b || !c || !d || side != "buy" && side != "sell" || qty <= 0 || price <= 0 || final < 0 {
		return f72Err(al.Invalid)
	}
	left := qty
	fill, fees := new(big.Int), new(big.Int)
	for _, r := range rows {
		x, e := inferenceRow(ctx, r, "quantity", "price", "fee")
		if e != nil {
			return nil, e
		}
		if x[0] <= 0 || x[0] > left || x[1] < 0 || x[2] < 0 {
			return f72Err(al.Invalid)
		}
		left -= x[0]
		fill.Add(fill, new(big.Int).Mul(f72I(x[0]), new(big.Int).Sub(f72I(x[1]), f72I(price))))
		fees.Add(fees, f72I(x[2]))
	}
	opp := new(big.Int).Mul(f72I(left), new(big.Int).Sub(f72I(final), f72I(price)))
	if side == "sell" {
		fill.Neg(fill)
		opp.Neg(opp)
	}
	cost := new(big.Int).Add(new(big.Int).Add(fill, opp), fees)
	notional := new(big.Int).Mul(f72I(qty), f72I(price))
	return wave12Finish(ctx, al.Inputs{"filled_quantity": qty - left, "unfilled_quantity": left, "fill_slippage": fill.String(), "opportunity_cost": opp.String(), "fees": fees.String(), "total_shortfall": cost.String(), "shortfall_fraction": new(big.Rat).SetFrac(cost, notional).RatString()})
}
func f72Turnover(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return f72Err(al.Canceled)
	}
	scale, ok := in["scale"].(int64)
	a, aok := in["cost_numerator"].(int64)
	b, bok := in["cost_denominator"].(int64)
	raw, rok := in["weights"].([]any)
	if !ok || !aok || !bok || !rok || scale <= 0 || a < 0 || b <= 0 || len(raw) < 1 || len(raw) > 64 {
		return f72Err(al.Invalid)
	}
	n := len(raw)
	w, e := f72Weights(ctx, raw, n, scale, false)
	if e != nil {
		return nil, e
	}
	target, e := f72Weights(ctx, in["target_weights"], n, scale, false)
	if e != nil {
		return nil, e
	}
	gross, e := f72Ints(ctx, in["gross_returns"], n, n)
	if e != nil {
		return nil, e
	}
	values := make([]*big.Int, n)
	total := new(big.Int)
	for i, v := range gross {
		if v < 0 {
			return f72Err(al.Invalid)
		}
		values[i] = new(big.Int).Mul(f72I(w[i]), f72I(v))
		total.Add(total, values[i])
	}
	if total.Sign() == 0 {
		return f72Err(al.Invalid)
	}
	out := []any{}
	sum := new(big.Rat)
	for i, v := range values {
		if ctx.Err() != nil {
			return f72Err(al.Canceled)
		}
		drift := new(big.Rat).SetFrac(v, total)
		delta := f72Sub(big.NewRat(target[i], scale), drift)
		sum.Add(sum, new(big.Rat).Abs(delta))
		out = append(out, al.Inputs{"ordinal": int64(i), "drifted_weight": drift.RatString(), "target_minus_drift": delta.RatString()})
	}
	turn := f72Div(sum, f72R(2))
	return wave12Finish(ctx, al.Inputs{"one_way_turnover": turn.RatString(), "hypothetical_cost_fraction": f72Mul(turn, big.NewRat(a, b)).RatString(), "assets": out})
}
func f72Grid(ctx context.Context, in al.Inputs) (any, error) {
	p, e := f72Matrix(ctx, in["returns"], 2, 64, 6)
	if e != nil {
		return nil, e
	}
	u, a := in["units"].(int64)
	floor, b := in["minimum_mean"].(int64)
	n, dim := int64(len(p)), len(p[0])
	if !a || !b || u < 1 || u > 16 || dim < 2 {
		return f72Err(al.Invalid)
	}
	sums := make([]*big.Int, dim)
	cross := make([][]*big.Int, dim)
	for i := range sums {
		sums[i] = new(big.Int)
		cross[i] = make([]*big.Int, dim)
		for j := range cross[i] {
			cross[i][j] = new(big.Int)
		}
	}
	for _, row := range p {
		if ctx.Err() != nil {
			return f72Err(al.Canceled)
		}
		for i, v := range row {
			sums[i].Add(sums[i], f72I(v))
			for j, w := range row {
				cross[i][j].Add(cross[i][j], new(big.Int).Mul(f72I(v), f72I(w)))
			}
		}
	}
	// n*sum cross - sum_i*sum_j, divide by n*(n-1)*units² for sample variance.
	for i := range cross {
		for j := range cross[i] {
			cross[i][j].Sub(new(big.Int).Mul(f72I(n), cross[i][j]), new(big.Int).Mul(sums[i], sums[j]))
		}
	}
	chosen := make([]int64, dim)
	var count, feasible int64
	var best, mean *big.Int
	var winner any
	threshold := new(big.Int).Mul(f72I(floor), f72I(n*u))
	var visit func(int, int64) error
	visit = func(i int, left int64) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if i == dim-1 {
			chosen[i] = left
			count++
			s := new(big.Int)
			for j, v := range chosen {
				s.Add(s, new(big.Int).Mul(f72I(v), sums[j]))
			}
			if s.Cmp(threshold) < 0 {
				return nil
			}
			feasible++
			v := new(big.Int)
			for j, a := range chosen {
				for k, b := range chosen {
					v.Add(v, new(big.Int).Mul(f72I(a*b), cross[j][k]))
				}
			}
			if best == nil || v.Cmp(best) < 0 {
				best = v
				mean = s
				out := []any{}
				for _, w := range chosen {
					out = append(out, w)
				}
				winner = out
			}
			return nil
		}
		for w := int64(0); w <= left; w++ {
			chosen[i] = w
			if e := visit(i+1, left-w); e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(0, u); e != nil {
		return nil, e
	}
	var m, v any
	if best != nil {
		m = new(big.Rat).SetFrac(mean, f72I(n*u)).RatString()
		v = new(big.Rat).SetFrac(best, f72I(n*(n-1)*u*u)).RatString()
	}
	return wave12Finish(ctx, al.Inputs{"candidate_count": count, "feasible_count": feasible, "weights_units": winner, "sample_mean": m, "sample_variance": v})
}

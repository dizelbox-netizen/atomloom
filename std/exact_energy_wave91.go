package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerEnergyWave91(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"meter.audit_register_deltas_int", al.Ports{"readings": al.Records, "modulus": al.Int}, e91Register},
		{"energy.bill_piecewise_usage_int", al.Ports{"usage": al.Records, "rates": al.Records}, e91Bill},
		{"energy.progressive_tier_charge_int", al.Ports{"usage": al.Int, "fixed": al.Int, "tiers": al.Records}, e91Tier},
		{"energy.compare_progressive_tariff_regions_int", al.Ports{"left": al.Object, "right": al.Object, "maximum_usage": al.Int}, e91Compare},
		{"energy.continuous_rolling_peak_int", al.Ports{"rates": al.Records, "window": al.Int}, e91Peak},
		{"energy.coincident_channel_peak_int", al.Ports{"intervals": al.Records}, e91Coincident},
		{"energy.duration_weighted_load_curve_int", al.Ports{"intervals": al.Records}, e91Duration},
		{"energy.replay_lossy_storage_int", al.Ports{"initial": al.Int, "capacity": al.Int, "steps": al.Records, "charge_efficiency": al.Object, "discharge_efficiency": al.Object, "retention": al.Object}, e91Storage},
		{"energy.degree_time_linear_knots_int", al.Ports{"knots": al.Records, "threshold": al.Int}, e91Degree},
		{"energy.minimum_continuous_curtailment_peak_int", al.Ports{"intervals": al.Records, "remaining_energy": al.Int}, e91Curtail},
		{"energy.net_contiguous_import_export_int", al.Ports{"imports": al.Records, "exports": al.Records}, e91Net},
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
func e91Rows(v any, min, max int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func e91Diff(a, b int64) *big.Int { return new(big.Int).Sub(big.NewInt(a), big.NewInt(b)) }
func e91IR(a *big.Int) *big.Rat   { return new(big.Rat).SetInt(a) }
func e91Register(ctx context.Context, in al.Inputs) (any, error) {
	m, M := s82Int(in, "modulus")
	if !M || m < 1 {
		return r80Err(al.Invalid)
	}
	raw, e := e91Rows(in["readings"], 1, 256)
	if e != nil {
		return nil, e
	}
	var prevTick, prev int64
	out := []any{}
	total := new(big.Int)
	unknown := int64(0)
	for i, r := range raw {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		x, ok := r.(al.Inputs)
		if !ok || len(x) != 4 {
			return r80Err(al.Invalid)
		}
		t, T := x["tick"].(int64)
		v, V := x["reading"].(int64)
		w, W := x["wraps"].(int64)
		cut, C := x["break_before"].(bool)
		if !T || !V || !W || !C || v < 0 || v >= m || w < 0 || w > 1000000 || i == 0 && (cut || w != 0) || i > 0 && t <= prevTick || cut && w != 0 {
			return r80Err(al.Invalid)
		}
		if i > 0 {
			var delta any
			if cut {
				unknown++
			} else {
				d := e91Diff(v, prev)
				d.Add(d, new(big.Int).Mul(big.NewInt(w), big.NewInt(m)))
				if d.Sign() < 0 {
					return r80Err(al.Invalid)
				}
				total.Add(total, d)
				delta = d.String()
			}
			out = append(out, al.Inputs{"start": prevTick, "end": t, "delta": delta, "known": !cut})
		}
		prevTick, prev = t, v
	}
	return al.Inputs{"intervals": out, "known_total": total.String(), "unknown_count": unknown}, nil
}

type e91Segment struct{ start, end, value int64 }

func e91Segments(ctx context.Context, v any, key string, contiguous, nonnegative bool) ([]e91Segment, error) {
	raw, e := e91Rows(v, 1, 128)
	if e != nil {
		return nil, e
	}
	out := []e91Segment{}
	for _, x := range raw {
		a, e := inferenceRow(ctx, x, "start", "end", key)
		if e != nil {
			return nil, e
		}
		if a[0] >= a[1] || nonnegative && a[2] < 0 {
			return nil, al.Reject(al.Invalid)
		}
		if len(out) > 0 {
			p := out[len(out)-1]
			if a[0] < p.end || contiguous && a[0] != p.end {
				return nil, al.Reject(al.Invalid)
			}
		}
		out = append(out, e91Segment{a[0], a[1], a[2]})
	}
	return out, nil
}
func e91Bill(ctx context.Context, in al.Inputs) (any, error) {
	u, e := e91Segments(ctx, in["usage"], "amount", false, true)
	if e != nil {
		return nil, e
	}
	r, e := e91Segments(ctx, in["rates"], "price", false, false)
	if e != nil {
		return nil, e
	}
	j := 0
	total, amount := r80R(0), new(big.Int)
	out := []any{}
	for i, a := range u {
		p := a.start
		amount.Add(amount, big.NewInt(a.value))
		for p < a.end {
			if ctx.Err() != nil {
				return r80Err(al.Canceled)
			}
			for j < len(r) && r[j].end <= p {
				j++
			}
			if j == len(r) || r[j].start > p {
				return r80Err(al.Invalid)
			}
			end := min(a.end, r[j].end)
			part := r80Mul(r80R(a.value), new(big.Rat).SetFrac(e91Diff(end, p), e91Diff(a.end, a.start)))
			charge := r80Mul(part, r80R(r[j].value))
			total.Add(total, charge)
			out = append(out, al.Inputs{"usage_ordinal": int64(i), "rate_ordinal": int64(j), "start": p, "end": end, "amount": part.RatString(), "charge": charge.RatString()})
			p = end
		}
	}
	return al.Inputs{"segments": out, "total_amount": amount.String(), "total_charge": total.RatString()}, nil
}

type e91TierRow struct {
	upper *int64
	price int64
}
type e91Tariff struct {
	fixed int64
	tiers []e91TierRow
}

func e91TariffRead(ctx context.Context, v any) (e91Tariff, error) {
	r, ok := v.(al.Inputs)
	if !ok || len(r) != 2 {
		return e91Tariff{}, al.Reject(al.Invalid)
	}
	f, F := r["fixed"].(int64)
	if !F {
		return e91Tariff{}, al.Reject(al.Invalid)
	}
	raw, e := e91Rows(r["tiers"], 1, 32)
	if e != nil {
		return e91Tariff{}, e
	}
	t := e91Tariff{fixed: f}
	prev := int64(0)
	for i, x := range raw {
		if ctx.Err() != nil {
			return t, al.Reject(al.Canceled)
		}
		o, ok := x.(al.Inputs)
		if !ok || len(o) != 2 {
			return t, al.Reject(al.Invalid)
		}
		p, P := o["price"].(int64)
		lim, L := o["limit"]
		if !P || !L {
			return t, al.Reject(al.Invalid)
		}
		var upper *int64
		if i == len(raw)-1 {
			if lim != nil {
				return t, al.Reject(al.Invalid)
			}
		} else {
			z, Z := lim.(int64)
			if !Z || z <= prev {
				return t, al.Reject(al.Invalid)
			}
			prev = z
			upper = &z
		}
		t.tiers = append(t.tiers, e91TierRow{upper, p})
	}
	return t, nil
}
func e91Cost(t e91Tariff, x *big.Rat) *big.Rat {
	val := r80R(t.fixed)
	prev := r80R(0)
	for _, tier := range t.tiers {
		if x.Cmp(prev) <= 0 {
			break
		}
		end := x
		if tier.upper != nil && x.Cmp(r80R(*tier.upper)) > 0 {
			end = r80R(*tier.upper)
		}
		val.Add(val, r80Mul(r80Sub(end, prev), r80R(tier.price)))
		prev = end
	}
	return val
}
func e91Tier(ctx context.Context, in al.Inputs) (any, error) {
	x, X := s82Int(in, "usage")
	if !X || x < 0 {
		return r80Err(al.Invalid)
	}
	t, e := e91TariffRead(ctx, al.Inputs{"fixed": in["fixed"], "tiers": in["tiers"]})
	if e != nil {
		return nil, e
	}
	prev := int64(0)
	out := []any{}
	total := big.NewInt(t.fixed)
	for i, r := range t.tiers {
		end := x
		if r.upper != nil {
			end = min(end, *r.upper)
		}
		amt := max(int64(0), end-prev)
		charge := new(big.Int).Mul(big.NewInt(amt), big.NewInt(r.price))
		total.Add(total, charge)
		out = append(out, al.Inputs{"ordinal": int64(i), "amount": amt, "charge": charge.String()})
		if r.upper != nil {
			prev = *r.upper
		}
	}
	return al.Inputs{"tiers": out, "fixed": t.fixed, "total_charge": total.String()}, nil
}
func e91Compare(ctx context.Context, in al.Inputs) (any, error) {
	a, e := e91TariffRead(ctx, in["left"])
	if e != nil {
		return nil, e
	}
	b, e := e91TariffRead(ctx, in["right"])
	if e != nil {
		return nil, e
	}
	hi, H := s82Int(in, "maximum_usage")
	if !H || hi < 0 {
		return r80Err(al.Invalid)
	}
	knots := map[int64]bool{0: true, hi: true}
	for _, t := range []e91Tariff{a, b} {
		for _, v := range t.tiers {
			if v.upper != nil && *v.upper < hi {
				knots[*v.upper] = true
			}
		}
	}
	xs := []int64{}
	for k := range knots {
		xs = append(xs, k)
	}
	sort.Slice(xs, func(i, j int) bool { return xs[i] < xs[j] })
	diff := func(x *big.Rat) *big.Rat { return r80Sub(e91Cost(a, x), e91Cost(b, x)) }
	points := []*big.Rat{}
	for i, x := range xs {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		left := r80R(x)
		points = append(points, left)
		if i+1 == len(xs) {
			break
		}
		right := r80R(xs[i+1])
		da, db := diff(left), diff(right)
		if da.Sign()*db.Sign() < 0 {
			root := r80Add(left, r80Mul(r80Sub(right, left), r80Div(da, r80Sub(da, db))))
			points = append(points, root)
		}
	}
	winner := func(x *big.Rat) string {
		switch diff(x).Sign() {
		case -1:
			return "left"
		case 1:
			return "right"
		default:
			return "equal"
		}
	}
	boundaries, regions := []any{}, []any{}
	for i, x := range points {
		boundaries = append(boundaries, al.Inputs{"usage": x.RatString(), "winner": winner(x)})
		if i+1 < len(points) {
			y := points[i+1]
			mid := r80Div(r80Add(x, y), r80R(2))
			regions = append(regions, al.Inputs{"start": x.RatString(), "end": y.RatString(), "interior_winner": winner(mid)})
		}
	}
	return al.Inputs{"boundaries": boundaries, "regions": regions}, nil
}
func e91Integrate(ctx context.Context, r []e91Segment, a, b int64) (*big.Int, error) {
	total := new(big.Int)
	for _, x := range r {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		lo, hi := max(a, x.start), min(b, x.end)
		if hi > lo {
			total.Add(total, new(big.Int).Mul(e91Diff(hi, lo), big.NewInt(x.value)))
		}
	}
	return total, nil
}
func e91Peak(ctx context.Context, in al.Inputs) (any, error) {
	r, e := e91Segments(ctx, in["rates"], "rate", true, true)
	if e != nil {
		return nil, e
	}
	w, W := s82Int(in, "window")
	if !W || w <= 0 {
		return r80Err(al.Invalid)
	}
	lo, hi := r[0].start, r[len(r)-1].end
	if e91Diff(hi, lo).Cmp(big.NewInt(w)) < 0 {
		return r80Err(al.Invalid)
	}
	maxStart := e91Diff(hi, w).Int64()
	starts := map[int64]bool{lo: true, maxStart: true}
	for _, x := range r {
		for _, t := range []int64{x.start, x.end} {
			if t >= lo && t <= maxStart {
				starts[t] = true
			}
			u := e91Diff(t, w)
			if u.IsInt64() && u.Int64() >= lo && u.Int64() <= maxStart {
				starts[u.Int64()] = true
			}
		}
	}
	var best *big.Int
	at := lo
	for s := range starts {
		v, e := e91Integrate(ctx, r, s, s+w)
		if e != nil {
			return nil, e
		}
		if best == nil || v.Cmp(best) > 0 || v.Cmp(best) == 0 && s < at {
			best = v
			at = s
		}
	}
	return al.Inputs{"start": at, "end": at + w, "energy": best.String(), "average_rate": new(big.Rat).SetFrac(best, big.NewInt(w)).RatString()}, nil
}
func e91Coincident(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := e91Rows(in["intervals"], 1, 128)
	if e != nil {
		return nil, e
	}
	var peaks, atPeak []int64
	energies := []*big.Int{}
	var best *big.Int
	ordinal := 0
	for i, x := range raw {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 2 {
			return r80Err(al.Invalid)
		}
		duration, D := r["duration"].(int64)
		if !D || duration <= 0 {
			return r80Err(al.Invalid)
		}
		loads, e := r80Ints(ctx, r["loads"], 1, 16)
		if e != nil {
			return nil, e
		}
		if i == 0 {
			peaks = make([]int64, len(loads))
			for range loads {
				energies = append(energies, new(big.Int))
			}
		}
		if len(loads) != len(peaks) {
			return r80Err(al.Invalid)
		}
		sum := new(big.Int)
		for j, v := range loads {
			if v < 0 {
				return r80Err(al.Invalid)
			}
			sum.Add(sum, big.NewInt(v))
			peaks[j] = max(peaks[j], v)
			energies[j].Add(energies[j], new(big.Int).Mul(big.NewInt(duration), big.NewInt(v)))
		}
		if best == nil || sum.Cmp(best) > 0 {
			best = sum
			ordinal = i
			atPeak = append([]int64{}, loads...)
		}
	}
	sumPeak := new(big.Int)
	out := []any{}
	for i, p := range peaks {
		sumPeak.Add(sumPeak, big.NewInt(p))
		out = append(out, al.Inputs{"ordinal": int64(i), "individual_peak": p, "at_coincident_peak": atPeak[i], "energy": energies[i].String()})
	}
	var factor any
	if sumPeak.Sign() > 0 {
		factor = new(big.Rat).SetFrac(best, sumPeak).RatString()
	}
	return al.Inputs{"aggregate_peak": best.String(), "peak_ordinal": int64(ordinal), "channels": out, "coincidence_factor": factor}, nil
}
func e91DurationRows(ctx context.Context, in al.Inputs) ([][]int64, error) {
	rows, e := r80Pairs(ctx, in["intervals"], 1, 128, "duration", "rate")
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		if r[0] <= 0 || r[1] < 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	return rows, nil
}
func e91Duration(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := e91DurationRows(ctx, in)
	if e != nil {
		return nil, e
	}
	by := map[int64]*big.Int{}
	energy, duration := new(big.Int), new(big.Int)
	for _, r := range rows {
		d, v := big.NewInt(r[0]), big.NewInt(r[1])
		duration.Add(duration, d)
		energy.Add(energy, new(big.Int).Mul(d, v))
		if by[r[1]] == nil {
			by[r[1]] = new(big.Int)
		}
		by[r[1]].Add(by[r[1]], d)
	}
	rates := []int64{}
	for k := range by {
		rates = append(rates, k)
	}
	sort.Slice(rates, func(i, j int) bool { return rates[i] > rates[j] })
	out := []any{}
	cumulative := new(big.Int)
	for _, r := range rates {
		cumulative.Add(cumulative, by[r])
		out = append(out, al.Inputs{"rate": r, "duration": by[r].String(), "cumulative_duration": cumulative.String()})
	}
	var factor any
	if rates[0] > 0 {
		factor = new(big.Rat).SetFrac(energy, new(big.Int).Mul(duration, big.NewInt(rates[0]))).RatString()
	}
	return al.Inputs{"curve": out, "total_energy": energy.String(), "total_duration": duration.String(), "mean_rate": new(big.Rat).SetFrac(energy, duration).RatString(), "load_factor": factor}, nil
}
func e91Ratio(ctx context.Context, v any, zero bool) (*big.Rat, error) {
	a, e := inferenceRow(ctx, v, "numerator", "denominator")
	if e != nil {
		return nil, e
	}
	if a[1] <= 0 || a[0] < 0 || a[0] > a[1] || !zero && a[0] == 0 {
		return nil, al.Reject(al.Invalid)
	}
	return new(big.Rat).SetFrac64(a[0], a[1]), nil
}
func e91Storage(ctx context.Context, in al.Inputs) (any, error) {
	initial, I := s82Int(in, "initial")
	capacity, C := s82Int(in, "capacity")
	if !I || !C || initial < 0 || capacity < initial {
		return r80Err(al.Invalid)
	}
	ce, e := e91Ratio(ctx, in["charge_efficiency"], false)
	if e != nil {
		return nil, e
	}
	de, e := e91Ratio(ctx, in["discharge_efficiency"], false)
	if e != nil {
		return nil, e
	}
	ret, e := e91Ratio(ctx, in["retention"], true)
	if e != nil {
		return nil, e
	}
	raw, e := e91Rows(in["steps"], 0, 128)
	if e != nil {
		return nil, e
	}
	state := r80R(initial)
	out := []any{}
	for i, x := range raw {
		a, e := inferenceRow(ctx, x, "charge", "discharge")
		if e != nil {
			return nil, e
		}
		if a[0] < 0 || a[1] < 0 || a[0] > 0 && a[1] > 0 {
			return r80Err(al.Invalid)
		}
		retained := r80Mul(state, ret)
		standing := r80Sub(state, retained)
		add := r80Mul(r80R(a[0]), ce)
		sub := r80Div(r80R(a[1]), de)
		next := r80Sub(r80Add(retained, add), sub)
		if next.Sign() < 0 || next.Cmp(r80R(capacity)) > 0 {
			return r80Err(al.Invalid)
		}
		loss := r80Add(r80Sub(r80R(a[0]), add), r80Sub(sub, r80R(a[1])))
		out = append(out, al.Inputs{"ordinal": int64(i), "stored_before": state.RatString(), "standing_loss": standing.RatString(), "conversion_loss": loss.RatString(), "stored_after": next.RatString()})
		state = next
	}
	return al.Inputs{"steps": out, "final_stored": state.RatString()}, nil
}
func e91PositiveArea(left, right *big.Rat, d *big.Int) *big.Rat {
	if left.Sign() <= 0 && right.Sign() <= 0 {
		return r80R(0)
	}
	if left.Sign() >= 0 && right.Sign() >= 0 {
		return r80Div(r80Mul(r80Add(left, right), e91IR(d)), r80R(2))
	}
	positive, negative := left, right
	if positive.Sign() < 0 {
		positive, negative = right, left
	}
	return r80Div(r80Mul(e91IR(d), r80Sq(positive)), r80Mul(r80R(2), r80Sub(positive, negative)))
}
func e91Degree(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := r80Pairs(ctx, in["knots"], 2, 128, "tick", "temperature")
	if e != nil {
		return nil, e
	}
	threshold, T := s82Int(in, "threshold")
	if !T {
		return r80Err(al.Invalid)
	}
	heat, cool := r80R(0), r80R(0)
	out := []any{}
	for i := 1; i < len(rows); i++ {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		a, b := rows[i-1], rows[i]
		if b[0] <= a[0] {
			return r80Err(al.Invalid)
		}
		d := e91Diff(b[0], a[0])
		l, r := r80Sub(r80R(a[1]), r80R(threshold)), r80Sub(r80R(b[1]), r80R(threshold))
		c := e91PositiveArea(l, r, d)
		h := e91PositiveArea(new(big.Rat).Neg(l), new(big.Rat).Neg(r), d)
		heat.Add(heat, h)
		cool.Add(cool, c)
		out = append(out, al.Inputs{"start": a[0], "end": b[0], "heating_degree_time": h.RatString(), "cooling_degree_time": c.RatString()})
	}
	return al.Inputs{"segments": out, "heating_degree_time": heat.RatString(), "cooling_degree_time": cool.RatString()}, nil
}
func e91Curtail(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := e91DurationRows(ctx, in)
	if e != nil {
		return nil, e
	}
	target, T := s82Int(in, "remaining_energy")
	if !T || target < 0 {
		return r80Err(al.Invalid)
	}
	total := new(big.Int)
	active := new(big.Int)
	by := map[int64]*big.Int{}
	for _, r := range rows {
		total.Add(total, new(big.Int).Mul(big.NewInt(r[0]), big.NewInt(r[1])))
		active.Add(active, big.NewInt(r[0]))
		if by[r[1]] == nil {
			by[r[1]] = new(big.Int)
		}
		by[r[1]].Add(by[r[1]], big.NewInt(r[0]))
	}
	if total.Cmp(big.NewInt(target)) < 0 {
		return r80Err(al.Invalid)
	}
	rates := []int64{}
	for v := range by {
		rates = append(rates, v)
	}
	sort.Slice(rates, func(i, j int) bool { return rates[i] < rates[j] })
	left := big.NewInt(target)
	prev := int64(0)
	level := r80R(0)
	for _, v := range rates {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		step := new(big.Int).Mul(e91Diff(v, prev), active)
		if left.Cmp(step) <= 0 {
			if left.Sign() == 0 {
				level = r80R(prev)
			} else {
				level = r80Add(r80R(prev), new(big.Rat).SetFrac(left, active))
			}
			break
		}
		left.Sub(left, step)
		active.Sub(active, by[v])
		prev = v
	}
	out := []any{}
	for _, r := range rows {
		rate := r80R(r[1])
		if rate.Cmp(level) > 0 {
			rate = new(big.Rat).Set(level)
		}
		out = append(out, al.Inputs{"retained_rate": rate.RatString(), "retained_energy": r80Mul(rate, r80R(r[0])).RatString()})
	}
	return al.Inputs{"minimum_peak": level.RatString(), "intervals": out, "removed_energy": new(big.Int).Sub(total, big.NewInt(target)).String()}, nil
}
func e91Net(ctx context.Context, in al.Inputs) (any, error) {
	a, e := e91Segments(ctx, in["imports"], "rate", true, true)
	if e != nil {
		return nil, e
	}
	b, e := e91Segments(ctx, in["exports"], "rate", true, true)
	if e != nil {
		return nil, e
	}
	if a[0].start != b[0].start || a[len(a)-1].end != b[len(b)-1].end {
		return r80Err(al.Invalid)
	}
	i, j := 0, 0
	pos := a[0].start
	grossI, grossE, netI, netE := new(big.Int), new(big.Int), new(big.Int), new(big.Int)
	out := []any{}
	for i < len(a) && j < len(b) {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		end := min(a[i].end, b[j].end)
		d := e91Diff(end, pos)
		imp := new(big.Int).Mul(d, big.NewInt(a[i].value))
		exp := new(big.Int).Mul(d, big.NewInt(b[j].value))
		grossI.Add(grossI, imp)
		grossE.Add(grossE, exp)
		diff := new(big.Int).Sub(imp, exp)
		ni, ne := new(big.Int), new(big.Int)
		if diff.Sign() > 0 {
			ni.Set(diff)
		} else {
			ne.Neg(diff)
		}
		netI.Add(netI, ni)
		netE.Add(netE, ne)
		out = append(out, al.Inputs{"start": pos, "end": end, "gross_import": imp.String(), "gross_export": exp.String(), "net_import": ni.String(), "net_export": ne.String()})
		pos = end
		if a[i].end == end {
			i++
		}
		if b[j].end == end {
			j++
		}
	}
	return al.Inputs{"segments": out, "gross_import": grossI.String(), "gross_export": grossE.String(), "net_import": netI.String(), "net_export": netE.String(), "offset_energy": new(big.Int).Sub(grossI, netI).String()}, nil
}

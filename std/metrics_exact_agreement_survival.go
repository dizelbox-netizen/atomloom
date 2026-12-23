package std

import (
	"context"
	"math/big"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactAgreementSurvival(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.multiclass_matthews_squared_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "class_count": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: stats30MCC},
		{Descriptor: al.Spec{Name: "metrics.quadratic_weighted_kappa_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "class_count": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: stats30Kappa},
		{Descriptor: al.Spec{Name: "metrics.intraclass_absolute_agreement_int", Version: "1.0.0", Inputs: al.Ports{"ratings": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: stats30ICC},
		{Descriptor: al.Spec{Name: "metrics.interval_krippendorff_alpha_int", Version: "1.0.0", Inputs: al.Ports{"units": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: stats30Alpha},
		{Descriptor: al.Spec{Name: "metrics.two_group_logrank_statistic_int", Version: "1.0.0", Inputs: al.Ports{"observations": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: stats30Logrank},
		{Descriptor: al.Spec{Name: "metrics.competing_risk_incidence_int", Version: "1.0.0", Inputs: al.Ports{"observations": al.Records, "cause_count": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: stats30Competing},
	} {
		if err := r.Register(spec); err != nil {
			return err
		}
	}
	return nil
}
func stats30Categories(ctx context.Context, in al.Inputs, left, right string) ([]int64, []int64, int64, int64, error) {
	rows, e := inferenceArray(ctx, in["rows"], 4096)
	if e != nil {
		return nil, nil, 0, 0, e
	}
	k, ok := in["class_count"].(int64)
	if len(in) != 2 || !ok || k < 2 || k > 64 {
		return nil, nil, 0, 0, al.Reject(al.Invalid)
	}
	l, r := make([]int64, k), make([]int64, k)
	var same, disagreement int64
	for _, row := range rows {
		v, e := inferenceRow(ctx, row, left, right)
		if e != nil {
			return nil, nil, 0, 0, e
		}
		a, b := v[0], v[1]
		if a < 0 || b < 0 || a >= k || b >= k {
			return nil, nil, 0, 0, al.Reject(al.Invalid)
		}
		l[a]++
		r[b]++
		if a == b {
			same++
		}
		d := a - b
		disagreement += d * d
	}
	return l, r, same, disagreement, nil
}
func stats30MCC(ctx context.Context, in al.Inputs) (any, error) {
	l, r, c, _, e := stats30Categories(ctx, in, "actual", "predicted")
	if e != nil {
		return nil, e
	}
	var n, lr, ll, rr int64
	for i, v := range l {
		n += v
		lr += v * r[i]
		ll += v * v
		rr += r[i] * r[i]
	}
	numerator := c*n - lr
	den := new(big.Int).Mul(big.NewInt(n*n-ll), big.NewInt(n*n-rr))
	if den.Sign() == 0 {
		return inferenceFinish(ctx, al.Inputs{"direction": nil, "mcc_squared": nil})
	}
	num := big.NewInt(numerator)
	direction := int64(num.Sign())
	num.Mul(num, num)
	return inferenceFinish(ctx, al.Inputs{"direction": direction, "mcc_squared": inferenceRatio(num, den)})
}
func stats30Kappa(ctx context.Context, in al.Inputs) (any, error) {
	l, r, _, d, e := stats30Categories(ctx, in, "left", "right")
	if e != nil {
		return nil, e
	}
	var n, expected int64
	for i, c := range l {
		n += c
		for j, v := range r {
			x := int64(i - j)
			expected += x * x * c * v
		}
	}
	observed := big.NewRat(d, n)
	exp := big.NewRat(expected, n*n)
	var kappa any
	if expected != 0 {
		kappa = inferenceRat(new(big.Rat).Sub(big.NewRat(1, 1), new(big.Rat).Quo(observed, exp)))
	}
	return inferenceFinish(ctx, al.Inputs{"observed_disagreement": inferenceRat(observed), "expected_disagreement": inferenceRat(exp), "kappa": kappa})
}
func stats30ICC(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["ratings"], 64)
	if e != nil {
		return nil, e
	}
	n, k := len(a), len(a[0])
	if len(in) != 1 || n < 2 || k < 2 {
		return nil, al.Reject(al.Invalid)
	}
	rs, cs := make([]*big.Int, n), make([]*big.Int, k)
	for i := range rs {
		rs[i] = new(big.Int)
	}
	for i := range cs {
		cs[i] = new(big.Int)
	}
	total, squares := new(big.Int), new(big.Int)
	for i, row := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j, v := range row {
			x := big.NewInt(v)
			rs[i].Add(rs[i], x)
			cs[j].Add(cs[j], x)
			total.Add(total, x)
			squares.Add(squares, new(big.Int).Mul(x, x))
		}
	}
	n0, k0 := int64(n), int64(k)
	correction := new(big.Rat).SetFrac(new(big.Int).Mul(total, total), big.NewInt(n0*k0))
	ssT := new(big.Rat).Sub(new(big.Rat).SetInt(squares), correction)
	rowSq, colSq := new(big.Int), new(big.Int)
	for _, v := range rs {
		rowSq.Add(rowSq, new(big.Int).Mul(v, v))
	}
	for _, v := range cs {
		colSq.Add(colSq, new(big.Int).Mul(v, v))
	}
	ssR := new(big.Rat).Sub(new(big.Rat).SetFrac(rowSq, big.NewInt(k0)), correction)
	ssC := new(big.Rat).Sub(new(big.Rat).SetFrac(colSq, big.NewInt(n0)), correction)
	ssE := new(big.Rat).Sub(new(big.Rat).Sub(ssT, ssR), ssC)
	msR := new(big.Rat).Quo(ssR, big.NewRat(n0-1, 1))
	msC := new(big.Rat).Quo(ssC, big.NewRat(k0-1, 1))
	msE := new(big.Rat).Quo(ssE, big.NewRat((n0-1)*(k0-1), 1))
	numerator := new(big.Rat).Sub(msR, msE)
	denom := new(big.Rat).Add(msR, new(big.Rat).Mul(msE, big.NewRat(k0-1, 1)))
	denom.Add(denom, new(big.Rat).Mul(new(big.Rat).Sub(msC, msE), big.NewRat(k0, n0)))
	var icc any
	if denom.Sign() != 0 {
		icc = inferenceRat(new(big.Rat).Quo(numerator, denom))
	}
	return inferenceFinish(ctx, al.Inputs{"subject_count": n0, "rater_count": k0, "ms_subject": inferenceRat(msR), "ms_rater": inferenceRat(msC), "ms_error": inferenceRat(msE), "icc": icc})
}
func stats30PairSquared(n int64, sum, squares *big.Int) *big.Int {
	v := new(big.Int).Sub(new(big.Int).Mul(big.NewInt(n), squares), new(big.Int).Mul(sum, sum))
	return v.Lsh(v, 1)
}
func stats30Alpha(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["units"], 512)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	var units, total int64
	sum, squares := new(big.Int), new(big.Int)
	observedAccum := new(big.Rat)
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		ratings, rok := row["ratings"].([]any)
		if !ok || !rok || len(row) != 1 {
			return nil, al.Reject(al.Invalid)
		}
		if len(ratings) > 64 {
			return nil, al.Reject(al.Limit)
		}
		var n int64
		s, q := new(big.Int), new(big.Int)
		for _, raw := range ratings {
			if raw == nil {
				continue
			}
			x, ok := raw.(int64)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			n++
			v := big.NewInt(x)
			s.Add(s, v)
			q.Add(q, new(big.Int).Mul(v, v))
		}
		if n < 2 {
			continue
		}
		units++
		total += n
		sum.Add(sum, s)
		squares.Add(squares, q)
		observedAccum.Add(observedAccum, new(big.Rat).SetFrac(stats30PairSquared(n, s, q), big.NewInt(n-1)))
	}
	var observed, expected, alpha any
	if total > 0 {
		do := new(big.Rat).Quo(observedAccum, big.NewRat(total, 1))
		de := new(big.Rat).SetFrac(stats30PairSquared(total, sum, squares), big.NewInt(total*(total-1)))
		observed, expected = inferenceRat(do), inferenceRat(de)
		if de.Sign() > 0 {
			alpha = inferenceRat(new(big.Rat).Sub(big.NewRat(1, 1), new(big.Rat).Quo(do, de)))
		}
	}
	return inferenceFinish(ctx, al.Inputs{"used_units": units, "used_ratings": total, "observed_disagreement": observed, "expected_disagreement": expected, "alpha": alpha})
}

type stats30RiskRow struct {
	time, group int64
	event       bool
}

func stats30Logrank(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["observations"], 256)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	rows := make([]stats30RiskRow, len(raw))
	var risk [2]int64
	for i, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		t, tok := row["time"].(int64)
		g, gok := row["group"].(int64)
		event, eok := row["event"].(bool)
		if !ok || !tok || !gok || !eok || len(row) != 3 || t < 0 || g < 0 || g > 1 {
			return nil, al.Reject(al.Invalid)
		}
		rows[i] = stats30RiskRow{t, g, event}
		risk[g]++
	}
	if risk[0] == 0 || risk[1] == 0 {
		return nil, al.Reject(al.Invalid)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].time < rows[j].time })
	observed := int64(0)
	expected, variance := new(big.Rat), new(big.Rat)
	out := []any{}
	for i := 0; i < len(rows); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var events, censored [2]int64
		j := i
		for j < len(rows) && rows[j].time == rows[i].time {
			r := rows[j]
			if r.event {
				events[r.group]++
			} else {
				censored[r.group]++
			}
			j++
		}
		n, d := risk[0]+risk[1], events[0]+events[1]
		exp := big.NewRat(d*risk[1], n)
		vr := new(big.Rat)
		if n > 1 {
			vr.SetFrac(big.NewInt(d*risk[0]*risk[1]*(n-d)), big.NewInt(n*n*(n-1)))
		}
		observed += events[1]
		expected.Add(expected, exp)
		variance.Add(variance, vr)
		out = append(out, al.Inputs{"time": rows[i].time, "risk_0": risk[0], "risk_1": risk[1], "events_0": events[0], "events_1": events[1], "censored_0": censored[0], "censored_1": censored[1], "expected_1": inferenceRat(exp), "variance": inferenceRat(vr)})
		for k := 0; k < 2; k++ {
			risk[k] -= events[k] + censored[k]
		}
		i = j
	}
	diff := new(big.Rat).Sub(new(big.Rat).SetInt64(observed), expected)
	var chi any
	if variance.Sign() > 0 {
		chi = inferenceRat(new(big.Rat).Quo(new(big.Rat).Mul(diff, diff), variance))
	}
	return inferenceFinish(ctx, al.Inputs{"observed_1": observed, "expected_1": inferenceRat(expected), "observed_minus_expected_1": inferenceRat(diff), "variance": inferenceRat(variance), "chi_squared": chi, "rows": out})
}

type stats30Cause struct{ time, cause int64 }

func stats30Competing(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["observations"], 128)
	if e != nil {
		return nil, e
	}
	k, ok := in["cause_count"].(int64)
	if len(in) != 2 || !ok || k < 1 || k > 8 {
		return nil, al.Reject(al.Invalid)
	}
	rows := make([]stats30Cause, len(raw))
	for i, row := range raw {
		v, e := inferenceRow(ctx, row, "time", "cause")
		if e != nil {
			return nil, e
		}
		if v[0] < 0 || v[1] < 0 || v[1] > k {
			return nil, al.Reject(al.Invalid)
		}
		rows[i] = stats30Cause{v[0], v[1]}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].time < rows[j].time })
	risk := int64(len(rows))
	survival := big.NewRat(1, 1)
	incidence := make([]*big.Rat, k)
	for i := range incidence {
		incidence[i] = new(big.Rat)
	}
	out := []any{}
	for i := 0; i < len(rows); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		events := make([]int64, k)
		var censored, total int64
		j := i
		for j < len(rows) && rows[j].time == rows[i].time {
			c := rows[j].cause
			if c == 0 {
				censored++
			} else {
				events[c-1]++
				total++
			}
			j++
		}
		receipt, ci := make([]any, k), make([]any, k)
		for u, d := range events {
			incidence[u].Add(incidence[u], new(big.Rat).Mul(survival, big.NewRat(d, risk)))
			ci[u] = inferenceRat(incidence[u])
			receipt[u] = d
		}
		survival.Mul(survival, big.NewRat(risk-total, risk))
		out = append(out, al.Inputs{"time": rows[i].time, "risk": risk, "events": receipt, "censored": censored, "survival": inferenceRat(survival), "incidence": ci})
		risk -= total + censored
		i = j
	}
	return inferenceFinish(ctx, out)
}

package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerExactResearchWave46(r *al.Registry) error {
	for _, s := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.simple_linear_influence_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: research46Influence},
		{Descriptor: al.Spec{Name: "metrics.decision_curve_net_benefit_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "threshold": al.Int, "scale": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: research46Benefit},
		{Descriptor: al.Spec{Name: "metrics.bland_altman_proportional_bias_int", Version: "1.0.0", Inputs: al.Ports{"pairs": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: research46Bland},
		{Descriptor: al.Spec{Name: "metrics.binary_partial_roc_auc_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "fpr_numerator": al.Int, "fpr_denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: research46PartialROC},
		{Descriptor: al.Spec{Name: "metrics.one_sample_hotelling_t_squared_int", Version: "1.0.0", Inputs: al.Ports{"observations": al.Array, "null_mean": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: research46Hotelling},
		{Descriptor: al.Spec{Name: "metrics.oaxaca_blinder_two_group_linear_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: research46Oaxaca},
	} {
		if e := r.Register(s); e != nil {
			return e
		}
	}
	return nil
}

type research46Fit struct{ xm, ym, ssx, slope, intercept, rss *big.Rat }

func research46Linear(ctx context.Context, x, y []*big.Rat) (research46Fit, error) {
	f := research46Fit{}
	if len(x) < 2 || len(x) != len(y) {
		return f, al.Reject(al.Invalid)
	}
	n := research45R(int64(len(x)))
	sx, sy := new(big.Rat), new(big.Rat)
	for i, v := range x {
		sx.Add(sx, v)
		sy.Add(sy, y[i])
	}
	f.xm = research45Div(sx, n)
	f.ym = research45Div(sy, n)
	f.ssx = new(big.Rat)
	sxy := new(big.Rat)
	for i, v := range x {
		if ctx.Err() != nil {
			return f, al.Reject(al.Canceled)
		}
		dx := research45Sub(v, f.xm)
		f.ssx.Add(f.ssx, inferenceSquare(dx))
		sxy.Add(sxy, research45Mul(dx, research45Sub(y[i], f.ym)))
	}
	if f.ssx.Sign() == 0 {
		return f, al.Reject(al.Invalid)
	}
	f.slope = research45Div(sxy, f.ssx)
	f.intercept = research45Sub(f.ym, research45Mul(f.slope, f.xm))
	f.rss = new(big.Rat)
	for i, v := range x {
		res := research45Sub(y[i], research45Add(f.intercept, research45Mul(f.slope, v)))
		f.rss.Add(f.rss, inferenceSquare(res))
	}
	return f, nil
}
func research46Influence(ctx context.Context, in al.Inputs) (any, error) {
	a, e := inferenceArray(ctx, in["rows"], 256)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(a) < 4 {
		return nil, al.Reject(al.Invalid)
	}
	x, y := []*big.Rat{}, []*big.Rat{}
	for _, r := range a {
		v, e := inferenceRow(ctx, r, "x", "y")
		if e != nil {
			return nil, e
		}
		x = append(x, research45R(v[0]))
		y = append(y, research45R(v[1]))
	}
	f, e := research46Linear(ctx, x, y)
	if e != nil {
		return nil, e
	}
	if f.rss.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	n := int64(len(a))
	mse := research45Div(f.rss, research45R(n-2))
	out := []any{}
	for i, v := range x {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		h := research45Add(big.NewRat(1, n), research45Div(inferenceSquare(research45Sub(v, f.xm)), f.ssx))
		oneMinus := research45Sub(research45R(1), h)
		if oneMinus.Sign() <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		res := research45Sub(y[i], research45Add(f.intercept, research45Mul(f.slope, v)))
		cook := research45Div(research45Mul(inferenceSquare(res), h), research45Mul(research45Mul(research45R(2), mse), inferenceSquare(oneMinus)))
		out = append(out, al.Inputs{"ordinal": int64(i), "residual": inferenceRat(res), "leverage": inferenceRat(h), "cook_distance": inferenceRat(cook)})
	}
	return inferenceFinish(ctx, al.Inputs{"count": n, "slope": inferenceRat(f.slope), "intercept": inferenceRat(f.intercept), "residual_mean_square": inferenceRat(mse), "observations": out})
}

type research46Score struct {
	score int64
	event bool
}

func research46Scores(ctx context.Context, raw any) ([]research46Score, error) {
	a, e := inferenceArray(ctx, raw, 512)
	if e != nil {
		return nil, e
	}
	out := make([]research46Score, 0, len(a))
	for _, r := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, ok := r.(al.Inputs)
		if !ok || len(m) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		s, a := m["score"].(int64)
		ev, b := m["event"].(bool)
		if !a || !b {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, research46Score{s, ev})
	}
	return out, nil
}
func research46Benefit(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := research46Scores(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	t, a := in["threshold"].(int64)
	scale, b := in["scale"].(int64)
	if len(in) != 3 || !a || !b || t <= 0 || scale <= t {
		return nil, al.Reject(al.Invalid)
	}
	var positives, tp, fp int64
	n := int64(len(rows))
	for _, r := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if r.score < 0 || r.score > scale {
			return nil, al.Reject(al.Invalid)
		}
		if r.event {
			positives++
		}
		if r.score >= t {
			if r.event {
				tp++
			} else {
				fp++
			}
		}
	}
	weight := big.NewRat(t, scale-t)
	nb := func(p, f int64) *big.Rat {
		return research45Div(research45Sub(research45R(p), research45Mul(research45R(f), weight)), research45R(n))
	}
	return inferenceFinish(ctx, al.Inputs{"count": n, "event_count": positives, "true_positive": tp, "false_positive": fp, "threshold": inferenceRat(big.NewRat(t, scale)), "model_net_benefit": inferenceRat(nb(tp, fp)), "treat_all_net_benefit": inferenceRat(nb(positives, n-positives)), "treat_none_net_benefit": inferenceRat(research45R(0))})
}
func research46Bland(ctx context.Context, in al.Inputs) (any, error) {
	a, e := inferenceArray(ctx, in["pairs"], 512)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(a) < 3 {
		return nil, al.Reject(al.Invalid)
	}
	x, y := []*big.Rat{}, []*big.Rat{}
	for _, r := range a {
		v, e := inferenceRow(ctx, r, "left", "right")
		if e != nil {
			return nil, e
		}
		l, rr := research45R(v[0]), research45R(v[1])
		x = append(x, research45Div(research45Add(l, rr), research45R(2)))
		y = append(y, research45Sub(rr, l))
	}
	f, e := research46Linear(ctx, x, y)
	if e != nil {
		return nil, e
	}
	ss := new(big.Rat)
	for _, v := range y {
		ss.Add(ss, inferenceSquare(research45Sub(v, f.ym)))
	}
	n := int64(len(a))
	return inferenceFinish(ctx, al.Inputs{"count": n, "mean_difference": inferenceRat(f.ym), "difference_sample_variance": inferenceRat(research45Div(ss, research45R(n-1))), "mean_pair_average": inferenceRat(f.xm), "difference_slope_on_pair_average": inferenceRat(f.slope), "difference_intercept": inferenceRat(f.intercept), "regression_residual_mean_square": inferenceRat(research45Div(f.rss, research45R(n-2)))})
}
func research46PartialROC(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := research46Scores(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	p, a := in["fpr_numerator"].(int64)
	d, b := in["fpr_denominator"].(int64)
	if len(in) != 3 || !a || !b || p <= 0 || d < p {
		return nil, al.Reject(al.Invalid)
	}
	var pos int64
	for _, r := range rows {
		if r.event {
			pos++
		}
	}
	neg := int64(len(rows)) - pos
	if pos == 0 || neg == 0 {
		return nil, al.Reject(al.Invalid)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].score > rows[j].score })
	cap := big.NewRat(p, d)
	area, x, y := new(big.Rat), new(big.Rat), new(big.Rat)
	var tp, fp int64
	for i := 0; i < len(rows); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		j := i
		for j < len(rows) && rows[j].score == rows[i].score {
			if rows[j].event {
				tp++
			} else {
				fp++
			}
			j++
		}
		i = j
		nx, ny := big.NewRat(fp, neg), big.NewRat(tp, pos)
		if nx.Cmp(x) == 0 {
			y = ny
			continue
		}
		endX, endY := nx, ny
		if nx.Cmp(cap) > 0 {
			endX = cap
			endY = research45Add(y, research45Mul(research45Sub(ny, y), research45Div(research45Sub(cap, x), research45Sub(nx, x))))
		}
		area.Add(area, research45Div(research45Mul(research45Sub(endX, x), research45Add(y, endY)), research45R(2)))
		x, y = endX, endY
		if nx.Cmp(cap) > 0 {
			break
		}
		// Include vertical segments at cap for endpoint convention (right-continuous TPR).
	}
	return inferenceFinish(ctx, al.Inputs{"positive_count": pos, "negative_count": neg, "fpr_limit": inferenceRat(cap), "partial_auc": inferenceRat(area), "mean_tpr_over_fpr": inferenceRat(research45Div(area, cap))})
}
func research46Hotelling(ctx context.Context, in al.Inputs) (any, error) {
	a, e := inferenceArray(ctx, in["observations"], 128)
	if e != nil {
		return nil, e
	}
	null, e := research45Ints(ctx, in["null_mean"], 8)
	if e != nil {
		return nil, e
	}
	n, d := len(a), len(null)
	if len(in) != 2 || n <= d || d < 2 {
		return nil, al.Reject(al.Invalid)
	}
	rows := make([][]int64, n)
	mean := make([]*big.Rat, d)
	for j := range mean {
		mean[j] = new(big.Rat)
	}
	for i, r := range a {
		v, e := research45Ints(ctx, r, 8)
		if e != nil {
			return nil, e
		}
		if len(v) != d {
			return nil, al.Reject(al.Invalid)
		}
		rows[i] = v
		for j, x := range v {
			mean[j].Add(mean[j], research45R(x))
		}
	}
	del := make([]*big.Rat, d)
	out := []any{}
	for j := range mean {
		mean[j].Quo(mean[j], research45R(int64(n)))
		del[j] = research45Sub(mean[j], research45R(null[j]))
		out = append(out, inferenceRat(del[j]))
	}
	// Augmented covariance matrix with mean-difference rhs; exact pivot elimination.
	m := make([][]*big.Rat, d)
	for i := 0; i < d; i++ {
		m[i] = make([]*big.Rat, d+1)
		for j := 0; j < d; j++ {
			v := new(big.Rat)
			for _, r := range rows {
				v.Add(v, research45Mul(research45Sub(research45R(r[i]), mean[i]), research45Sub(research45R(r[j]), mean[j])))
			}
			m[i][j] = research45Div(v, research45R(int64(n-1)))
		}
		m[i][d] = new(big.Rat).Set(del[i])
	}
	for i := 0; i < d; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := i
		for p < d && m[p][i].Sign() == 0 {
			p++
		}
		if p == d {
			return nil, al.Reject(al.Invalid)
		}
		m[i], m[p] = m[p], m[i]
		pivot := new(big.Rat).Set(m[i][i])
		for j := i; j <= d; j++ {
			m[i][j].Quo(m[i][j], pivot)
		}
		for k := 0; k < d; k++ {
			if k == i {
				continue
			}
			factor := new(big.Rat).Set(m[k][i])
			for j := i; j <= d; j++ {
				m[k][j].Sub(m[k][j], research45Mul(factor, m[i][j]))
			}
		}
	}
	t2 := new(big.Rat)
	for j, v := range del {
		t2.Add(t2, research45Mul(v, m[j][d]))
	}
	t2.Mul(t2, research45R(int64(n)))
	f := research45Mul(t2, big.NewRat(int64(n-d), int64(d*(n-1))))
	return inferenceFinish(ctx, al.Inputs{"observation_count": int64(n), "dimension": int64(d), "mean_difference": out, "t_squared": inferenceRat(t2), "f_statistic": inferenceRat(f), "numerator_df": int64(d), "denominator_df": int64(n - d)})
}
func research46Oaxaca(ctx context.Context, in al.Inputs) (any, error) {
	a, e := inferenceArray(ctx, in["rows"], 512)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	var x, y [2][]*big.Rat
	for _, r := range a {
		v, e := inferenceRow(ctx, r, "group", "x", "y")
		if e != nil {
			return nil, e
		}
		g := v[0]
		if g < 0 || g > 1 {
			return nil, al.Reject(al.Invalid)
		}
		x[g] = append(x[g], research45R(v[1]))
		y[g] = append(y[g], research45R(v[2]))
	}
	f0, e := research46Linear(ctx, x[0], y[0])
	if e != nil {
		return nil, e
	}
	f1, e := research46Linear(ctx, x[1], y[1])
	if e != nil {
		return nil, e
	}
	gap := research45Sub(f1.ym, f0.ym)
	endowment := research45Mul(f0.slope, research45Sub(f1.xm, f0.xm))
	coeff := research45Add(research45Sub(f1.intercept, f0.intercept), research45Mul(research45Sub(f1.slope, f0.slope), f1.xm))
	return inferenceFinish(ctx, al.Inputs{"group0_count": int64(len(x[0])), "group1_count": int64(len(x[1])), "group0_slope": inferenceRat(f0.slope), "group1_slope": inferenceRat(f1.slope), "group0_intercept": inferenceRat(f0.intercept), "group1_intercept": inferenceRat(f1.intercept), "mean_gap_1_minus_0": inferenceRat(gap), "endowment_component": inferenceRat(endowment), "coefficient_component": inferenceRat(coeff)})
}

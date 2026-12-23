package std

import (
	"context"
	"math/big"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const researchRowsCap = 4096

func registerResearchExactMetrics(r *al.Registry) error {
	specs := []al.Func{
		{Descriptor: al.Spec{Name: "metrics.quantile_loss_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "quantile": al.Int, "scale": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: researchQuantileLoss},
		{Descriptor: al.Spec{Name: "metrics.interval_forecast_score_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "alpha": al.Int, "scale": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: researchIntervalScore},
		{Descriptor: al.Spec{Name: "metrics.pearson_r_squared_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: researchPearson},
		{Descriptor: al.Spec{Name: "metrics.spearman_rank_squared_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: researchSpearman},
		{Descriptor: al.Spec{Name: "metrics.autocovariance_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "lags": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: researchAutocovariance},
		{Descriptor: al.Spec{Name: "metrics.classification_class_scores", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "class_count": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: researchClassScores},
		{Descriptor: al.Spec{Name: "metrics.multiclass_brier_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "class_count": al.Int, "scale": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: researchBrier},
	}
	for _, spec := range specs {
		if e := r.Register(spec); e != nil {
			return e
		}
	}
	return nil
}

func researchRatio(n, d *big.Int) al.Inputs {
	q := new(big.Rat).SetFrac(n, d)
	return al.Inputs{"numerator": q.Num().String(), "denominator": q.Denom().String()}
}
func researchSmallRatio(n, d int64) any {
	if d == 0 {
		return nil
	}
	return researchRatio(big.NewInt(n), big.NewInt(d))
}
func researchArray(ctx context.Context, in al.Inputs, field string, cap int) ([]any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in[field].([]any)
	if !ok || len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > cap {
		return nil, al.Reject(al.Limit)
	}
	return rows, nil
}
func researchInts(ctx context.Context, row any, names ...string) ([]int64, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	o, ok := row.(al.Inputs)
	if !ok || len(o) != len(names) {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]int64, len(names))
	for i, name := range names {
		v, ok := o[name].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = v
	}
	return out, nil
}
func researchFinish(ctx context.Context, out any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
func researchFraction(in al.Inputs, name string) (int64, int64, error) {
	q, qok := in[name].(int64)
	scale, sok := in["scale"].(int64)
	if !qok || !sok || scale <= 0 || q <= 0 || q >= scale {
		return 0, 0, al.Reject(al.Invalid)
	}
	return q, scale, nil
}
func researchQuantileLoss(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := researchArray(ctx, in, "rows", researchRowsCap)
	if e != nil {
		return nil, e
	}
	q, scale, e := researchFraction(in, "quantile")
	if len(in) != 3 || e != nil {
		return nil, al.Reject(al.Invalid)
	}
	sum := new(big.Int)
	var below, equal, above int64
	for _, row := range rows {
		v, e := researchInts(ctx, row, "actual", "prediction")
		if e != nil {
			return nil, e
		}
		d := new(big.Int).Sub(big.NewInt(v[0]), big.NewInt(v[1]))
		w := q
		switch d.Sign() {
		case -1:
			below++
			w = scale - q
			d.Neg(d)
		case 0:
			equal++
		case 1:
			above++
		}
		sum.Add(sum, d.Mul(d, big.NewInt(w)))
	}
	n := int64(len(rows))
	den := new(big.Int).Mul(big.NewInt(n), big.NewInt(scale))
	return researchFinish(ctx, al.Inputs{"count": n, "actual_below": below, "equal": equal, "actual_above": above, "mean_loss": researchRatio(sum, den)})
}
func researchIntervalScore(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := researchArray(ctx, in, "rows", researchRowsCap)
	if e != nil {
		return nil, e
	}
	alpha, scale, e := researchFraction(in, "alpha")
	if len(in) != 3 || e != nil {
		return nil, al.Reject(al.Invalid)
	}
	sum, width := new(big.Int), new(big.Int)
	var below, covered, above int64
	for _, row := range rows {
		v, e := researchInts(ctx, row, "actual", "lower", "upper")
		if e != nil {
			return nil, e
		}
		y, l, u := v[0], v[1], v[2]
		if l > u {
			return nil, al.Reject(al.Invalid)
		}
		w := new(big.Int).Sub(big.NewInt(u), big.NewInt(l))
		width.Add(width, w)
		sum.Add(sum, w.Mul(w, big.NewInt(alpha)))
		d := new(big.Int)
		switch {
		case y < l:
			below++
			d.Sub(big.NewInt(l), big.NewInt(y))
		case y > u:
			above++
			d.Sub(big.NewInt(y), big.NewInt(u))
		default:
			covered++
		}
		d.Mul(d, big.NewInt(scale))
		d.Lsh(d, 1)
		sum.Add(sum, d)
	}
	n := int64(len(rows))
	den := new(big.Int).Mul(big.NewInt(n), big.NewInt(alpha))
	return researchFinish(ctx, al.Inputs{"count": n, "below": below, "covered": covered, "above": above, "mean_width": researchRatio(width, big.NewInt(n)), "mean_score": researchRatio(sum, den)})
}
func researchXY(ctx context.Context, in al.Inputs) ([]int64, []int64, error) {
	rows, e := researchArray(ctx, in, "rows", researchRowsCap)
	if e != nil {
		return nil, nil, e
	}
	if len(in) != 1 || len(rows) < 2 {
		return nil, nil, al.Reject(al.Invalid)
	}
	x, y := make([]int64, len(rows)), make([]int64, len(rows))
	for i, row := range rows {
		v, e := researchInts(ctx, row, "x", "y")
		if e != nil {
			return nil, nil, e
		}
		x[i], y[i] = v[0], v[1]
	}
	return x, y, nil
}
func researchSquared(ctx context.Context, x, y []int64) (any, error) {
	sx, sy, sxx, syy, sxy := new(big.Int), new(big.Int), new(big.Int), new(big.Int), new(big.Int)
	for i, v := range x {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a, b := big.NewInt(v), big.NewInt(y[i])
		sx.Add(sx, a)
		sy.Add(sy, b)
		sxx.Add(sxx, new(big.Int).Mul(a, a))
		syy.Add(syy, new(big.Int).Mul(b, b))
		sxy.Add(sxy, new(big.Int).Mul(a, b))
	}
	n := big.NewInt(int64(len(x)))
	center := func(s, t, u *big.Int) *big.Int {
		return new(big.Int).Sub(new(big.Int).Mul(n, s), new(big.Int).Mul(t, u))
	}
	xx, yy, xy := center(sxx, sx, sx), center(syy, sy, sy), center(sxy, sx, sy)
	out := al.Inputs{"count": n.Int64(), "defined": xx.Sign() > 0 && yy.Sign() > 0, "sign": nil, "r_squared": nil}
	if out["defined"] == true {
		out["sign"] = int64(xy.Sign())
		out["r_squared"] = researchRatio(new(big.Int).Mul(xy, xy), new(big.Int).Mul(xx, yy))
	}
	return researchFinish(ctx, out)
}
func researchPearson(ctx context.Context, in al.Inputs) (any, error) {
	x, y, e := researchXY(ctx, in)
	if e != nil {
		return nil, e
	}
	return researchSquared(ctx, x, y)
}
func researchTwiceRanks(ctx context.Context, x []int64) ([]int64, error) {
	order := make([]int, len(x))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(i, j int) int {
		if x[i] < x[j] {
			return -1
		}
		if x[i] > x[j] {
			return 1
		}
		return 0
	})
	ranks := make([]int64, len(x))
	for i := 0; i < len(order); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		j := i + 1
		for j < len(order) && x[order[j]] == x[order[i]] {
			j++
		}
		for k := i; k < j; k++ {
			ranks[order[k]] = int64(i + j + 1)
		}
		i = j
	}
	return ranks, nil
}
func researchSpearman(ctx context.Context, in al.Inputs) (any, error) {
	x, y, e := researchXY(ctx, in)
	if e != nil {
		return nil, e
	}
	a, e := researchTwiceRanks(ctx, x)
	if e != nil {
		return nil, e
	}
	b, e := researchTwiceRanks(ctx, y)
	if e != nil {
		return nil, e
	}
	return researchSquared(ctx, a, b)
}
func researchAutocovariance(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := researchArray(ctx, in, "samples", researchRowsCap)
	if e != nil {
		return nil, e
	}
	lags, e := researchArray(ctx, in, "lags", 64)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	x := make([]int64, len(raw))
	sum := new(big.Int)
	for i, r := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, ok := r.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		x[i] = v
		sum.Add(sum, big.NewInt(v))
	}
	n := big.NewInt(int64(len(x)))
	n2 := new(big.Int).Mul(n, n)
	centered := make([]*big.Int, len(x))
	for i, v := range x {
		centered[i] = new(big.Int).Sub(new(big.Int).Mul(n, big.NewInt(v)), sum)
	}
	seen := map[int64]bool{}
	out := make([]any, 0, len(lags))
	for _, r := range lags {
		lag, ok := r.(int64)
		if !ok || lag < 0 || lag >= int64(len(x)) || seen[lag] {
			return nil, al.Reject(al.Invalid)
		}
		seen[lag] = true
		count := len(x) - int(lag)
		num := new(big.Int)
		for i := 0; i < count; i++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			num.Add(num, new(big.Int).Mul(centered[i], centered[i+int(lag)]))
		}
		out = append(out, al.Inputs{"lag": lag, "pairs": int64(count), "autocovariance": researchRatio(num, new(big.Int).Mul(n2, big.NewInt(int64(count))))})
	}
	return researchFinish(ctx, out)
}
func researchClasses(in al.Inputs) (int64, error) {
	n, ok := in["class_count"].(int64)
	if !ok || n < 2 || n > 64 {
		return 0, al.Reject(al.Invalid)
	}
	return n, nil
}
func researchClassScores(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := researchArray(ctx, in, "rows", researchRowsCap)
	if e != nil {
		return nil, e
	}
	n, e := researchClasses(in)
	if len(in) != 2 || e != nil {
		return nil, al.Reject(al.Invalid)
	}
	actual, pred, tp := make([]int64, n), make([]int64, n), make([]int64, n)
	for _, row := range rows {
		v, e := researchInts(ctx, row, "actual", "predicted")
		if e != nil {
			return nil, e
		}
		a, p := v[0], v[1]
		if a < 0 || a >= n || p < 0 || p >= n {
			return nil, al.Reject(al.Invalid)
		}
		actual[a]++
		pred[p]++
		if a == p {
			tp[a]++
		}
	}
	out := make([]any, 0, n)
	for i := int64(0); i < n; i++ {
		out = append(out, al.Inputs{"class": i, "support": actual[i], "predicted": pred[i], "true_positive": tp[i], "precision": researchSmallRatio(tp[i], pred[i]), "recall": researchSmallRatio(tp[i], actual[i]), "f1": researchSmallRatio(2*tp[i], actual[i]+pred[i])})
	}
	return researchFinish(ctx, out)
}
func researchBrier(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := researchArray(ctx, in, "rows", researchRowsCap)
	if e != nil {
		return nil, e
	}
	n, e := researchClasses(in)
	scale, ok := in["scale"].(int64)
	if len(in) != 3 || e != nil || !ok || scale <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	if int64(len(rows))*n > 65536 {
		return nil, al.Reject(al.Limit)
	}
	sum := new(big.Int)
	scaleBig := big.NewInt(scale)
	for _, row := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		obj, ok := row.(al.Inputs)
		if !ok || len(obj) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		actual, aok := obj["actual"].(int64)
		scores, sok := obj["scores"].([]any)
		if !aok || actual < 0 || actual >= n || !sok || int64(len(scores)) != n {
			return nil, al.Reject(al.Invalid)
		}
		remaining := scale
		for j, raw := range scores {
			v, ok := raw.(int64)
			if !ok || v < 0 || v > remaining {
				return nil, al.Reject(al.Invalid)
			}
			remaining -= v
			d := big.NewInt(v)
			if int64(j) == actual {
				d.Sub(d, scaleBig)
			}
			sum.Add(sum, d.Mul(d, d))
		}
		if remaining != 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	count := int64(len(rows))
	den := new(big.Int).Mul(new(big.Int).Mul(scaleBig, scaleBig), big.NewInt(count))
	return researchFinish(ctx, al.Inputs{"count": count, "class_count": n, "mean_brier": researchRatio(sum, den)})
}

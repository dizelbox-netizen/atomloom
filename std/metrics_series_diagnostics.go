package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"slices"
)

func registerExactSeriesDiagnostics(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.durbin_watson_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: seriesDiagnosticDW},
		{Descriptor: al.Spec{Name: "metrics.mean_absolute_scaled_error_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "training": al.Array, "lag": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: seriesDiagnosticMASE},
		{Descriptor: al.Spec{Name: "metrics.symmetric_absolute_percentage_error_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: seriesDiagnosticSMAPE},
		{Descriptor: al.Spec{Name: "metrics.rolling_median_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "window": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: seriesDiagnosticMedian},
		{Descriptor: al.Spec{Name: "metrics.ljung_box_statistic_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "max_lag": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: seriesDiagnosticLjungBox},
		{Descriptor: al.Spec{Name: "metrics.tukey_fences_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "multiplier": al.Int, "scale": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: seriesDiagnosticTukey},
	} {
		if e := r.Register(spec); e != nil {
			return e
		}
	}
	return nil
}
func seriesDiagnosticArray(ctx context.Context, v any, cap int) ([]any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := v.([]any)
	if !ok || len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func seriesDiagnosticInts(ctx context.Context, v any, cap int) ([]int64, error) {
	a, e := seriesDiagnosticArray(ctx, v, cap)
	if e != nil {
		return nil, e
	}
	x := make([]int64, len(a))
	for i, r := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, ok := r.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		x[i] = n
	}
	return x, nil
}
func seriesDiagnosticPair(ctx context.Context, v any) (int64, int64, error) {
	if ctx.Err() != nil {
		return 0, 0, al.Reject(al.Canceled)
	}
	o, ok := v.(al.Inputs)
	a, aok := o["actual"].(int64)
	p, pok := o["prediction"].(int64)
	if !ok || len(o) != 2 || !aok || !pok {
		return 0, 0, al.Reject(al.Invalid)
	}
	return a, p, nil
}
func seriesDiagnosticFinish(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func seriesDiagnosticRat(v *big.Rat) al.Inputs {
	return al.Inputs{"numerator": v.Num().String(), "denominator": v.Denom().String()}
}
func seriesDiagnosticRatio(n, d *big.Int) al.Inputs {
	return seriesDiagnosticRat(new(big.Rat).SetFrac(n, d))
}
func seriesDiagnosticAbs(a, b int64) *big.Int {
	v := new(big.Int).Sub(big.NewInt(a), big.NewInt(b))
	return v.Abs(v)
}
func seriesDiagnosticDW(ctx context.Context, in al.Inputs) (any, error) {
	x, e := seriesDiagnosticInts(ctx, in["samples"], 4096)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(x) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	num, den := new(big.Int), new(big.Int)
	for i, v := range x {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		z := big.NewInt(v)
		den.Add(den, z.Mul(z, z))
		if i > 0 {
			d := new(big.Int).Sub(big.NewInt(v), big.NewInt(x[i-1]))
			num.Add(num, d.Mul(d, d))
		}
	}
	var stat any
	if den.Sign() > 0 {
		stat = seriesDiagnosticRatio(num, den)
	}
	return seriesDiagnosticFinish(ctx, al.Inputs{"count": int64(len(x)), "statistic": stat})
}
func seriesDiagnosticMASE(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := seriesDiagnosticArray(ctx, in["rows"], 4096)
	if e != nil {
		return nil, e
	}
	x, e := seriesDiagnosticInts(ctx, in["training"], 4096)
	if e != nil {
		return nil, e
	}
	lag, ok := in["lag"].(int64)
	if len(in) != 3 || !ok || lag < 1 || lag >= int64(len(x)) {
		return nil, al.Reject(al.Invalid)
	}
	scale, errsum := new(big.Int), new(big.Int)
	for i := int(lag); i < len(x); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		scale.Add(scale, seriesDiagnosticAbs(x[i], x[i-int(lag)]))
	}
	for _, r := range raw {
		a, p, e := seriesDiagnosticPair(ctx, r)
		if e != nil {
			return nil, e
		}
		errsum.Add(errsum, seriesDiagnosticAbs(a, p))
	}
	trainPairs, n := int64(len(x))-lag, int64(len(raw))
	var mase any
	if scale.Sign() > 0 {
		mase = seriesDiagnosticRatio(new(big.Int).Mul(errsum, big.NewInt(trainPairs)), new(big.Int).Mul(scale, big.NewInt(n)))
	}
	return seriesDiagnosticFinish(ctx, al.Inputs{"count": n, "training_pairs": trainPairs, "mae": seriesDiagnosticRatio(errsum, big.NewInt(n)), "naive_scale": seriesDiagnosticRatio(scale, big.NewInt(trainPairs)), "mase": mase})
}
func seriesDiagnosticSMAPE(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := seriesDiagnosticArray(ctx, in["rows"], 256)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	sum := new(big.Rat)
	zeros := int64(0)
	for _, r := range raw {
		a, p, e := seriesDiagnosticPair(ctx, r)
		if e != nil {
			return nil, e
		}
		d := new(big.Int).Add(new(big.Int).Abs(big.NewInt(a)), new(big.Int).Abs(big.NewInt(p)))
		if d.Sign() == 0 {
			zeros++
			continue
		}
		u := seriesDiagnosticAbs(a, p)
		u.Lsh(u, 1)
		sum.Add(sum, new(big.Rat).SetFrac(u, d))
	}
	n := int64(len(raw))
	return seriesDiagnosticFinish(ctx, al.Inputs{"count": n, "both_zero": zeros, "mean_smape": seriesDiagnosticRat(sum.Quo(sum, big.NewRat(n, 1)))})
}
func seriesDiagnosticMedian(ctx context.Context, in al.Inputs) (any, error) {
	x, e := seriesDiagnosticInts(ctx, in["samples"], 2048)
	if e != nil {
		return nil, e
	}
	w, ok := in["window"].(int64)
	if len(in) != 2 || !ok || w < 1 || w > int64(len(x)) {
		return nil, al.Reject(al.Invalid)
	}
	if w > 512 {
		return nil, al.Reject(al.Limit)
	}
	k := int(w)
	out := make([]any, 0, len(x)-k+1)
	buf := make([]int64, k)
	for start := 0; start+k <= len(x); start++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		copy(buf, x[start:start+k])
		slices.Sort(buf)
		median := new(big.Rat).SetInt64(buf[k/2])
		if k%2 == 0 {
			median.SetFrac(new(big.Int).Add(big.NewInt(buf[k/2-1]), big.NewInt(buf[k/2])), big.NewInt(2))
		}
		out = append(out, al.Inputs{"start": int64(start), "end": int64(start + k), "median": seriesDiagnosticRat(median)})
	}
	return seriesDiagnosticFinish(ctx, out)
}
func seriesDiagnosticLjungBox(ctx context.Context, in al.Inputs) (any, error) {
	x, e := seriesDiagnosticInts(ctx, in["samples"], 2048)
	if e != nil {
		return nil, e
	}
	lag, ok := in["max_lag"].(int64)
	n := int64(len(x))
	if len(in) != 2 || !ok || lag < 1 || lag >= n {
		return nil, al.Reject(al.Invalid)
	}
	if lag > 64 {
		return nil, al.Reject(al.Limit)
	}
	sum := new(big.Int)
	for _, v := range x {
		sum.Add(sum, big.NewInt(v))
	}
	centered := make([]*big.Int, len(x))
	den := new(big.Int)
	for i, v := range x {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		c := new(big.Int).Sub(new(big.Int).Mul(big.NewInt(n), big.NewInt(v)), sum)
		centered[i] = c
		den.Add(den, new(big.Int).Mul(c, c))
	}
	out := make([]any, 0, lag)
	q := new(big.Rat)
	for l := int64(1); l <= lag; l++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var autocorr any
		if den.Sign() > 0 {
			cross := new(big.Int)
			for i := int64(0); i < n-l; i++ {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				cross.Add(cross, new(big.Int).Mul(centered[i], centered[i+l]))
			}
			r := new(big.Rat).SetFrac(cross, den)
			autocorr = seriesDiagnosticRat(r)
			q.Add(q, new(big.Rat).Quo(new(big.Rat).Mul(r, r), big.NewRat(n-l, 1)))
		}
		out = append(out, al.Inputs{"lag": l, "autocorrelation": autocorr})
	}
	var statistic any
	if den.Sign() > 0 {
		statistic = seriesDiagnosticRat(q.Mul(q, big.NewRat(n*(n+2), 1)))
	}
	return seriesDiagnosticFinish(ctx, al.Inputs{"count": n, "max_lag": lag, "statistic": statistic, "lags": out})
}
func seriesDiagnosticTukey(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := seriesDiagnosticInts(ctx, in["samples"], 4096)
	if e != nil {
		return nil, e
	}
	mul, mok := in["multiplier"].(int64)
	scale, sok := in["scale"].(int64)
	if len(in) != 3 || !mok || !sok || mul < 0 || scale <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	x := slices.Clone(raw)
	slices.Sort(x)
	n := len(x)
	q1, q3 := x[(n+3)/4-1], x[(3*n+3)/4-1]
	iqr := new(big.Int).Sub(big.NewInt(q3), big.NewInt(q1))
	delta := new(big.Rat).Mul(new(big.Rat).SetInt(iqr), big.NewRat(mul, scale))
	lower := new(big.Rat).Sub(new(big.Rat).SetInt64(q1), delta)
	upper := new(big.Rat).Add(new(big.Rat).SetInt64(q3), delta)
	below, above := []any{}, []any{}
	for i, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := new(big.Rat).SetInt64(v)
		if r.Cmp(lower) < 0 {
			below = append(below, int64(i))
		} else if r.Cmp(upper) > 0 {
			above = append(above, int64(i))
		}
	}
	return seriesDiagnosticFinish(ctx, al.Inputs{"count": int64(n), "q1": q1, "q3": q3, "iqr": iqr.String(), "lower_fence": seriesDiagnosticRat(lower), "upper_fence": seriesDiagnosticRat(upper), "below_ordinals": below, "above_ordinals": above})
}

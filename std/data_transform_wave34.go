package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerDataTransformWave34(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.evaluate_keyed_linear_curves_int", Version: "1.0.0", Inputs: al.Ports{"knots": al.Records, "queries": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: evaluateKeyedLinearCurves},
		{Descriptor: al.Spec{Name: "records.integrate_keyed_linear_curves_int", Version: "1.0.0", Inputs: al.Ports{"knots": al.Records, "windows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: integrateKeyedLinearCurves},
		{Descriptor: al.Spec{Name: "records.invert_monotone_keyed_linear_curves_int", Version: "1.0.0", Inputs: al.Ports{"knots": al.Records, "queries": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: invertMonotoneKeyedLinearCurves},
		{Descriptor: al.Spec{Name: "records.keyed_linear_curve_slopes_int", Version: "1.0.0", Inputs: al.Ports{"knots": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: keyedLinearCurveSlopes},
		{Descriptor: al.Spec{Name: "records.keyed_linear_curve_window_extrema_int", Version: "1.0.0", Inputs: al.Ports{"knots": al.Records, "windows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: keyedLinearCurveWindowExtrema},
		{Descriptor: al.Spec{Name: "records.compare_keyed_linear_curves_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records, "windows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: compareKeyedLinearCurves},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}

type wave34Knot struct{ x, y int64 }
type wave34Curves map[string][]wave34Knot

func wave34Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}
func wave34Read(ctx context.Context, v any) (wave34Curves, []string, error) {
	rows, e := wave12Rows(v)
	if e != nil {
		return nil, nil, e
	}
	curves := wave34Curves{}
	keys := make([]string, 0)
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		row := raw.(al.Inputs)
		key, e := wave12Text(row["key"])
		if e != nil {
			return nil, nil, e
		}
		x, ok := row["x"].(int64)
		y, ok2 := row["y"].(int64)
		if len(row) != 3 || !ok || !ok2 {
			return nil, nil, al.Reject(al.Invalid)
		}
		prev := curves[key]
		if len(prev) == 0 {
			keys = append(keys, key)
		} else if prev[len(prev)-1].x >= x {
			return nil, nil, al.Reject(al.Invalid)
		}
		curves[key] = append(prev, wave34Knot{x, y})
	}
	for _, k := range keys {
		if len(curves[k]) < 2 {
			return nil, nil, al.Reject(al.Invalid)
		}
	}
	return curves, keys, nil
}
func wave34Diff(a, b int64) *big.Int { return new(big.Int).Sub(big.NewInt(a), big.NewInt(b)) }
func wave34R(n int64) *big.Rat       { return new(big.Rat).SetInt64(n) }
func wave34Wire(r *big.Rat) al.Inputs {
	return al.Inputs{"numerator": r.Num().String(), "denominator": r.Denom().String()}
}
func wave34Slope(a, b wave34Knot) *big.Rat {
	return new(big.Rat).SetFrac(wave34Diff(b.y, a.y), wave34Diff(b.x, a.x))
}
func wave34Eval(a []wave34Knot, x int64) *big.Rat {
	i := sort.Search(len(a), func(i int) bool { return a[i].x >= x })
	if a[i].x == x {
		return wave34R(a[i].y)
	}
	return new(big.Rat).Add(wave34R(a[i-1].y), new(big.Rat).Mul(wave34Slope(a[i-1], a[i]), new(big.Rat).SetInt(wave34Diff(x, a[i-1].x))))
}
func wave34In(a []wave34Knot, x int64) bool { return len(a) > 0 && a[0].x <= x && x <= a[len(a)-1].x }
func wave34PointQueries(ctx context.Context, in al.Inputs, inverse bool) (any, error) {
	if e := wave34Start(ctx, in, 2); e != nil {
		return nil, e
	}
	curves, keys, e := wave34Read(ctx, in["knots"])
	if e != nil {
		return nil, e
	}
	if inverse {
		for _, key := range keys {
			a := curves[key]
			ascending := a[1].y > a[0].y
			for i := 1; i < len(a); i++ {
				if a[i].y == a[i-1].y || (a[i].y > a[i-1].y) != ascending {
					return nil, al.Reject(al.Invalid)
				}
			}
		}
	}
	rows, e := wave12Rows(in["queries"])
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := raw.(al.Inputs)
		key, e := wave12Text(row["key"])
		if e != nil {
			return nil, e
		}
		field := "x"
		if inverse {
			field = "y"
		}
		x, ok := row[field].(int64)
		a := curves[key]
		if len(row) != 2 || !ok || len(a) == 0 {
			return nil, al.Reject(al.Invalid)
		}
		var r *big.Rat
		if !inverse {
			if !wave34In(a, x) {
				return nil, al.Reject(al.Invalid)
			}
			r = wave34Eval(a, x)
		} else {
			ascending := a[0].y < a[len(a)-1].y
			if x < min(a[0].y, a[len(a)-1].y) || x > max(a[0].y, a[len(a)-1].y) {
				return nil, al.Reject(al.Invalid)
			}
			j := sort.Search(len(a), func(j int) bool {
				if ascending {
					return a[j].y >= x
				}
				return a[j].y <= x
			})
			if x == a[j].y {
				r = wave34R(a[j].x)
			} else {
				p, q := a[j-1], a[j]
				r = new(big.Rat).Add(wave34R(p.x), new(big.Rat).SetFrac(new(big.Int).Mul(wave34Diff(x, p.y), wave34Diff(q.x, p.x)), wave34Diff(q.y, p.y)))
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "key": key, "value": wave34Wire(r)})
	}
	return wave12Finish(ctx, out)
}
func evaluateKeyedLinearCurves(ctx context.Context, in al.Inputs) (any, error) {
	return wave34PointQueries(ctx, in, false)
}
func invertMonotoneKeyedLinearCurves(ctx context.Context, in al.Inputs) (any, error) {
	return wave34PointQueries(ctx, in, true)
}
func keyedLinearCurveSlopes(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave34Start(ctx, in, 1); e != nil {
		return nil, e
	}
	curves, keys, e := wave34Read(ctx, in["knots"])
	if e != nil {
		return nil, e
	}
	out := make([]any, 0)
	for _, key := range keys {
		a := curves[key]
		for i := 1; i < len(a); i++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			out = append(out, al.Inputs{"key": key, "start": a[i-1].x, "end": a[i].x, "slope": wave34Wire(wave34Slope(a[i-1], a[i]))})
		}
	}
	return wave12Finish(ctx, out)
}
func wave34Breaks(a []wave34Knot, start, end int64) []int64 {
	out := []int64{start}
	for _, p := range a {
		if start < p.x && p.x < end {
			out = append(out, p.x)
		}
	}
	return append(out, end)
}
func wave34Windows(ctx context.Context, in al.Inputs, mode string) (any, error) {
	n := 2
	name := "knots"
	if mode == "compare" {
		n = 3
		name = "left"
	}
	if e := wave34Start(ctx, in, n); e != nil {
		return nil, e
	}
	curves, _, e := wave34Read(ctx, in[name])
	if e != nil {
		return nil, e
	}
	var right wave34Curves
	if mode == "compare" {
		right, _, e = wave34Read(ctx, in["right"])
		if e != nil {
			return nil, e
		}
	}
	rows, e := wave12Rows(in["windows"])
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(rows))
	work := 0
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := raw.(al.Inputs)
		key, e := wave12Text(row["key"])
		if e != nil {
			return nil, e
		}
		start, ok := row["start"].(int64)
		end, ok2 := row["end"].(int64)
		a := curves[key]
		if len(row) != 3 || !ok || !ok2 || start >= end || !wave34In(a, start) || !wave34In(a, end) {
			return nil, al.Reject(al.Invalid)
		}
		work += len(a)
		if mode == "compare" {
			work += len(right[key])
		}
		if work > 32768 {
			return nil, al.Reject(al.Limit)
		}
		xs := wave34Breaks(a, start, end)
		result := al.Inputs{"ordinal": int64(i), "key": key}
		switch mode {
		case "integral":
			sum := new(big.Rat)
			last := wave34Eval(a, xs[0])
			for j := 1; j < len(xs); j++ {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				cur := wave34Eval(a, xs[j])
				area := new(big.Rat).Mul(new(big.Rat).Add(last, cur), new(big.Rat).SetFrac(wave34Diff(xs[j], xs[j-1]), big.NewInt(2)))
				sum.Add(sum, area)
				last = cur
			}
			result["integral"] = wave34Wire(sum)
		case "extrema":
			lo, hi := wave34Eval(a, start), wave34Eval(a, start)
			lx, hx := start, start
			for _, x := range xs[1:] {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				v := wave34Eval(a, x)
				if v.Cmp(lo) < 0 {
					lo, lx = v, x
				}
				if v.Cmp(hi) > 0 {
					hi, hx = v, x
				}
			}
			result["minimum"], result["maximum"], result["minimum_at"], result["maximum_at"] = wave34Wire(lo), wave34Wire(hi), lx, hx
		case "compare":
			b := right[key]
			if !wave34In(b, start) || !wave34In(b, end) {
				return nil, al.Reject(al.Invalid)
			}
			xs = append(xs, wave34Breaks(b, start, end)...)
			sort.Slice(xs, func(i, j int) bool { return xs[i] < xs[j] })
			best := new(big.Rat)
			at := start
			for _, x := range xs {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				d := new(big.Rat).Abs(new(big.Rat).Sub(wave34Eval(a, x), wave34Eval(b, x)))
				if d.Cmp(best) > 0 {
					best, at = d, x
				}
			}
			result["max_abs_difference"], result["at"] = wave34Wire(best), at
		}
		out = append(out, result)
	}
	return wave12Finish(ctx, out)
}
func integrateKeyedLinearCurves(ctx context.Context, in al.Inputs) (any, error) {
	return wave34Windows(ctx, in, "integral")
}
func keyedLinearCurveWindowExtrema(ctx context.Context, in al.Inputs) (any, error) {
	return wave34Windows(ctx, in, "extrema")
}
func compareKeyedLinearCurves(ctx context.Context, in al.Inputs) (any, error) {
	return wave34Windows(ctx, in, "compare")
}

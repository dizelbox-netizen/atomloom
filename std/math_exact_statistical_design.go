package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerExactStatisticalDesign(r *al.Registry) error {
	for _, s := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.partial_autocorrelation_sequence_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "max_lag": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: stat40PACF},
		{Descriptor: al.Spec{Name: "math.local_polynomial_derivative_weights_int", Version: "1.0.0", Inputs: al.Ports{"nodes": al.Array, "at": al.Int, "degree": al.Int, "order": al.Int}, Output: al.Array, Effect: al.Pure}, Apply: stat40Local},
		{Descriptor: al.Spec{Name: "metrics.bowker_symmetry_statistic_int", Version: "1.0.0", Inputs: al.Ports{"counts": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: stat40Bowker},
		{Descriptor: al.Spec{Name: "metrics.stuart_maxwell_marginal_homogeneity_int", Version: "1.0.0", Inputs: al.Ports{"counts": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: stat40Stuart},
		{Descriptor: al.Spec{Name: "metrics.welch_one_way_anova_statistic_int", Version: "1.0.0", Inputs: al.Ports{"groups": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: stat40Welch},
		{Descriptor: al.Spec{Name: "metrics.brown_forsythe_dispersion_statistic_int", Version: "1.0.0", Inputs: al.Ports{"groups": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: stat40Brown},
	} {
		if e := r.Register(s); e != nil {
			return e
		}
	}
	return nil
}
func stat40R(x int64) *big.Rat { return new(big.Rat).SetInt64(x) }
func stat40PACF(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraInts(ctx, in["samples"], 256)
	if e != nil {
		return nil, e
	}
	maxlag, ok := in["max_lag"].(int64)
	n := int64(len(a))
	if len(in) != 2 || !ok || maxlag < 1 || maxlag >= n {
		return nil, al.Reject(al.Invalid)
	}
	if maxlag > 16 {
		return nil, al.Reject(al.Limit)
	}
	sum := new(big.Int)
	for _, v := range a {
		sum.Add(sum, big.NewInt(v))
	}
	centered := make([]*big.Int, len(a))
	for i, v := range a {
		centered[i] = new(big.Int).Sub(new(big.Int).Mul(big.NewInt(v), big.NewInt(n)), sum)
	}
	gamma := make([]*big.Rat, maxlag+1)
	den := new(big.Int).Exp(big.NewInt(n), big.NewInt(3), nil)
	for k := range gamma {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := new(big.Int)
		for j := k; j < len(a); j++ {
			s.Add(s, new(big.Int).Mul(centered[j], centered[j-k]))
		}
		gamma[k] = new(big.Rat).SetFrac(s, den)
	}
	variance := new(big.Rat).Set(gamma[0])
	phi := []*big.Rat{}
	out := []any{}
	for k := 1; k <= int(maxlag); k++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var partial, pred any
		if variance.Sign() > 0 {
			v := new(big.Rat).Set(gamma[k])
			for j, p := range phi {
				v.Sub(v, new(big.Rat).Mul(p, gamma[k-j-1]))
			}
			v.Quo(v, variance)
			next := make([]*big.Rat, k)
			for j, p := range phi {
				next[j] = new(big.Rat).Sub(p, new(big.Rat).Mul(v, phi[len(phi)-1-j]))
			}
			next[k-1] = v
			phi = next
			variance.Mul(variance, new(big.Rat).Sub(big.NewRat(1, 1), new(big.Rat).Mul(v, v)))
			partial = inferenceRat(v)
			pred = inferenceRat(variance)
		}
		out = append(out, al.Inputs{"lag": int64(k), "partial_autocorrelation": partial, "prediction_variance": pred})
	}
	return inferenceFinish(ctx, out)
}
func stat40Local(ctx context.Context, in al.Inputs) (any, error) {
	nodes, e := algebraInts(ctx, in["nodes"], 16)
	if e != nil {
		return nil, e
	}
	at, ok := in["at"].(int64)
	degree, ok2 := in["degree"].(int64)
	order, ok3 := in["order"].(int64)
	if len(in) != 4 || !ok || !ok2 || !ok3 || degree < 0 || degree >= int64(len(nodes)) || order < 0 || order > degree {
		return nil, al.Reject(al.Invalid)
	}
	if degree > 6 {
		return nil, al.Reject(al.Limit)
	}
	n := int(degree) + 1
	seen := map[int64]bool{}
	design := make([][]*big.Int, len(nodes))
	for i, v := range nodes {
		if seen[v] {
			return nil, al.Reject(al.Invalid)
		}
		seen[v] = true
		z := new(big.Int).Sub(big.NewInt(v), big.NewInt(at))
		design[i] = make([]*big.Int, n)
		power := big.NewInt(1)
		for j := 0; j < n; j++ {
			design[i][j] = new(big.Int).Set(power)
			power.Mul(power, z)
		}
	}
	q := make([][]*big.Rat, n)
	for i := 0; i < n; i++ {
		q[i] = prob15Zeros(n + 1)
		for j := 0; j < n; j++ {
			s := new(big.Int)
			for _, r := range design {
				s.Add(s, new(big.Int).Mul(r[i], r[j]))
			}
			q[i][j].SetInt(s)
		}
		if int64(i) == order {
			q[i][n].SetInt(new(big.Int).MulRange(1, order))
		}
	}
	pivots, _, e := algebraReduce(ctx, q, n)
	if e != nil {
		return nil, e
	}
	if len(pivots) != n {
		return nil, al.Reject(al.Failed)
	}
	out := []any{}
	for _, row := range design {
		w := new(big.Rat)
		for j, v := range row {
			w.Add(w, new(big.Rat).Mul(new(big.Rat).SetInt(v), q[j][n]))
		}
		out = append(out, inferenceRat(w))
	}
	return inferenceFinish(ctx, out)
}
func stat40Counts(ctx context.Context, in al.Inputs) ([][]int64, error) {
	a, e := algebraMatrix(ctx, in["counts"], 16)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(a) < 2 || len(a[0]) != len(a) {
		return nil, al.Reject(al.Invalid)
	}
	for _, r := range a {
		for _, v := range r {
			if v < 0 {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	return a, nil
}
func stat40Bowker(ctx context.Context, in al.Inputs) (any, error) {
	a, e := stat40Counts(ctx, in)
	if e != nil {
		return nil, e
	}
	q := new(big.Rat)
	var df int64
	for i, row := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := i + 1; j < len(a); j++ {
			x, y := big.NewInt(row[j]), big.NewInt(a[j][i])
			s := new(big.Int).Add(x, y)
			if s.Sign() == 0 {
				continue
			}
			df++
			d := new(big.Int).Sub(x, y)
			q.Add(q, new(big.Rat).SetFrac(new(big.Int).Mul(d, d), s))
		}
	}
	var value any
	if df > 0 {
		value = inferenceRat(q)
	}
	return inferenceFinish(ctx, al.Inputs{"degrees_freedom": df, "statistic": value})
}
func stat40Stuart(ctx context.Context, in al.Inputs) (any, error) {
	a, e := stat40Counts(ctx, in)
	if e != nil {
		return nil, e
	}
	n := len(a)
	q := make([][]*big.Rat, n)
	d := prob15Zeros(n)
	for i, row := range a {
		q[i] = prob15Zeros(n + 1)
		for j, v := range row {
			if i == j {
				continue
			}
			x, y := stat40R(v), stat40R(a[j][i])
			mass := new(big.Rat).Add(x, y)
			q[i][j].Neg(mass)
			q[i][i].Add(q[i][i], mass)
			d[i].Add(d[i], new(big.Rat).Sub(x, y))
		}
		q[i][n].Set(d[i])
	}
	p, _, e := algebraReduce(ctx, q, n)
	if e != nil {
		return nil, e
	}
	rank := len(p)
	var value any
	if rank > 0 {
		stat := new(big.Rat)
		for i, v := range p {
			stat.Add(stat, new(big.Rat).Mul(d[v], q[i][n]))
		}
		value = inferenceRat(stat)
	}
	diffs := []any{}
	for _, v := range d {
		diffs = append(diffs, v.Num().String())
	}
	return inferenceFinish(ctx, al.Inputs{"degrees_freedom": int64(rank), "marginal_differences": diffs, "statistic": value})
}
func stat40Groups(ctx context.Context, in al.Inputs) ([][]int64, error) {
	raw, e := inferenceArray(ctx, in["groups"], 16)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(raw) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	a := make([][]int64, len(raw))
	for i, v := range raw {
		a[i], e = algebraInts(ctx, v, 64)
		if e != nil {
			return nil, e
		}
		if len(a[i]) < 2 {
			return nil, al.Reject(al.Invalid)
		}
	}
	return a, nil
}
func stat40Mean(a []*big.Rat) *big.Rat {
	s := new(big.Rat)
	for _, x := range a {
		s.Add(s, x)
	}
	return s.Quo(s, stat40R(int64(len(a))))
}
func stat40SSE(a []*big.Rat, m *big.Rat) *big.Rat {
	s := new(big.Rat)
	for _, x := range a {
		d := new(big.Rat).Sub(x, m)
		s.Add(s, new(big.Rat).Mul(d, d))
	}
	return s
}
func stat40Welch(ctx context.Context, in al.Inputs) (any, error) {
	a, e := stat40Groups(ctx, in)
	if e != nil {
		return nil, e
	}
	k := int64(len(a))
	weights, means := make([]*big.Rat, k), make([]*big.Rat, k)
	total, weighted := new(big.Rat), new(big.Rat)
	summaries := []any{}
	defined := true
	for i, g := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v := make([]*big.Rat, len(g))
		for j, x := range g {
			v[j] = stat40R(x)
		}
		m := stat40Mean(v)
		var0 := new(big.Rat).Quo(stat40SSE(v, m), stat40R(int64(len(g)-1)))
		summaries = append(summaries, al.Inputs{"count": int64(len(g)), "mean": inferenceRat(m), "sample_variance": inferenceRat(var0)})
		if var0.Sign() == 0 {
			defined = false
			continue
		}
		means[i] = m
		weights[i] = new(big.Rat).Quo(stat40R(int64(len(g))), var0)
		total.Add(total, weights[i])
		weighted.Add(weighted, new(big.Rat).Mul(weights[i], m))
	}
	var f, df any
	if defined {
		mean := new(big.Rat).Quo(weighted, total)
		num, adjust := new(big.Rat), new(big.Rat)
		for i, w := range weights {
			d := new(big.Rat).Sub(means[i], mean)
			num.Add(num, new(big.Rat).Mul(w, new(big.Rat).Mul(d, d)))
			z := new(big.Rat).Sub(big.NewRat(1, 1), new(big.Rat).Quo(w, total))
			adjust.Add(adjust, new(big.Rat).Quo(new(big.Rat).Mul(z, z), stat40R(int64(len(a[i])-1))))
		}
		num.Quo(num, stat40R(k-1))
		correction := new(big.Rat).Add(big.NewRat(1, 1), new(big.Rat).Mul(big.NewRat(2*(k-2), k*k-1), adjust))
		f = inferenceRat(new(big.Rat).Quo(num, correction))
		df = inferenceRat(new(big.Rat).Quo(stat40R(k*k-1), new(big.Rat).Mul(stat40R(3), adjust)))
	}
	return inferenceFinish(ctx, al.Inputs{"defined": defined, "df_numerator": k - 1, "df_denominator": df, "statistic": f, "groups": summaries})
}
func stat40Brown(ctx context.Context, in al.Inputs) (any, error) {
	a, e := stat40Groups(ctx, in)
	if e != nil {
		return nil, e
	}
	k := int64(len(a))
	means := make([]*big.Rat, k)
	total, within := new(big.Rat), new(big.Rat)
	var n int64
	summaries := []any{}
	for i, g := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		sort.Slice(g, func(i, j int) bool { return g[i] < g[j] })
		m := stat40R(g[len(g)/2])
		if len(g)%2 == 0 {
			m.Quo(new(big.Rat).Add(m, stat40R(g[len(g)/2-1])), stat40R(2))
		}
		z := make([]*big.Rat, len(g))
		for j, x := range g {
			z[j] = new(big.Rat).Abs(new(big.Rat).Sub(stat40R(x), m))
		}
		means[i] = stat40Mean(z)
		within.Add(within, stat40SSE(z, means[i]))
		t := int64(len(g))
		n += t
		total.Add(total, new(big.Rat).Mul(means[i], stat40R(t)))
		summaries = append(summaries, al.Inputs{"count": t, "median": inferenceRat(m), "mean_absolute_deviation": inferenceRat(means[i])})
	}
	gm := new(big.Rat).Quo(total, stat40R(n))
	between := new(big.Rat)
	for i, m := range means {
		d := new(big.Rat).Sub(m, gm)
		between.Add(between, new(big.Rat).Mul(stat40R(int64(len(a[i]))), new(big.Rat).Mul(d, d)))
	}
	var f any
	if within.Sign() > 0 {
		f = inferenceRat(new(big.Rat).Quo(new(big.Rat).Mul(between, stat40R(n-k)), new(big.Rat).Mul(within, stat40R(k-1))))
	}
	return inferenceFinish(ctx, al.Inputs{"df_numerator": k - 1, "df_denominator": n - k, "ss_between": inferenceRat(between), "ss_within": inferenceRat(within), "statistic": f, "groups": summaries})
}

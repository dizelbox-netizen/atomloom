package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerExactModelComposition(r *al.Registry) error {
	for _, s := range []al.Func{
		{Descriptor: al.Spec{Name: "math.integer_haar_lifting_transform_int", Version: "1.0.0", Inputs: al.Ports{"values": al.Array, "inverse": al.Bool}, Output: al.Array, Effect: al.Pure}, Apply: model34Haar},
		{Descriptor: al.Spec{Name: "math.newton_divided_difference_coefficients_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: model34Newton},
		{Descriptor: al.Spec{Name: "math.bezier_subdivide_rational_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Records, "numerator": al.Int, "denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: model34Bezier},
		{Descriptor: al.Spec{Name: "probability.markov_finite_horizon_reward_int", Version: "1.0.0", Inputs: al.Ports{"initial_weights": al.Array, "transition_weights": al.Array, "steps": al.Int, "rewards": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: model34Reward},
		{Descriptor: al.Spec{Name: "metrics.expected_value_of_perfect_information_int", Version: "1.0.0", Inputs: al.Ports{"weights": al.Array, "payoffs": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: model34EVPI},
		{Descriptor: al.Spec{Name: "metrics.spatial_semivariogram_bins_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Records, "upper_squared": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: model34Semivariogram},
	} {
		if e := r.Register(s); e != nil {
			return e
		}
	}
	return nil
}
func model34Haar(ctx context.Context, in al.Inputs) (any, error) {
	a, e := discrete29BigArray(ctx, in["values"], 128)
	if e != nil {
		return nil, e
	}
	inv, ok := in["inverse"].(bool)
	n := len(a)
	if len(in) != 2 || !ok || n&(n-1) != 0 {
		return nil, al.Reject(al.Invalid)
	}
	if !inv {
		for width := n; width > 1; width /= 2 {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			q := make([]*big.Int, width)
			for j := 0; j < width/2; j++ {
				d := new(big.Int).Sub(a[2*j+1], a[2*j])
				q[j] = new(big.Int).Add(a[2*j], new(big.Int).Rsh(new(big.Int).Set(d), 1))
				q[j+width/2] = d
			}
			copy(a, q)
		}
	} else {
		for width := 2; width <= n; width *= 2 {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			q := make([]*big.Int, width)
			for j := 0; j < width/2; j++ {
				d := a[j+width/2]
				x := new(big.Int).Sub(a[j], new(big.Int).Rsh(new(big.Int).Set(d), 1))
				q[2*j] = x
				q[2*j+1] = new(big.Int).Add(x, d)
			}
			copy(a, q)
		}
	}
	return discrete29Strings(ctx, a)
}
func model34Newton(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["points"], 16)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	n := len(rows)
	x := make([]int64, n)
	c := make([]*big.Rat, n)
	seen := map[int64]bool{}
	for i, row := range rows {
		v, e := inferenceRow(ctx, row, "x", "y")
		if e != nil {
			return nil, e
		}
		if seen[v[0]] {
			return nil, al.Reject(al.Invalid)
		}
		seen[v[0]] = true
		x[i] = v[0]
		c[i] = new(big.Rat).SetInt64(v[1])
	}
	for k := 1; k < n; k++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := n - 1; j >= k; j-- {
			den := new(big.Int).Sub(big.NewInt(x[j]), big.NewInt(x[j-k]))
			c[j].Quo(new(big.Rat).Sub(c[j], c[j-1]), new(big.Rat).SetInt(den))
		}
	}
	out := []any{}
	for j, v := range c {
		out = append(out, al.Inputs{"node": x[j], "coefficient": inferenceRat(v)})
	}
	return inferenceFinish(ctx, out)
}
func model34Bezier(ctx context.Context, in al.Inputs) (any, error) {
	p, e := planarPoints(ctx, in["points"], 16, false)
	if e != nil {
		return nil, e
	}
	n, ok := in["numerator"].(int64)
	d, ok2 := in["denominator"].(int64)
	if len(in) != 3 || !ok || !ok2 || d <= 0 || n < 0 || n > d {
		return nil, al.Reject(al.Invalid)
	}
	t := big.NewRat(n, d)
	q := make([]geom22RatPoint, len(p))
	for j, v := range p {
		q[j] = geom22RPoint(v)
	}
	left, right := make([]any, len(q)), make([]any, len(q))
	for k := len(q); k > 0; k-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		left[len(q)-k] = planarRatPoint(q[0].x, q[0].y)
		right[k-1] = planarRatPoint(q[k-1].x, q[k-1].y)
		for j := 0; j < k-1; j++ {
			q[j] = geom22Interpolate(q[j], q[j+1], t)
		}
	}
	return planarFinish(ctx, al.Inputs{"left": left, "right": right})
}
func model34Reward(ctx context.Context, in al.Inputs) (any, error) {
	if len(in) != 4 {
		return nil, al.Reject(al.Invalid)
	}
	p, m, steps, e := prob15MarkovInputs(ctx, in)
	if e != nil {
		return nil, e
	}
	r, e := algebraInts(ctx, in["rewards"], 8)
	if e != nil {
		return nil, e
	}
	if len(r) != len(p) {
		return nil, al.Reject(al.Invalid)
	}
	out := []any{}
	total := new(big.Rat)
	for t := 0; t <= steps; t++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		reward := new(big.Rat)
		for j, x := range r {
			reward.Add(reward, new(big.Rat).Mul(p[j], new(big.Rat).SetInt64(x)))
		}
		total.Add(total, reward)
		out = append(out, al.Inputs{"step": int64(t), "expected_reward": inferenceRat(reward), "cumulative_reward": inferenceRat(total)})
		if t < steps {
			p, e = prob15Step(ctx, p, m, nil)
			if e != nil {
				return nil, e
			}
		}
	}
	return inferenceFinish(ctx, al.Inputs{"total_expected_reward": inferenceRat(total), "steps": out})
}
func model34EVPI(ctx context.Context, in al.Inputs) (any, error) {
	w, e := algebraInts(ctx, in["weights"], 64)
	if e != nil {
		return nil, e
	}
	a, e := algebraMatrix(ctx, in["payoffs"], 64)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 || len(a) != len(w) {
		return nil, al.Reject(al.Invalid)
	}
	p, e := prob15Normalize(ctx, w)
	if e != nil {
		return nil, e
	}
	means := make([]*big.Rat, len(a[0]))
	for j := range means {
		means[j] = new(big.Rat)
	}
	perfect := new(big.Rat)
	for i, row := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		best := row[0]
		for j, x := range row {
			if x > best {
				best = x
			}
			means[j].Add(means[j], new(big.Rat).Mul(p[i], new(big.Rat).SetInt64(x)))
		}
		perfect.Add(perfect, new(big.Rat).Mul(p[i], new(big.Rat).SetInt64(best)))
	}
	best := means[0]
	for _, v := range means {
		if v.Cmp(best) > 0 {
			best = v
		}
	}
	actions, optimal := []any{}, []any{}
	for j, v := range means {
		actions = append(actions, al.Inputs{"action": int64(j), "expected_payoff": inferenceRat(v)})
		if v.Cmp(best) == 0 {
			optimal = append(optimal, int64(j))
		}
	}
	return inferenceFinish(ctx, al.Inputs{"actions": actions, "optimal_actions": optimal, "best_fixed_expected_payoff": inferenceRat(best), "perfect_expected_payoff": inferenceRat(perfect), "value_of_information": inferenceRat(new(big.Rat).Sub(perfect, best))})
}
func model34Semivariogram(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["points"], 128)
	if e != nil {
		return nil, e
	}
	bounds, e := algebraInts(ctx, in["upper_squared"], 32)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	for j, v := range bounds {
		if v < 0 || j > 0 && bounds[j-1] >= v {
			return nil, al.Reject(al.Invalid)
		}
	}
	rows := make([][]int64, len(raw))
	for j, row := range raw {
		rows[j], e = inferenceRow(ctx, row, "x", "y", "value")
		if e != nil {
			return nil, e
		}
	}
	sums := make([]*big.Int, len(bounds))
	counts := make([]int64, len(bounds))
	for j := range sums {
		sums[j] = new(big.Int)
	}
	var outside int64
	squareDiff := func(a, b int64) *big.Int { d := new(big.Int).Sub(big.NewInt(a), big.NewInt(b)); return d.Mul(d, d) }
	for i, a := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, b := range rows[i+1:] {
			dist := new(big.Int).Add(squareDiff(a[0], b[0]), squareDiff(a[1], b[1]))
			j := sort.Search(len(bounds), func(j int) bool { return dist.Cmp(big.NewInt(bounds[j])) <= 0 })
			if j == len(bounds) {
				outside++
				continue
			}
			counts[j]++
			sums[j].Add(sums[j], squareDiff(a[2], b[2]))
		}
	}
	out := []any{}
	for j, v := range bounds {
		var gamma any
		if counts[j] > 0 {
			gamma = inferenceRatio(sums[j], big.NewInt(2*counts[j]))
		}
		out = append(out, al.Inputs{"upper_squared": v, "pair_count": counts[j], "semivariance": gamma})
	}
	return inferenceFinish(ctx, al.Inputs{"bins": out, "outside_pairs": outside})
}

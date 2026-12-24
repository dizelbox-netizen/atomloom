package std

import (
	"context"
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactResearchWave47(r *al.Registry) error {
	for _, f := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.horvitz_thompson_total_variance_int", Version: "1.0.0", Inputs: al.Ports{"values": al.Array, "joint_weights": al.Array, "scale": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: research47HT},
		{Descriptor: al.Spec{Name: "metrics.gehan_wilcoxon_statistic_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: research47Gehan},
		{Descriptor: al.Spec{Name: "metrics.tukey_one_degree_nonadditivity_int", Version: "1.0.0", Inputs: al.Ports{"table": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: research47Tukey},
		{Descriptor: al.Spec{Name: "probability.markov_occupation_count_pmf_int", Version: "1.0.0", Inputs: al.Ports{"initial_weights": al.Array, "transition_weights": al.Array, "target_state": al.Int, "steps": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: research47Occupation},
	} {
		if e := r.Register(f); e != nil {
			return e
		}
	}
	return nil
}

func research47Ints(ctx context.Context, v any, cap int) ([]int64, error) {
	a, e := inferenceArray(ctx, v, cap)
	if e != nil {
		return nil, e
	}
	out := make([]int64, len(a))
	for i, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, ok := x.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = n
	}
	return out, nil
}
func research47Matrix(ctx context.Context, v any, cap int) ([][]int64, error) {
	a, e := inferenceArray(ctx, v, cap)
	if e != nil {
		return nil, e
	}
	out := make([][]int64, len(a))
	for i, x := range a {
		row, e := research47Ints(ctx, x, cap)
		if e != nil {
			return nil, e
		}
		if i > 0 && len(row) != len(out[0]) {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = row
	}
	return out, nil
}

// Horvitz-Thompson estimator using supplied first- and second-order sample
// inclusion probabilities (diagonal and off-diagonal, respectively).
func research47HT(ctx context.Context, in al.Inputs) (any, error) {
	y, e := research47Ints(ctx, in["values"], 16)
	if e != nil {
		return nil, e
	}
	w, e := research47Matrix(ctx, in["joint_weights"], 16)
	if e != nil {
		return nil, e
	}
	s, ok := in["scale"].(int64)
	n := len(y)
	if len(in) != 3 || !ok || s <= 0 || s > 1_000_000 || len(w) != n || len(w[0]) != n {
		return nil, al.Reject(al.Invalid)
	}
	expanded := make([]*big.Rat, n)
	total := new(big.Rat)
	for i := range y {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if w[i][i] <= 0 || w[i][i] > s {
			return nil, al.Reject(al.Invalid)
		}
		expanded[i] = research45Div(research45R(y[i]), big.NewRat(w[i][i], s))
		total.Add(total, expanded[i])
	}
	variance := new(big.Rat)
	for i := range y {
		for j := range y {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			q := w[i][j]
			a, b := w[i][i], w[j][j]
			if q <= 0 || q > a || q > b || q < a+b-s || q != w[j][i] {
				return nil, al.Reject(al.Invalid)
			}
			// (pi_ij - pi_i*pi_j)/pi_ij, with integer weights on scale s.
			num := q*s - a*b
			den := q * s
			term := research45Mul(big.NewRat(num, den), research45Mul(expanded[i], expanded[j]))
			variance.Add(variance, term)
		}
	}
	return inferenceFinish(ctx, al.Inputs{"sample_count": int64(n), "estimated_total": inferenceRat(total), "estimated_variance": inferenceRat(variance), "variance_nonnegative": variance.Sign() >= 0})
}

type research47Observed struct {
	time  int64
	event bool
}

func research47Observations(ctx context.Context, v any) ([]research47Observed, error) {
	a, e := inferenceArray(ctx, v, 512)
	if e != nil {
		return nil, e
	}
	out := make([]research47Observed, 0, len(a))
	for _, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		t, b := r["time"].(int64)
		event, c := r["event"].(bool)
		if !b || !c || t < 0 {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, research47Observed{t, event})
	}
	return out, nil
}

// Strict-time version: comparable only if one observed event is strictly
// earlier than the other record's observed time.
func research47Gehan(ctx context.Context, in al.Inputs) (any, error) {
	left, e := research47Observations(ctx, in["left"])
	if e != nil {
		return nil, e
	}
	right, e := research47Observations(ctx, in["right"])
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	var earlierLeft, earlierRight, tied, unknown int64
	for _, a := range left {
		for _, b := range right {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			switch {
			case a.time == b.time:
				tied++
			case a.time < b.time && a.event:
				earlierLeft++
			case b.time < a.time && b.event:
				earlierRight++
			default:
				unknown++
			}
		}
	}
	comparable := earlierLeft + earlierRight
	return inferenceFinish(ctx, al.Inputs{"left_count": int64(len(left)), "right_count": int64(len(right)), "left_earlier_event": earlierLeft, "right_earlier_event": earlierRight, "tied_time": tied, "unresolved_order": unknown, "comparable_pairs": comparable, "score_left_earlier": earlierLeft - earlierRight})
}

// One-degree Tukey nonadditivity diagnostic in a balanced rectangular
// table. Row and column effects are centered on the grand mean.
func research47Tukey(ctx context.Context, in al.Inputs) (any, error) {
	x, e := research47Matrix(ctx, in["table"], 32)
	if e != nil {
		return nil, e
	}
	nr, nc := len(x), len(x[0])
	if len(in) != 1 || nr < 3 || nc < 3 {
		return nil, al.Reject(al.Invalid)
	}
	rows, cols := make([]*big.Rat, nr), make([]*big.Rat, nc)
	for i := range rows {
		rows[i] = new(big.Rat)
	}
	for j := range cols {
		cols[j] = new(big.Rat)
	}
	sum := new(big.Rat)
	for i, row := range x {
		for j, v := range row {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			r := research45R(v)
			rows[i].Add(rows[i], r)
			cols[j].Add(cols[j], r)
			sum.Add(sum, r)
		}
	}
	grand := research45Div(sum, research45R(int64(nr*nc)))
	for i := range rows {
		rows[i] = research45Sub(research45Div(rows[i], research45R(int64(nc))), grand)
	}
	for j := range cols {
		cols[j] = research45Sub(research45Div(cols[j], research45R(int64(nr))), grand)
	}
	rss, zss, cross := new(big.Rat), new(big.Rat), new(big.Rat)
	for i, row := range x {
		for j, v := range row {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			residual := research45Sub(research45R(v), research45Add(grand, research45Add(rows[i], cols[j])))
			z := research45Mul(rows[i], cols[j])
			rss.Add(rss, inferenceSquare(residual))
			zss.Add(zss, inferenceSquare(z))
			cross.Add(cross, research45Mul(residual, z))
		}
	}
	if zss.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	nonadd := research45Div(inferenceSquare(cross), zss)
	remain := research45Sub(rss, nonadd)
	df := int64((nr-1)*(nc-1) - 1)
	var f any
	if remain.Sign() > 0 {
		f = inferenceRat(research45Div(research45Mul(nonadd, research45R(df)), remain))
	}
	return inferenceFinish(ctx, al.Inputs{"row_count": int64(nr), "column_count": int64(nc), "additive_residual_ss": inferenceRat(rss), "nonadditivity_ss": inferenceRat(nonadd), "remaining_ss": inferenceRat(remain), "remaining_df": df, "f_statistic": f})
}

func research47WeightProb(ctx context.Context, w []int64) ([]*big.Rat, error) {
	var s int64
	for _, x := range w {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if x < 0 || x > 1_000_000 {
			return nil, al.Reject(al.Invalid)
		}
		s += x
	}
	if s == 0 {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]*big.Rat, len(w))
	for i, x := range w {
		out[i] = big.NewRat(x, s)
	}
	return out, nil
}

// Distribution of the number of visits to one target in X_0,...,X_steps,
// including initial occupancy. Rows and initial weights normalize separately.
func research47Occupation(ctx context.Context, in al.Inputs) (any, error) {
	w, e := research47Ints(ctx, in["initial_weights"], 8)
	if e != nil {
		return nil, e
	}
	tr, e := research47Matrix(ctx, in["transition_weights"], 8)
	if e != nil {
		return nil, e
	}
	target, a := in["target_state"].(int64)
	steps, b := in["steps"].(int64)
	n := len(w)
	if len(in) != 4 || !a || !b || target < 0 || target >= int64(n) || steps < 0 || steps > 24 || len(tr) != n || len(tr[0]) != n {
		return nil, al.Reject(al.Invalid)
	}
	initial, e := research47WeightProb(ctx, w)
	if e != nil {
		return nil, e
	}
	probs := make([][]*big.Rat, n)
	for i, row := range tr {
		probs[i], e = research47WeightProb(ctx, row)
		if e != nil {
			return nil, e
		}
	}
	alloc := func() [][]*big.Rat {
		p := make([][]*big.Rat, n)
		for i := range p {
			p[i] = make([]*big.Rat, int(steps)+2)
			for j := range p[i] {
				p[i][j] = new(big.Rat)
			}
		}
		return p
	}
	cur := alloc()
	for i, v := range initial {
		count := 0
		if int64(i) == target {
			count = 1
		}
		cur[i][count].Set(v)
	}
	for t := 0; t < int(steps); t++ {
		next := alloc()
		for i := 0; i < n; i++ {
			for c := 0; c <= t+1; c++ {
				for j := 0; j < n; j++ {
					if ctx.Err() != nil {
						return nil, al.Reject(al.Canceled)
					}
					if cur[i][c].Sign() == 0 || probs[i][j].Sign() == 0 {
						continue
					}
					k := c
					if int64(j) == target {
						k++
					}
					next[j][k].Add(next[j][k], research45Mul(cur[i][c], probs[i][j]))
				}
			}
		}
		cur = next
	}
	dist := make([]any, int(steps)+2)
	mean := new(big.Rat)
	for c := range dist {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := new(big.Rat)
		for i := 0; i < n; i++ {
			p.Add(p, cur[i][c])
		}
		dist[c] = al.Inputs{"count": int64(c), "probability": inferenceRat(p)}
		mean.Add(mean, research45Mul(research45R(int64(c)), p))
	}
	return inferenceFinish(ctx, al.Inputs{"state_count": int64(n), "target_state": target, "transitions": steps, "observed_positions": steps + 1, "distribution": dist, "expected_count": inferenceRat(mean)})
}

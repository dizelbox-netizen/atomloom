package std

import (
	"context"
	"math/big"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactCorrelationDecisions(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.pearson_permutation_exact_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: corr19Permutation},
		{Descriptor: al.Spec{Name: "metrics.partial_pearson_squared_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: corr19Partial},
		{Descriptor: al.Spec{Name: "metrics.leave_one_out_linear_prediction_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: corr19LOO},
		{Descriptor: al.Spec{Name: "metrics.kendall_concordance_int", Version: "1.0.0", Inputs: al.Ports{"ratings": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: corr19Kendall},
		{Descriptor: al.Spec{Name: "optimization.minimum_cost_sequence_labeling_int", Version: "1.0.0", Inputs: al.Ports{"emission_costs": al.Array, "transition_costs": al.Array, "initial_costs": al.Array, "terminal_costs": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: corr19Labeling},
		{Descriptor: al.Spec{Name: "optimization.minimax_regret_choice_int", Version: "1.0.0", Inputs: al.Ports{"costs": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: corr19Regret},
	} {
		if err := r.Register(spec); err != nil {
			return err
		}
	}
	return nil
}
func corr19Centered(n int64, sx, sy, sxy *big.Int) *big.Int {
	return new(big.Int).Sub(new(big.Int).Mul(big.NewInt(n), sxy), new(big.Int).Mul(sx, sy))
}

type corr19Moments struct {
	n     int64
	sum   []*big.Int
	cross [][]*big.Int
}

func corr19New(k int) *corr19Moments {
	m := &corr19Moments{sum: make([]*big.Int, k), cross: make([][]*big.Int, k)}
	for i := range m.sum {
		m.sum[i] = new(big.Int)
		m.cross[i] = make([]*big.Int, k)
		for j := range m.cross[i] {
			m.cross[i][j] = new(big.Int)
		}
	}
	return m
}
func (m *corr19Moments) update(row []int64, sign int64) {
	m.n += sign
	s := big.NewInt(sign)
	for i, x := range row {
		m.sum[i].Add(m.sum[i], new(big.Int).Mul(big.NewInt(x), s))
		for j, y := range row {
			m.cross[i][j].Add(m.cross[i][j], new(big.Int).Mul(new(big.Int).Mul(big.NewInt(x), big.NewInt(y)), s))
		}
	}
}
func (m *corr19Moments) center(i, j int) *big.Int {
	return corr19Centered(m.n, m.sum[i], m.sum[j], m.cross[i][j])
}
func corr19Pairs(ctx context.Context, in al.Inputs, keys []string, cap, min int) ([][]int64, *corr19Moments, error) {
	rows, e := inferenceArray(ctx, in["rows"], cap)
	if e != nil {
		return nil, nil, e
	}
	if len(in) != 1 || len(rows) < min {
		return nil, nil, al.Reject(al.Invalid)
	}
	m := corr19New(len(keys))
	out := make([][]int64, len(rows))
	for i, r := range rows {
		v, e := inferenceRow(ctx, r, keys...)
		if e != nil {
			return nil, nil, e
		}
		out[i] = v
		m.update(v, 1)
	}
	return out, m, nil
}
func corr19Permutation(ctx context.Context, in al.Inputs) (any, error) {
	rows, m, e := corr19Pairs(ctx, in, []string{"x", "y"}, 8, 2)
	if e != nil {
		return nil, e
	}
	xx, yy, xy := m.center(0, 0), m.center(1, 1), m.center(0, 1)
	if xx.Sign() == 0 || yy.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	n := len(rows)
	direction := int64(xy.Sign())
	squared := inferenceRatio(new(big.Int).Mul(xy, xy), new(big.Int).Mul(xx, yy))
	obs := new(big.Int).Abs(xy)
	var tail, total int64
	used := make([]bool, n)
	x, y := make([]*big.Int, n), make([]*big.Int, n)
	for i, r := range rows {
		x[i] = big.NewInt(r[0])
		y[i] = big.NewInt(r[1])
	}
	fixed := new(big.Int).Mul(m.sum[0], m.sum[1])
	bn := big.NewInt(int64(n))
	var visit func(int, *big.Int) error
	visit = func(i int, sum *big.Int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if i == n {
			total++
			v := new(big.Int).Sub(new(big.Int).Mul(bn, sum), fixed)
			if v.Abs(v).Cmp(obs) >= 0 {
				tail++
			}
			return nil
		}
		for j := 0; j < n; j++ {
			if used[j] {
				continue
			}
			used[j] = true
			e := visit(i+1, new(big.Int).Add(sum, new(big.Int).Mul(x[i], y[j])))
			used[j] = false
			if e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(0, new(big.Int)); e != nil {
		return nil, e
	}
	return inferenceFinish(ctx, al.Inputs{"direction": direction, "r_squared": squared, "extreme_permutations": tail, "permutations": total, "p_value": inferenceRat(big.NewRat(tail, total))})
}
func corr19Partial(ctx context.Context, in al.Inputs) (any, error) {
	_, m, e := corr19Pairs(ctx, in, []string{"x", "y", "control"}, 1024, 3)
	if e != nil {
		return nil, e
	}
	xx, yy, zz, xy, xz, yz := m.center(0, 0), m.center(1, 1), m.center(2, 2), m.center(0, 1), m.center(0, 2), m.center(1, 2)
	if zz.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	vx := new(big.Int).Sub(new(big.Int).Mul(xx, zz), new(big.Int).Mul(xz, xz))
	vy := new(big.Int).Sub(new(big.Int).Mul(yy, zz), new(big.Int).Mul(yz, yz))
	if vx.Sign() <= 0 || vy.Sign() <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	cov := new(big.Int).Sub(new(big.Int).Mul(xy, zz), new(big.Int).Mul(xz, yz))
	return inferenceFinish(ctx, al.Inputs{"direction": int64(cov.Sign()), "partial_r_squared": inferenceRatio(new(big.Int).Mul(cov, cov), new(big.Int).Mul(vx, vy))})
}
func corr19LOO(ctx context.Context, in al.Inputs) (any, error) {
	rows, m, e := corr19Pairs(ctx, in, []string{"x", "y"}, 1024, 3)
	if e != nil {
		return nil, e
	}
	sumSquared := new(big.Rat)
	var valid int64
	out := make([]any, len(rows))
	for i, row := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m.update(row, -1)
		xx, xy := m.center(0, 0), m.center(0, 1)
		receipt := al.Inputs{"omitted_ordinal": int64(i), "prediction": nil, "residual": nil, "squared_error": nil}
		if xx.Sign() > 0 {
			beta := new(big.Rat).SetFrac(xy, xx)
			// predicted = mean(y) + beta*(omitted x - mean(x)).
			mx := new(big.Rat).SetFrac(m.sum[0], big.NewInt(m.n))
			my := new(big.Rat).SetFrac(m.sum[1], big.NewInt(m.n))
			pred := new(big.Rat).Add(my, new(big.Rat).Mul(beta, new(big.Rat).Sub(new(big.Rat).SetInt64(row[0]), mx)))
			residual := new(big.Rat).Sub(new(big.Rat).SetInt64(row[1]), pred)
			sq := new(big.Rat).Mul(residual, residual)
			receipt["prediction"], receipt["residual"], receipt["squared_error"] = inferenceRat(pred), inferenceRat(residual), inferenceRat(sq)
			sumSquared.Add(sumSquared, sq)
			valid++
		}
		out[i] = receipt
		m.update(row, 1)
	}
	var mse any
	if valid > 0 {
		mse = inferenceRat(sumSquared.Quo(sumSquared, big.NewRat(valid, 1)))
	}
	return inferenceFinish(ctx, al.Inputs{"valid_predictions": valid, "mean_squared_error": mse, "rows": out})
}
func corr19Kendall(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["ratings"], 64)
	if e != nil {
		return nil, e
	}
	m, n := len(a), len(a[0])
	if len(in) != 1 || m < 2 || n < 2 {
		return nil, al.Reject(al.Invalid)
	}
	doubled := make([]int64, n)
	var ties int64
	for _, row := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		idx := make([]int, n)
		for i := range idx {
			idx[i] = i
		}
		sort.SliceStable(idx, func(i, j int) bool { return row[idx[i]] < row[idx[j]] })
		for i := 0; i < n; {
			j := i + 1
			for j < n && row[idx[j]] == row[idx[i]] {
				j++
			}
			for k := i; k < j; k++ {
				doubled[idx[k]] += int64(i + 1 + j)
			}
			t := int64(j - i)
			ties += t*t*t - t
			i = j
		}
	}
	mm, nn := int64(m), int64(n)
	mean := mm * (nn + 1)
	var squares int64
	for _, r := range doubled {
		d := r - mean
		squares += d * d
	}
	denom := mm*mm*(nn*nn*nn-nn) - mm*ties
	var w any
	if denom > 0 {
		w = inferenceRat(big.NewRat(3*squares, denom))
	}
	return inferenceFinish(ctx, al.Inputs{"rater_count": mm, "item_count": nn, "concordance": w})
}
func corr19Labeling(ctx context.Context, in al.Inputs) (any, error) {
	em, e := algebraMatrix(ctx, in["emission_costs"], 64)
	if e != nil {
		return nil, e
	}
	tr, e := algebraMatrix(ctx, in["transition_costs"], 8)
	if e != nil {
		return nil, e
	}
	ini, e := algebraInts(ctx, in["initial_costs"], 8)
	if e != nil {
		return nil, e
	}
	term, e := algebraInts(ctx, in["terminal_costs"], 8)
	if e != nil {
		return nil, e
	}
	n, k := len(em), len(em[0])
	if len(in) != 4 || k > 8 || len(tr) != k || len(tr[0]) != k || len(ini) != k || len(term) != k {
		return nil, al.Reject(al.Invalid)
	}
	dp := make([]*big.Int, k)
	choices := make([][]int, n)
	for j := range dp {
		dp[j] = new(big.Int).Add(big.NewInt(em[n-1][j]), big.NewInt(term[j]))
	}
	for i := n - 2; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := make([]*big.Int, k)
		choices[i] = make([]int, k)
		for a := 0; a < k; a++ {
			for b := 0; b < k; b++ {
				v := new(big.Int).Add(big.NewInt(tr[a][b]), dp[b])
				if next[a] == nil || v.Cmp(next[a]) < 0 {
					next[a] = v
					choices[i][a] = b
				}
			}
			next[a].Add(next[a], big.NewInt(em[i][a]))
		}
		dp = next
	}
	var best *big.Int
	state := 0
	for j, v := range dp {
		z := new(big.Int).Add(v, big.NewInt(ini[j]))
		if best == nil || z.Cmp(best) < 0 {
			best = z
			state = j
		}
	}
	out := make([]any, n)
	for i := range out {
		out[i] = int64(state)
		if i < n-1 {
			state = choices[i][state]
		}
	}
	return inferenceFinish(ctx, al.Inputs{"cost": best.String(), "states": out})
}
func corr19Regret(ctx context.Context, in al.Inputs) (any, error) {
	costs, e := algebraMatrix(ctx, in["costs"], 64)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	n := len(costs[0])
	if n > 32 {
		return nil, al.Reject(al.Limit)
	}
	regret := make([]*big.Int, n)
	worst := make([]int64, n)
	for i, row := range costs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		minimum := row[0]
		for _, v := range row[1:] {
			minimum = min(minimum, v)
		}
		for j, v := range row {
			r := new(big.Int).Sub(big.NewInt(v), big.NewInt(minimum))
			if regret[j] == nil || r.Cmp(regret[j]) > 0 {
				regret[j] = r
				worst[j] = int64(i)
			}
		}
	}
	best := 0
	out := make([]any, n)
	for j, v := range regret {
		if v.Cmp(regret[best]) < 0 {
			best = j
		}
		out[j] = al.Inputs{"action": int64(j), "max_regret": v.String(), "worst_scenario": worst[j]}
	}
	return inferenceFinish(ctx, al.Inputs{"action": int64(best), "max_regret": regret[best].String(), "actions": out})
}

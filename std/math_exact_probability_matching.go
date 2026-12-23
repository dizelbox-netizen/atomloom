package std

import (
	"context"
	"math/big"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactProbabilityMatching(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "probability.multinomial_count_probability_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: match20Multinomial},
		{Descriptor: al.Spec{Name: "probability.beta_binomial_pmf_int", Version: "1.0.0", Inputs: al.Ports{"alpha": al.Int, "beta": al.Int, "trials": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: match20BetaBinomial},
		{Descriptor: al.Spec{Name: "probability.markov_expected_first_hit_int", Version: "1.0.0", Inputs: al.Ports{"transition_weights": al.Array, "targets": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: match20ExpectedHit},
		{Descriptor: al.Spec{Name: "probability.markov_stationary_irreducible_int", Version: "1.0.0", Inputs: al.Ports{"transition_weights": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: match20Stationary},
		{Descriptor: al.Spec{Name: "optimization.maximum_bipartite_matching_int", Version: "1.0.0", Inputs: al.Ports{"left_count": al.Int, "right_count": al.Int, "edges": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: match20Bipartite},
		{Descriptor: al.Spec{Name: "optimization.minimum_weight_dominating_path_int", Version: "1.0.0", Inputs: al.Ports{"weights": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: match20Dominating},
	} {
		if err := r.Register(spec); err != nil {
			return err
		}
	}
	return nil
}
func match20Multinomial(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["rows"], 16)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	var count int64
	totalWeight := new(big.Int)
	num := big.NewInt(1)
	for _, row := range rows {
		v, e := inferenceRow(ctx, row, "weight", "count")
		if e != nil {
			return nil, e
		}
		w, c := v[0], v[1]
		if w < 0 || c < 0 {
			return nil, al.Reject(al.Invalid)
		}
		if c > 128-count {
			return nil, al.Reject(al.Limit)
		}
		count += c
		totalWeight.Add(totalWeight, big.NewInt(w))
		num.Mul(num, new(big.Int).Binomial(count, c))
		num.Mul(num, new(big.Int).Exp(big.NewInt(w), big.NewInt(c), nil))
	}
	if totalWeight.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	den := new(big.Int).Exp(totalWeight, big.NewInt(count), nil)
	return inferenceFinish(ctx, al.Inputs{"count": count, "probability": inferenceRatio(num, den)})
}
func match20Rising(a *big.Int, n int64) []*big.Int {
	out := make([]*big.Int, n+1)
	out[0] = big.NewInt(1)
	for i := int64(1); i <= n; i++ {
		out[i] = new(big.Int).Mul(out[i-1], new(big.Int).Add(a, big.NewInt(i-1)))
	}
	return out
}
func match20BetaBinomial(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, aok := in["alpha"].(int64)
	b, bok := in["beta"].(int64)
	n, nok := in["trials"].(int64)
	if len(in) != 3 || !aok || !bok || !nok || a < 1 || b < 1 || n < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if n > 128 {
		return nil, al.Reject(al.Limit)
	}
	pa, pb := match20Rising(big.NewInt(a), n), match20Rising(big.NewInt(b), n)
	den := match20Rising(new(big.Int).Add(big.NewInt(a), big.NewInt(b)), n)[n]
	out := make([]any, n+1)
	for k := int64(0); k <= n; k++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		num := new(big.Int).Mul(new(big.Int).Binomial(n, k), pa[k])
		num.Mul(num, pb[n-k])
		out[k] = al.Inputs{"successes": k, "probability": inferenceRatio(num, den)}
	}
	return inferenceFinish(ctx, out)
}
func match20Chain(ctx context.Context, raw any) ([][]*big.Rat, error) {
	m, e := algebraMatrix(ctx, raw, 8)
	if e != nil {
		return nil, e
	}
	if len(m) != len(m[0]) {
		return nil, al.Reject(al.Invalid)
	}
	out := make([][]*big.Rat, len(m))
	for i, row := range m {
		out[i], e = prob15Normalize(ctx, row)
		if e != nil {
			return nil, e
		}
	}
	return out, nil
}

// Reverse reachability closure through allowed predecessor states; initial seeds kept.
func match20Reverse(m [][]*big.Rat, seeds, blocked []bool) []bool {
	reach := append([]bool(nil), seeds...)
	for changed := true; changed; {
		changed = false
		for i, row := range m {
			if reach[i] || blocked != nil && blocked[i] {
				continue
			}
			for j, w := range row {
				if reach[j] && w.Sign() > 0 {
					reach[i] = true
					changed = true
					break
				}
			}
		}
	}
	return reach
}
func match20ExpectedHit(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	m, e := match20Chain(ctx, in["transition_weights"])
	if e != nil {
		return nil, e
	}
	n := len(m)
	raw, e := algebraInts(ctx, in["targets"], n)
	if e != nil {
		return nil, e
	}
	targets := make([]bool, n)
	for _, v := range raw {
		if v < 0 || v >= int64(n) {
			return nil, al.Reject(al.Invalid)
		}
		if targets[v] {
			return nil, al.Reject(al.Conflict)
		}
		targets[v] = true
	}
	reach := match20Reverse(m, targets, nil)
	bad := make([]bool, n)
	for i, v := range reach {
		bad[i] = !v
	}
	// Any path to a non-target state from which no target is reachable has
	// positive probability of never hitting; do not traverse through targets.
	bad = match20Reverse(m, bad, targets)
	good := []int{}
	out := make([]any, n)
	for i := 0; i < n; i++ {
		if targets[i] {
			out[i] = al.Inputs{"state": int64(i), "expected_steps": inferenceRat(big.NewRat(0, 1))}
		} else if bad[i] {
			out[i] = al.Inputs{"state": int64(i), "expected_steps": nil}
		} else {
			good = append(good, i)
		}
	}
	k := len(good)
	if k > 0 {
		matrix := make([][]*big.Rat, k)
		for i, u := range good {
			matrix[i] = make([]*big.Rat, k+1)
			for j, v := range good {
				matrix[i][j] = new(big.Rat).Neg(m[u][v])
				if i == j {
					matrix[i][j].Add(matrix[i][j], big.NewRat(1, 1))
				}
			}
			matrix[i][k] = big.NewRat(1, 1)
		}
		piv, _, e := algebraReduce(ctx, matrix, k)
		if e != nil {
			return nil, e
		}
		if len(piv) != k {
			return nil, al.Reject(al.Failed)
		}
		for i, u := range good {
			if matrix[i][k].Sign() < 0 {
				return nil, al.Reject(al.Failed)
			}
			out[u] = al.Inputs{"state": int64(u), "expected_steps": inferenceRat(matrix[i][k])}
		}
	}
	return inferenceFinish(ctx, out)
}
func match20Stationary(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	m, e := match20Chain(ctx, in["transition_weights"])
	if e != nil {
		return nil, e
	}
	n := len(m)
	for i := 0; i < n; i++ {
		seed := make([]bool, n)
		seed[i] = true
		for _, v := range match20Reverse(m, seed, nil) {
			if !v {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	matrix := make([][]*big.Rat, n)
	for i := 0; i < n; i++ {
		matrix[i] = make([]*big.Rat, n+1)
		for j := 0; j < n; j++ {
			if i == n-1 {
				matrix[i][j] = big.NewRat(1, 1)
			} else {
				matrix[i][j] = new(big.Rat).Set(m[j][i])
				if i == j {
					matrix[i][j].Sub(matrix[i][j], big.NewRat(1, 1))
				}
			}
		}
		matrix[i][n] = new(big.Rat)
		if i == n-1 {
			matrix[i][n].SetInt64(1)
		}
	}
	piv, _, e := algebraReduce(ctx, matrix, n)
	if e != nil {
		return nil, e
	}
	if len(piv) != n {
		return nil, al.Reject(al.Failed)
	}
	out := make([]any, n)
	for i, row := range matrix {
		if row[n].Sign() <= 0 {
			return nil, al.Reject(al.Failed)
		}
		out[i] = al.Inputs{"state": int64(i), "probability": inferenceRat(row[n])}
	}
	return inferenceFinish(ctx, out)
}
func match20Bipartite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	l, lok := in["left_count"].(int64)
	r, rok := in["right_count"].(int64)
	edges, eok := in["edges"].([]any)
	if len(in) != 3 || !lok || !rok || !eok || l < 1 || r < 1 {
		return nil, al.Reject(al.Invalid)
	}
	if l > 128 || r > 128 || len(edges) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	adj := make([][]int, l)
	present := make([][]bool, l)
	for i := range present {
		present[i] = make([]bool, r)
	}
	for _, edge := range edges {
		v, e := inferenceRow(ctx, edge, "left", "right")
		if e != nil {
			return nil, e
		}
		a, b := v[0], v[1]
		if a < 0 || a >= l || b < 0 || b >= r {
			return nil, al.Reject(al.Invalid)
		}
		if present[a][b] {
			return nil, al.Reject(al.Conflict)
		}
		present[a][b] = true
		adj[a] = append(adj[a], int(b))
	}
	for _, row := range adj {
		sort.Ints(row)
	}
	mate := make([]int, r)
	for i := range mate {
		mate[i] = -1
	}
	var augment func(int, []bool) (bool, error)
	augment = func(a int, seen []bool) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		for _, b := range adj[a] {
			if seen[b] {
				continue
			}
			seen[b] = true
			if mate[b] < 0 {
				mate[b] = a
				return true, nil
			}
			found, e := augment(mate[b], seen)
			if e != nil {
				return false, e
			}
			if found {
				mate[b] = a
				return true, nil
			}
		}
		return false, nil
	}
	for a := range adj {
		if _, e := augment(a, make([]bool, r)); e != nil {
			return nil, e
		}
	}
	leftMate := make([]int, l)
	for i := range leftMate {
		leftMate[i] = -1
	}
	for b, a := range mate {
		if a >= 0 {
			leftMate[a] = b
		}
	}
	out := []any{}
	for a, b := range leftMate {
		if b >= 0 {
			out = append(out, al.Inputs{"left": int64(a), "right": int64(b)})
		}
	}
	return inferenceFinish(ctx, al.Inputs{"cardinality": int64(len(out)), "pairs": out})
}
func match20Dominating(ctx context.Context, in al.Inputs) (any, error) {
	w, e := algebraInts(ctx, in["weights"], 4096)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	for _, v := range w {
		if v < 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	n := len(w)
	dp := make([][4]*big.Int, n+1)
	choice := make([][4]int, n)
	// State bits encode membership of previous two vertices; after last,
	// vertex n-1 is dominated iff at least one of these bits is 1.
	for state := 1; state < 4; state++ {
		dp[n][state] = new(big.Int)
	}
	for i := n - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for state := 0; state < 4; state++ {
			for take := 0; take <= 1; take++ {
				if i > 0 && state == 0 && take == 0 {
					continue
				}
				next := ((state & 1) << 1) | take
				if dp[i+1][next] == nil {
					continue
				}
				cost := new(big.Int).Set(dp[i+1][next])
				if take == 1 {
					cost.Add(cost, big.NewInt(w[i]))
				}
				if dp[i][state] == nil || cost.Cmp(dp[i][state]) < 0 {
					dp[i][state] = cost
					choice[i][state] = take
				}
			}
		}
	}
	state := 0
	out := []any{}
	for i := 0; i < n; i++ {
		take := choice[i][state]
		if take == 1 {
			out = append(out, int64(i))
		}
		state = ((state & 1) << 1) | take
	}
	return inferenceFinish(ctx, al.Inputs{"weight": dp[0][0].String(), "ordinals": out})
}

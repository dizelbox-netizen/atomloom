package std

import (
	"context"
	"math/big"
	"math/bits"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactExperimentOptimization(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.factorial_two_level_effects_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: exp17Factorial},
		{Descriptor: al.Spec{Name: "metrics.blocked_treatment_effect_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: exp17Blocked},
		{Descriptor: al.Spec{Name: "metrics.jackknife_ratio_of_sums_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: exp17Jackknife},
		{Descriptor: al.Spec{Name: "metrics.grouped_residual_decomposition_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: exp17Residual},
		{Descriptor: al.Spec{Name: "optimization.minimum_cost_transport_int", Version: "1.0.0", Inputs: al.Ports{"supply": al.Array, "demand": al.Array, "costs": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: exp17Transport},
		{Descriptor: al.Spec{Name: "optimization.minimum_identical_machine_makespan_int", Version: "1.0.0", Inputs: al.Ports{"durations": al.Array, "machines": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: exp17Machines},
	} {
		if err := r.Register(spec); err != nil {
			return err
		}
	}
	return nil
}
func exp17Factorial(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["rows"], 256)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	var counts []int
	var sums []*big.Int
	var factors int
	grand := new(big.Int)
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		y, yok := row["response"].(int64)
		if !ok || len(row) != 2 || !yok {
			return nil, al.Reject(al.Invalid)
		}
		levels, e := algebraInts(ctx, row["levels"], 6)
		if e != nil {
			return nil, e
		}
		if counts == nil {
			factors = len(levels)
			counts = make([]int, 1<<factors)
			sums = make([]*big.Int, len(counts))
			for i := range sums {
				sums[i] = new(big.Int)
			}
		}
		if len(levels) != factors {
			return nil, al.Reject(al.Invalid)
		}
		mask := 0
		for i, x := range levels {
			if x == 1 {
				mask |= 1 << i
			} else if x != -1 {
				return nil, al.Reject(al.Invalid)
			}
		}
		counts[mask]++
		sums[mask].Add(sums[mask], big.NewInt(y))
		grand.Add(grand, big.NewInt(y))
	}
	if counts[0] == 0 {
		return nil, al.Reject(al.Invalid)
	}
	for _, n := range counts {
		if n != counts[0] {
			return nil, al.Reject(al.Invalid)
		}
	}
	n := big.NewInt(int64(len(rows)))
	effects := make([]any, 0, len(counts)-1)
	for term := 1; term < len(counts); term++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		contrast := new(big.Int)
		for cell, s := range sums {
			// Negative sign for every selected factor at its -1 level.
			if bits.OnesCount(uint(term&^cell))%2 == 0 {
				contrast.Add(contrast, s)
			} else {
				contrast.Sub(contrast, s)
			}
		}
		indices := []any{}
		for i := 0; i < factors; i++ {
			if term&(1<<i) != 0 {
				indices = append(indices, int64(i))
			}
		}
		effects = append(effects, al.Inputs{"factors": indices, "effect": inferenceRatio(contrast.Lsh(contrast, 1), n)})
	}
	return inferenceFinish(ctx, al.Inputs{"factor_count": int64(factors), "replicates_per_cell": int64(counts[0]), "grand_mean": inferenceRatio(grand, n), "effects": effects})
}

type exp17Block struct {
	count [2]int64
	sum   [2]*big.Int
}

func exp17Blocked(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["rows"], 1024)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	groups := map[int64]*exp17Block{}
	for _, row := range rows {
		v, e := inferenceRow(ctx, row, "block", "treatment", "response")
		if e != nil {
			return nil, e
		}
		key, t, y := v[0], v[1], v[2]
		if t != 0 && t != 1 {
			return nil, al.Reject(al.Invalid)
		}
		g := groups[key]
		if g == nil {
			g = &exp17Block{sum: [2]*big.Int{new(big.Int), new(big.Int)}}
			groups[key] = g
		}
		g.count[t]++
		g.sum[t].Add(g.sum[t], big.NewInt(y))
	}
	keys := make([]int64, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	total := new(big.Rat)
	out := make([]any, 0, len(keys))
	for _, key := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		g := groups[key]
		if g.count[0] == 0 || g.count[1] == 0 {
			return nil, al.Reject(al.Invalid)
		}
		a := new(big.Rat).SetFrac(g.sum[0], big.NewInt(g.count[0]))
		b := new(big.Rat).SetFrac(g.sum[1], big.NewInt(g.count[1]))
		effect := new(big.Rat).Sub(b, a)
		total.Add(total, effect)
		out = append(out, al.Inputs{"block": key, "control_count": g.count[0], "treatment_count": g.count[1], "control_mean": inferenceRat(a), "treatment_mean": inferenceRat(b), "effect": inferenceRat(effect)})
	}
	return inferenceFinish(ctx, al.Inputs{"effect": inferenceRat(total.Quo(total, big.NewRat(int64(len(keys)), 1))), "blocks": out})
}
func exp17Jackknife(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["rows"], 128)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(rows) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	values := make([][2]int64, len(rows))
	totalN, totalD := new(big.Int), new(big.Int)
	for i, row := range rows {
		v, e := inferenceRow(ctx, row, "numerator", "denominator")
		if e != nil {
			return nil, e
		}
		if v[1] <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		values[i] = [2]int64{v[0], v[1]}
		totalN.Add(totalN, big.NewInt(v[0]))
		totalD.Add(totalD, big.NewInt(v[1]))
	}
	estimate := new(big.Rat).SetFrac(totalN, totalD)
	replicates := make([]*big.Rat, len(rows))
	avg := new(big.Rat)
	for i, v := range values {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		replicates[i] = new(big.Rat).SetFrac(new(big.Int).Sub(totalN, big.NewInt(v[0])), new(big.Int).Sub(totalD, big.NewInt(v[1])))
		avg.Add(avg, replicates[i])
	}
	n := int64(len(rows))
	avg.Quo(avg, big.NewRat(n, 1))
	bias := new(big.Rat).Mul(new(big.Rat).Sub(avg, estimate), big.NewRat(n-1, 1))
	variance := new(big.Rat)
	out := make([]any, len(rows))
	for i, v := range replicates {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		delta := new(big.Rat).Sub(v, avg)
		variance.Add(variance, delta.Mul(delta, delta))
		out[i] = al.Inputs{"omitted_ordinal": int64(i), "estimate": inferenceRat(v)}
	}
	return inferenceFinish(ctx, al.Inputs{"estimate": inferenceRat(estimate), "replicate_mean": inferenceRat(avg), "bias_estimate": inferenceRat(bias), "variance_estimate": inferenceRat(variance.Mul(variance, big.NewRat(n-1, n))), "replicates": out})
}

type exp17ResidualGroup struct {
	count        int64
	sum, squares *big.Int
}

func exp17Residual(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["rows"], 1024)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	groups := map[int64]*exp17ResidualGroup{}
	sum, squares := new(big.Int), new(big.Int)
	for _, row := range rows {
		v, e := inferenceRow(ctx, row, "group", "actual", "predicted")
		if e != nil {
			return nil, e
		}
		x := new(big.Int).Sub(big.NewInt(v[2]), big.NewInt(v[1]))
		sq := new(big.Int).Mul(x, x)
		g := groups[v[0]]
		if g == nil {
			g = &exp17ResidualGroup{sum: new(big.Int), squares: new(big.Int)}
			groups[v[0]] = g
		}
		g.count++
		g.sum.Add(g.sum, x)
		g.squares.Add(g.squares, sq)
		sum.Add(sum, x)
		squares.Add(squares, sq)
	}
	keys := make([]int64, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	n := int64(len(rows))
	mean := new(big.Rat).SetFrac(sum, big.NewInt(n))
	mse := new(big.Rat).SetFrac(squares, big.NewInt(n))
	within, between := new(big.Rat), new(big.Rat)
	out := make([]any, 0, len(keys))
	for _, k := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		g := groups[k]
		mu := new(big.Rat).SetFrac(g.sum, big.NewInt(g.count))
		ms := new(big.Rat).SetFrac(g.squares, big.NewInt(g.count))
		variance := new(big.Rat).Sub(ms, new(big.Rat).Mul(mu, mu))
		weight := big.NewRat(g.count, n)
		within.Add(within, new(big.Rat).Mul(weight, variance))
		delta := new(big.Rat).Sub(mu, mean)
		between.Add(between, new(big.Rat).Mul(weight, delta.Mul(delta, delta)))
		out = append(out, al.Inputs{"group": k, "count": g.count, "mean_residual": inferenceRat(mu), "variance": inferenceRat(variance), "mean_squared_error": inferenceRat(ms)})
	}
	return inferenceFinish(ctx, al.Inputs{"mean_residual": inferenceRat(mean), "mean_squared_error": inferenceRat(mse), "within_variance": inferenceRat(within), "between_variance": inferenceRat(between), "squared_bias": inferenceRat(new(big.Rat).Mul(mean, mean)), "groups": out})
}
func exp17Transport(ctx context.Context, in al.Inputs) (any, error) {
	supply, e := algebraInts(ctx, in["supply"], 8)
	if e != nil {
		return nil, e
	}
	demand, e := algebraInts(ctx, in["demand"], 8)
	if e != nil {
		return nil, e
	}
	costs, e := algebraMatrix(ctx, in["costs"], 8)
	if e != nil {
		return nil, e
	}
	n, m := len(supply), len(demand)
	if len(in) != 3 || len(costs) != n || len(costs[0]) != m {
		return nil, al.Reject(al.Invalid)
	}
	var s, d int64
	for _, v := range supply {
		if v < 0 {
			return nil, al.Reject(al.Invalid)
		}
		if v > 256-s {
			return nil, al.Reject(al.Limit)
		}
		s += v
	}
	for _, v := range demand {
		if v < 0 {
			return nil, al.Reject(al.Invalid)
		}
		if v > 256-d {
			return nil, al.Reject(al.Limit)
		}
		d += v
	}
	if s != d {
		return nil, al.Reject(al.Invalid)
	}
	nodes := n + m + 2
	source, sink := 0, nodes-1
	cap := make([][]int64, nodes)
	cost := make([][]*big.Int, nodes)
	for i := range cap {
		cap[i] = make([]int64, nodes)
		cost[i] = make([]*big.Int, nodes)
	}
	edge := func(u, v int, c int64, w int64) {
		cap[u][v] = c
		cost[u][v] = big.NewInt(w)
		cost[v][u] = new(big.Int).Neg(cost[u][v])
	}
	for i, v := range supply {
		edge(source, 1+i, v, 0)
	}
	for j, v := range demand {
		edge(1+n+j, sink, v, 0)
	}
	for i := 0; i < n; i++ {
		for j := 0; j < m; j++ {
			edge(1+i, 1+n+j, s, costs[i][j])
		}
	}
	// Successive shortest augmenting paths; Bellman-Ford accounts for reverse negative costs.
	var sent int64
	for sent < s {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		dist := make([]*big.Int, nodes)
		prev := make([]int, nodes)
		for i := range prev {
			prev[i] = -1
		}
		dist[source] = new(big.Int)
		for j := 0; j < nodes-1; j++ {
			changed := false
			for u := 0; u < nodes; u++ {
				if dist[u] == nil {
					continue
				}
				for v := 0; v < nodes; v++ {
					if cap[u][v] <= 0 {
						continue
					}
					next := new(big.Int).Add(dist[u], cost[u][v])
					if dist[v] == nil || next.Cmp(dist[v]) < 0 {
						dist[v] = next
						prev[v] = u
						changed = true
					}
				}
			}
			if !changed {
				break
			}
		}
		if dist[sink] == nil {
			return nil, al.Reject(al.Failed)
		}
		amount := s - sent
		length := 0
		for v := sink; v != source; v = prev[v] {
			if prev[v] < 0 || length >= nodes {
				return nil, al.Reject(al.Failed)
			}
			length++
			amount = min(amount, cap[prev[v]][v])
		}
		if amount <= 0 {
			return nil, al.Reject(al.Failed)
		}
		for v := sink; v != source; v = prev[v] {
			u := prev[v]
			cap[u][v] -= amount
			cap[v][u] += amount
		}
		sent += amount
	}
	total := new(big.Int)
	flows := make([]any, n)
	for i := 0; i < n; i++ {
		row := make([]any, m)
		for j := 0; j < m; j++ {
			x := cap[1+n+j][1+i]
			row[j] = x
			total.Add(total, new(big.Int).Mul(big.NewInt(x), big.NewInt(costs[i][j])))
		}
		flows[i] = row
	}
	return inferenceFinish(ctx, al.Inputs{"cost": total.String(), "flows": flows})
}
func exp17Machines(ctx context.Context, in al.Inputs) (any, error) {
	d, e := algebraInts(ctx, in["durations"], 10)
	if e != nil {
		return nil, e
	}
	m, ok := in["machines"].(int64)
	if len(in) != 2 || !ok || m < 1 || m > 4 {
		return nil, al.Reject(al.Invalid)
	}
	for _, v := range d {
		if v < 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	loads := make([]*big.Int, m)
	for i := range loads {
		loads[i] = new(big.Int)
	}
	assignment := make([]int64, len(d))
	var best *big.Int
	var bestAssignment []int64
	var visit func(int, *big.Int) error
	visit = func(i int, current *big.Int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if best != nil && current.Cmp(best) >= 0 {
			return nil
		}
		if i == len(d) {
			best = new(big.Int).Set(current)
			bestAssignment = append([]int64(nil), assignment...)
			return nil
		}
		delta := big.NewInt(d[i])
		for j := range loads {
			same := false
			for k := 0; k < j; k++ {
				if loads[k].Cmp(loads[j]) == 0 {
					same = true
					break
				}
			}
			if same {
				continue
			}
			loads[j].Add(loads[j], delta)
			assignment[i] = int64(j)
			next := current
			if loads[j].Cmp(current) > 0 {
				next = new(big.Int).Set(loads[j])
			}
			e := visit(i+1, next)
			loads[j].Sub(loads[j], delta)
			if e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(0, new(big.Int)); e != nil {
		return nil, e
	}
	out := make([]any, len(bestAssignment))
	for i, v := range bestAssignment {
		out[i] = v
	}
	return inferenceFinish(ctx, al.Inputs{"makespan": best.String(), "machines": out})
}

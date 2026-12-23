package std

import (
	"context"
	"math/big"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactDesignPlanning(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "design.greedy_pairwise_cover_int", Version: "1.0.0", Inputs: al.Ports{"level_counts": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: design18Greedy},
		{Descriptor: al.Spec{Name: "design.audit_pairwise_coverage_int", Version: "1.0.0", Inputs: al.Ports{"level_counts": al.Array, "rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: design18Audit},
		{Descriptor: al.Spec{Name: "design.d_optimal_subset_int", Version: "1.0.0", Inputs: al.Ports{"candidates": al.Array, "count": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: design18Optimal},
		{Descriptor: al.Spec{Name: "metrics.quantile_forecast_consistency_int", Version: "1.0.0", Inputs: al.Ports{"quantiles": al.Array, "scale": al.Int, "rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: design18Crossings},
		{Descriptor: al.Spec{Name: "probability.weighted_sum_distribution_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: design18WeightedSum},
		{Descriptor: al.Spec{Name: "optimization.minimum_cost_inventory_plan_int", Version: "1.0.0", Inputs: al.Ports{"periods": al.Records, "capacity": al.Int, "initial_stock": al.Int, "terminal_stock": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: design18Inventory},
	} {
		if err := r.Register(spec); err != nil {
			return err
		}
	}
	return nil
}

type design18Pair struct{ i, j, offset, ni, nj int }

func design18Layout(ctx context.Context, raw any) ([]int, []design18Pair, int, error) {
	x, e := algebraInts(ctx, raw, 8)
	if e != nil {
		return nil, nil, 0, e
	}
	if len(x) < 2 {
		return nil, nil, 0, al.Reject(al.Invalid)
	}
	levels := make([]int, len(x))
	for i, v := range x {
		if v < 1 || v > 8 {
			return nil, nil, 0, al.Reject(al.Invalid)
		}
		levels[i] = int(v)
	}
	pairs := []design18Pair{}
	total := 0
	for i := range levels {
		for j := i + 1; j < len(levels); j++ {
			pairs = append(pairs, design18Pair{i, j, total, levels[i], levels[j]})
			total += levels[i] * levels[j]
		}
	}
	return levels, pairs, total, nil
}
func design18PairIDs(r []int, pairs []design18Pair) []int {
	ids := make([]int, len(pairs))
	for i, p := range pairs {
		ids[i] = p.offset + r[p.i]*p.nj + r[p.j]
	}
	return ids
}
func design18Levels(r []int) []any {
	out := make([]any, len(r))
	for i, v := range r {
		out[i] = int64(v)
	}
	return out
}
func design18Greedy(ctx context.Context, in al.Inputs) (any, error) {
	levels, pairs, total, e := design18Layout(ctx, in["level_counts"])
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	count := 1
	for _, v := range levels {
		count *= v
		if count > 512 {
			return nil, al.Reject(al.Limit)
		}
	}
	candidates := make([][]int, count)
	ids := make([][]int, count)
	for k := 0; k < count; k++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := make([]int, len(levels))
		x := k
		for j := len(r) - 1; j >= 0; j-- {
			r[j] = x % levels[j]
			x /= levels[j]
		}
		candidates[k] = r
		ids[k] = design18PairIDs(r, pairs)
	}
	covered := make([]bool, total)
	remaining := total
	out := []any{}
	for remaining > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		best, score := -1, 0
		for k, req := range ids {
			points := 0
			for _, id := range req {
				if !covered[id] {
					points++
				}
			}
			if points > score {
				best, score = k, points
			}
		}
		if best < 0 {
			return nil, al.Reject(al.Failed)
		}
		for _, id := range ids[best] {
			if !covered[id] {
				covered[id] = true
				remaining--
			}
		}
		out = append(out, al.Inputs{"levels": design18Levels(candidates[best])})
	}
	return inferenceFinish(ctx, out)
}
func design18Audit(ctx context.Context, in al.Inputs) (any, error) {
	levels, pairs, total, e := design18Layout(ctx, in["level_counts"])
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	rows, ok := in["rows"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 1024 {
		return nil, al.Reject(al.Limit)
	}
	counts := make([]int64, total)
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		if !ok || len(row) != 1 {
			return nil, al.Reject(al.Invalid)
		}
		raw, e := algebraInts(ctx, row["levels"], 8)
		if e != nil {
			return nil, e
		}
		if len(raw) != len(levels) {
			return nil, al.Reject(al.Invalid)
		}
		r := make([]int, len(raw))
		for i, x := range raw {
			if x < 0 || x >= int64(levels[i]) {
				return nil, al.Reject(al.Invalid)
			}
			r[i] = int(x)
		}
		for _, id := range design18PairIDs(r, pairs) {
			counts[id]++
		}
	}
	out := make([]any, len(pairs))
	covered := int64(0)
	for k, p := range pairs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		missing := []any{}
		var seen int64
		for i := 0; i < p.ni; i++ {
			for j := 0; j < p.nj; j++ {
				if counts[p.offset+i*p.nj+j] == 0 {
					missing = append(missing, al.Inputs{"left_level": int64(i), "right_level": int64(j)})
				} else {
					seen++
				}
			}
		}
		covered += seen
		out[k] = al.Inputs{"left_factor": int64(p.i), "right_factor": int64(p.j), "required": int64(p.ni * p.nj), "covered": seen, "missing": missing}
	}
	return inferenceFinish(ctx, al.Inputs{"required": int64(total), "covered": covered, "complete": covered == int64(total), "pairs": out})
}
func design18Optimal(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["candidates"], 12)
	if e != nil {
		return nil, e
	}
	count, ok := in["count"].(int64)
	n, p := len(a), len(a[0])
	if len(in) != 2 || !ok || count < int64(p) || count > int64(n) {
		return nil, al.Reject(al.Invalid)
	}
	if p > 4 {
		return nil, al.Reject(al.Limit)
	}
	outer := make([][][]*big.Int, n)
	for i, row := range a {
		outer[i] = make([][]*big.Int, p)
		for j, x := range row {
			outer[i][j] = make([]*big.Int, p)
			for k, y := range row {
				outer[i][j][k] = new(big.Int).Mul(big.NewInt(x), big.NewInt(y))
			}
		}
	}
	info := make([][]*big.Int, p)
	for i := range info {
		info[i] = make([]*big.Int, p)
		for j := range info[i] {
			info[i][j] = new(big.Int)
		}
	}
	selected := make([]int, int(count))
	var best *big.Int
	var winner []int
	var visit func(int, int) error
	visit = func(depth, start int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if depth == len(selected) {
			matrix := make([][]*big.Rat, p)
			for i := range matrix {
				matrix[i] = make([]*big.Rat, p)
				for j := range matrix[i] {
					matrix[i][j] = new(big.Rat).SetInt(info[i][j])
				}
			}
			piv, det, e := algebraReduce(ctx, matrix, p)
			if e != nil {
				return e
			}
			if len(piv) < p {
				det.SetInt64(0)
			}
			if !det.IsInt() || det.Sign() < 0 {
				return al.Reject(al.Failed)
			}
			if best == nil || det.Num().Cmp(best) > 0 {
				best = new(big.Int).Set(det.Num())
				winner = append([]int(nil), selected...)
			}
			return nil
		}
		for k := start; k <= n-(len(selected)-depth); k++ {
			selected[depth] = k
			for i := range info {
				for j := range info[i] {
					info[i][j].Add(info[i][j], outer[k][i][j])
				}
			}
			e := visit(depth+1, k+1)
			for i := range info {
				for j := range info[i] {
					info[i][j].Sub(info[i][j], outer[k][i][j])
				}
			}
			if e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(0, 0); e != nil {
		return nil, e
	}
	return inferenceFinish(ctx, al.Inputs{"determinant": best.String(), "ordinals": design18Levels(winner), "full_rank": best.Sign() > 0})
}
func design18Crossings(ctx context.Context, in al.Inputs) (any, error) {
	q, e := algebraInts(ctx, in["quantiles"], 32)
	if e != nil {
		return nil, e
	}
	rows, e := inferenceArray(ctx, in["rows"], 512)
	if e != nil {
		return nil, e
	}
	scale, ok := in["scale"].(int64)
	if len(in) != 3 || !ok || scale <= 1 || len(q) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	for i, v := range q {
		if v <= 0 || v >= scale || i > 0 && q[i-1] >= v {
			return nil, al.Reject(al.Invalid)
		}
	}
	var totalCount, violatingRows int64
	totalSeverity, maxSeverity := new(big.Int), new(big.Int)
	out := make([]any, len(rows))
	for k, r := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := r.(al.Inputs)
		if !ok || len(row) != 1 {
			return nil, al.Reject(al.Invalid)
		}
		pred, e := algebraInts(ctx, row["predictions"], 32)
		if e != nil {
			return nil, e
		}
		if len(pred) != len(q) {
			return nil, al.Reject(al.Invalid)
		}
		var count int64
		severity := new(big.Int)
		for i, v := range pred {
			for _, w := range pred[i+1:] {
				if v > w {
					count++
					d := new(big.Int).Sub(big.NewInt(v), big.NewInt(w))
					severity.Add(severity, d)
					if d.Cmp(maxSeverity) > 0 {
						maxSeverity.Set(d)
					}
				}
			}
		}
		if count > 0 {
			violatingRows++
		}
		totalCount += count
		totalSeverity.Add(totalSeverity, severity)
		out[k] = al.Inputs{"ordinal": int64(k), "violating_pairs": count, "severity": severity.String()}
	}
	return inferenceFinish(ctx, al.Inputs{"violating_rows": violatingRows, "violating_pairs": totalCount, "severity": totalSeverity.String(), "max_pair_severity": maxSeverity.String(), "rows": out})
}

type design18Mass struct{ value, weight *big.Int }

func design18Weights(ctx context.Context, raw any) ([]design18Mass, *big.Int, error) {
	rows, e := inferenceArray(ctx, raw, 64)
	if e != nil {
		return nil, nil, e
	}
	out := make([]design18Mass, 0, len(rows))
	total := new(big.Int)
	for _, row := range rows {
		v, e := inferenceRow(ctx, row, "value", "weight")
		if e != nil {
			return nil, nil, e
		}
		if v[1] < 0 {
			return nil, nil, al.Reject(al.Invalid)
		}
		if v[1] > 0 {
			out = append(out, design18Mass{big.NewInt(v[0]), big.NewInt(v[1])})
			total.Add(total, big.NewInt(v[1]))
		}
	}
	if total.Sign() == 0 {
		return nil, nil, al.Reject(al.Invalid)
	}
	return out, total, nil
}
func design18WeightedSum(ctx context.Context, in al.Inputs) (any, error) {
	a, sa, e := design18Weights(ctx, in["left"])
	if e != nil {
		return nil, e
	}
	b, sb, e := design18Weights(ctx, in["right"])
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	mass := map[string]design18Mass{}
	for _, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, y := range b {
			z := new(big.Int).Add(x.value, y.value)
			k := z.String()
			m := mass[k]
			if m.weight == nil {
				m = design18Mass{z, new(big.Int)}
				mass[k] = m
			}
			m.weight.Add(m.weight, new(big.Int).Mul(x.weight, y.weight))
		}
	}
	ms := make([]design18Mass, 0, len(mass))
	for _, m := range mass {
		ms = append(ms, m)
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].value.Cmp(ms[j].value) < 0 })
	denom := new(big.Int).Mul(sa, sb)
	out := make([]any, len(ms))
	for i, m := range ms {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		out[i] = al.Inputs{"value": m.value.String(), "probability": inferenceRatio(m.weight, denom)}
	}
	return inferenceFinish(ctx, out)
}

type design18Period struct{ demand, limit, cost, hold int64 }

func design18Inventory(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["periods"], 64)
	if e != nil {
		return nil, e
	}
	capacity, cok := in["capacity"].(int64)
	initial, iok := in["initial_stock"].(int64)
	terminal, tok := in["terminal_stock"].(int64)
	if len(in) != 4 || !cok || !iok || !tok || capacity < 0 || initial < 0 || terminal < 0 || initial > capacity || terminal > capacity {
		return nil, al.Reject(al.Invalid)
	}
	if capacity > 128 {
		return nil, al.Reject(al.Limit)
	}
	periods := make([]design18Period, len(rows))
	for i, row := range rows {
		v, e := inferenceRow(ctx, row, "demand", "purchase_limit", "purchase_cost", "holding_cost")
		if e != nil {
			return nil, e
		}
		for _, x := range v {
			if x < 0 {
				return nil, al.Reject(al.Invalid)
			}
		}
		periods[i] = design18Period{v[0], v[1], v[2], v[3]}
	}
	n := len(periods)
	dp := make([]*big.Int, capacity+1)
	dp[terminal] = new(big.Int)
	choice := make([][]int64, n)
	for j := n - 1; j >= 0; j-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := periods[j]
		next := make([]*big.Int, capacity+1)
		choice[j] = make([]int64, capacity+1)
		for stock := int64(0); stock <= capacity; stock++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			for buy := int64(0); buy <= min(p.limit, capacity-stock); buy++ {
				if stock+buy < p.demand {
					continue
				}
				end := stock + buy - p.demand
				if dp[end] == nil {
					continue
				}
				cost := new(big.Int).Add(new(big.Int).Mul(big.NewInt(buy), big.NewInt(p.cost)), new(big.Int).Mul(big.NewInt(end), big.NewInt(p.hold)))
				cost.Add(cost, dp[end])
				if next[stock] == nil || cost.Cmp(next[stock]) < 0 {
					next[stock] = cost
					choice[j][stock] = buy
				}
			}
		}
		dp = next
	}
	if dp[initial] == nil {
		return inferenceFinish(ctx, al.Inputs{"feasible": false, "cost": nil, "periods": []any{}})
	}
	stock := initial
	out := make([]any, n)
	for i, p := range periods {
		buy := choice[i][stock]
		end := stock + buy - p.demand
		out[i] = al.Inputs{"ordinal": int64(i), "start_stock": stock, "purchase": buy, "end_stock": end}
		stock = end
	}
	return inferenceFinish(ctx, al.Inputs{"feasible": true, "cost": dp[initial].String(), "periods": out})
}

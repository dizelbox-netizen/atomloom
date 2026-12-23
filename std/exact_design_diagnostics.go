package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"slices"
)

func registerExactDesignDiagnostics(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		kind  al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.two_stage_flow_shop_int", al.Ports{"jobs": al.Records}, al.Object, designFlowShop},
		{"metrics.parallel_scaling_profile_int", al.Ports{"serial_ticks": al.Int, "rows": al.Records}, al.Records, designScaling},
		{"metrics.ensemble_rank_tie_histogram_int", al.Ports{"cases": al.Records}, al.Object, designRankHistogram},
		{"metrics.audit_quantile_crossings_int", al.Ports{"levels_basis_points": al.Array, "rows": al.Records}, al.Records, designCrossings},
		{"metrics.audit_binary_design_aliases_int", al.Ports{"runs": al.Array}, al.Object, designAliases},
		{"metrics.audit_latin_square_balance_int", al.Ports{"schedule": al.Array}, al.Object, designLatin},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.ports, Output: op.kind, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v, e := op.fn(ctx, in)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			return v, e
		}}); e != nil {
			return e
		}
	}
	return nil
}
func designI(n int64) *big.Int { return big.NewInt(n) }
func designR(q *big.Rat) al.Inputs {
	return al.Inputs{"numerator": q.Num().String(), "denominator": q.Denom().String()}
}
func designFlowShop(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["jobs"].([]any)
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	type job struct {
		ordinal       int64
		first, second int64
	}
	jobs := []job{}
	for i, v := range rows {
		r := v.(al.Inputs)
		a, ok := r["stage_a"].(int64)
		b, yes := r["stage_b"].(int64)
		if len(r) != 2 || !ok || !yes || a <= 0 || b <= 0 {
			return bad()
		}
		jobs = append(jobs, job{int64(i), a, b})
	}
	slices.SortStableFunc(jobs, func(a, b job) int {
		af, bf := a.first <= a.second, b.first <= b.second
		if af != bf {
			if af {
				return -1
			}
			return 1
		}
		x, y := a.first, b.first
		if !af {
			x, y = b.second, a.second
		}
		if x < y {
			return -1
		}
		if x > y {
			return 1
		}
		return 0
	})
	whenA, whenB := new(big.Int), new(big.Int)
	out := []any{}
	for _, j := range jobs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		aStart := whenA.String()
		whenA.Add(whenA, designI(j.first))
		if whenB.Cmp(whenA) < 0 {
			whenB.Set(whenA)
		}
		bStart := whenB.String()
		whenB.Add(whenB, designI(j.second))
		out = append(out, al.Inputs{"job_ordinal": j.ordinal, "a_start_decimal": aStart, "a_finish_decimal": whenA.String(), "b_start_decimal": bStart, "b_finish_decimal": whenB.String()})
	}
	return al.Inputs{"makespan_decimal": whenB.String(), "jobs": out}, nil
}
func designScaling(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	serial := in["serial_ticks"].(int64)
	if len(rows) > 512 {
		return nil, al.Reject(al.Limit)
	}
	if serial <= 0 {
		return bad()
	}
	out := []any{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		p, a := r["workers"].(int64)
		ticks, b := r["elapsed_ticks"].(int64)
		if len(r) != 2 || !a || !b || p < 2 || ticks <= 0 {
			return bad()
		}
		pt := new(big.Int).Mul(designI(p), designI(ticks))
		serialFraction := new(big.Rat).SetFrac(new(big.Int).Sub(pt, designI(serial)), new(big.Int).Mul(designI(p-1), designI(serial)))
		out = append(out, al.Inputs{"ordinal": int64(i), "speedup": designR(big.NewRat(serial, ticks)),
			"efficiency": designR(new(big.Rat).SetFrac(designI(serial), pt)), "implied_serial_fraction": designR(serialFraction),
			"within_simple_model": serialFraction.Sign() >= 0 && serialFraction.Cmp(big.NewRat(1, 1)) <= 0})
	}
	return out, nil
}
func designRankHistogram(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["cases"].([]any)
	if len(rows) > 128 {
		return nil, al.Reject(al.Limit)
	}
	if len(rows) == 0 {
		return bad()
	}
	size := -1
	hist := []*big.Rat{}
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		p, a := r["ensemble"].([]any)
		actual, b := r["actual"].(int64)
		if len(r) != 2 || !a || !b || len(p) == 0 || len(p) > 64 || size >= 0 && len(p) != size {
			return bad()
		}
		if size < 0 {
			size = len(p)
			hist = make([]*big.Rat, size+1)
			for i := range hist {
				hist[i] = new(big.Rat)
			}
		}
		low, equal := 0, 0
		for _, v := range p {
			f, ok := v.(int64)
			if !ok {
				return bad()
			}
			if f < actual {
				low++
			} else if f == actual {
				equal++
			}
		}
		part := big.NewRat(1, int64(equal+1))
		for j := low; j <= low+equal; j++ {
			hist[j].Add(hist[j], part)
		}
	}
	out := []any{}
	for i, q := range hist {
		out = append(out, al.Inputs{"rank": int64(i), "mass": designR(q)})
	}
	return al.Inputs{"cases": int64(len(rows)), "ensemble_size": int64(size), "histogram": out}, nil
}
func designCrossings(ctx context.Context, in al.Inputs) (any, error) {
	levels, rows := in["levels_basis_points"].([]any), in["rows"].([]any)
	if len(levels) > 64 || len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	if len(levels) < 2 {
		return bad()
	}
	var last int64 = -1
	axis := []int64{}
	for _, v := range levels {
		n, ok := v.(int64)
		if !ok || n <= last || n > 10000 {
			return bad()
		}
		axis = append(axis, n)
		last = n
	}
	out := []any{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		values, ok := r["values"].([]any)
		if len(r) != 1 || !ok || len(values) != len(axis) {
			return bad()
		}
		crossings := []any{}
		var previous int64
		var worst *big.Int
		for j, v := range values {
			n, ok := v.(int64)
			if !ok {
				return bad()
			}
			if j > 0 && n < previous {
				d := new(big.Int).Sub(designI(previous), designI(n))
				if worst == nil || d.Cmp(worst) > 0 {
					worst = d
				}
				crossings = append(crossings, al.Inputs{"left_level": axis[j-1], "right_level": axis[j], "drop_decimal": d.String()})
			}
			previous = n
		}
		var drop any
		if worst != nil {
			drop = worst.String()
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "crossings": crossings, "max_adjacent_drop_decimal": drop})
	}
	return out, nil
}
func designAliases(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["runs"].([]any)
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	if len(rows) == 0 {
		return bad()
	}
	n := 0
	data := [][]int64{}
	for _, v := range rows {
		vals, ok := v.([]any)
		if !ok || len(vals) == 0 || len(vals) > 32 || n > 0 && len(vals) != n {
			return bad()
		}
		n = len(vals)
		row := []int64{}
		for _, v := range vals {
			x, ok := v.(int64)
			if !ok || x != 0 && x != 1 {
				return bad()
			}
			row = append(row, x)
		}
		data = append(data, row)
	}
	constant, aliases := []any{}, []any{}
	fixed := make([]bool, n)
	for i := range n {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		ones := 0
		for _, r := range data {
			ones += int(r[i])
		}
		if ones == 0 || ones == len(data) {
			fixed[i] = true
			constant = append(constant, al.Inputs{"column": int64(i), "value": data[0][i]})
		}
	}
	for i := range n {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if fixed[i] {
			continue
		}
		for j := i + 1; j < n; j++ {
			if fixed[j] {
				continue
			}
			same, opposite := true, true
			for _, r := range data {
				if r[i] == r[j] {
					opposite = false
				} else {
					same = false
				}
				if !same && !opposite {
					break
				}
			}
			if same || opposite {
				mode := "same"
				if opposite {
					mode = "opposite"
				}
				aliases = append(aliases, al.Inputs{"left_column": int64(i), "right_column": int64(j), "relation": mode})
			}
		}
	}
	return al.Inputs{"runs": int64(len(data)), "columns": int64(n), "constant_columns": constant, "aliases": aliases}, nil
}
func designLatin(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["schedule"].([]any)
	n := len(rows)
	if n > 32 {
		return nil, al.Reject(al.Limit)
	}
	if n == 0 {
		return bad()
	}
	rCount, cCount := make([][]int64, n), make([][]int64, n)
	for i := range n {
		rCount[i] = make([]int64, n)
		cCount[i] = make([]int64, n)
	}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.([]any)
		if !ok || len(row) != n {
			return bad()
		}
		for j, v := range row {
			k, ok := v.(int64)
			if !ok || k < 0 || k >= int64(n) {
				return bad()
			}
			rCount[i][k]++
			cCount[j][k]++
		}
	}
	project := func(count [][]int64) []any {
		out := []any{}
		for i, r := range count {
			missing, duplicated := []any{}, []any{}
			for k, n := range r {
				if n == 0 {
					missing = append(missing, int64(k))
				}
				if n > 1 {
					duplicated = append(duplicated, al.Inputs{"treatment": int64(k), "count": n})
				}
			}
			if len(missing) > 0 || len(duplicated) > 0 {
				out = append(out, al.Inputs{"ordinal": int64(i), "missing": missing, "duplicated": duplicated})
			}
		}
		return out
	}
	badRows, badCols := project(rCount), project(cCount)
	return al.Inputs{"order": int64(n), "balanced": len(badRows) == 0 && len(badCols) == 0, "rows": badRows, "columns": badCols}, nil
}

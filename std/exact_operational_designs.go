package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"math/bits"
	"slices"
)

func registerExactOperationalDesigns(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.minimum_weighted_restart_work_int", al.Ports{"steps": al.Records, "checkpoints": al.Int}, al.Object, designRestart},
		{"optimization.minimum_binary_probe_depth", al.Ports{"signatures": al.Array}, al.Object, designProbe},
		{"metrics.discrete_convexity_witness_int", al.Ports{"points": al.Records}, al.Records, designConvex},
		{"optimization.minimum_tree_k_center_radius_hops", al.Ports{"parents": al.Array, "count": al.Int}, al.Object, designCenters},
		{"records.audit_parallel_stage_access_conflicts_int", al.Ports{"operations": al.Records}, al.Records, designConflicts},
		{"optimization.minimum_initial_stock_order_int", al.Ports{"actions": al.Records}, al.Object, designStock},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.ports, Output: op.out, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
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
func designOrdinals(mask, n int) []any {
	out := []any{}
	for i := 0; i < n; i++ {
		if mask&(1<<i) != 0 {
			out = append(out, int64(i))
		}
	}
	return out
}

func designRestart(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["steps"].([]any)
	if len(raw) > 15 {
		return nil, al.Reject(al.Limit)
	}
	k := in["checkpoints"].(int64)
	if k < 0 || k > int64(len(raw)) {
		return bad()
	}
	type step struct{ cost, weight int64 }
	steps := []step{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		cost, a := r["cost"].(int64)
		weight, b := r["failure_weight"].(int64)
		if !a || !b || cost <= 0 || weight < 0 {
			return bad()
		}
		steps = append(steps, step{cost, weight})
	}
	best := -1
	var optimum big.Int
	for mask := 0; mask < 1<<len(steps); mask++ {
		if mask%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if bits.OnesCount(uint(mask)) != int(k) {
			continue
		}
		var total, replay, term big.Int
		for i, s := range steps {
			if mask&(1<<i) != 0 {
				replay.SetInt64(0)
			} else {
				replay.Add(&replay, big.NewInt(s.cost))
			}
			term.Mul(&replay, big.NewInt(s.weight))
			total.Add(&total, &term)
		}
		if best < 0 || total.Cmp(&optimum) < 0 {
			best = mask
			optimum.Set(&total)
		}
	}
	return al.Inputs{"cost_decimal": optimum.String(), "after_step_ordinals": designOrdinals(best, len(steps))}, nil
}

func designProbe(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["signatures"].([]any)
	if len(raw) > 12 {
		return nil, al.Reject(al.Limit)
	}
	if len(raw) == 0 {
		return bad()
	}
	var allTrue []int
	width := -1
	for i, v := range raw {
		row, ok := v.([]any)
		if !ok || width >= 0 && len(row) != width {
			return bad()
		}
		if len(row) > 16 {
			return nil, al.Reject(al.Limit)
		}
		if width < 0 {
			width = len(row)
			allTrue = make([]int, width)
		}
		for j, x := range row {
			b, ok := x.(bool)
			if !ok {
				return bad()
			}
			if b {
				allTrue[j] |= 1 << i
			}
		}
	}
	const unreachable = 100
	type state struct{ depth, probe int }
	memo := map[int]state{}
	var solve func(int) int
	solve = func(mask int) int {
		if ctx.Err() != nil {
			return unreachable
		}
		if mask != 0 && mask&(mask-1) == 0 {
			return 0
		}
		if s, ok := memo[mask]; ok {
			return s.depth
		}
		best := state{unreachable, -1}
		for j, t := range allTrue {
			left, right := mask&^t, mask&t
			if left == 0 || right == 0 {
				continue
			}
			d := 1 + max(solve(left), solve(right))
			if d < best.depth {
				best = state{d, j}
			}
		}
		memo[mask] = best
		return best.depth
	}
	full := (1 << len(raw)) - 1
	depth := solve(full)
	if depth == unreachable {
		return al.Inputs{"distinguishable": false, "worst_depth": nil, "nodes": nil}, nil
	}
	out := []any{}
	var emit func(int) int64
	emit = func(mask int) int64 {
		id := int64(len(out))
		r := al.Inputs{"ordinal": id, "candidate": nil, "probe": nil, "false_child": nil, "true_child": nil}
		out = append(out, r)
		if mask&(mask-1) == 0 {
			r["candidate"] = int64(bits.TrailingZeros(uint(mask)))
			return id
		}
		j := memo[mask].probe
		r["probe"] = int64(j)
		r["false_child"] = emit(mask &^ allTrue[j])
		r["true_child"] = emit(mask & allTrue[j])
		return id
	}
	emit(full)
	return al.Inputs{"distinguishable": true, "worst_depth": int64(depth), "nodes": out}, nil
}

func designConvex(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["points"].([]any)
	if len(raw) > 1024 {
		return nil, al.Reject(al.Limit)
	}
	type point struct{ x, y int64 }
	points := []point{}
	for i, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		x, a := r["tick"].(int64)
		y, b := r["value"].(int64)
		if !a || !b || i > 0 && x <= points[i-1].x {
			return bad()
		}
		points = append(points, point{x, y})
	}
	out := []any{}
	for i := 1; i+1 < len(points); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a, b, c := points[i-1], points[i], points[i+1]
		var dx0, dx1, dy0, dy1 big.Int
		dx0.Sub(big.NewInt(b.x), big.NewInt(a.x))
		dx1.Sub(big.NewInt(c.x), big.NewInt(b.x))
		dy0.Sub(big.NewInt(b.y), big.NewInt(a.y))
		dy1.Sub(big.NewInt(c.y), big.NewInt(b.y))
		dy1.Mul(&dy1, &dx0)
		dy0.Mul(&dy0, &dx1)
		dy1.Sub(&dy1, &dy0)
		out = append(out, al.Inputs{"middle_ordinal": int64(i), "sign": int64(dy1.Sign()), "cross_decimal": dy1.String()})
	}
	return out, nil
}

func designCenters(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["parents"].([]any)
	if len(raw) > 16 {
		return nil, al.Reject(al.Limit)
	}
	k := in["count"].(int64)
	n := len(raw)
	if k < 1 || k > int64(n) {
		return bad()
	}
	d := make([][]int, n)
	for i, v := range raw {
		p, ok := v.(int64)
		if !ok || i == 0 && p != -1 || i > 0 && (p < 0 || p >= int64(i)) {
			return bad()
		}
		d[i] = make([]int, n)
		if i > 0 {
			for j := 0; j < i; j++ {
				d[i][j] = 1 + d[p][j]
				d[j][i] = d[i][j]
			}
		}
	}
	optimum, best := n, -1
	for mask := 1; mask < 1<<n; mask++ {
		if mask%64 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if bits.OnesCount(uint(mask)) != int(k) {
			continue
		}
		radius := 0
		for i := range d {
			near := n
			for j, dist := range d[i] {
				if mask&(1<<j) != 0 {
					near = min(near, dist)
				}
			}
			radius = max(radius, near)
			if radius >= optimum {
				break
			}
		}
		if radius < optimum {
			optimum, best = radius, mask
		}
	}
	return al.Inputs{"radius": int64(optimum), "centers": designOrdinals(best, n)}, nil
}

func designAccess(raw []any) (map[int64]bool, error) {
	if len(raw) > 32 {
		return nil, al.Reject(al.Limit)
	}
	out := map[int64]bool{}
	for _, v := range raw {
		i, ok := v.(int64)
		if !ok || i < 0 || out[i] {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = true
	}
	return out, nil
}

func designConflicts(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["operations"].([]any)
	if len(raw) > 64 {
		return nil, al.Reject(al.Limit)
	}
	type access struct {
		stage       int64
		read, write map[int64]bool
	}
	ops := []access{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return bad()
		}
		s, a := r["stage"].(int64)
		rr, b := r["reads"].([]any)
		wr, c := r["writes"].([]any)
		if !a || !b || !c || s < 0 {
			return bad()
		}
		reads, e := designAccess(rr)
		if e != nil {
			return nil, e
		}
		writes, e := designAccess(wr)
		if e != nil {
			return nil, e
		}
		ops = append(ops, access{s, reads, writes})
	}
	out := []any{}
	for i, a := range ops {
		for j := i + 1; j < len(ops); j++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			b := ops[j]
			if a.stage != b.stage {
				continue
			}
			var conflicts, both int64
			for id := range a.write {
				if b.write[id] {
					both++
					conflicts++
				} else if b.read[id] {
					conflicts++
				}
			}
			for id := range b.write {
				if !a.write[id] && a.read[id] {
					conflicts++
				}
			}
			if conflicts > 0 {
				out = append(out, al.Inputs{"left": int64(i), "right": int64(j), "conflicts": conflicts, "both_write": both})
			}
		}
	}
	return out, nil
}

func designStock(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["actions"].([]any)
	if len(raw) > 256 {
		return nil, al.Reject(al.Limit)
	}
	type action struct {
		consume, produce int64
		ordinal          int
	}
	actions := []action{}
	for i, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		consume, a := r["consume"].(int64)
		produce, b := r["produce"].(int64)
		if !a || !b || consume < 0 || produce < 0 {
			return bad()
		}
		actions = append(actions, action{consume, produce, i})
	}
	slices.SortFunc(actions, func(a, b action) int {
		aa, bb := a.produce >= a.consume, b.produce >= b.consume
		if aa != bb {
			if aa {
				return -1
			}
			return 1
		}
		if aa && a.consume != b.consume {
			if a.consume < b.consume {
				return -1
			}
			return 1
		}
		if !aa && a.produce != b.produce {
			if a.produce > b.produce {
				return -1
			}
			return 1
		}
		return a.ordinal - b.ordinal
	})
	out := []any{}
	var balance, required, gap big.Int
	for _, a := range actions {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		c, p := big.NewInt(a.consume), big.NewInt(a.produce)
		gap.Sub(c, &balance)
		if gap.Cmp(&required) > 0 {
			required.Set(&gap)
		}
		balance.Sub(&balance, c)
		balance.Add(&balance, p)
		out = append(out, int64(a.ordinal))
	}
	return al.Inputs{"minimum_decimal": required.String(), "order": out}, nil
}

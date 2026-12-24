package std

import (
	"context"
	"math/big"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactOperationalPatterns(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"sequence.longest_repeated_nonoverlap_block_int", al.Ports{"tokens": al.Array}, al.Object, patRepeat},
		{"optimization.minimum_run_limited_binary_penalty_int", al.Ports{"costs": al.Records, "min_run": al.Int, "max_run": al.Int}, al.Object, patBinary},
		{"optimization.maximum_label_distinct_dag_path_int", al.Ports{"nodes": al.Records, "arcs": al.Records}, al.Object, patLabelPath},
		{"metrics.dominant_two_resource_shares_int", al.Ports{"rows": al.Records, "capacity_a": al.Int, "capacity_b": al.Int}, al.Records, patShares},
		{"metrics.adjacent_likelihood_ratio_order_int", al.Ports{"bins": al.Records}, al.Records, patRatio},
		{"optimization.minimum_monotone_grid_path_int", al.Ports{"grid": al.Array}, al.Object, patGrid},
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

func patRepeat(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["tokens"].([]any)
	if len(raw) > 1024 {
		return nil, al.Reject(al.Limit)
	}
	a := []int64{}
	for _, v := range raw {
		n, ok := v.(int64)
		if !ok {
			return bad()
		}
		a = append(a, n)
	}
	prev := make([]int, len(a)+1)
	best, first, second := 0, 0, 0
	for i := len(a) - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := make([]int, len(a)+1)
		for j := len(a) - 1; j > i; j-- {
			if a[i] == a[j] {
				row[j] = 1 + prev[j+1]
				n := min(row[j], j-i)
				if n > best || n == best && (i < first || i == first && j < second) {
					best, first, second = n, i, j
				}
			}
		}
		prev = row
	}
	var pair any
	if best > 0 {
		pair = al.Inputs{"first": int64(first), "second": int64(second)}
	}
	return al.Inputs{"length": int64(best), "starts": pair}, nil
}

func patBinary(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["costs"].([]any)
	if len(raw) > 128 {
		return nil, al.Reject(al.Limit)
	}
	lo, hi := in["min_run"].(int64), in["max_run"].(int64)
	if lo < 1 || hi < lo || hi > 64 {
		return bad()
	}
	cost := [][2]int64{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		a, x := r["zero"].(int64)
		b, y := r["one"].(int64)
		if !x || !y || a < 0 || b < 0 {
			return bad()
		}
		cost = append(cost, [2]int64{a, b})
	}
	type key struct{ i, last, len int }
	type st struct {
		feasible bool
		cost     big.Int
		next     int
	}
	memo := map[key]*st{}
	var solve func(key) *st
	solve = func(k key) *st {
		if ctx.Err() != nil {
			return &st{}
		}
		if k.i == len(cost) {
			return &st{feasible: k.len == 0 || int64(k.len) >= lo}
		}
		if v := memo[k]; v != nil {
			return v
		}
		best := &st{}
		for bit := 0; bit < 2; bit++ {
			length := 1
			if bit == k.last {
				length = k.len + 1
				if int64(length) > hi {
					continue
				}
			} else if k.last >= 0 && int64(k.len) < lo {
				continue
			}
			child := solve(key{k.i + 1, bit, length})
			if !child.feasible {
				continue
			}
			var v big.Int
			v.Add(&child.cost, big.NewInt(cost[k.i][bit]))
			if !best.feasible || v.Cmp(&best.cost) < 0 {
				best.feasible = true
				best.cost.Set(&v)
				best.next = bit
			}
		}
		memo[k] = best
		return best
	}
	k := key{last: -1}
	best := solve(k)
	if !best.feasible {
		return al.Inputs{"feasible": false, "penalty_decimal": nil, "values": nil}, nil
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	out := []any{}
	for k.i < len(cost) {
		bit := memo[k].next
		length := 1
		if bit == k.last {
			length = k.len + 1
		}
		out = append(out, bit == 1)
		k = key{k.i + 1, bit, length}
	}
	return al.Inputs{"feasible": true, "penalty_decimal": best.cost.String(), "values": out}, nil
}

func patLabelPath(ctx context.Context, in al.Inputs) (any, error) {
	raw, arcs := in["nodes"].([]any), in["arcs"].([]any)
	if len(raw) > 12 || len(arcs) > 66 {
		return nil, al.Reject(al.Limit)
	}
	type node struct{ label, weight int64 }
	nodes := []node{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		a, x := r["label"].(int64)
		b, y := r["weight"].(int64)
		if !x || !y {
			return bad()
		}
		nodes = append(nodes, node{a, b})
	}
	n := len(nodes)
	pred, succ := make([]int, n), make([]int, n)
	for _, v := range arcs {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		a, x := r["from"].(int64)
		b, y := r["to"].(int64)
		if !x || !y || a < 0 || b < 0 || a >= int64(n) || b >= int64(n) || a == b || pred[b]&(1<<a) != 0 {
			return bad()
		}
		pred[b] |= 1 << a
		succ[a] |= 1 << b
	}
	done := 0
	for changed := true; changed; {
		changed = false
		for i, p := range pred {
			if done&(1<<i) == 0 && p&^done == 0 {
				done |= 1 << i
				changed = true
			}
		}
	}
	if done != (1<<n)-1 {
		return bad()
	}
	if n == 0 {
		return al.Inputs{"weight_decimal": nil, "path": nil}, nil
	}
	seen := map[int64]bool{}
	var best big.Int
	var winner []int
	path := []int{}
	var visit func(int, *big.Int)
	visit = func(i int, weight *big.Int) {
		if ctx.Err() != nil {
			return
		}
		v := nodes[i]
		if seen[v.label] {
			return
		}
		seen[v.label] = true
		path = append(path, i)
		var total big.Int
		total.Add(weight, big.NewInt(v.weight))
		if winner == nil || total.Cmp(&best) > 0 || total.Cmp(&best) == 0 && slices.Compare(path, winner) < 0 {
			best.Set(&total)
			winner = slices.Clone(path)
		}
		for j := range nodes {
			if succ[i]&(1<<j) != 0 {
				visit(j, &total)
			}
		}
		delete(seen, v.label)
		path = path[:len(path)-1]
	}
	for i := range nodes {
		visit(i, new(big.Int))
	}
	out := []any{}
	for _, i := range winner {
		out = append(out, int64(i))
	}
	return al.Inputs{"weight_decimal": best.String(), "path": out}, nil
}

func patShares(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["rows"].([]any)
	if len(raw) > 1024 {
		return nil, al.Reject(al.Limit)
	}
	a, b := in["capacity_a"].(int64), in["capacity_b"].(int64)
	if a <= 0 || b <= 0 {
		return bad()
	}
	out := []any{}
	for i, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		x, c := r["a"].(int64)
		y, d := r["b"].(int64)
		if !c || !d || x < 0 || y < 0 {
			return bad()
		}
		u, w := big.NewRat(x, a), big.NewRat(y, b)
		axis := "a"
		dominant := u
		if u.Cmp(w) < 0 {
			axis = "b"
			dominant = w
		} else if u.Cmp(w) == 0 {
			axis = "both"
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "a_rational": u.RatString(), "b_rational": w.RatString(), "dominant_axis": axis, "dominant_rational": dominant.RatString()})
	}
	return out, nil
}

func patRatio(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["bins"].([]any)
	if len(raw) > 1024 {
		return nil, al.Reject(al.Limit)
	}
	bins := [][2]int64{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		a, x := r["reference"].(int64)
		b, y := r["observed"].(int64)
		if !x || !y || a < 0 || b < 0 {
			return bad()
		}
		bins = append(bins, [2]int64{a, b})
	}
	out := []any{}
	for i, a := range bins {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if i+1 == len(bins) {
			break
		}
		b := bins[i+1]
		var sign, product any
		if a != ([2]int64{}) && b != ([2]int64{}) {
			var u, v big.Int
			u.Mul(big.NewInt(a[0]), big.NewInt(b[1]))
			v.Mul(big.NewInt(a[1]), big.NewInt(b[0]))
			u.Sub(&u, &v)
			sign = int64(u.Sign())
			product = u.String()
		}
		out = append(out, al.Inputs{"left": int64(i), "right": int64(i + 1), "sign": sign, "cross_decimal": product})
	}
	return out, nil
}

func patGrid(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["grid"].([]any)
	if len(raw) > 40 {
		return nil, al.Reject(al.Limit)
	}
	if len(raw) == 0 {
		return bad()
	}
	type value struct {
		valid bool
		tick  int64
	}
	grid := [][]value{}
	width := 0
	for _, v := range raw {
		row, ok := v.([]any)
		if !ok || len(row) == 0 || width > 0 && len(row) != width {
			return bad()
		}
		if len(row) > 40 {
			return nil, al.Reject(al.Limit)
		}
		width = len(row)
		cells := []value{}
		for _, v := range row {
			if v == nil {
				cells = append(cells, value{})
				continue
			}
			x, ok := v.(int64)
			if !ok {
				return bad()
			}
			cells = append(cells, value{true, x})
		}
		grid = append(grid, cells)
	}
	type state struct {
		valid       bool
		cost, count big.Int
	}
	rows := make([][]state, len(grid))
	for i := range rows {
		rows[i] = make([]state, width)
	}
	for i := len(grid) - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := width - 1; j >= 0; j-- {
			v := grid[i][j]
			if !v.valid {
				continue
			}
			r := &rows[i][j]
			if i == len(grid)-1 && j == width-1 {
				r.valid = true
				r.cost.SetInt64(v.tick)
				r.count.SetInt64(1)
				continue
			}
			choices := []*state{}
			if j+1 < width {
				choices = append(choices, &rows[i][j+1])
			}
			if i+1 < len(grid) {
				choices = append(choices, &rows[i+1][j])
			}
			for _, z := range choices {
				if !z.valid {
					continue
				}
				var sum big.Int
				sum.Add(&z.cost, big.NewInt(v.tick))
				if !r.valid || sum.Cmp(&r.cost) < 0 {
					r.valid = true
					r.cost.Set(&sum)
					r.count.Set(&z.count)
				} else if sum.Cmp(&r.cost) == 0 {
					r.count.Add(&r.count, &z.count)
				}
			}
		}
	}
	r := &rows[0][0]
	if !r.valid {
		return al.Inputs{"reachable": false, "cost_decimal": nil, "optimal_paths_decimal": "0", "path": nil}, nil
	}
	out := []any{}
	for i, j := 0, 0; ; {
		out = append(out, al.Inputs{"row": int64(i), "column": int64(j)})
		if i == len(grid)-1 && j == width-1 {
			break
		}
		var c big.Int
		c.Sub(&rows[i][j].cost, big.NewInt(grid[i][j].tick))
		if j+1 < width && rows[i][j+1].valid && rows[i][j+1].cost.Cmp(&c) == 0 {
			j++
		} else {
			i++
		}
	}
	return al.Inputs{"reachable": true, "cost_decimal": r.cost.String(), "optimal_paths_decimal": r.count.String(), "path": out}, nil
}

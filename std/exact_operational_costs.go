package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"slices"
)

func registerExactOperationalCosts(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.minimum_weighted_graph_linear_arrangement_int", al.Ports{"node_count": al.Int, "edges": al.Records}, al.Object, costArrangement},
		{"optimization.minimum_length_limited_prefix_code_int", al.Ports{"weights": al.Array, "max_length": al.Int}, al.Object, costPrefixCode},
		{"optimization.minimum_budgeted_read_extents_int", al.Ports{"ranges": al.Records, "extra_budget": al.Int}, al.Object, costReadExtents},
		{"records.audit_reference_count_events_int", al.Ports{"events": al.Records}, al.Object, costReferenceEvents},
		{"optimization.directed_euler_edge_trail", al.Ports{"node_count": al.Int, "arcs": al.Records}, al.Object, costEuler},
		{"metrics.replay_finite_stock_clipping_int", al.Ports{"deltas": al.Array, "capacity": al.Int, "initial": al.Int}, al.Object, costClipping},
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

func costInts(raw []any, cap int) ([]int64, error) {
	if len(raw) > cap {
		return nil, al.Reject(al.Limit)
	}
	out := []int64{}
	for _, v := range raw {
		n, ok := v.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, n)
	}
	return out, nil
}
func costArrangement(ctx context.Context, in al.Inputs) (any, error) {
	n64 := in["node_count"].(int64)
	raw := in["edges"].([]any)
	if n64 > 12 || len(raw) > 66 {
		return nil, al.Reject(al.Limit)
	}
	if n64 < 0 {
		return bad()
	}
	n := int(n64)
	type edge struct {
		a, b int
		w    int64
	}
	edges := []edge{}
	seen := map[[2]int64]bool{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return bad()
		}
		a, x := r["left"].(int64)
		b, y := r["right"].(int64)
		w, z := r["weight"].(int64)
		if !x || !y || !z || a < 0 || b < 0 || a >= n64 || b >= n64 || a == b || w < 0 {
			return bad()
		}
		key := [2]int64{min(a, b), max(a, b)}
		if seen[key] {
			return bad()
		}
		seen[key] = true
		edges = append(edges, edge{int(a), int(b), w})
	}
	full := (1 << n) - 1
	dp := make([]big.Int, full+1)
	next := make([]int, full+1)
	for mask := full - 1; mask >= 0; mask-- {
		if mask%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var cross big.Int
		for _, e := range edges {
			if (mask>>e.a)&1 != (mask>>e.b)&1 {
				cross.Add(&cross, big.NewInt(e.w))
			}
		}
		found := false
		for i := 0; i < n; i++ {
			if mask&(1<<i) != 0 {
				continue
			}
			if !found || dp[mask|(1<<i)].Cmp(&dp[mask]) < 0 {
				dp[mask].Set(&dp[mask|(1<<i)])
				next[mask] = i
				found = true
			}
		}
		dp[mask].Add(&dp[mask], &cross)
	}
	out := []any{}
	for mask := 0; mask != full; {
		i := next[mask]
		out = append(out, int64(i))
		mask |= 1 << i
	}
	return al.Inputs{"cost_decimal": dp[0].String(), "order": out}, nil
}

func costPrefixCode(ctx context.Context, in al.Inputs) (any, error) {
	w, e := costInts(in["weights"].([]any), 64)
	if e != nil {
		return nil, e
	}
	l := in["max_length"].(int64)
	if l < 1 || l > 8 {
		return bad()
	}
	for _, v := range w {
		if v <= 0 {
			return bad()
		}
	}
	type state struct {
		valid  bool
		cost   big.Int
		length int
	}
	limit := 1 << l
	rows := make([][]state, len(w)+1)
	for i := range rows {
		rows[i] = make([]state, limit+1)
	}
	for i := range rows[len(w)] {
		rows[len(w)][i].valid = true
	}
	for i := len(w) - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for slots := 0; slots <= limit; slots++ {
			s := &rows[i][slots]
			for lenCode := 1; lenCode <= int(l); lenCode++ {
				used := 1 << (int(l) - lenCode)
				if used > slots || !rows[i+1][slots-used].valid {
					continue
				}
				var value big.Int
				value.Mul(big.NewInt(w[i]), big.NewInt(int64(lenCode)))
				value.Add(&value, &rows[i+1][slots-used].cost)
				if !s.valid || value.Cmp(&s.cost) < 0 {
					s.valid = true
					s.cost.Set(&value)
					s.length = lenCode
				}
			}
		}
	}
	best := &rows[0][limit]
	if !best.valid {
		return al.Inputs{"feasible": false, "cost_decimal": nil, "lengths": nil}, nil
	}
	out := []any{}
	for i, slots := 0, limit; i < len(w); i++ {
		length := rows[i][slots].length
		slots -= 1 << (int(l) - length)
		out = append(out, int64(length))
	}
	return al.Inputs{"feasible": true, "cost_decimal": best.cost.String(), "lengths": out}, nil
}

func costReadExtents(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["ranges"].([]any)
	if len(raw) > 1024 {
		return nil, al.Reject(al.Limit)
	}
	budget := in["extra_budget"].(int64)
	if budget < 0 {
		return bad()
	}
	type interval struct{ start, end int64 }
	ranges := []interval{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		a, x := r["start"].(int64)
		b, y := r["end"].(int64)
		if !x || !y || a < 0 || a >= b || len(ranges) > 0 && a < ranges[len(ranges)-1].end {
			return bad()
		}
		ranges = append(ranges, interval{a, b})
	}
	type gap struct {
		at   int
		size int64
	}
	gaps := []gap{}
	for i := 1; i < len(ranges); i++ {
		gaps = append(gaps, gap{i - 1, ranges[i].start - ranges[i-1].end})
	}
	slices.SortFunc(gaps, func(a, b gap) int {
		if a.size < b.size {
			return -1
		}
		if a.size > b.size {
			return 1
		}
		return a.at - b.at
	})
	merge := make([]bool, len(gaps))
	remaining := budget
	for _, g := range gaps {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if g.size > remaining {
			break
		}
		remaining -= g.size
		merge[g.at] = true
	}
	out := []any{}
	var start int64
	for i, v := range ranges {
		if i == 0 || !merge[i-1] {
			start = v.start
		}
		if i == len(ranges)-1 || !merge[i] {
			out = append(out, al.Inputs{"start": start, "end": v.end})
		}
	}
	return al.Inputs{"overread": budget - remaining, "extents": out}, nil
}

func costReferenceEvents(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["events"].([]any)
	if len(raw) > 1024 {
		return nil, al.Reject(al.Limit)
	}
	type event struct{ key, delta int64 }
	events := []event{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		a, x := r["key"].(int64)
		b, y := r["delta"].(int64)
		if !x || !y || b == 0 {
			return bad()
		}
		events = append(events, event{a, b})
	}
	type counter struct{ current, peak big.Int }
	counters := map[int64]*counter{}
	order := []int64{}
	out := []any{}
	for i, v := range events {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		c := counters[v.key]
		if c == nil {
			c = &counter{}
			counters[v.key] = c
			order = append(order, v.key)
		}
		var next big.Int
		next.Add(&c.current, big.NewInt(v.delta))
		status := "accepted"
		transition := "none"
		if next.Sign() < 0 {
			status = "underflow_refused"
		} else {
			if c.current.Sign() == 0 && next.Sign() > 0 {
				transition = "zero_to_positive"
			} else if c.current.Sign() > 0 && next.Sign() == 0 {
				transition = "positive_to_zero"
			}
			c.current.Set(&next)
			if next.Cmp(&c.peak) > 0 {
				c.peak.Set(&next)
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "status": status, "transition": transition, "balance_decimal": c.current.String()})
	}
	summary := []any{}
	for _, k := range order {
		c := counters[k]
		summary = append(summary, al.Inputs{"key": k, "balance_decimal": c.current.String(), "peak_decimal": c.peak.String()})
	}
	return al.Inputs{"events": out, "summary": summary}, nil
}

func costEuler(ctx context.Context, in al.Inputs) (any, error) {
	n64 := in["node_count"].(int64)
	raw := in["arcs"].([]any)
	if n64 > 128 || len(raw) > 512 {
		return nil, al.Reject(al.Limit)
	}
	if n64 < 0 {
		return bad()
	}
	n := int(n64)
	type arc struct{ from, to int }
	arcs := []arc{}
	out := make([][]int, n)
	indegree := make([]int, n)
	for i, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		a, x := r["from"].(int64)
		b, y := r["to"].(int64)
		if !x || !y || a < 0 || b < 0 || a >= n64 || b >= n64 {
			return bad()
		}
		arcs = append(arcs, arc{int(a), int(b)})
		out[a] = append(out[a], i)
		indegree[b]++
	}
	if len(arcs) == 0 {
		return al.Inputs{"feasible": true, "start": nil, "arc_ordinals": []any{}}, nil
	}
	no := func() (any, error) { return al.Inputs{"feasible": false, "start": nil, "arc_ordinals": nil}, nil }
	start, end, first := -1, -1, -1
	for i, row := range out {
		if len(row) > 0 && first < 0 {
			first = i
		}
		d := len(row) - indegree[i]
		switch d {
		case 0:
		case 1:
			if start >= 0 {
				return no()
			}
			start = i
		case -1:
			if end >= 0 {
				return no()
			}
			end = i
		default:
			return no()
		}
	}
	if (start < 0) != (end < 0) {
		return no()
	}
	if start < 0 {
		start = first
	}
	type visit struct{ node, edge int }
	stack := []visit{{start, -1}}
	next := make([]int, n)
	reverse := []int{}
	for len(stack) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v := stack[len(stack)-1]
		if next[v.node] < len(out[v.node]) {
			i := out[v.node][next[v.node]]
			next[v.node]++
			stack = append(stack, visit{arcs[i].to, i})
		} else {
			stack = stack[:len(stack)-1]
			if v.edge >= 0 {
				reverse = append(reverse, v.edge)
			}
		}
	}
	if len(reverse) != len(arcs) {
		return no()
	}
	edges := []any{}
	for i := len(reverse) - 1; i >= 0; i-- {
		edges = append(edges, int64(reverse[i]))
	}
	return al.Inputs{"feasible": true, "start": int64(start), "arc_ordinals": edges}, nil
}

func costClipping(ctx context.Context, in al.Inputs) (any, error) {
	d, e := costInts(in["deltas"].([]any), 1024)
	if e != nil {
		return nil, e
	}
	cap, initial := in["capacity"].(int64), in["initial"].(int64)
	if cap < 0 || initial < 0 || initial > cap {
		return bad()
	}
	stock := initial
	rows := []any{}
	var overflow, underflow big.Int
	for i, v := range d {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var remainder big.Int
		actual := v
		if v > 0 && v > cap-stock {
			actual = cap - stock
			remainder.Sub(big.NewInt(v), big.NewInt(actual))
			overflow.Add(&overflow, &remainder)
		} else if v < 0 && v < -stock {
			actual = -stock
			remainder.Sub(big.NewInt(actual), big.NewInt(v))
			underflow.Add(&underflow, &remainder)
		}
		stock += actual
		rows = append(rows, al.Inputs{"ordinal": int64(i), "applied": actual, "stock": stock, "unapplied_magnitude_decimal": remainder.String()})
	}
	return al.Inputs{"final": stock, "overflow_decimal": overflow.String(), "underflow_decimal": underflow.String(), "rows": rows}, nil
}

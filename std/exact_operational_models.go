package std

import (
	"context"
	"math/big"
	"math/bits"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactOperationalModels(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.minimum_token_dictionary_segmentation_int", al.Ports{"tokens": al.Array, "dictionary": al.Records}, al.Object, omDictionary},
		{"optimization.minimum_pair_evidence_partition_int", al.Ports{"node_count": al.Int, "evidence": al.Records}, al.Object, omPartition},
		{"optimization.maximum_weight_strict_coordinate_chain_int", al.Ports{"points": al.Records}, al.Object, omChain},
		{"optimization.minimum_fixed_cardinality_undirected_cut_int", al.Ports{"node_count": al.Int, "left_count": al.Int, "edges": al.Records}, al.Object, omBalancedCut},
		{"metrics.overlapping_step_signal_product_integral_int", al.Ports{"first": al.Records, "second": al.Records}, al.Object, omProduct},
		{"sequence.count_distinct_shared_subsequences_int", al.Ports{"first": al.Array, "second": al.Array, "length": al.Int}, al.Object, omSubsequences},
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

func omInts(raw []any, cap int) ([]int64, error) {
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
func omDictionary(ctx context.Context, in al.Inputs) (any, error) {
	tokens, e := omInts(in["tokens"].([]any), 128)
	if e != nil {
		return nil, e
	}
	raw := in["dictionary"].([]any)
	if len(raw) > 32 {
		return nil, al.Reject(al.Limit)
	}
	type word struct {
		tokens []int64
		cost   int64
	}
	words := []word{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		a, x := r["tokens"].([]any)
		b, y := r["cost"].(int64)
		if !x || !y || b < 0 {
			return bad()
		}
		w, e := omInts(a, 8)
		if e != nil {
			return nil, e
		}
		if len(w) == 0 {
			return bad()
		}
		for _, v := range words {
			if slices.Equal(v.tokens, w) {
				return bad()
			}
		}
		words = append(words, word{w, b})
	}
	type state struct {
		valid bool
		cost  big.Int
		next  int
	}
	dp := make([]state, len(tokens)+1)
	dp[len(tokens)].valid = true
	for i := len(tokens) - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := &dp[i]
		for j, w := range words {
			k := i + len(w.tokens)
			if k > len(tokens) || !dp[k].valid || !slices.Equal(tokens[i:k], w.tokens) {
				continue
			}
			var cost big.Int
			cost.Add(&dp[k].cost, big.NewInt(w.cost))
			if !s.valid || cost.Cmp(&s.cost) < 0 {
				s.valid = true
				s.cost.Set(&cost)
				s.next = j
			}
		}
	}
	if !dp[0].valid {
		return al.Inputs{"feasible": false, "cost_decimal": nil, "segments": nil}, nil
	}
	out := []any{}
	for i := 0; i < len(tokens); {
		j := dp[i].next
		k := i + len(words[j].tokens)
		out = append(out, al.Inputs{"dictionary_ordinal": int64(j), "start": int64(i), "end": int64(k)})
		i = k
	}
	return al.Inputs{"feasible": true, "cost_decimal": dp[0].cost.String(), "segments": out}, nil
}

func omPartition(ctx context.Context, in al.Inputs) (any, error) {
	n64 := in["node_count"].(int64)
	raw := in["evidence"].([]any)
	if n64 > 9 || len(raw) > 36 {
		return nil, al.Reject(al.Limit)
	}
	if n64 < 0 {
		return bad()
	}
	n := int(n64)
	type evidence struct {
		seen            bool
		together, apart int64
	}
	mat := make([][]evidence, n)
	for i := range mat {
		mat[i] = make([]evidence, n)
	}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 4 {
			return bad()
		}
		a, w := r["left"].(int64)
		b, x := r["right"].(int64)
		c, y := r["together_cost"].(int64)
		d, z := r["apart_cost"].(int64)
		if !w || !x || !y || !z || a < 0 || b < 0 || a >= n64 || b >= n64 || a == b || c < 0 || d < 0 {
			return bad()
		}
		i, j := max(a, b), min(a, b)
		if mat[i][j].seen {
			return bad()
		}
		mat[i][j] = evidence{true, c, d}
	}
	assignment := make([]int, n)
	var optimum big.Int
	var best []int
	var visit func(int, int, *big.Int)
	visit = func(i, groups int, cost *big.Int) {
		if ctx.Err() != nil {
			return
		}
		if i == n {
			if best == nil || cost.Cmp(&optimum) < 0 {
				optimum.Set(cost)
				best = slices.Clone(assignment)
				if best == nil {
					best = []int{}
				}
			}
			return
		}
		for g := 0; g <= groups; g++ {
			var add big.Int
			add.Set(cost)
			for j := 0; j < i; j++ {
				c := mat[i][j]
				v := c.apart
				if assignment[j] == g {
					v = c.together
				}
				add.Add(&add, big.NewInt(v))
			}
			if best != nil && add.Cmp(&optimum) >= 0 {
				continue
			}
			assignment[i] = g
			visit(i+1, max(groups, g+1), &add)
		}
	}
	visit(0, 0, new(big.Int))
	out := []any{}
	for i, g := range best {
		out = append(out, al.Inputs{"ordinal": int64(i), "group": int64(g)})
	}
	return al.Inputs{"cost_decimal": optimum.String(), "assignment": out}, nil
}

func omChain(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["points"].([]any)
	if len(raw) > 128 {
		return nil, al.Reject(al.Limit)
	}
	type point struct {
		x, y, weight int64
		ordinal      int
	}
	points := []point{}
	for i, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return bad()
		}
		a, x := r["x"].(int64)
		b, y := r["y"].(int64)
		w, z := r["weight"].(int64)
		if !x || !y || !z {
			return bad()
		}
		points = append(points, point{a, b, w, i})
	}
	if len(points) == 0 {
		return al.Inputs{"weight_decimal": nil, "ordinals": nil}, nil
	}
	slices.SortFunc(points, func(a, b point) int {
		if a.x < b.x {
			return -1
		}
		if a.x > b.x {
			return 1
		}
		return a.ordinal - b.ordinal
	})
	type state struct {
		cost big.Int
		path []int
	}
	dp := make([]state, len(points))
	best := -1
	for i := len(points) - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a := points[i]
		s := &dp[i]
		s.cost.SetInt64(a.weight)
		s.path = []int{a.ordinal}
		for j := i + 1; j < len(points); j++ {
			b := points[j]
			if b.x <= a.x || b.y <= a.y {
				continue
			}
			var z big.Int
			z.Add(big.NewInt(a.weight), &dp[j].cost)
			path := append([]int{a.ordinal}, dp[j].path...)
			if z.Cmp(&s.cost) > 0 || z.Cmp(&s.cost) == 0 && slices.Compare(path, s.path) < 0 {
				s.cost.Set(&z)
				s.path = path
			}
		}
		if best < 0 || s.cost.Cmp(&dp[best].cost) > 0 || s.cost.Cmp(&dp[best].cost) == 0 && slices.Compare(s.path, dp[best].path) < 0 {
			best = i
		}
	}
	out := []any{}
	for _, i := range dp[best].path {
		out = append(out, int64(i))
	}
	return al.Inputs{"weight_decimal": dp[best].cost.String(), "ordinals": out}, nil
}

func omBalancedCut(ctx context.Context, in al.Inputs) (any, error) {
	n64, k := in["node_count"].(int64), in["left_count"].(int64)
	raw := in["edges"].([]any)
	if n64 > 16 || len(raw) > 120 {
		return nil, al.Reject(al.Limit)
	}
	if n64 < 2 || k < 1 || k >= n64 {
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
	var optimum big.Int
	best := -1
	for mask := 1; mask < (1<<n)-1; mask++ {
		if mask%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if bits.OnesCount(uint(mask)) != int(k) {
			continue
		}
		var value big.Int
		for _, e := range edges {
			if (mask>>e.a)&1 != (mask>>e.b)&1 {
				value.Add(&value, big.NewInt(e.w))
			}
		}
		if best < 0 || value.Cmp(&optimum) < 0 {
			optimum.Set(&value)
			best = mask
		}
	}
	a, b := []any{}, []any{}
	for i := 0; i < n; i++ {
		if best&(1<<i) != 0 {
			a = append(a, int64(i))
		} else {
			b = append(b, int64(i))
		}
	}
	return al.Inputs{"weight_decimal": optimum.String(), "left": a, "right": b}, nil
}

type omStep struct{ start, end, value int64 }

func omSteps(raw []any) ([]omStep, *big.Int, error) {
	if len(raw) > 256 {
		return nil, nil, al.Reject(al.Limit)
	}
	out := []omStep{}
	total := new(big.Int)
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, nil, al.Reject(al.Invalid)
		}
		a, x := r["start"].(int64)
		b, y := r["end"].(int64)
		c, z := r["value"].(int64)
		if !x || !y || !z || a >= b || len(out) > 0 && out[len(out)-1].end > a {
			return nil, nil, al.Reject(al.Invalid)
		}
		out = append(out, omStep{a, b, c})
		var ticks big.Int
		ticks.Sub(big.NewInt(b), big.NewInt(a))
		total.Add(total, &ticks)
	}
	return out, total, nil
}
func omProduct(ctx context.Context, in al.Inputs) (any, error) {
	a, ta, e := omSteps(in["first"].([]any))
	if e != nil {
		return nil, e
	}
	b, tb, e := omSteps(in["second"].([]any))
	if e != nil {
		return nil, e
	}
	i, j := 0, 0
	var area, covered big.Int
	out := []any{}
	for i < len(a) && j < len(b) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p, q := a[i], b[j]
		lo, hi := max(p.start, q.start), min(p.end, q.end)
		if lo < hi {
			var span, value big.Int
			span.Sub(big.NewInt(hi), big.NewInt(lo))
			covered.Add(&covered, &span)
			value.Mul(big.NewInt(p.value), big.NewInt(q.value))
			value.Mul(&value, &span)
			area.Add(&area, &value)
			out = append(out, al.Inputs{"first_ordinal": int64(i), "second_ordinal": int64(j), "start": lo, "end": hi, "product_integral_decimal": value.String()})
		}
		if p.end <= q.end {
			i++
		}
		if q.end <= p.end {
			j++
		}
	}
	ta.Sub(ta, &covered)
	tb.Sub(tb, &covered)
	return al.Inputs{"integral_decimal": area.String(), "overlap_ticks_decimal": covered.String(), "first_only_ticks_decimal": ta.String(), "second_only_ticks_decimal": tb.String(), "intersections": out}, nil
}

func omSubsequences(ctx context.Context, in al.Inputs) (any, error) {
	a, e := omInts(in["first"].([]any), 16)
	if e != nil {
		return nil, e
	}
	b, e := omInts(in["second"].([]any), 16)
	if e != nil {
		return nil, e
	}
	k := in["length"].(int64)
	if k < 0 || k > 8 {
		return bad()
	}
	type key [8]int64
	collect := func(v []int64) map[key]bool {
		out := map[key]bool{}
		for mask := 0; mask < 1<<len(v); mask++ {
			if mask%128 == 0 && ctx.Err() != nil {
				return nil
			}
			if int64(bits.OnesCount(uint(mask))) != k {
				continue
			}
			var s key
			j := 0
			for i, x := range v {
				if mask&(1<<i) != 0 {
					s[j] = x
					j++
				}
			}
			out[s] = true
		}
		return out
	}
	left, right := collect(a), collect(b)
	var first key
	count := 0
	for v := range left {
		if right[v] {
			if count == 0 || slices.Compare(v[:k], first[:k]) < 0 {
				first = v
			}
			count++
		}
	}
	var witness any
	if count > 0 {
		out := []any{}
		for i := int64(0); i < k; i++ {
			out = append(out, first[i])
		}
		witness = out
	}
	return al.Inputs{"distinct_count": int64(count), "lex_first": witness}, nil
}

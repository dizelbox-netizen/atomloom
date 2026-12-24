package std

import (
	"context"
	"math/big"
	"math/bits"
	"slices"
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactOperationalDiagnostics(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"design.count_balanced_binary_allocations_int", al.Ports{"rows": al.Records, "treated": al.Int, "bound_a": al.Int, "bound_b": al.Int}, al.Object, odBalance},
		{"metrics.audit_priority_inversion_overlap_int", al.Ports{"waits": al.Records, "running": al.Records}, al.Records, odInversion},
		{"optimization.replay_dynamic_undirected_connectivity", al.Ports{"node_count": al.Int, "events": al.Records}, al.Object, odConnectivity},
		{"optimization.minimum_weight_bipartite_vertex_cover_int", al.Ports{"left_weights": al.Array, "right_weights": al.Array, "edges": al.Records}, al.Object, odBipartite},
		{"records.compare_unordered_labeled_subtree_inventory_int", al.Ports{"first": al.Records, "second": al.Records}, al.Records, odSubtrees},
		{"sequence.shortest_three_way_supersequence_int", al.Ports{"first": al.Array, "second": al.Array, "third": al.Array}, al.Object, odSupersequence},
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
func odInts(raw []any, cap int) ([]int64, error) {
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
func odBalance(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["rows"].([]any)
	if len(raw) > 16 {
		return nil, al.Reject(al.Limit)
	}
	n := int64(len(raw))
	k, ba, bb := in["treated"].(int64), in["bound_a"].(int64), in["bound_b"].(int64)
	if k < 1 || k >= n || ba < 0 || bb < 0 {
		return bad()
	}
	rows := [][2]int64{}
	var totals [2]big.Int
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		a, x := r["a"].(int64)
		b, y := r["b"].(int64)
		if !x || !y {
			return bad()
		}
		rows = append(rows, [2]int64{a, b})
		totals[0].Add(&totals[0], big.NewInt(a))
		totals[1].Add(&totals[1], big.NewInt(b))
	}
	for i := range totals {
		totals[i].Mul(&totals[i], big.NewInt(k))
	}
	var winner any
	count := int64(0)
	for mask := 1; mask < 1<<n; mask++ {
		if mask%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if int64(bits.OnesCount(uint(mask))) != k {
			continue
		}
		var sum [2]big.Int
		for i, r := range rows {
			if mask&(1<<i) != 0 {
				sum[0].Add(&sum[0], big.NewInt(r[0]))
				sum[1].Add(&sum[1], big.NewInt(r[1]))
			}
		}
		for i := range sum {
			sum[i].Mul(&sum[i], big.NewInt(n))
			sum[i].Sub(&sum[i], &totals[i])
			sum[i].Abs(&sum[i])
		}
		if sum[0].Cmp(big.NewInt(ba)) > 0 || sum[1].Cmp(big.NewInt(bb)) > 0 {
			continue
		}
		count++
		if winner == nil {
			out := []any{}
			for i := range rows {
				if mask&(1<<i) != 0 {
					out = append(out, int64(i))
				}
			}
			winner = out
		}
	}
	return al.Inputs{"count": count, "treated_ordinals": winner}, nil
}

func odInversion(ctx context.Context, in al.Inputs) (any, error) {
	w, r := in["waits"].([]any), in["running"].([]any)
	if len(w) > 128 || len(r) > 512 {
		return nil, al.Reject(al.Limit)
	}
	type event struct{ start, end, priority int64 }
	runs := []event{}
	for i, v := range r {
		a, ok := v.(al.Inputs)
		if !ok || len(a) != 3 {
			return bad()
		}
		s, x := a["start"].(int64)
		e, y := a["end"].(int64)
		p, z := a["priority"].(int64)
		if !x || !y || !z || s >= e || i > 0 && runs[i-1].end > s {
			return bad()
		}
		runs = append(runs, event{s, e, p})
	}
	type wait struct{ start, end, owner, waiter int64 }
	waits := []wait{}
	for _, v := range w {
		a, ok := v.(al.Inputs)
		if !ok || len(a) != 4 {
			return bad()
		}
		s, x := a["start"].(int64)
		e, y := a["end"].(int64)
		o, z := a["owner_priority"].(int64)
		p, k := a["waiter_priority"].(int64)
		if !x || !y || !z || !k || s >= e {
			return bad()
		}
		waits = append(waits, wait{s, e, o, p})
	}
	out := []any{}
	for i, v := range waits {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var elapsed, overlap big.Int
		elapsed.Sub(big.NewInt(v.end), big.NewInt(v.start))
		pieces := int64(0)
		for _, r := range runs {
			if r.priority <= v.owner || r.priority >= v.waiter {
				continue
			}
			a, b := max(v.start, r.start), min(v.end, r.end)
			if a >= b {
				continue
			}
			var d big.Int
			d.Sub(big.NewInt(b), big.NewInt(a))
			overlap.Add(&overlap, &d)
			pieces++
		}
		out = append(out, al.Inputs{"wait_ordinal": int64(i), "lower_priority_owner": v.owner < v.waiter, "wait_ticks_decimal": elapsed.String(), "intermediate_run_ticks_decimal": overlap.String(), "intersections": pieces})
	}
	return out, nil
}

func odConnectivity(ctx context.Context, in al.Inputs) (any, error) {
	n64 := in["node_count"].(int64)
	raw := in["events"].([]any)
	if n64 > 128 || len(raw) > 1024 {
		return nil, al.Reject(al.Limit)
	}
	if n64 < 0 {
		return bad()
	}
	n := int(n64)
	type event struct {
		kind string
		a, b int
	}
	events := []event{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return bad()
		}
		k, x := r["kind"].(string)
		a, y := r["left"].(int64)
		b, z := r["right"].(int64)
		if !x || !y || !z || a < 0 || b < 0 || a >= n64 || b >= n64 || k != "add" && k != "remove" && k != "query" || a == b && k != "query" {
			return bad()
		}
		events = append(events, event{k, int(a), int(b)})
	}
	adj := make([]map[int]bool, n)
	for i := range adj {
		adj[i] = map[int]bool{}
	}
	out := []any{}
	edges := int64(0)
	for i, v := range events {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		switch v.kind {
		case "add":
			if adj[v.a][v.b] {
				return bad()
			}
			adj[v.a][v.b] = true
			adj[v.b][v.a] = true
			edges++
		case "remove":
			if !adj[v.a][v.b] {
				return bad()
			}
			delete(adj[v.a], v.b)
			delete(adj[v.b], v.a)
			edges--
		case "query":
			seen := make([]bool, n)
			seen[v.a] = true
			queue := []int{v.a}
			for len(queue) > 0 && !seen[v.b] {
				a := queue[0]
				queue = queue[1:]
				for b := range adj[a] {
					if !seen[b] {
						seen[b] = true
						queue = append(queue, b)
					}
				}
			}
			out = append(out, al.Inputs{"ordinal": int64(i), "connected": seen[v.b]})
		}
	}
	return al.Inputs{"queries": out, "final_edge_count": edges}, nil
}

func odBipartite(ctx context.Context, in al.Inputs) (any, error) {
	a, e := odInts(in["left_weights"].([]any), 16)
	if e != nil {
		return nil, e
	}
	b, e := odInts(in["right_weights"].([]any), 32)
	if e != nil {
		return nil, e
	}
	for _, v := range a {
		if v < 0 {
			return bad()
		}
	}
	for _, v := range b {
		if v < 0 {
			return bad()
		}
	}
	raw := in["edges"].([]any)
	if len(raw) > 512 {
		return nil, al.Reject(al.Limit)
	}
	neighbors := make([]uint64, len(a))
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		i, x := r["left"].(int64)
		j, y := r["right"].(int64)
		if !x || !y || i < 0 || j < 0 || i >= int64(len(a)) || j >= int64(len(b)) || neighbors[i]&(uint64(1)<<j) != 0 {
			return bad()
		}
		neighbors[i] |= uint64(1) << j
	}
	var optimum big.Int
	best := -1
	var right uint64
	for mask := 0; mask < 1<<len(a); mask++ {
		if mask%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var total big.Int
		var required uint64
		for i, w := range a {
			if mask&(1<<i) != 0 {
				total.Add(&total, big.NewInt(w))
			} else {
				required |= neighbors[i]
			}
		}
		for i, w := range b {
			if required&(uint64(1)<<i) != 0 {
				total.Add(&total, big.NewInt(w))
			}
		}
		if best < 0 || total.Cmp(&optimum) < 0 {
			optimum.Set(&total)
			best = mask
			right = required
		}
	}
	leftOut, rightOut := []any{}, []any{}
	for i := range a {
		if best&(1<<i) != 0 {
			leftOut = append(leftOut, int64(i))
		}
	}
	for i := range b {
		if right&(uint64(1)<<i) != 0 {
			rightOut = append(rightOut, int64(i))
		}
	}
	return al.Inputs{"weight_decimal": optimum.String(), "left": leftOut, "right": rightOut}, nil
}

type odTreeNode struct {
	parent int
	label  int64
}

func odTree(raw []any) ([]odTreeNode, error) {
	if len(raw) > 128 {
		return nil, al.Reject(al.Limit)
	}
	out := []odTreeNode{}
	for i, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		p, x := r["parent"].(int64)
		l, y := r["label"].(int64)
		if !x || !y || i == 0 && p != -1 || i > 0 && (p < 0 || p >= int64(i)) {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, odTreeNode{int(p), l})
	}
	return out, nil
}
func odSubtrees(ctx context.Context, in al.Inputs) (any, error) {
	a, e := odTree(in["first"].([]any))
	if e != nil {
		return nil, e
	}
	b, e := odTree(in["second"].([]any))
	if e != nil {
		return nil, e
	}
	intern := map[string]int{}
	sizes := []int64{}
	canonical := func(v []odTreeNode) []int {
		children := make([][]int, len(v))
		ids := make([]int, len(v))
		for i := len(v) - 1; i >= 0; i-- {
			if ctx.Err() != nil {
				return nil
			}
			c := children[i]
			slices.Sort(c)
			key := strconv.AppendInt(nil, v[i].label, 10)
			key = append(key, ':')
			size := int64(1)
			for _, j := range c {
				key = strconv.AppendInt(key, int64(j), 10)
				key = append(key, ',')
				size += sizes[j]
			}
			s := string(key)
			id, ok := intern[s]
			if !ok {
				id = len(sizes)
				intern[s] = id
				sizes = append(sizes, size)
			}
			ids[i] = id
			if v[i].parent >= 0 {
				children[v[i].parent] = append(children[v[i].parent], id)
			}
		}
		return ids
	}
	left, right := canonical(a), canonical(b)
	lc, rc := map[int]int64{}, map[int]int64{}
	firstRight := map[int]int{}
	for _, id := range left {
		lc[id]++
	}
	for i, id := range right {
		if rc[id] == 0 {
			firstRight[id] = i
		}
		rc[id]++
	}
	seen := map[int]bool{}
	out := []any{}
	for i, id := range left {
		if seen[id] || rc[id] == 0 {
			continue
		}
		seen[id] = true
		out = append(out, al.Inputs{"first_ordinal": int64(i), "second_ordinal": int64(firstRight[id]), "nodes": sizes[id], "first_count": lc[id], "second_count": rc[id]})
	}
	return out, nil
}

func odSupersequence(ctx context.Context, in al.Inputs) (any, error) {
	ports := []string{"first", "second", "third"}
	seq := make([][]int64, 3)
	for i, p := range ports {
		v, e := odInts(in[p].([]any), 16)
		if e != nil {
			return nil, e
		}
		seq[i] = v
	}
	end := [3]int{len(seq[0]), len(seq[1]), len(seq[2])}
	type state struct {
		length int
		next   int64
	}
	memo := map[[3]int]state{}
	advance := func(pos [3]int, v int64) [3]int {
		for i, j := range pos {
			if j < end[i] && seq[i][j] == v {
				pos[i]++
			}
		}
		return pos
	}
	var solve func([3]int) int
	solve = func(pos [3]int) int {
		if ctx.Err() != nil {
			return 100
		}
		if pos == end {
			return 0
		}
		if v, ok := memo[pos]; ok {
			return v.length
		}
		best := state{length: 100}
		for i, j := range pos {
			if j == end[i] {
				continue
			}
			v := seq[i][j]
			length := 1 + solve(advance(pos, v))
			if length < best.length || length == best.length && v < best.next {
				best = state{length, v}
			}
		}
		memo[pos] = best
		return best.length
	}
	pos := [3]int{}
	n := solve(pos)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	out := []any{}
	for pos != end {
		v := memo[pos].next
		out = append(out, v)
		pos = advance(pos, v)
	}
	return al.Inputs{"length": int64(n), "tokens": out}, nil
}

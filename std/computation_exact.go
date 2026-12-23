package std

import (
	"context"
	"math"
	"math/big"
	"slices"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactComputation(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "optimization.weighted_interval_schedule_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: exactSchedule},
		{Descriptor: al.Spec{Name: "optimization.minimum_set_cover_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "universe_count": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: exactCover},
		{Descriptor: al.Spec{Name: "graph.shortest_weighted_path_int", Version: "1.0.0", Inputs: al.Ports{"edges": al.Records, "node_count": al.Int, "source": al.Int, "target": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: exactShortest},
		{Descriptor: al.Spec{Name: "graph.maximum_flow_int", Version: "1.0.0", Inputs: al.Ports{"edges": al.Records, "node_count": al.Int, "source": al.Int, "target": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: exactFlow},
		{Descriptor: al.Spec{Name: "graph.minimum_spanning_forest_int", Version: "1.0.0", Inputs: al.Ports{"edges": al.Records, "node_count": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: exactForest},
		{Descriptor: al.Spec{Name: "sequence.longest_common_subsequence_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: exactLCS},
		{Descriptor: al.Spec{Name: "optimization.segment_least_squares_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "segment_count": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: exactSegments},
	} {
		if e := r.Register(spec); e != nil {
			return e
		}
	}
	return nil
}
func computationArray(ctx context.Context, v any, cap int, empty bool) ([]any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := v.([]any)
	if !ok || (!empty && len(rows) == 0) {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > cap {
		return nil, al.Reject(al.Limit)
	}
	return rows, nil
}
func computationInts(ctx context.Context, v any, cap int, empty bool) ([]int64, error) {
	raw, e := computationArray(ctx, v, cap, empty)
	if e != nil {
		return nil, e
	}
	x := make([]int64, len(raw))
	for i, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, ok := v.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		x[i] = n
	}
	return x, nil
}
func computationRow(ctx context.Context, row any, names ...string) ([]int64, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	r, ok := row.(al.Inputs)
	if !ok || len(r) != len(names) {
		return nil, al.Reject(al.Invalid)
	}
	v := make([]int64, len(names))
	for i, k := range names {
		n, ok := r[k].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		v[i] = n
	}
	return v, nil
}
func computationFinish(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func computationRatio(v *big.Rat) al.Inputs {
	return al.Inputs{"numerator": v.Num().String(), "denominator": v.Denom().String()}
}
func exactSchedule(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := computationArray(ctx, in["rows"], 4096, true)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	type interval struct {
		start, end, value int64
		index             int
	}
	x := make([]interval, len(raw))
	for i, r := range raw {
		v, e := computationRow(ctx, r, "start", "end", "value")
		if e != nil {
			return nil, e
		}
		if v[0] >= v[1] {
			return nil, al.Reject(al.Invalid)
		}
		x[i] = interval{v[0], v[1], v[2], i}
	}
	sort.Slice(x, func(i, j int) bool {
		a, b := x[i], x[j]
		if a.end != b.end {
			return a.end < b.end
		}
		if a.start != b.start {
			return a.start < b.start
		}
		return a.index < b.index
	})
	dp := make([]big.Int, len(x)+1)
	take := make([]bool, len(x))
	prev := make([]int, len(x))
	for i, a := range x {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := sort.Search(i, func(j int) bool { return x[j].end > a.start })
		prev[i] = p
		candidate := new(big.Int).Add(&dp[p], big.NewInt(a.value))
		if candidate.Cmp(&dp[i]) > 0 {
			dp[i+1].Set(candidate)
			take[i] = true
		} else {
			dp[i+1].Set(&dp[i])
		}
	}
	selected := []any{}
	for i := len(x); i > 0; {
		if take[i-1] {
			selected = append(selected, int64(x[i-1].index))
			i = prev[i-1]
		} else {
			i--
		}
	}
	slices.Reverse(selected)
	return computationFinish(ctx, al.Inputs{"total_value": dp[len(x)].String(), "selected_ordinals": selected})
}
func exactCover(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := computationArray(ctx, in["rows"], 18, true)
	if e != nil {
		return nil, e
	}
	n, ok := in["universe_count"].(int64)
	if len(in) != 2 || !ok || n < 1 || n > 64 {
		return nil, al.Reject(al.Invalid)
	}
	full := uint64(math.MaxUint64)
	if n < 64 {
		full = (uint64(1) << uint(n)) - 1
	}
	masks := make([]uint64, len(raw))
	costs := make([]*big.Int, len(raw))
	for i, r := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		o, ok := r.(al.Inputs)
		if !ok || len(o) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		cost, ok := o["cost"].(int64)
		if !ok || cost < 0 {
			return nil, al.Reject(al.Invalid)
		}
		members, e := computationInts(ctx, o["members"], 64, false)
		if e != nil {
			return nil, e
		}
		var mask uint64
		for _, j := range members {
			if j < 0 || j >= n {
				return nil, al.Reject(al.Invalid)
			}
			bit := uint64(1) << uint(j)
			if mask&bit != 0 {
				return nil, al.Reject(al.Invalid)
			}
			mask |= bit
		}
		masks[i] = mask
		costs[i] = big.NewInt(cost)
	}
	suffix := make([]uint64, len(raw)+1)
	for i := len(raw) - 1; i >= 0; i-- {
		suffix[i] = suffix[i+1] | masks[i]
	}
	var best *big.Int
	var bestList []int
	chosen := []int{}
	sum := new(big.Int)
	var visit func(int, uint64) error
	visit = func(i int, mask uint64) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if best != nil && sum.Cmp(best) > 0 {
			return nil
		}
		if mask == full {
			if best == nil || sum.Cmp(best) < 0 || (sum.Cmp(best) == 0 && (len(chosen) < len(bestList) || len(chosen) == len(bestList) && slices.Compare(chosen, bestList) < 0)) {
				best = new(big.Int).Set(sum)
				bestList = slices.Clone(chosen)
			}
			return nil
		}
		if i == len(raw) || mask|suffix[i] != full {
			return nil
		}
		if e := visit(i+1, mask); e != nil {
			return e
		}
		chosen = append(chosen, i)
		sum.Add(sum, costs[i])
		e := visit(i+1, mask|masks[i])
		sum.Sub(sum, costs[i])
		chosen = chosen[:len(chosen)-1]
		return e
	}
	if e := visit(0, 0); e != nil {
		return nil, e
	}
	out := al.Inputs{"feasible": best != nil, "total_cost": nil, "selected_ordinals": []any{}}
	if best != nil {
		a := make([]any, len(bestList))
		for i, v := range bestList {
			a[i] = int64(v)
		}
		out["total_cost"] = best.String()
		out["selected_ordinals"] = a
	}
	return computationFinish(ctx, out)
}

type computationEdge struct {
	from, to, ordinal int
	weight            int64
}

func computationGraph(ctx context.Context, in al.Inputs, nodeCap, edgeCap int, field string, nonnegative bool) (int, []computationEdge, error) {
	if ctx.Err() != nil {
		return 0, nil, al.Reject(al.Canceled)
	}
	n, ok := in["node_count"].(int64)
	if !ok || n < 1 {
		return 0, nil, al.Reject(al.Invalid)
	}
	if n > int64(nodeCap) {
		return 0, nil, al.Reject(al.Limit)
	}
	raw, e := computationArray(ctx, in["edges"], edgeCap, true)
	if e != nil {
		return 0, nil, e
	}
	edges := make([]computationEdge, len(raw))
	for i, r := range raw {
		v, e := computationRow(ctx, r, "from", "to", field)
		if e != nil {
			return 0, nil, e
		}
		if v[0] < 0 || v[0] >= n || v[1] < 0 || v[1] >= n || v[0] == v[1] || nonnegative && v[2] < 0 {
			return 0, nil, al.Reject(al.Invalid)
		}
		edges[i] = computationEdge{int(v[0]), int(v[1]), i, v[2]}
	}
	return int(n), edges, nil
}
func computationEndpoints(in al.Inputs, n int) (int, int, error) {
	s, sok := in["source"].(int64)
	t, tok := in["target"].(int64)
	if len(in) != 4 || !sok || !tok || s < 0 || s >= int64(n) || t < 0 || t >= int64(n) {
		return 0, 0, al.Reject(al.Invalid)
	}
	return int(s), int(t), nil
}
func exactShortest(ctx context.Context, in al.Inputs) (any, error) {
	n, edges, e := computationGraph(ctx, in, 512, 4096, "cost", true)
	if e != nil {
		return nil, e
	}
	s, t, e := computationEndpoints(in, n)
	if e != nil {
		return nil, e
	}
	adj := make([][]computationEdge, n)
	for _, a := range edges {
		adj[a.from] = append(adj[a.from], a)
	}
	dist := make([]*big.Int, n)
	done := make([]bool, n)
	prev := make([]int, n)
	for i := range prev {
		prev[i] = -1
	}
	dist[s] = new(big.Int)
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		u := -1
		for i, d := range dist {
			if !done[i] && d != nil && (u < 0 || d.Cmp(dist[u]) < 0) {
				u = i
			}
		}
		if u < 0 {
			break
		}
		done[u] = true
		if u == t {
			break
		}
		for _, a := range adj[u] {
			if done[a.to] {
				continue
			}
			d := new(big.Int).Add(dist[u], big.NewInt(a.weight))
			if dist[a.to] == nil || d.Cmp(dist[a.to]) < 0 {
				dist[a.to] = d
				prev[a.to] = a.ordinal
			}
		}
	}
	nodes, ords := []any{}, []any{}
	var distance any
	if dist[t] != nil {
		distance = dist[t].String()
		u := t
		for u != s {
			nodes = append(nodes, int64(u))
			i := prev[u]
			if i < 0 {
				return nil, al.Reject(al.Failed)
			}
			ords = append(ords, int64(i))
			u = edges[i].from
		}
		nodes = append(nodes, int64(s))
		slices.Reverse(nodes)
		slices.Reverse(ords)
	}
	return computationFinish(ctx, al.Inputs{"reachable": dist[t] != nil, "distance": distance, "nodes": nodes, "edge_ordinals": ords})
}

type computationResidual struct {
	to, rev  int
	capacity int64
}

func exactFlow(ctx context.Context, in al.Inputs) (any, error) {
	n, edges, e := computationGraph(ctx, in, 128, 512, "capacity", true)
	if e != nil {
		return nil, e
	}
	s, t, e := computationEndpoints(in, n)
	if e != nil || s == t {
		return nil, al.Reject(al.Invalid)
	}
	adj := make([][]computationResidual, n)
	forward := make([]int, len(edges))
	for _, a := range edges {
		u, v := a.from, a.to
		forward[a.ordinal] = len(adj[u])
		i, j := len(adj[u]), len(adj[v])
		adj[u] = append(adj[u], computationResidual{v, j, a.weight})
		adj[v] = append(adj[v], computationResidual{u, i, 0})
	}
	level := make([]int, n)
	next := make([]int, n)
	bfs := func() error {
		for i := range level {
			level[i] = -1
		}
		level[s] = 0
		q := []int{s}
		for head := 0; head < len(q); head++ {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			u := q[head]
			for _, a := range adj[u] {
				if a.capacity > 0 && level[a.to] < 0 {
					level[a.to] = level[u] + 1
					q = append(q, a.to)
				}
			}
		}
		return nil
	}
	var dfs func(int, int64) (int64, error)
	dfs = func(u int, limit int64) (int64, error) {
		if ctx.Err() != nil {
			return 0, al.Reject(al.Canceled)
		}
		if u == t {
			return limit, nil
		}
		for next[u] < len(adj[u]) {
			i := next[u]
			a := adj[u][i]
			if a.capacity > 0 && level[a.to] == level[u]+1 {
				f, e := dfs(a.to, min(limit, a.capacity))
				if e != nil {
					return 0, e
				}
				if f > 0 {
					adj[u][i].capacity -= f
					adj[a.to][a.rev].capacity += f
					return f, nil
				}
			}
			next[u]++
		}
		return 0, nil
	}
	flow := new(big.Int)
	for {
		if e := bfs(); e != nil {
			return nil, e
		}
		if level[t] < 0 {
			break
		}
		clear(next)
		for {
			f, e := dfs(s, math.MaxInt64)
			if e != nil {
				return nil, e
			}
			if f == 0 {
				break
			}
			flow.Add(flow, big.NewInt(f))
		}
	}
	cut, flows := []any{}, []any{}
	cutCap := new(big.Int)
	for i, l := range level {
		if l >= 0 {
			cut = append(cut, int64(i))
		}
	}
	for _, a := range edges {
		f := a.weight - adj[a.from][forward[a.ordinal]].capacity
		flows = append(flows, al.Inputs{"edge_ordinal": int64(a.ordinal), "flow": f})
		if level[a.from] >= 0 && level[a.to] < 0 {
			cutCap.Add(cutCap, big.NewInt(a.weight))
		}
	}
	if flow.Cmp(cutCap) != 0 {
		return nil, al.Reject(al.Failed)
	}
	return computationFinish(ctx, al.Inputs{"maximum_flow": flow.String(), "cut_capacity": cutCap.String(), "source_side": cut, "edge_flows": flows})
}
func exactForest(ctx context.Context, in al.Inputs) (any, error) {
	n, edges, e := computationGraph(ctx, in, 512, 4096, "weight", false)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].weight != edges[j].weight {
			return edges[i].weight < edges[j].weight
		}
		return edges[i].ordinal < edges[j].ordinal
	})
	parent := make([]int, n)
	for i := range parent {
		parent[i] = i
	}
	find := func(u int) int {
		for parent[u] != u {
			parent[u] = parent[parent[u]]
			u = parent[u]
		}
		return u
	}
	components := n
	cost := new(big.Int)
	selected := []any{}
	for _, a := range edges {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		u, v := find(a.from), find(a.to)
		if u == v {
			continue
		}
		parent[v] = u
		components--
		cost.Add(cost, big.NewInt(a.weight))
		selected = append(selected, int64(a.ordinal))
	}
	return computationFinish(ctx, al.Inputs{"components": int64(components), "total_weight": cost.String(), "edge_ordinals": selected})
}
func exactLCS(ctx context.Context, in al.Inputs) (any, error) {
	x, e := computationInts(ctx, in["left"], 512, true)
	if e != nil {
		return nil, e
	}
	y, e := computationInts(ctx, in["right"], 512, true)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	n, m := len(x), len(y)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := m - 1; j >= 0; j-- {
			if x[i] == y[j] {
				dp[i][j] = 1 + dp[i+1][j+1]
			} else {
				dp[i][j] = max(dp[i+1][j], dp[i][j+1])
			}
		}
	}
	pairs := []any{}
	for i, j := 0, 0; i < n && j < m; {
		if x[i] == y[j] {
			pairs = append(pairs, al.Inputs{"left_ordinal": int64(i), "right_ordinal": int64(j)})
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			i++
		} else {
			j++
		}
	}
	return computationFinish(ctx, al.Inputs{"length": int64(dp[0][0]), "matches": pairs})
}
func exactSegments(ctx context.Context, in al.Inputs) (any, error) {
	x, e := computationInts(ctx, in["samples"], 128, false)
	if e != nil {
		return nil, e
	}
	k, ok := in["segment_count"].(int64)
	if len(in) != 2 || !ok || k < 1 || k > 16 || k > int64(len(x)) {
		return nil, al.Reject(al.Invalid)
	}
	n := len(x)
	sum, sq := make([]big.Int, n+1), make([]big.Int, n+1)
	for i, v := range x {
		a := big.NewInt(v)
		sum[i+1].Add(&sum[i], a)
		sq[i+1].Add(&sq[i], a.Mul(a, a))
	}
	segment := func(a, b int) (*big.Rat, *big.Rat) {
		s := new(big.Int).Sub(&sum[b], &sum[a])
		q := new(big.Int).Sub(&sq[b], &sq[a])
		l := big.NewInt(int64(b - a))
		numerator := new(big.Int).Sub(new(big.Int).Mul(l, q), new(big.Int).Mul(s, s))
		return new(big.Rat).SetFrac(s, l), new(big.Rat).SetFrac(numerator, l)
	}
	dp := make([][]*big.Rat, int(k)+1)
	prev := make([][]int, int(k)+1)
	for i := range dp {
		dp[i] = make([]*big.Rat, n+1)
		prev[i] = make([]int, n+1)
	}
	dp[0][0] = new(big.Rat)
	for count := 1; count <= int(k); count++ {
		for end := count; end <= n; end++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			for start := count - 1; start < end; start++ {
				if dp[count-1][start] == nil {
					continue
				}
				_, cost := segment(start, end)
				cost.Add(cost, dp[count-1][start])
				if dp[count][end] == nil || cost.Cmp(dp[count][end]) < 0 {
					dp[count][end] = cost
					prev[count][end] = start
				}
			}
		}
	}
	out := []any{}
	end := n
	for count := int(k); count > 0; count-- {
		start := prev[count][end]
		mean, sse := segment(start, end)
		out = append(out, al.Inputs{"start": int64(start), "end": int64(end), "mean": computationRatio(mean), "sse": computationRatio(sse)})
		end = start
	}
	slices.Reverse(out)
	return computationFinish(ctx, al.Inputs{"total_sse": computationRatio(dp[int(k)][n]), "segments": out})
}

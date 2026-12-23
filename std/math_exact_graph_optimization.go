package std

import (
	"context"
	"math/big"
	"math/bits"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactGraphOptimization(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "math.weighted_spanning_tree_sum_int", Version: "1.0.0", Inputs: al.Ports{"node_count": al.Int, "edges": al.Records}, Output: al.String, Effect: al.Pure}, Apply: graph24TreeSum},
		{Descriptor: al.Spec{Name: "math.network_effective_resistance_int", Version: "1.0.0", Inputs: al.Ports{"node_count": al.Int, "edges": al.Records, "source": al.Int, "target": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: graph24Resistance},
		{Descriptor: al.Spec{Name: "optimization.minimum_graph_coloring_int", Version: "1.0.0", Inputs: al.Ports{"node_count": al.Int, "edges": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: graph24Color},
		{Descriptor: al.Spec{Name: "optimization.maximum_weight_clique_int", Version: "1.0.0", Inputs: al.Ports{"weights": al.Array, "edges": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: graph24Clique},
		{Descriptor: al.Spec{Name: "optimization.maximum_weight_cut_int", Version: "1.0.0", Inputs: al.Ports{"node_count": al.Int, "edges": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: graph24Cut},
		{Descriptor: al.Spec{Name: "optimization.minimum_feedback_vertex_set_int", Version: "1.0.0", Inputs: al.Ports{"weights": al.Array, "edges": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: graph24Feedback},
	} {
		if err := r.Register(spec); err != nil {
			return err
		}
	}
	return nil
}

type graph24Edge struct {
	a, b int
	w    int64
}

func graph24Count(raw any, cap int) (int, error) {
	n, ok := raw.(int64)
	if !ok || n < 1 {
		return 0, al.Reject(al.Invalid)
	}
	if n > int64(cap) {
		return 0, al.Reject(al.Limit)
	}
	return int(n), nil
}
func graph24Edges(ctx context.Context, raw any, n int, weighted, directed bool) ([]graph24Edge, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := raw.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > n*n {
		return nil, al.Reject(al.Limit)
	}
	keys := []string{"a", "b"}
	if weighted {
		keys = append(keys, "weight")
	}
	if directed {
		keys = []string{"from", "to"}
	}
	out := make([]graph24Edge, 0, len(rows))
	seen := map[[2]int]bool{}
	for _, v := range rows {
		row, e := inferenceRow(ctx, v, keys...)
		if e != nil {
			return nil, e
		}
		a, b := row[0], row[1]
		if a < 0 || b < 0 || a >= int64(n) || b >= int64(n) || !directed && a == b {
			return nil, al.Reject(al.Invalid)
		}
		if !directed && a > b {
			a, b = b, a
		}
		key := [2]int{int(a), int(b)}
		if seen[key] {
			return nil, al.Reject(al.Conflict)
		}
		seen[key] = true
		w := int64(1)
		if weighted {
			w = row[2]
			if w <= 0 {
				return nil, al.Reject(al.Invalid)
			}
		}
		out = append(out, graph24Edge{key[0], key[1], w})
	}
	return out, nil
}
func graph24Laplacian(n int, edges []graph24Edge) [][]*big.Int {
	m := make([][]*big.Int, n)
	for i := range m {
		m[i] = make([]*big.Int, n)
		for j := range m[i] {
			m[i][j] = new(big.Int)
		}
	}
	for _, e := range edges {
		w := big.NewInt(e.w)
		m[e.a][e.a].Add(m[e.a][e.a], w)
		m[e.b][e.b].Add(m[e.b][e.b], w)
		m[e.a][e.b].Sub(m[e.a][e.b], w)
		m[e.b][e.a].Sub(m[e.b][e.a], w)
	}
	return m
}
func graph24TreeSum(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	n, e := graph24Count(in["node_count"], 16)
	if e != nil {
		return nil, e
	}
	edges, e := graph24Edges(ctx, in["edges"], n, true, false)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	if n == 1 {
		return inferenceFinish(ctx, "1")
	}
	m := graph24Laplacian(n, edges)
	a := make([][]*big.Rat, n-1)
	for i := range a {
		a[i] = make([]*big.Rat, n-1)
		for j := range a[i] {
			a[i][j] = new(big.Rat).SetInt(m[i][j])
		}
	}
	piv, det, e := algebraReduce(ctx, a, n-1)
	if e != nil {
		return nil, e
	}
	if len(piv) < n-1 {
		return inferenceFinish(ctx, "0")
	}
	if !det.IsInt() || det.Sign() < 0 {
		return nil, al.Reject(al.Failed)
	}
	return inferenceFinish(ctx, det.Num().String())
}
func graph24Resistance(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	n, e := graph24Count(in["node_count"], 16)
	if e != nil {
		return nil, e
	}
	edges, e := graph24Edges(ctx, in["edges"], n, true, false)
	if e != nil {
		return nil, e
	}
	s, sok := in["source"].(int64)
	t, tok := in["target"].(int64)
	if len(in) != 4 || !sok || !tok || s < 0 || t < 0 || s >= int64(n) || t >= int64(n) {
		return nil, al.Reject(al.Invalid)
	}
	if s == t {
		return inferenceFinish(ctx, al.Inputs{"connected": true, "resistance": inferenceRat(big.NewRat(0, 1))})
	}
	connected := make([]bool, n)
	connected[s] = true
	for changed := true; changed; {
		changed = false
		for _, e := range edges {
			if connected[e.a] != connected[e.b] {
				connected[e.a], connected[e.b] = true, true
				changed = true
			}
		}
	}
	if !connected[t] {
		return inferenceFinish(ctx, al.Inputs{"connected": false, "resistance": nil})
	}
	lap := graph24Laplacian(n, edges)
	idx := []int{}
	sourceIndex := 0
	for i, v := range connected {
		if v && int64(i) != t {
			if int64(i) == s {
				sourceIndex = len(idx)
			}
			idx = append(idx, i)
		}
	}
	k := len(idx)
	m := make([][]*big.Rat, k)
	for i, u := range idx {
		m[i] = make([]*big.Rat, k+1)
		for j, v := range idx {
			m[i][j] = new(big.Rat).SetInt(lap[u][v])
		}
		m[i][k] = new(big.Rat)
		if int64(u) == s {
			m[i][k].SetInt64(1)
		}
	}
	piv, _, e := algebraReduce(ctx, m, k)
	if e != nil {
		return nil, e
	}
	if len(piv) != k || m[sourceIndex][k].Sign() <= 0 {
		return nil, al.Reject(al.Failed)
	}
	return inferenceFinish(ctx, al.Inputs{"connected": true, "resistance": inferenceRat(m[sourceIndex][k])})
}
func graph24Adj(n int, edges []graph24Edge, directed bool) []uint32 {
	adj := make([]uint32, n)
	for _, e := range edges {
		adj[e.a] |= 1 << e.b
		if !directed {
			adj[e.b] |= 1 << e.a
		}
	}
	return adj
}
func graph24Color(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	n, e := graph24Count(in["node_count"], 10)
	if e != nil {
		return nil, e
	}
	edges, e := graph24Edges(ctx, in["edges"], n, false, false)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	adj := graph24Adj(n, edges, false)
	color := make([]int, n)
	for k := 1; k <= n; k++ {
		var visit func(int, int) (bool, error)
		visit = func(v, used int) (bool, error) {
			if ctx.Err() != nil {
				return false, al.Reject(al.Canceled)
			}
			if v == n {
				return true, nil
			}
			for c := 0; c < min(k, used+1); c++ {
				valid := true
				for u := 0; u < v; u++ {
					if adj[v]&(1<<u) != 0 && color[u] == c {
						valid = false
						break
					}
				}
				if !valid {
					continue
				}
				color[v] = c
				ok, e := visit(v+1, max(used, c+1))
				if e != nil {
					return false, e
				}
				if ok {
					return true, nil
				}
			}
			return false, nil
		}
		ok, e := visit(0, 0)
		if e != nil {
			return nil, e
		}
		if ok {
			out := make([]any, n)
			for i, c := range color {
				out[i] = int64(c)
			}
			return inferenceFinish(ctx, al.Inputs{"color_count": int64(k), "colors": out})
		}
	}
	return nil, al.Reject(al.Failed)
}
func graph24Ordinals(mask uint32, n int) []any {
	out := []any{}
	for i := 0; i < n; i++ {
		if mask&(1<<i) != 0 {
			out = append(out, int64(i))
		}
	}
	return out
}
func graph24Clique(ctx context.Context, in al.Inputs) (any, error) {
	w, e := algebraInts(ctx, in["weights"], 18)
	if e != nil {
		return nil, e
	}
	n := len(w)
	edges, e := graph24Edges(ctx, in["edges"], n, false, false)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	for _, x := range w {
		if x < 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	adj := graph24Adj(n, edges, false)
	best := new(big.Int)
	var winner uint32
	var visit func(int, uint32, *big.Int) error
	visit = func(i int, mask uint32, cost *big.Int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if i == n {
			if cost.Cmp(best) > 0 {
				best = new(big.Int).Set(cost)
				winner = mask
			}
			return nil
		}
		if e := visit(i+1, mask, cost); e != nil {
			return e
		}
		if mask&^adj[i] == 0 {
			return visit(i+1, mask|(1<<i), new(big.Int).Add(cost, big.NewInt(w[i])))
		}
		return nil
	}
	if e := visit(0, 0, new(big.Int)); e != nil {
		return nil, e
	}
	return inferenceFinish(ctx, al.Inputs{"weight": best.String(), "ordinals": graph24Ordinals(winner, n)})
}
func graph24Cut(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	n, e := graph24Count(in["node_count"], 16)
	if e != nil {
		return nil, e
	}
	edges, e := graph24Edges(ctx, in["edges"], n, true, false)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	prior := make([][]graph24Edge, n)
	for _, e := range edges {
		prior[e.b] = append(prior[e.b], e)
	}
	best := new(big.Int)
	var winner uint32
	var visit func(int, uint32, *big.Int) error
	visit = func(i int, mask uint32, cost *big.Int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if i == n {
			if cost.Cmp(best) > 0 {
				best = new(big.Int).Set(cost)
				winner = mask
			}
			return nil
		}
		for side := uint32(0); side < 2; side++ {
			next := new(big.Int).Set(cost)
			for _, e := range prior[i] {
				if (mask>>e.a)&1 != side {
					next.Add(next, big.NewInt(e.w))
				}
			}
			if e := visit(i+1, mask|(side<<i), next); e != nil {
				return e
			}
		}
		return nil
	}
	// Fix node zero on side zero: cut complements have equal weight and
	// lexicographically earlier membership mask has zero at node zero.
	if e := visit(1, 0, new(big.Int)); e != nil {
		return nil, e
	}
	return inferenceFinish(ctx, al.Inputs{"weight": best.String(), "side_one": graph24Ordinals(winner, n)})
}
func graph24Feedback(ctx context.Context, in al.Inputs) (any, error) {
	w, e := algebraInts(ctx, in["weights"], 14)
	if e != nil {
		return nil, e
	}
	n := len(w)
	edges, e := graph24Edges(ctx, in["edges"], n, false, true)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	for _, x := range w {
		if x < 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	adj := graph24Adj(n, edges, true)
	all := (uint32(1) << n) - 1
	acyclic := func(removed uint32) bool {
		remain := all &^ removed
		degree := make([]int, n)
		for u := 0; u < n; u++ {
			if remain&(1<<u) != 0 {
				for v := adj[u] & remain; v != 0; v &= v - 1 {
					degree[bits.TrailingZeros32(v)]++
				}
			}
		}
		queue := []int{}
		for i, d := range degree {
			if d == 0 && remain&(1<<i) != 0 {
				queue = append(queue, i)
			}
		}
		count := 0
		for j := 0; j < len(queue); j++ {
			u := queue[j]
			count++
			for v := adj[u] & remain; v != 0; v &= v - 1 {
				k := bits.TrailingZeros32(v)
				degree[k]--
				if degree[k] == 0 {
					queue = append(queue, k)
				}
			}
		}
		return count == bits.OnesCount32(remain)
	}
	var best *big.Int
	var winner uint32
	var visit func(int, uint32, *big.Int) error
	visit = func(i int, removed uint32, cost *big.Int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if best != nil && cost.Cmp(best) >= 0 {
			return nil
		}
		if i == n {
			if acyclic(removed) {
				best = new(big.Int).Set(cost)
				winner = removed
			}
			return nil
		}
		if e := visit(i+1, removed, cost); e != nil {
			return e
		}
		return visit(i+1, removed|(1<<i), new(big.Int).Add(cost, big.NewInt(w[i])))
	}
	if e := visit(0, 0, new(big.Int)); e != nil {
		return nil, e
	}
	return inferenceFinish(ctx, al.Inputs{"weight": best.String(), "ordinals": graph24Ordinals(winner, n)})
}

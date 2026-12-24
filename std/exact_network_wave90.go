package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerNetworkWave90(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "graph.undirected_shortest_path_betweenness_int", Version: "1.0.0", Inputs: al.Ports{"node_count": al.Int, "edges": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: n90Between},
		{Descriptor: al.Spec{Name: "graph.undirected_harmonic_distance_profile_int", Version: "1.0.0", Inputs: al.Ports{"node_count": al.Int, "edges": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: n90Harmonic},
		{Descriptor: al.Spec{Name: "graph.undirected_katz_centrality_exact_int", Version: "1.0.0", Inputs: al.Ports{"node_count": al.Int, "edges": al.Records, "alpha_numerator": al.Int, "alpha_denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: n90Katz},
		{Descriptor: al.Spec{Name: "graph.directed_pagerank_exact_int", Version: "1.0.0", Inputs: al.Ports{"node_count": al.Int, "edges": al.Records, "damping_numerator": al.Int, "damping_denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: n90PageRank},
		{Descriptor: al.Spec{Name: "graph.undirected_partition_modularity_int", Version: "1.0.0", Inputs: al.Ports{"node_count": al.Int, "edges": al.Records, "labels": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: n90Modularity},
		{Descriptor: al.Spec{Name: "graph.undirected_greedy_modularity_merge_int", Version: "1.0.0", Inputs: al.Ports{"node_count": al.Int, "edges": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: n90Greedy},
		{Descriptor: al.Spec{Name: "graph.undirected_minimum_normalized_cut_int", Version: "1.0.0", Inputs: al.Ports{"node_count": al.Int, "edges": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: n90Cut},
		{Descriptor: al.Spec{Name: "graph.undirected_edge_truss_numbers_int", Version: "1.0.0", Inputs: al.Ports{"node_count": al.Int, "edges": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: n90Truss},
		{Descriptor: al.Spec{Name: "graph.directed_induced_triad_census_int", Version: "1.0.0", Inputs: al.Ports{"node_count": al.Int, "edges": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: n90Triad},
		{Descriptor: al.Spec{Name: "graph.undirected_burt_constraint_int", Version: "1.0.0", Inputs: al.Ports{"node_count": al.Int, "edges": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: n90Burt},
		{Descriptor: al.Spec{Name: "graph.undirected_degree_assortativity_int", Version: "1.0.0", Inputs: al.Ports{"node_count": al.Int, "edges": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: n90Assort},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}

type n90Edge struct{ u, v int }
type n90Graph struct {
	n         int
	edges     []n90Edge
	adj       [][]bool
	neighbors [][]int
}

func n90Read(ctx context.Context, in al.Inputs, max int, directed bool) (n90Graph, error) {
	if ctx.Err() != nil {
		return n90Graph{}, al.Reject(al.Canceled)
	}
	n, ok := s82Int(in, "node_count")
	if !ok || n < 1 {
		return n90Graph{}, al.Reject(al.Invalid)
	}
	if n > int64(max) {
		return n90Graph{}, al.Reject(al.Limit)
	}
	g := n90Graph{n: int(n), adj: make([][]bool, n), neighbors: make([][]int, n)}
	for i := range g.adj {
		g.adj[i] = make([]bool, n)
	}
	raw, ok := in["edges"].([]any)
	if !ok {
		return g, al.Reject(al.Invalid)
	}
	if len(raw) > 512 {
		return g, al.Reject(al.Limit)
	}
	for _, r := range raw {
		x, e := inferenceRow(ctx, r, "from", "to")
		if e != nil {
			return g, e
		}
		u, v := x[0], x[1]
		if u < 0 || u >= n || v < 0 || v >= n || u == v || g.adj[u][v] {
			return g, al.Reject(al.Invalid)
		}
		g.adj[u][v] = true
		g.neighbors[u] = append(g.neighbors[u], int(v))
		if !directed {
			g.adj[v][u] = true
			g.neighbors[v] = append(g.neighbors[v], int(u))
			if u > v {
				u, v = v, u
			}
		}
		g.edges = append(g.edges, n90Edge{int(u), int(v)})
	}
	sort.Slice(g.edges, func(i, j int) bool {
		a, b := g.edges[i], g.edges[j]
		if a.u != b.u {
			return a.u < b.u
		}
		return a.v < b.v
	})
	for i := range g.neighbors {
		sort.Ints(g.neighbors[i])
	}
	return g, nil
}
func n90BFS(g n90Graph, s int) ([]int, []int, [][]int, []*big.Int) {
	d := make([]int, g.n)
	pred := make([][]int, g.n)
	ways := make([]*big.Int, g.n)
	for i := range d {
		d[i] = -1
		ways[i] = new(big.Int)
	}
	d[s] = 0
	ways[s].SetInt64(1)
	q := []int{s}
	for k := 0; k < len(q); k++ {
		v := q[k]
		for _, u := range g.neighbors[v] {
			if d[u] < 0 {
				d[u] = d[v] + 1
				q = append(q, u)
			}
			if d[u] == d[v]+1 {
				ways[u].Add(ways[u], ways[v])
				pred[u] = append(pred[u], v)
			}
		}
	}
	return d, q, pred, ways
}
func n90Between(ctx context.Context, in al.Inputs) (any, error) {
	g, e := n90Read(ctx, in, 64, false)
	if e != nil {
		return nil, e
	}
	vertices := f86Zeros(g.n)
	scores := map[n90Edge]*big.Rat{}
	for _, e := range g.edges {
		scores[e] = r80R(0)
	}
	for s := 0; s < g.n; s++ {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		_, order, pred, ways := n90BFS(g, s)
		delta := f86Zeros(g.n)
		for i := len(order) - 1; i >= 0; i-- {
			w := order[i]
			for _, v := range pred[w] {
				ratio := new(big.Rat).SetFrac(ways[v], ways[w])
				c := r80Mul(ratio, r80Add(r80R(1), delta[w]))
				delta[v].Add(delta[v], c)
				u, z := v, w
				if u > z {
					u, z = z, u
				}
				scores[n90Edge{u, z}].Add(scores[n90Edge{u, z}], c)
			}
			if w != s {
				vertices[w].Add(vertices[w], delta[w])
			}
		}
	}
	for _, v := range vertices {
		v.Quo(v, r80R(2))
	}
	out := []any{}
	for _, e := range g.edges {
		out = append(out, map[string]any{"from": int64(e.u), "to": int64(e.v), "betweenness": r80Div(scores[e], r80R(2)).RatString()})
	}
	return wave12Finish(ctx, map[string]any{"vertex_betweenness": r80Wire(vertices), "edge_betweenness": out})
}
func n90Harmonic(ctx context.Context, in al.Inputs) (any, error) {
	g, e := n90Read(ctx, in, 64, false)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for s := 0; s < g.n; s++ {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		d, _, _, _ := n90BFS(g, s)
		z := r80R(0)
		reach, far := int64(0), int64(0)
		for _, v := range d {
			if v > 0 {
				reach++
				if int64(v) > far {
					far = int64(v)
				}
				z.Add(z, new(big.Rat).SetFrac64(1, int64(v)))
			}
		}
		out = append(out, map[string]any{"node": int64(s), "harmonic_centrality": z.RatString(), "reachable_other_count": reach, "component_eccentricity": far})
	}
	return wave12Finish(ctx, map[string]any{"nodes": out})
}
func n90Ratio(in al.Inputs, prefix string) (*big.Rat, error) {
	a, ok := s82Int(in, prefix+"_numerator")
	b, bok := s82Int(in, prefix+"_denominator")
	if !ok || !bok || a < 0 || b <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	return new(big.Rat).SetFrac64(a, b), nil
}
func n90Katz(ctx context.Context, in al.Inputs) (any, error) {
	g, e := n90Read(ctx, in, 16, false)
	if e != nil {
		return nil, e
	}
	alpha, e := n90Ratio(in, "alpha")
	if e != nil {
		return nil, e
	}
	max := 0
	for _, v := range g.neighbors {
		if len(v) > max {
			max = len(v)
		}
	}
	if r80Mul(alpha, r80R(int64(max))).Cmp(r80R(1)) >= 0 {
		return r80Err(al.Invalid)
	}
	a := t68Matrix(g.n)
	b := f86Ones(g.n)
	for i := range a {
		a[i][i].SetInt64(1)
		for _, j := range g.neighbors[i] {
			a[i][j].Neg(alpha)
		}
	}
	z, e := t68Solve(ctx, a, b)
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, map[string]any{"centrality": r80Wire(z)})
}
func n90PageRank(ctx context.Context, in al.Inputs) (any, error) {
	g, e := n90Read(ctx, in, 16, true)
	if e != nil {
		return nil, e
	}
	d, e := n90Ratio(in, "damping")
	if e != nil {
		return nil, e
	}
	if d.Cmp(r80R(1)) >= 0 {
		return r80Err(al.Invalid)
	}
	a := t68Matrix(g.n)
	b := f86Zeros(g.n)
	for i := range a {
		a[i][i].SetInt64(1)
		b[i].Set(r80Div(r80Sub(r80R(1), d), r80R(int64(g.n))))
	}
	for j, s := range g.neighbors {
		neighbors := s
		if len(s) == 0 {
			neighbors = f86All(g.n)
		}
		p := r80Div(d, r80R(int64(len(neighbors))))
		for _, i := range neighbors {
			a[i][j].Sub(a[i][j], p)
		}
	}
	z, e := t68Solve(ctx, a, b)
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, map[string]any{"probabilities": r80Wire(z)})
}
func n90Partition(g n90Graph, labels []int64) (*big.Rat, []any) {
	type stats struct {
		inner, volume int64
		nodes         []any
	}
	groups := map[int64]*stats{}
	for i, v := range labels {
		p := groups[v]
		if p == nil {
			p = &stats{}
			groups[v] = p
		}
		p.nodes = append(p.nodes, int64(i))
		p.volume += int64(len(g.neighbors[i]))
	}
	for _, e := range g.edges {
		if labels[e.u] == labels[e.v] {
			groups[labels[e.u]].inner++
		}
	}
	keys := []int64{}
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	rows := []any{}
	m := int64(len(g.edges))
	score := r80R(0)
	for _, k := range keys {
		p := groups[k]
		v := r80Sub(new(big.Rat).SetFrac64(p.inner, m), r80Sq(new(big.Rat).SetFrac64(p.volume, 2*m)))
		score.Add(score, v)
		rows = append(rows, map[string]any{"label": k, "nodes": p.nodes, "internal_edges": p.inner, "volume": p.volume, "contribution": v.RatString()})
	}
	return score, rows
}
func n90Modularity(ctx context.Context, in al.Inputs) (any, error) {
	g, e := n90Read(ctx, in, 64, false)
	if e != nil {
		return nil, e
	}
	if len(g.edges) == 0 {
		return r80Err(al.Invalid)
	}
	labels, e := r80Ints(ctx, in["labels"], g.n, g.n)
	if e != nil {
		return nil, e
	}
	score, groups := n90Partition(g, labels)
	return wave12Finish(ctx, map[string]any{"modularity": score.RatString(), "groups": groups})
}
func n90Greedy(ctx context.Context, in al.Inputs) (any, error) {
	g, e := n90Read(ctx, in, 64, false)
	if e != nil {
		return nil, e
	}
	if len(g.edges) == 0 {
		return r80Err(al.Invalid)
	}
	labels := make([]int64, g.n)
	for i := range labels {
		labels[i] = int64(i)
	}
	initial, groups := n90Partition(g, labels)
	score := new(big.Rat).Set(initial)
	out := []any{}
	m := int64(len(g.edges))
	for {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		volume := map[int64]int64{}
		cross := map[[2]int64]int64{}
		for i, v := range labels {
			volume[v] += int64(len(g.neighbors[i]))
		}
		for _, e := range g.edges {
			u, v := labels[e.u], labels[e.v]
			if u == v {
				continue
			}
			if u > v {
				u, v = v, u
			}
			cross[[2]int64{u, v}]++
		}
		keys := []int64{}
		for k := range volume {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
		best := r80R(0)
		var pair [2]int64
		for i, u := range keys {
			for _, v := range keys[i+1:] {
				gain := r80Sub(new(big.Rat).SetFrac64(cross[[2]int64{u, v}], m), new(big.Rat).SetFrac64(volume[u]*volume[v], 2*m*m))
				if gain.Cmp(best) > 0 {
					best, pair = gain, [2]int64{u, v}
				}
			}
		}
		if best.Sign() <= 0 {
			break
		}
		for i, v := range labels {
			if v == pair[1] {
				labels[i] = pair[0]
			}
		}
		score.Add(score, best)
		out = append(out, map[string]any{"left_label": pair[0], "right_label": pair[1], "gain": best.RatString(), "modularity": score.RatString()})
	}
	actual, groups := n90Partition(g, labels)
	if score.Cmp(actual) != 0 {
		return r80Err(al.Invalid)
	}
	return wave12Finish(ctx, map[string]any{"initial_modularity": initial.RatString(), "merges": out, "modularity": score.RatString(), "groups": groups})
}
func n90Cut(ctx context.Context, in al.Inputs) (any, error) {
	g, e := n90Read(ctx, in, 16, false)
	if e != nil {
		return nil, e
	}
	if g.n < 2 || len(g.edges) == 0 {
		return r80Err(al.Invalid)
	}
	all := 1 << g.n
	var best *big.Rat
	bestMask := 0
	var bc, bv, bw int64
	total := int64(2 * len(g.edges))
	for mask := 1; mask < all-1; mask += 2 {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		v, c := int64(0), int64(0)
		for i, s := range g.neighbors {
			if mask&(1<<i) != 0 {
				v += int64(len(s))
			}
		}
		if v == 0 || v == total {
			continue
		}
		for _, e := range g.edges {
			if (mask&(1<<e.u) == 0) != (mask&(1<<e.v) == 0) {
				c++
			}
		}
		w := total - v
		z := r80Add(new(big.Rat).SetFrac64(c, v), new(big.Rat).SetFrac64(c, w))
		if best == nil || z.Cmp(best) < 0 {
			best, bestMask, bc, bv, bw = z, mask, c, v, w
		}
	}
	if best == nil {
		return r80Err(al.Invalid)
	}
	left, right := []int{}, []int{}
	for i := 0; i < g.n; i++ {
		if bestMask&(1<<i) != 0 {
			left = append(left, i)
		} else {
			right = append(right, i)
		}
	}
	return wave12Finish(ctx, map[string]any{"left": r80Ord(left), "right": r80Ord(right), "cut_edges": bc, "left_volume": bv, "right_volume": bw, "normalized_cut": best.RatString()})
}
func n90Truss(ctx context.Context, in al.Inputs) (any, error) {
	g, e := n90Read(ctx, in, 64, false)
	if e != nil {
		return nil, e
	}
	alive := len(g.edges)
	nums := map[n90Edge]int64{}
	k := 3
	for alive > 0 {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		remove := []n90Edge{}
		for _, e := range g.edges {
			if !g.adj[e.u][e.v] {
				continue
			}
			support := 0
			for w := 0; w < g.n; w++ {
				if g.adj[e.u][w] && g.adj[e.v][w] {
					support++
				}
			}
			if support < k-2 {
				remove = append(remove, e)
			}
		}
		if len(remove) == 0 {
			k++
			continue
		}
		for _, e := range remove {
			g.adj[e.u][e.v], g.adj[e.v][e.u] = false, false
			nums[e] = int64(k - 1)
			alive--
		}
	}
	out := []any{}
	for _, e := range g.edges {
		out = append(out, map[string]any{"from": int64(e.u), "to": int64(e.v), "truss_number": nums[e]})
	}
	return wave12Finish(ctx, map[string]any{"edges": out})
}

var n90Perms = [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}}

func n90Mask(adj func(int, int) bool, p [3]int) int {
	mask, bit := 0, 0
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			if i == j {
				continue
			}
			if adj(p[i], p[j]) {
				mask |= 1 << bit
			}
			bit++
		}
	}
	return mask
}
func n90Canonical(adj func(int, int) bool) int {
	best := 64
	for _, p := range n90Perms {
		v := n90Mask(adj, p)
		if v < best {
			best = v
		}
	}
	return best
}
func n90Triad(ctx context.Context, in al.Inputs) (any, error) {
	g, e := n90Read(ctx, in, 40, true)
	if e != nil {
		return nil, e
	}
	counts := map[int]int64{}
	for m := 0; m < 64; m++ {
		mask := m
		c := n90Canonical(func(i, j int) bool {
			bit := 2*i + j
			if j > i {
				bit--
			}
			return mask&(1<<bit) != 0
		})
		counts[c] = 0
	}
	for i := 0; i < g.n; i++ {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		for j := i + 1; j < g.n; j++ {
			for k := j + 1; k < g.n; k++ {
				nodes := [3]int{i, j, k}
				c := n90Canonical(func(i, j int) bool { return g.adj[nodes[i]][nodes[j]] })
				counts[c]++
			}
		}
	}
	keys := []int{}
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	out := []any{}
	for _, k := range keys {
		out = append(out, map[string]any{"canonical_mask": int64(k), "count": counts[k]})
	}
	return wave12Finish(ctx, map[string]any{"triads": out})
}
func n90Burt(ctx context.Context, in al.Inputs) (any, error) {
	g, e := n90Read(ctx, in, 64, false)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for i, s := range g.neighbors {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		if len(s) == 0 {
			out = append(out, nil)
			continue
		}
		p := new(big.Rat).SetFrac64(1, int64(len(s)))
		z := r80R(0)
		for _, j := range s {
			v := new(big.Rat).Set(p)
			for _, q := range s {
				if g.adj[q][j] {
					v.Add(v, r80Div(p, r80R(int64(len(g.neighbors[q])))))
				}
			}
			z.Add(z, r80Sq(v))
		}
		_ = i
		out = append(out, z.RatString())
	}
	return wave12Finish(ctx, map[string]any{"constraints": out})
}
func n90Assort(ctx context.Context, in al.Inputs) (any, error) {
	g, e := n90Read(ctx, in, 64, false)
	if e != nil {
		return nil, e
	}
	m := int64(len(g.edges))
	var result any
	if m > 0 {
		sum, ss, cross := int64(0), int64(0), int64(0)
		for _, e := range g.edges {
			a, b := int64(len(g.neighbors[e.u])), int64(len(g.neighbors[e.v]))
			sum += a + b
			ss += a*a + b*b
			cross += 2 * a * b
		}
		N := 2 * m
		den := N*ss - sum*sum
		if den > 0 {
			result = new(big.Rat).SetFrac64(N*cross-sum*sum, den).RatString()
		}
	}
	return wave12Finish(ctx, map[string]any{"degree_assortativity": result})
}

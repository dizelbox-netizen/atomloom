package std

import (
	"context"
	"math/bits"
	"slices"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	graph50NodeLimit  = 128
	graph50EdgeLimit  = 1024
	graph50CountLimit = 18
	graph50IDLimit    = 128
)

// These operations consume only finite topology supplied by the caller. They
// neither access a real network nor infer reliability from unobserved edges.
func registerGraphDiagnosticsWave50(r *al.Registry) error {
	graphPorts := al.Ports{"nodes": al.Array, "edges": al.Records}
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "graph.undirected_cut_failures_int", Version: "1.0.0", Inputs: graphPorts, Output: al.Object, Effect: al.Pure}, Apply: graph50Cut},
		{Descriptor: al.Spec{Name: "graph.undirected_core_numbers_int", Version: "1.0.0", Inputs: graphPorts, Output: al.Records, Effect: al.Pure}, Apply: graph50Core},
		{Descriptor: al.Spec{Name: "graph.undirected_bipartite_witness", Version: "1.0.0", Inputs: graphPorts, Output: al.Object, Effect: al.Pure}, Apply: graph50Bipartite},
		{Descriptor: al.Spec{Name: "graph.undirected_euler_trail", Version: "1.0.0", Inputs: graphPorts, Output: al.Object, Effect: al.Pure}, Apply: graph50Euler},
		{Descriptor: al.Spec{Name: "graph.dag_minimum_chain_cover", Version: "1.0.0", Inputs: graphPorts, Output: al.Object, Effect: al.Pure}, Apply: graph50ChainCover},
		{Descriptor: al.Spec{Name: "graph.dag_topological_order_count_int", Version: "1.0.0", Inputs: graphPorts, Output: al.Int, Effect: al.Pure}, Apply: graph50TopoCount},
		{Descriptor: al.Spec{Name: "graph.bipartite_minimum_vertex_cover", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array, "edges": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: graph50VertexCover},
		{Descriptor: al.Spec{Name: "graph.directed_immediate_dominators", Version: "1.0.0", Inputs: al.Ports{"nodes": al.Array, "edges": al.Records, "start": al.String}, Output: al.Records, Effect: al.Pure}, Apply: graph50Dominators},
		{Descriptor: al.Spec{Name: "graph.dag_maximum_antichain", Version: "1.0.0", Inputs: graphPorts, Output: al.Object, Effect: al.Pure}, Apply: graph50Antichain},
	} {
		if err := r.Register(a); err != nil {
			return err
		}
	}
	return nil
}

type graph50Edge struct{ a, b int }
type graph50 struct {
	ids     []string
	edges   []graph50Edge
	out, in [][]int
	by      map[string]int
}

func graph50Names(v any) ([]string, map[string]int, error) {
	raw, ok := v.([]any)
	if !ok {
		return nil, nil, al.Reject(al.Invalid)
	}
	if len(raw) > graph50NodeLimit {
		return nil, nil, al.Reject(al.Limit)
	}
	ids := make([]string, len(raw))
	by := make(map[string]int, len(raw))
	for i, value := range raw {
		id, ok := value.(string)
		if !ok || id == "" || !utf8.ValidString(id) || strings.ContainsRune(id, '\uFFFD') {
			return nil, nil, al.Reject(al.Invalid)
		}
		if len(id) > graph50IDLimit {
			return nil, nil, al.Reject(al.Limit)
		}
		if _, found := by[id]; found {
			return nil, nil, al.Reject(al.Conflict)
		}
		by[id] = i
		ids[i] = id
	}
	slices.Sort(ids)
	for i, id := range ids {
		by[id] = i
	}
	return ids, by, nil
}

func graph50Links(ctx context.Context, raw any, left, right map[string]int, from, to string, undirected, same bool) ([]graph50Edge, error) {
	rows, ok := raw.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > graph50EdgeLimit {
		return nil, al.Reject(al.Limit)
	}
	links := make([]graph50Edge, 0, len(rows))
	seen := make(map[graph50Edge]bool, len(rows))
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		a, aok := row[from].(string)
		b, bok := row[to].(string)
		x, lok := left[a]
		y, rok := right[b]
		if !aok || !bok || !lok || !rok || same && x == y {
			return nil, al.Reject(al.Invalid)
		}
		if undirected && x > y {
			x, y = y, x
		}
		link := graph50Edge{x, y}
		if seen[link] {
			return nil, al.Reject(al.Conflict)
		}
		seen[link] = true
		links = append(links, link)
	}
	slices.SortFunc(links, func(a, b graph50Edge) int {
		if a.a != b.a {
			return a.a - b.a
		}
		return a.b - b.b
	})
	return links, nil
}

func graph50Read(ctx context.Context, in al.Inputs, undirected, start bool) (graph50, error) {
	var g graph50
	if ctx.Err() != nil {
		return g, al.Reject(al.Canceled)
	}
	n := 2
	if start {
		n++
	}
	if len(in) != n {
		return g, al.Reject(al.Invalid)
	}
	if e := wave12Cap(in); e != nil {
		return g, e
	}
	var e error
	g.ids, g.by, e = graph50Names(in["nodes"])
	if e != nil {
		return g, e
	}
	g.edges, e = graph50Links(ctx, in["edges"], g.by, g.by, "from", "to", undirected, true)
	if e != nil {
		return g, e
	}
	g.out, g.in = make([][]int, len(g.ids)), make([][]int, len(g.ids))
	for _, e := range g.edges {
		g.out[e.a] = append(g.out[e.a], e.b)
		g.in[e.b] = append(g.in[e.b], e.a)
		if undirected {
			g.out[e.b] = append(g.out[e.b], e.a)
			g.in[e.a] = append(g.in[e.a], e.b)
		}
	}
	for i := range g.ids {
		slices.Sort(g.out[i])
		slices.Sort(g.in[i])
	}
	return g, nil
}

func graph50IDs(ids []string, indices []int) []any {
	out := make([]any, 0, len(indices))
	for _, i := range indices {
		out = append(out, ids[i])
	}
	return out
}

// Connected unordered pairs after temporarily removing a vertex or edge.
// Vertex failures exclude all pairs incident to the removed vertex itself.
func graph50Pairs(ctx context.Context, g graph50, removed int, skip graph50Edge) (int64, error) {
	seen := make([]bool, len(g.ids))
	if removed >= 0 {
		seen[removed] = true
	}
	var pairs int64
	for i := range g.ids {
		if ctx.Err() != nil {
			return 0, al.Reject(al.Canceled)
		}
		if seen[i] {
			continue
		}
		q := []int{i}
		seen[i] = true
		for head := 0; head < len(q); head++ {
			if ctx.Err() != nil {
				return 0, al.Reject(al.Canceled)
			}
			x := q[head]
			for _, y := range g.out[x] {
				if seen[y] || x == skip.a && y == skip.b || x == skip.b && y == skip.a {
					continue
				}
				seen[y] = true
				q = append(q, y)
			}
		}
		s := int64(len(q))
		pairs += s * (s - 1) / 2
	}
	return pairs, nil
}

func graph50Reach(ctx context.Context, g graph50, start, removed int) ([]bool, error) {
	seen := make([]bool, len(g.ids))
	if start == removed {
		return seen, nil
	}
	q := []int{start}
	seen[start] = true
	for head := 0; head < len(q); head++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, y := range g.out[q[head]] {
			if y != removed && !seen[y] {
				seen[y] = true
				q = append(q, y)
			}
		}
	}
	return seen, nil
}

func graph50Cut(ctx context.Context, in al.Inputs) (any, error) {
	g, e := graph50Read(ctx, in, true, false)
	if e != nil {
		return nil, e
	}
	base, e := graph50Pairs(ctx, g, -1, graph50Edge{-1, -1})
	if e != nil {
		return nil, e
	}
	art, bridges := []any{}, []any{}
	for i, id := range g.ids {
		seen, e := graph50Reach(ctx, g, i, -1)
		if e != nil {
			return nil, e
		}
		var incident int64
		for _, v := range seen {
			if v {
				incident++
			}
		}
		pairs, e := graph50Pairs(ctx, g, i, graph50Edge{-1, -1})
		if e != nil {
			return nil, e
		}
		if loss := base - (incident - 1) - pairs; loss > 0 {
			art = append(art, al.Inputs{"id": id, "separated_surviving_pairs": loss})
		}
	}
	for _, edge := range g.edges {
		pairs, e := graph50Pairs(ctx, g, -1, edge)
		if e != nil {
			return nil, e
		}
		if loss := base - pairs; loss > 0 {
			bridges = append(bridges, al.Inputs{"from": g.ids[edge.a], "to": g.ids[edge.b], "separated_pairs": loss})
		}
	}
	return wave12Finish(ctx, al.Inputs{"connected_pairs": base, "articulations": art, "bridges": bridges})
}

// Matula-Beck minimum degree peeling. The running max of removed degrees
// gives each vertex's largest k-core membership (including core zero).
func graph50Core(ctx context.Context, in al.Inputs) (any, error) {
	g, e := graph50Read(ctx, in, true, false)
	if e != nil {
		return nil, e
	}
	n := len(g.ids)
	deg := make([]int, n)
	dead := make([]bool, n)
	core := make([]int, n)
	for i := range g.ids {
		deg[i] = len(g.out[i])
	}
	level := 0
	for k := 0; k < n; k++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x := -1
		for i := range g.ids {
			if !dead[i] && (x < 0 || deg[i] < deg[x]) {
				x = i
			}
		}
		level = max(level, deg[x])
		core[x] = level
		dead[x] = true
		for _, y := range g.out[x] {
			if !dead[y] {
				deg[y]--
			}
		}
	}
	out := make([]any, 0, n)
	for i, id := range g.ids {
		out = append(out, al.Inputs{"id": id, "core": int64(core[i])})
	}
	return wave12Finish(ctx, out)
}

// BFS coloring, with an actual closed odd walk through the conflicting edge.
// The two BFS parent paths are trimmed to their first common ancestor, so
// the witness is a simple odd cycle, not merely an arbitrary closed walk.
func graph50Bipartite(ctx context.Context, in al.Inputs) (any, error) {
	g, e := graph50Read(ctx, in, true, false)
	if e != nil {
		return nil, e
	}
	n := len(g.ids)
	color := make([]int, n)
	parent := make([]int, n)
	for i := range color {
		color[i] = -1
		parent[i] = -1
	}
	for root := range g.ids {
		if color[root] >= 0 {
			continue
		}
		q := []int{root}
		color[root] = 0
		for head := 0; head < len(q); head++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			x := q[head]
			for _, y := range g.out[x] {
				if color[y] < 0 {
					color[y] = 1 - color[x]
					parent[y] = x
					q = append(q, y)
					continue
				}
				if color[y] != color[x] {
					continue
				}
				px := []int{}
				ancestor := map[int]int{}
				for v := x; v >= 0; v = parent[v] {
					ancestor[v] = len(px)
					px = append(px, v)
				}
				py := []int{}
				v := y
				for {
					if _, ok := ancestor[v]; ok {
						break
					}
					py = append(py, v)
					v = parent[v]
				}
				cycle := append([]int{}, px[:ancestor[v]+1]...)
				for k := len(py) - 1; k >= 0; k-- {
					cycle = append(cycle, py[k])
				}
				cycle = append(cycle, x)
				return wave12Finish(ctx, al.Inputs{"bipartite": false, "colors": []any{}, "odd_cycle": graph50IDs(g.ids, cycle)})
			}
		}
	}
	colors := make([]any, 0, n)
	for i, id := range g.ids {
		colors = append(colors, al.Inputs{"id": id, "color": int64(color[i])})
	}
	return wave12Finish(ctx, al.Inputs{"bipartite": true, "colors": colors, "odd_cycle": []any{}})
}

// Deterministic Hierholzer on a simple undirected topology. Isolates need
// no edge coverage; an empty edge set has the unique empty edge walk chosen.
func graph50Euler(ctx context.Context, in al.Inputs) (any, error) {
	g, e := graph50Read(ctx, in, true, false)
	if e != nil {
		return nil, e
	}
	n := len(g.ids)
	odd := []int{}
	root := -1
	for i := range g.ids {
		d := len(g.out[i])
		if d > 0 && root < 0 {
			root = i
		}
		if d%2 != 0 {
			odd = append(odd, i)
		}
	}
	if len(g.edges) == 0 {
		return wave12Finish(ctx, al.Inputs{"status": "empty", "trail": []any{}, "odd_vertices": []any{}})
	}
	if len(odd) == 2 {
		root = odd[0]
	}
	seen, e := graph50Reach(ctx, g, root, -1)
	if e != nil {
		return nil, e
	}
	for i := range g.ids {
		if len(g.out[i]) > 0 && !seen[i] {
			return wave12Finish(ctx, al.Inputs{"status": "disconnected", "trail": []any{}, "odd_vertices": graph50IDs(g.ids, odd)})
		}
	}
	if len(odd) != 0 && len(odd) != 2 {
		return wave12Finish(ctx, al.Inputs{"status": "odd_degree", "trail": []any{}, "odd_vertices": graph50IDs(g.ids, odd)})
	}
	used := make([][]bool, n)
	for i := range used {
		used[i] = make([]bool, n)
	}
	cursor := make([]int, n)
	stack := []int{root}
	rev := make([]int, 0, len(g.edges)+1)
	for len(stack) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x := stack[len(stack)-1]
		for cursor[x] < len(g.out[x]) && used[x][g.out[x][cursor[x]]] {
			cursor[x]++
		}
		if cursor[x] == len(g.out[x]) {
			rev = append(rev, x)
			stack = stack[:len(stack)-1]
			continue
		}
		y := g.out[x][cursor[x]]
		cursor[x]++
		used[x][y] = true
		used[y][x] = true
		stack = append(stack, y)
	}
	if len(rev) != len(g.edges)+1 {
		return nil, al.Reject(al.Invalid)
	}
	slices.Reverse(rev)
	status := "trail"
	if len(odd) == 0 {
		status = "circuit"
	}
	return wave12Finish(ctx, al.Inputs{"status": status, "trail": graph50IDs(g.ids, rev), "odd_vertices": graph50IDs(g.ids, odd)})
}

func graph50Topo(ctx context.Context, g graph50) ([]int, error) {
	indeg := make([]int, len(g.ids))
	q := []int{}
	for i := range g.ids {
		indeg[i] = len(g.in[i])
		if indeg[i] == 0 {
			q = append(q, i)
		}
	}
	for head := 0; head < len(q); head++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, y := range g.out[q[head]] {
			indeg[y]--
			if indeg[y] == 0 {
				q = append(q, y)
			}
		}
	}
	if len(q) != len(g.ids) {
		return nil, al.Reject(al.Invalid)
	}
	return q, nil
}

// Deterministic augmenting-path matching with cancellation in each BFS.
// Each left prefix stays maximum; unmatched roots can be used to obtain
// a Koenig alternating-reachability witness.
func graph50Match(ctx context.Context, adj [][]int, rightCount int) ([]int, []int, error) {
	lm, rm := make([]int, len(adj)), make([]int, rightCount)
	for i := range lm {
		lm[i] = -1
	}
	for j := range rm {
		rm[j] = -1
	}
	for root := range adj {
		if ctx.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		prev := make([]int, rightCount)
		for j := range prev {
			prev[j] = -1
		}
		seen := make([]bool, len(adj))
		seen[root] = true
		q := []int{root}
		end := -1
		for head := 0; head < len(q) && end < 0; head++ {
			if ctx.Err() != nil {
				return nil, nil, al.Reject(al.Canceled)
			}
			x := q[head]
			for _, y := range adj[x] {
				if y == lm[x] || prev[y] >= 0 {
					continue
				}
				prev[y] = x
				if rm[y] < 0 {
					end = y
					break
				}
				z := rm[y]
				if !seen[z] {
					seen[z] = true
					q = append(q, z)
				}
			}
		}
		for end >= 0 {
			x := prev[end]
			old := lm[x]
			lm[x] = end
			rm[end] = x
			end = old
		}
	}
	return lm, rm, nil
}

func graph50Alternating(ctx context.Context, adj [][]int, lm, rm []int) ([]bool, []bool, error) {
	zl, zr := make([]bool, len(lm)), make([]bool, len(rm))
	q := []int{}
	for i, j := range lm {
		if j < 0 {
			zl[i] = true
			q = append(q, i)
		}
	}
	for head := 0; head < len(q); head++ {
		if ctx.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		i := q[head]
		for _, j := range adj[i] {
			if j == lm[i] || zr[j] {
				continue
			}
			zr[j] = true
			k := rm[j]
			if k >= 0 && !zl[k] {
				zl[k] = true
				q = append(q, k)
			}
		}
	}
	return zl, zr, nil
}

// Strict reachability of a validated DAG. Intervening vertices are
// deliberately not consumed by a comparable pair of chain members.
func graph50DAGClosure(ctx context.Context, g graph50) ([][]int, error) {
	if _, e := graph50Topo(ctx, g); e != nil {
		return nil, e
	}
	adj := make([][]int, len(g.ids))
	for i := range g.ids {
		seen, e := graph50Reach(ctx, g, i, -1)
		if e != nil {
			return nil, e
		}
		for j, v := range seen {
			if j != i && v {
				adj[i] = append(adj[i], j)
			}
		}
	}
	return adj, nil
}

// A minimum partition into chains of the strict reachability order, not
// into direct-edge paths. Matching on the transitive DAG gives the optimum.
func graph50ChainCover(ctx context.Context, in al.Inputs) (any, error) {
	g, e := graph50Read(ctx, in, false, false)
	if e != nil {
		return nil, e
	}
	adj, e := graph50DAGClosure(ctx, g)
	if e != nil {
		return nil, e
	}
	lm, rm, e := graph50Match(ctx, adj, len(g.ids))
	if e != nil {
		return nil, e
	}
	chains := []any{}
	for i := range g.ids {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if rm[i] >= 0 {
			continue
		}
		chain := []any{}
		for x := i; x >= 0; x = lm[x] {
			chain = append(chain, g.ids[x])
		}
		chains = append(chains, chain)
	}
	return wave12Finish(ctx, al.Inputs{"chain_count": int64(len(chains)), "chains": chains})
}

// Subset DP over ideals. Count is <=18! and therefore exact int64; cycle
// refusal is explicit (not the ambiguous zero count of a cyclic relation).
func graph50TopoCount(ctx context.Context, in al.Inputs) (any, error) {
	g, e := graph50Read(ctx, in, false, false)
	if e != nil {
		return nil, e
	}
	n := len(g.ids)
	if n > graph50CountLimit {
		return nil, al.Reject(al.Limit)
	}
	if _, e := graph50Topo(ctx, g); e != nil {
		return nil, e
	}
	req := make([]uint32, n)
	for i := range g.ids {
		for _, p := range g.in[i] {
			req[i] |= uint32(1) << p
		}
	}
	size := 1 << n
	dp := make([]int64, size)
	dp[0] = 1
	for raw := 0; raw < size; raw++ {
		if raw%256 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if dp[raw] == 0 {
			continue
		}
		mask := uint32(raw)
		for i, p := range req {
			bit := uint32(1) << i
			if mask&bit == 0 && mask&p == p {
				dp[mask|bit] += dp[raw]
			}
		}
	}
	return wave12Finish(ctx, dp[size-1])
}

func graph50VertexCover(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	if e := wave12Cap(in); e != nil {
		return nil, e
	}
	left, li, e := graph50Names(in["left"])
	if e != nil {
		return nil, e
	}
	right, ri, e := graph50Names(in["right"])
	if e != nil {
		return nil, e
	}
	edges, e := graph50Links(ctx, in["edges"], li, ri, "left", "right", false, false)
	if e != nil {
		return nil, e
	}
	adj := make([][]int, len(left))
	for _, edge := range edges {
		adj[edge.a] = append(adj[edge.a], edge.b)
	}
	lm, rm, e := graph50Match(ctx, adj, len(right))
	if e != nil {
		return nil, e
	}
	zl, zr, e := graph50Alternating(ctx, adj, lm, rm)
	if e != nil {
		return nil, e
	}
	cl, cr, matching := []any{}, []any{}, []any{}
	for i, id := range left {
		if !zl[i] {
			cl = append(cl, id)
		}
		if lm[i] >= 0 {
			matching = append(matching, al.Inputs{"left": id, "right": right[lm[i]]})
		}
	}
	for j, id := range right {
		if zr[j] {
			cr = append(cr, id)
		}
	}
	return wave12Finish(ctx, al.Inputs{"left_cover": cl, "right_cover": cr, "cover_size": int64(len(cl) + len(cr)), "matching": matching})
}

type graph50Bits [2]uint64

func (a *graph50Bits) set(i int)                     { a[i/64] |= uint64(1) << (i % 64) }
func (a graph50Bits) has(i int) bool                 { return a[i/64]&(uint64(1)<<(i%64)) != 0 }
func (a graph50Bits) both(b graph50Bits) graph50Bits { return graph50Bits{a[0] & b[0], a[1] & b[1]} }
func (a graph50Bits) count() int                     { return bits.OnesCount64(a[0]) + bits.OnesCount64(a[1]) }

// Standard monotone dataflow dominator sets over only root-reachable nodes.
// The chain of strict dominators is ordered by its set size.
func graph50Dominators(ctx context.Context, in al.Inputs) (any, error) {
	g, e := graph50Read(ctx, in, false, true)
	if e != nil {
		return nil, e
	}
	start, ok := in["start"].(string)
	root, found := g.by[start]
	if !ok || !found {
		return nil, al.Reject(al.Invalid)
	}
	reach, e := graph50Reach(ctx, g, root, -1)
	if e != nil {
		return nil, e
	}
	n := len(g.ids)
	sets := make([]graph50Bits, n)
	all := graph50Bits{}
	for i, v := range reach {
		if v {
			all.set(i)
		}
	}
	for i, v := range reach {
		if v {
			if i == root {
				sets[i].set(i)
			} else {
				sets[i] = all
			}
		}
	}
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		changed := false
		for i, v := range reach {
			if !v || i == root {
				continue
			}
			next := all
			for _, p := range g.in[i] {
				if reach[p] {
					next = next.both(sets[p])
				}
			}
			next.set(i)
			if next != sets[i] {
				sets[i] = next
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	out := make([]any, 0, n)
	for i, id := range g.ids {
		var immediate any
		if reach[i] && i != root {
			best := -1
			size := -1
			for j := range g.ids {
				if j != i && sets[i].has(j) {
					c := sets[j].count()
					if c > size {
						best, size = j, c
					}
				}
			}
			if best < 0 {
				return nil, al.Reject(al.Invalid)
			}
			immediate = g.ids[best]
		}
		out = append(out, al.Inputs{"id": id, "reachable": reach[i], "immediate_dominator": immediate})
	}
	return wave12Finish(ctx, out)
}

func graph50Antichain(ctx context.Context, in al.Inputs) (any, error) {
	g, e := graph50Read(ctx, in, false, false)
	if e != nil {
		return nil, e
	}
	n := len(g.ids)
	adj, e := graph50DAGClosure(ctx, g)
	if e != nil {
		return nil, e
	}
	lm, rm, e := graph50Match(ctx, adj, n)
	if e != nil {
		return nil, e
	}
	zl, zr, e := graph50Alternating(ctx, adj, lm, rm)
	if e != nil {
		return nil, e
	}
	antichain := []any{}
	matching := 0
	for i := range g.ids {
		if lm[i] >= 0 {
			matching++
		}
		if zl[i] && !zr[i] {
			antichain = append(antichain, g.ids[i])
		}
	}
	if len(antichain) != n-matching {
		return nil, al.Reject(al.Invalid)
	}
	return wave12Finish(ctx, al.Inputs{"width": int64(len(antichain)), "antichain": antichain})
}

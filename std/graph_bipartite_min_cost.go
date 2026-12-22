package std

import (
	"cmp"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	bipartiteCostSideLimit = 128
	bipartiteCostEdgeLimit = 4096
	bipartiteMaxEdgeCost   = 1_000_000_000
)

func registerBipartiteMinCost(r *al.Registry) error {
	return add(r, "graph.bipartite_match_min_cost", al.Ports{"left": al.Array, "right": al.Array, "edges": al.Records}, al.Object, bipartiteMinCost)
}

type costMatchingEdge struct {
	left, right int
	cost        int64
}
type costResidualArc struct {
	to, rev int
	cost    int64
	free    bool
}

func bipartiteMinCost(in al.Inputs) (any, error) {
	rawL, rawR, rawEdges := in["left"].([]any), in["right"].([]any), in["edges"].([]any)
	if len(rawL) > bipartiteCostSideLimit || len(rawR) > bipartiteCostSideLimit || len(rawEdges) > bipartiteCostEdgeLimit {
		return nil, al.Reject(al.Limit)
	}
	left, li, e := bipartiteIDs(rawL)
	if e != nil {
		return nil, e
	}
	right, ri, e := bipartiteIDs(rawR)
	if e != nil {
		return nil, e
	}
	edges := make([]costMatchingEdge, 0, len(rawEdges))
	seen := make(map[[2]int]struct{}, len(rawEdges))
	for _, raw := range rawEdges {
		row := raw.(al.Inputs)
		a, aOK := row["left"].(string)
		b, bOK := row["right"].(string)
		cost, cOK := row["cost"].(int64)
		i, okL := li[a]
		j, okR := ri[b]
		edge := [2]int{i, j}
		if _, dup := seen[edge]; len(row) != 3 || !aOK || !bOK || !cOK || !okL || !okR || cost < 0 || dup {
			return nil, al.Reject(al.Invalid)
		}
		if cost > bipartiteMaxEdgeCost {
			return nil, al.Reject(al.Limit)
		}
		seen[edge] = struct{}{}
		edges = append(edges, costMatchingEdge{i, j, cost})
	}
	slices.SortFunc(edges, func(a, b costMatchingEdge) int {
		if order := cmp.Compare(a.left, b.left); order != 0 {
			return order
		}
		return cmp.Compare(a.right, b.right)
	})
	const source = 0
	const leftBase = 1
	rightBase := leftBase + len(left)
	sink := rightBase + len(right)
	graph := make([][]costResidualArc, sink+1)
	add := func(a, b int, cost int64) {
		j, k := len(graph[a]), len(graph[b])
		graph[a] = append(graph[a], costResidualArc{to: b, rev: k, cost: cost, free: true})
		graph[b] = append(graph[b], costResidualArc{to: a, rev: j, cost: -cost})
	}
	for i := range left {
		add(source, leftBase+i, 0)
	}
	for _, edge := range edges {
		add(leftBase+edge.left, rightBase+edge.right, edge.cost)
	}
	for j := range right {
		add(rightBase+j, sink, 0)
	}
	if e := bipartiteMinCostAugment(graph, source, sink); e != nil {
		return nil, e
	}
	pairs := make([]any, 0, min(len(left), len(right)))
	unmatchedL, unmatchedR := make([]any, 0, len(left)), make([]any, 0, len(right))
	usedR := make([]bool, len(right))
	var total int64 // At most 128 pairs with 1e9 cost, well below int64.
	for i, id := range left {
		matched := false
		for _, a := range graph[leftBase+i] {
			j := a.to - rightBase
			if j < 0 || j >= len(right) || a.free {
				continue
			}
			pairs = append(pairs, al.Inputs{"left": id, "right": right[j], "cost": a.cost})
			usedR[j], matched = true, true
			total += a.cost
			break
		}
		if !matched {
			unmatchedL = append(unmatchedL, id)
		}
	}
	for j, id := range right {
		if !usedR[j] {
			unmatchedR = append(unmatchedR, id)
		}
	}
	return al.Inputs{"pairs": pairs, "total_cost": total, "unmatched_left": unmatchedL, "unmatched_right": unmatchedR}, nil
}

// Successive shortest paths on a unit-capacity residual graph. Feasible
// reduced costs let Dijkstra find each augmentation despite reverse arcs.
// This leaves a minimum-cost matching at each size; if no path remains,
// no larger matching is feasible.
func bipartiteMinCostAugment(g [][]costResidualArc, source, sink int) error {
	const inf int64 = 1 << 62
	p, dist := make([]int64, len(g)), make([]int64, len(g))
	prevNode, prevArc := make([]int, len(g)), make([]int, len(g))
	settled := make([]bool, len(g))
	for {
		for v := range dist {
			dist[v] = inf
		}
		clear(settled)
		dist[source] = 0
		for {
			u, best := -1, inf
			// Equal distances choose the lowest canonical node index.
			for v, d := range dist {
				if !settled[v] && d < best {
					u, best = v, d
				}
			}
			if u < 0 {
				break
			}
			settled[u] = true
			if u == sink {
				break
			}
			for i, a := range g[u] {
				if !a.free {
					continue
				}
				reduced := a.cost + p[u] - p[a.to]
				if reduced < 0 {
					return al.Reject(al.Failed)
				}
				d := best + reduced
				if !settled[a.to] && d < dist[a.to] {
					dist[a.to], prevNode[a.to], prevArc[a.to] = d, u, i
				}
			}
		}
		if !settled[sink] {
			return nil
		}
		// Truncating the distance update at dist(sink) preserves feasible
		// potentials on unvisited nodes, and shortest path arcs become tight.
		// p[source] stays zero, p[sink] is the latest raw shortest path cost,
		// and all p[v] lie between them. A raw path has <258 bounded-cost arcs.
		for v, d := range dist {
			p[v] += min(d, dist[sink])
		}
		for v := sink; v != source; {
			u, i := prevNode[v], prevArc[v]
			rev := g[u][i].rev
			g[u][i].free = false
			g[v][rev].free = true
			v = u
		}
	}
}

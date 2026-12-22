package std

import (
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerGraphCycleImpact(r *al.Registry) error {
	return add(r, "graph.cycle_impact", al.Ports{"nodes": al.Records, "edges": al.Records}, al.Object, graphCycleImpact)
}

func graphCycleImpact(in al.Inputs) (any, error) {
	graph, e := parseComponentGraph(in)
	if e != nil {
		return nil, e
	}
	byID := make(map[string]int, len(graph))
	for i, n := range graph {
		byID[n.id] = i
	}
	cyclic := make([]bool, len(graph))
	reached := make([]bool, len(graph))
	queue := make([]int, 0, len(graph))
	for _, group := range componentGroups(graph) {
		if len(group.members) == 1 && !group.self {
			continue
		}
		for _, id := range group.members {
			i := byID[id]
			cyclic[i], reached[i] = true, true
			queue = append(queue, i)
		}
	}
	// Start from every cyclic member; follow prerequisite-to-dependent edges
	// once. Upstream prerequisites are not marked unless also reached forward.
	for at := 0; at < len(queue); at++ {
		for _, j := range graph[queue[at]].out {
			if !reached[j] {
				reached[j] = true
				queue = append(queue, j)
			}
		}
	}
	var cycles, blocked, unblocked []string
	for i, n := range graph {
		switch {
		case cyclic[i]:
			cycles = append(cycles, n.id)
		case reached[i]:
			blocked = append(blocked, n.id)
		default:
			unblocked = append(unblocked, n.id)
		}
	}
	sorted := func(ids []string) []any {
		slices.Sort(ids)
		out := make([]any, len(ids))
		for i, id := range ids {
			out[i] = id
		}
		return out
	}
	return al.Inputs{"cyclic": sorted(cycles), "blocked": sorted(blocked), "unblocked": sorted(unblocked)}, nil
}

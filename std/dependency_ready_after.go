package std

import (
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerDependencyReadyAfter(r *al.Registry) error {
	return add(r, "graph.ready_after", al.Ports{"nodes": al.Records, "edges": al.Records, "completed": al.Array}, al.Array, dependencyReadyAfter)
}

func dependencyReadyAfter(in al.Inputs) (any, error) {
	g, e := parseDependencyGraph(in)
	if e != nil {
		return nil, e
	}
	completed := in["completed"].([]any)
	if len(completed) > dependencyNodeLimit {
		return nil, al.Reject(al.Limit)
	}
	done := make([]bool, len(g.nodes))
	for _, raw := range completed {
		id, ok := raw.(string)
		i, found := g.byID[id]
		if !ok || !found || done[i] {
			return bad()
		}
		done[i] = true
	}
	blocked := make([]bool, len(g.nodes))
	for i, from := range g.nodes {
		if done[i] {
			continue
		}
		for _, to := range from.out {
			if done[to] {
				return bad()
			}
			blocked[to] = true
		}
	}
	names := []string{}
	for i, n := range g.nodes {
		if !done[i] && !blocked[i] {
			names = append(names, n.id)
		}
	}
	slices.Sort(names)
	out := make([]any, len(names))
	for i, name := range names {
		out[i] = name
	}
	return out, nil
}

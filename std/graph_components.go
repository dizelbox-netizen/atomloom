package std

import (
	"cmp"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

type componentNode struct {
	id      string
	out, in []int
	self    bool
}

type componentResult struct {
	members []string
	self    bool
}

func registerGraphComponents(r *al.Registry) error {
	if e := add(r, "graph.strong_components", al.Ports{"nodes": al.Records, "edges": al.Records}, al.Records, graphStrongComponents); e != nil {
		return e
	}
	if e := registerShortestGraphPath(r); e != nil {
		return e
	}
	if e := registerDAGPathSummary(r); e != nil {
		return e
	}
	return registerRequiredPathNodes(r)
}

func parseComponentGraph(in al.Inputs) ([]componentNode, error) {
	nodes, edges := in["nodes"].([]any), in["edges"].([]any)
	if len(nodes) > dependencyNodeLimit || len(edges) > dependencyEdgeLimit {
		return nil, al.Reject(al.Limit)
	}
	graph := make([]componentNode, 0, len(nodes))
	byID := make(map[string]int, len(nodes))
	for _, raw := range nodes {
		row := raw.(al.Inputs)
		id, idOK := row["id"].(string)
		duration, dOK := row["duration"].(int64)
		if _, exists := byID[id]; len(row) != 2 || !idOK || !dependencyValidID(id) || exists || !dOK || duration < 0 {
			return nil, al.Reject(al.Invalid)
		}
		byID[id] = len(graph)
		graph = append(graph, componentNode{id: id})
	}
	seen := make(map[[2]int]bool, len(edges))
	for _, raw := range edges {
		row := raw.(al.Inputs)
		f, fOK := row["from"].(string)
		t, tOK := row["to"].(string)
		a, aOK := byID[f]
		b, bOK := byID[t]
		link := [2]int{a, b}
		if len(row) != 2 || !fOK || !tOK || !aOK || !bOK || seen[link] {
			return nil, al.Reject(al.Invalid)
		}
		seen[link] = true
		if a == b {
			graph[a].self = true
		}
		graph[a].out = append(graph[a].out, b)
		graph[b].in = append(graph[b].in, a)
	}
	return graph, nil
}

func componentOrder(graph []componentNode) []int {
	seen := make([]bool, len(graph))
	finish := make([]int, 0, len(graph))
	type frame struct{ node, next int }
	stack := make([]frame, 0)
	for i := range graph {
		if seen[i] {
			continue
		}
		seen[i] = true
		stack = append(stack, frame{node: i})
		for len(stack) > 0 {
			at := &stack[len(stack)-1]
			edges := graph[at.node].out
			if at.next == len(edges) {
				finish = append(finish, at.node)
				stack = stack[:len(stack)-1]
				continue
			}
			next := edges[at.next]
			at.next++
			if !seen[next] {
				seen[next] = true
				stack = append(stack, frame{node: next})
			}
		}
	}
	return finish
}

func componentGroups(graph []componentNode) []componentResult {
	order := componentOrder(graph)
	seen := make([]bool, len(graph))
	out := make([]componentResult, 0)
	stack := make([]int, 0)
	for _, i := range slices.Backward(order) {
		if seen[i] {
			continue
		}
		part := componentResult{}
		seen[i] = true
		stack = append(stack, i)
		for len(stack) > 0 {
			last := len(stack) - 1
			n := graph[stack[last]]
			stack = stack[:last]
			part.members = append(part.members, n.id)
			part.self = part.self || n.self
			for _, j := range n.in {
				if !seen[j] {
					seen[j] = true
					stack = append(stack, j)
				}
			}
		}
		slices.Sort(part.members)
		out = append(out, part)
	}
	slices.SortFunc(out, func(a, b componentResult) int { return cmp.Compare(a.members[0], b.members[0]) })
	return out
}

func graphStrongComponents(in al.Inputs) (any, error) {
	graph, e := parseComponentGraph(in)
	if e != nil {
		return nil, e
	}
	groups := componentGroups(graph)
	out := make([]any, 0, len(groups))
	for _, g := range groups {
		members := make([]any, len(g.members))
		for i, id := range g.members {
			members[i] = id
		}
		out = append(out, al.Inputs{"nodes": members, "cyclic": len(members) > 1 || g.self, "self_loop": g.self})
	}
	return out, nil
}

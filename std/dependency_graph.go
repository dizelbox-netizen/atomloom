package std

import (
	"math"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	dependencyNodeLimit = 4096
	dependencyEdgeLimit = 16384
)

type dependencyNode struct {
	id       string
	duration int64
	in       int
	out      []int
}
type dependencyGraph struct {
	nodes   []dependencyNode
	byID    map[string]int
	batches [][]int
}

func registerDependencyGraph(r *al.Registry) error {
	ports := al.Ports{"nodes": al.Records, "edges": al.Records}
	for _, op := range []struct {
		name string
		in   al.Ports
		out  al.Kind
		run  handler
	}{
		{"graph.ready_batches", ports, al.Records, dependencyBatches},
		{"graph.critical_path_int", ports, al.Object, dependencyCriticalPath},
		{"graph.reachable", al.Ports{"nodes": al.Records, "edges": al.Records, "start": al.String}, al.Array, dependencyReachable},
	} {
		if e := add(r, op.name, op.in, op.out, op.run); e != nil {
			return e
		}
	}
	return nil
}

func dependencyValidID(name string) bool {
	if len(name) == 0 || len(name) > 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
			continue
		}
		if i == 0 || !(c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func parseDependencyGraph(in al.Inputs) (dependencyGraph, error) {
	rawNodes, rawEdges := in["nodes"].([]any), in["edges"].([]any)
	if len(rawNodes) > dependencyNodeLimit || len(rawEdges) > dependencyEdgeLimit {
		return dependencyGraph{}, al.Reject(al.Limit)
	}
	g := dependencyGraph{nodes: make([]dependencyNode, 0, len(rawNodes)), byID: make(map[string]int, len(rawNodes))}
	for _, raw := range rawNodes {
		row := raw.(al.Inputs)
		id, ok := row["id"].(string)
		duration, dOK := row["duration"].(int64)
		if _, duplicate := g.byID[id]; len(row) != 2 || !ok || !dOK || !dependencyValidID(id) || duplicate || duration < 0 {
			return dependencyGraph{}, al.Reject(al.Invalid)
		}
		g.byID[id] = len(g.nodes)
		g.nodes = append(g.nodes, dependencyNode{id: id, duration: duration})
	}
	edges := make(map[[2]int]bool, len(rawEdges))
	for _, raw := range rawEdges {
		row := raw.(al.Inputs)
		from, fOK := row["from"].(string)
		to, tOK := row["to"].(string)
		a, aOK := g.byID[from]
		b, bOK := g.byID[to]
		key := [2]int{a, b}
		if len(row) != 2 || !fOK || !tOK || !aOK || !bOK || a == b || edges[key] {
			return dependencyGraph{}, al.Reject(al.Invalid)
		}
		edges[key] = true
		g.nodes[a].out = append(g.nodes[a].out, b)
		g.nodes[b].in++
	}
	balance := make([]int, len(g.nodes))
	ready := make([]int, 0)
	for i, n := range g.nodes {
		balance[i] = n.in
		if n.in == 0 {
			ready = append(ready, i)
		}
	}
	visited := 0
	for len(ready) > 0 {
		slices.SortFunc(ready, func(a, b int) int {
			if g.nodes[a].id < g.nodes[b].id {
				return -1
			}
			if g.nodes[a].id > g.nodes[b].id {
				return 1
			}
			return 0
		})
		g.batches = append(g.batches, ready)
		visited += len(ready)
		next := make([]int, 0)
		for _, i := range ready {
			for _, j := range g.nodes[i].out {
				balance[j]--
				if balance[j] == 0 {
					next = append(next, j)
				}
			}
		}
		ready = next
	}
	if visited != len(g.nodes) {
		return dependencyGraph{}, al.Reject(al.Invalid)
	}
	return g, nil
}

func dependencyBatches(in al.Inputs) (any, error) {
	g, e := parseDependencyGraph(in)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(g.batches))
	for i, batch := range g.batches {
		ids := make([]any, 0, len(batch))
		for _, j := range batch {
			ids = append(ids, g.nodes[j].id)
		}
		out = append(out, al.Inputs{"batch": int64(i + 1), "nodes": ids})
	}
	return out, nil
}

func dependencyCriticalPath(in al.Inputs) (any, error) {
	g, e := parseDependencyGraph(in)
	if e != nil {
		return nil, e
	}
	durations := make([]int64, len(g.nodes))
	predecessor := make([]int, len(g.nodes))
	for i := range predecessor {
		predecessor[i] = -1
	}
	end := -1
	for _, batch := range g.batches {
		for _, i := range batch {
			node := g.nodes[i]
			if durations[i] > math.MaxInt64-node.duration {
				return nil, al.Reject(al.Invalid)
			}
			durations[i] += node.duration
			for _, j := range node.out {
				old := predecessor[j]
				if old < 0 || durations[i] > durations[j] || durations[i] == durations[j] && node.id < g.nodes[old].id {
					predecessor[j], durations[j] = i, durations[i]
				}
			}
			if len(node.out) == 0 && (end < 0 || durations[i] > durations[end] || durations[i] == durations[end] && node.id < g.nodes[end].id) {
				end = i
			}
		}
	}
	var duration int64
	if end >= 0 {
		duration = durations[end]
	}
	path := make([]any, 0)
	for i := end; i >= 0; i = predecessor[i] {
		path = append(path, g.nodes[i].id)
	}
	slices.Reverse(path)
	return al.Inputs{"duration": duration, "nodes": path}, nil
}

func dependencyReachable(in al.Inputs) (any, error) {
	g, e := parseDependencyGraph(in)
	if e != nil {
		return nil, e
	}
	start, ok := g.byID[in["start"].(string)]
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	queue := []int{start}
	seen := make([]bool, len(g.nodes))
	seen[start] = true
	ids := make([]string, 0)
	for i := 0; i < len(queue); i++ {
		for _, next := range g.nodes[queue[i]].out {
			if !seen[next] {
				seen[next] = true
				queue = append(queue, next)
				ids = append(ids, g.nodes[next].id)
			}
		}
	}
	slices.Sort(ids)
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out, nil
}

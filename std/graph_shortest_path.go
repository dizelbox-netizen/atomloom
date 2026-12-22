package std

import (
	"cmp"
	"context"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerShortestGraphPath(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{
			Name: "graph.shortest_path_hops", Version: "1.0.0",
			Inputs: al.Ports{"nodes": al.Records, "edges": al.Records, "start": al.String, "target": al.String},
			Output: al.Object, Effect: al.Pure,
		},
		Apply: graphShortestPathHops,
	})
}

func graphShortestPathHops(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	graph, err := parseComponentGraph(in)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	start, goal := -1, -1
	from, to := in["start"].(string), in["target"].(string)
	for i, node := range graph {
		if node.id == from {
			start = i
		}
		if node.id == to {
			goal = i
		}
	}
	if start < 0 || goal < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if start == goal {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		return al.Inputs{"found": true, "path": []any{from}, "hops": int64(0)}, nil
	}
	// FIFO processes equal-depth path prefixes in lexical order, once
	// outgoing neighbors are sorted. First discovery is the least tied path.
	prev := make([]int, len(graph))
	for i := range prev {
		prev[i] = -1
	}
	prev[start] = start
	queue := make([]int, 1, len(graph))
	queue[0] = start
	for head := 0; head < len(queue) && prev[goal] < 0; head++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		u := queue[head]
		out := graph[u].out
		slices.SortFunc(out, func(a, b int) int { return cmp.Compare(graph[a].id, graph[b].id) })
		for _, v := range out {
			if prev[v] >= 0 {
				continue
			}
			prev[v] = u
			queue = append(queue, v)
			if v == goal {
				break
			}
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if prev[goal] < 0 {
		return al.Inputs{"found": false, "path": []any{}, "hops": int64(0)}, nil
	}
	path := make([]any, 0)
	for at := goal; ; at = prev[at] {
		path = append(path, graph[at].id)
		if at == start {
			break
		}
	}
	slices.Reverse(path)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"found": true, "path": path, "hops": int64(len(path) - 1)}, nil
}

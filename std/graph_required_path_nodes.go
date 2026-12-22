package std

import (
	"context"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	requiredPathNodeLimit = 128
	requiredPathEdgeLimit = 1024
)

func registerRequiredPathNodes(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{
			Name: "graph.required_path_nodes", Version: "1.0.0",
			Inputs: al.Ports{"nodes": al.Records, "edges": al.Records, "start": al.String, "target": al.String},
			Output: al.Object, Effect: al.Pure,
		},
		Apply: graphRequiredPathNodes,
	})
}

func graphRequiredPathNodes(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in["nodes"].([]any)) > requiredPathNodeLimit || len(in["edges"].([]any)) > requiredPathEdgeLimit {
		return nil, al.Reject(al.Limit)
	}
	g, err := parseComponentGraph(in)
	if err != nil {
		return nil, err
	}
	start, target := -1, -1
	from, to := in["start"].(string), in["target"].(string)
	for i, n := range g {
		if n.id == from {
			start = i
		}
		if n.id == to {
			target = i
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if start < 0 || target < 0 {
		return nil, al.Reject(al.Invalid)
	}

	queue := make([]int, 0, len(g))
	walk := func(seen []bool, root, skip, stop int, reverse bool) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		clear(seen)
		queue = append(queue[:0], root)
		seen[root] = true
		for head := 0; head < len(queue); head++ {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			u := queue[head]
			if u == stop {
				break
			}
			adj := g[u].out
			if reverse {
				adj = g[u].in
			}
			for _, v := range adj {
				if v != skip && !seen[v] {
					seen[v] = true
					queue = append(queue, v)
				}
			}
		}
		return nil
	}

	ids := make([]string, 0)
	reachable := true
	if start != target {
		forward, backward, probe := make([]bool, len(g)), make([]bool, len(g)), make([]bool, len(g))
		if err := walk(forward, start, -1, -1, false); err != nil {
			return nil, err
		}
		reachable = forward[target]
		if reachable {
			if err := walk(backward, target, -1, -1, true); err != nil {
				return nil, err
			}
			for i, n := range g {
				if i == start || i == target || !forward[i] || !backward[i] {
					continue
				}
				if err := walk(probe, start, i, target, false); err != nil {
					return nil, err
				}
				if !probe[target] {
					ids = append(ids, n.id)
				}
			}
		}
	}
	slices.Sort(ids)
	required := make([]any, 0, len(ids))
	for _, id := range ids {
		required = append(required, id)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"reachable": reachable, "required": required}, nil
}

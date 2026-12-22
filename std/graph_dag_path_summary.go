package std

import (
	"context"
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

const dagPathNodeCap = 512
const dagPathEdgeCap = 4096

func registerDAGPathSummary(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "graph.dag_path_summary_hops", Version: "1.0.0",
			Inputs: al.Ports{"nodes": al.Records, "edges": al.Records, "start": al.String, "target": al.String},
			Output: al.Object, Effect: al.Pure},
		Apply: dagPathSummary,
	})
}

func dagPathSummary(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in["nodes"].([]any)) > dagPathNodeCap || len(in["edges"].([]any)) > dagPathEdgeCap {
		return nil, al.Reject(al.Limit)
	}
	graph, err := parseComponentGraph(in)
	if err != nil {
		return nil, err
	}
	start, target := -1, -1
	degrees := make([]int, len(graph))
	queue := make([]int, 0, len(graph))
	for i, node := range graph {
		if node.id == in["start"].(string) {
			start = i
		}
		if node.id == in["target"].(string) {
			target = i
		}
		degrees[i] = len(node.in)
		if degrees[i] == 0 {
			queue = append(queue, i)
		}
	}
	if start < 0 || target < 0 {
		return nil, al.Reject(al.Invalid)
	}

	type summary struct {
		count    big.Int
		min, max int64
	}
	at := make([]summary, len(graph))
	at[start].count.SetInt64(1)
	for head := 0; head < len(queue); head++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		i := queue[head]
		for _, j := range graph[i].out {
			if at[i].count.Sign() != 0 {
				lo, hi := at[i].min+1, at[i].max+1
				if at[j].count.Sign() == 0 {
					at[j].min, at[j].max = lo, hi
				} else {
					at[j].min = min(at[j].min, lo)
					at[j].max = max(at[j].max, hi)
				}
				at[j].count.Add(&at[j].count, &at[i].count)
			}
			degrees[j]--
			if degrees[j] == 0 {
				queue = append(queue, j)
			}
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(queue) != len(graph) {
		return nil, al.Reject(al.Invalid)
	}
	n := &at[target]
	if n.count.Sign() == 0 {
		return al.Inputs{"path_count": "0", "min_hops": nil, "max_hops": nil}, nil
	}
	return al.Inputs{"path_count": n.count.String(), "min_hops": n.min, "max_hops": n.max}, nil
}

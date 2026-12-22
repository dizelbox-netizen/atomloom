package std

import (
	"cmp"
	"encoding/json"
	"math"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const graphPathDiagnosticsMaxBytes = 1 << 20

func registerGraphPathDiagnostics(r *al.Registry) error {
	ports := al.Ports{"nodes": al.Records, "edges": al.Records}
	if err := add(r, "graph.critical_slack_int", ports, al.Records, graphCriticalSlack); err != nil {
		return err
	}
	return add(r, "graph.transitive_redundancies", ports, al.Records, graphTransitiveRedundancies)
}

func graphPathDiagnosticRows(rows []any) (any, error) {
	data, err := json.Marshal(rows)
	if err != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(data) > graphPathDiagnosticsMaxBytes {
		return nil, al.Reject(al.Limit)
	}
	return rows, nil
}

func graphCriticalSlack(in al.Inputs) (any, error) {
	g, err := parseDependencyGraph(in)
	if err != nil {
		return nil, err
	}
	n := len(g.nodes)
	earlyStart, earlyFinish := make([]int64, n), make([]int64, n)
	lateStart, lateFinish := make([]int64, n), make([]int64, n)
	var finish int64
	for _, batch := range g.batches {
		for _, i := range batch {
			node := g.nodes[i]
			if earlyStart[i] > math.MaxInt64-node.duration {
				return nil, al.Reject(al.Invalid)
			}
			earlyFinish[i] = earlyStart[i] + node.duration
			finish = max(finish, earlyFinish[i])
			for _, j := range node.out {
				earlyStart[j] = max(earlyStart[j], earlyFinish[i])
			}
		}
	}
	for bi := len(g.batches) - 1; bi >= 0; bi-- {
		for _, i := range g.batches[bi] {
			node := g.nodes[i]
			lateFinish[i] = finish
			for _, j := range node.out {
				lateFinish[i] = min(lateFinish[i], lateStart[j])
			}
			// Forward feasibility implies lateFinish >= earliestFinish and
			// earliestFinish >= duration; both subtractions stay nonnegative.
			lateStart[i] = lateFinish[i] - node.duration
		}
	}
	ids := slices.SortedFunc(slices.Values(g.nodes), func(a, b dependencyNode) int { return cmp.Compare(a.id, b.id) })
	out := make([]any, 0, n)
	for _, node := range ids {
		i := g.byID[node.id]
		out = append(out, al.Inputs{"id": node.id, "earliest_start": earlyStart[i], "earliest_finish": earlyFinish[i],
			"latest_start": lateStart[i], "latest_finish": lateFinish[i], "slack": lateStart[i] - earlyStart[i]})
	}
	return graphPathDiagnosticRows(out)
}

type graphRedundantEdge struct{ from, to string }

func graphRedundantEdges(g dependencyGraph) []graphRedundantEdge {
	n := len(g.nodes)
	words := (n + 63) / 64
	// 4096² bits = 2 MiB at the parser limit. Work is O(E*ceil(V/64)),
	// excluding result ordering, with no individual path enumeration.
	reachable := make([]uint64, n*words)
	out := make([]graphRedundantEdge, 0)
	for bi := len(g.batches) - 1; bi >= 0; bi-- {
		for _, i := range g.batches[bi] {
			row := reachable[i*words : (i+1)*words]
			for _, j := range g.nodes[i].out {
				succ := reachable[j*words : (j+1)*words]
				for k, bits := range succ {
					row[k] |= bits
				}
			}
			// The union excludes each successor itself unless another
			// successor reaches it; DAG validation makes that test exact.
			for _, j := range g.nodes[i].out {
				if row[j/64]&(uint64(1)<<uint(j%64)) != 0 {
					out = append(out, graphRedundantEdge{g.nodes[i].id, g.nodes[j].id})
				}
			}
			for _, j := range g.nodes[i].out {
				row[j/64] |= uint64(1) << uint(j%64)
			}
		}
	}
	slices.SortFunc(out, func(a, b graphRedundantEdge) int {
		if c := cmp.Compare(a.from, b.from); c != 0 {
			return c
		}
		return cmp.Compare(a.to, b.to)
	})
	return out
}

func graphTransitiveRedundancies(in al.Inputs) (any, error) {
	g, err := parseDependencyGraph(in)
	if err != nil {
		return nil, err
	}
	edges := graphRedundantEdges(g)
	out := make([]any, 0, len(edges))
	for _, e := range edges {
		out = append(out, al.Inputs{"from": e.from, "to": e.to})
	}
	return graphPathDiagnosticRows(out)
}

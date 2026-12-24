package std

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func graph50TestIDs(ids ...string) []any {
	r := make([]any, len(ids))
	for i, id := range ids {
		r[i] = id
	}
	return r
}
func graph50TestEdges(pairs ...[2]string) []any {
	r := make([]any, len(pairs))
	for i, e := range pairs {
		r[i] = al.Inputs{"from": e[0], "to": e[1]}
	}
	return r
}
func graph50TestGraph(nodes []any, pairs ...[2]string) al.Inputs {
	return al.Inputs{"nodes": nodes, "edges": graph50TestEdges(pairs...)}
}

func TestGraphDiagnosticsWave50Exact(t *testing.T) {
	i := func(n int) int64 { return int64(n) }
	edge := func(a, b string) [2]string { return [2]string{a, b} }
	ids := graph50TestIDs("E", "C", "A", "D", "B")
	undirected := graph50TestGraph(ids, edge("D", "C"), edge("B", "C"), edge("A", "C"), edge("B", "A"))
	dag := graph50TestGraph(ids, edge("C", "D"), edge("A", "C"), edge("B", "D"), edge("A", "B"))
	bowtie := graph50TestGraph(ids, edge("A", "C"), edge("B", "C"), edge("C", "D"), edge("C", "E"))
	start := graph50TestGraph(ids, edge("A", "C"), edge("C", "B"), edge("B", "D"), edge("A", "B"), edge("B", "C"), edge("C", "D"), edge("E", "D"))
	start["start"] = "A"
	bip := al.Inputs{"left": graph50TestIDs("L3", "L2", "L1"), "right": graph50TestIDs("R2", "R1"), "edges": []any{
		al.Inputs{"left": "L2", "right": "R2"}, al.Inputs{"left": "L3", "right": "R1"}, al.Inputs{"left": "L2", "right": "R1"}, al.Inputs{"left": "L1", "right": "R1"},
	}}
	blank := graph50TestGraph([]any{})
	pair := func(a, b string) al.Inputs { return al.Inputs{"left": a, "right": b} }
	for _, tt := range []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"undirected_cut_failures_int", undirected, al.Inputs{"connected_pairs": i(6), "articulations": []any{al.Inputs{"id": "C", "separated_surviving_pairs": i(2)}}, "bridges": []any{al.Inputs{"from": "C", "to": "D", "separated_pairs": i(3)}}}},
		{"undirected_core_numbers_int", undirected, []any{al.Inputs{"id": "A", "core": i(2)}, al.Inputs{"id": "B", "core": i(2)}, al.Inputs{"id": "C", "core": i(2)}, al.Inputs{"id": "D", "core": i(1)}, al.Inputs{"id": "E", "core": i(0)}}},
		{"undirected_bipartite_witness", undirected, al.Inputs{"bipartite": false, "colors": []any{}, "odd_cycle": graph50TestIDs("B", "A", "C", "B")}},
		{"undirected_bipartite_witness", graph50TestGraph(ids, edge("A", "B"), edge("C", "D")), al.Inputs{"bipartite": true, "colors": []any{al.Inputs{"id": "A", "color": i(0)}, al.Inputs{"id": "B", "color": i(1)}, al.Inputs{"id": "C", "color": i(0)}, al.Inputs{"id": "D", "color": i(1)}, al.Inputs{"id": "E", "color": i(0)}}, "odd_cycle": []any{}}},
		{"undirected_euler_trail", undirected, al.Inputs{"status": "trail", "trail": graph50TestIDs("C", "A", "B", "C", "D"), "odd_vertices": graph50TestIDs("C", "D")}},
		{"undirected_euler_trail", graph50TestGraph(ids, edge("A", "B"), edge("B", "C"), edge("C", "A")), al.Inputs{"status": "circuit", "trail": graph50TestIDs("A", "B", "C", "A"), "odd_vertices": []any{}}},
		{"undirected_euler_trail", graph50TestGraph(ids, edge("A", "B"), edge("A", "C"), edge("A", "D")), al.Inputs{"status": "odd_degree", "trail": []any{}, "odd_vertices": graph50TestIDs("A", "B", "C", "D")}},
		{"undirected_euler_trail", graph50TestGraph(ids, edge("A", "B"), edge("C", "D")), al.Inputs{"status": "disconnected", "trail": []any{}, "odd_vertices": graph50TestIDs("A", "B", "C", "D")}},
		{"dag_minimum_chain_cover", dag, al.Inputs{"chain_count": i(3), "chains": []any{graph50TestIDs("A", "B", "D"), graph50TestIDs("C"), graph50TestIDs("E")}}},
		// A/B -> C -> D/E has a direct path cover of 3, but chains
		// partition into two; B and D compare through C in the other chain.
		{"dag_minimum_chain_cover", bowtie, al.Inputs{"chain_count": i(2), "chains": []any{graph50TestIDs("A", "C", "E"), graph50TestIDs("B", "D")}}},

		{"dag_topological_order_count_int", dag, i(10)},
		{"bipartite_minimum_vertex_cover", bip, al.Inputs{"left_cover": graph50TestIDs("L2"), "right_cover": graph50TestIDs("R1"), "cover_size": i(2), "matching": []any{pair("L1", "R1"), pair("L2", "R2")}}},
		{"directed_immediate_dominators", start, []any{al.Inputs{"id": "A", "reachable": true, "immediate_dominator": nil}, al.Inputs{"id": "B", "reachable": true, "immediate_dominator": "A"}, al.Inputs{"id": "C", "reachable": true, "immediate_dominator": "A"}, al.Inputs{"id": "D", "reachable": true, "immediate_dominator": "A"}, al.Inputs{"id": "E", "reachable": false, "immediate_dominator": nil}}},
		{"dag_maximum_antichain", dag, al.Inputs{"width": i(3), "antichain": graph50TestIDs("B", "C", "E")}},
		{"undirected_cut_failures_int", blank, al.Inputs{"connected_pairs": i(0), "articulations": []any{}, "bridges": []any{}}},
		{"undirected_core_numbers_int", blank, []any{}},
		{"undirected_euler_trail", blank, al.Inputs{"status": "empty", "trail": []any{}, "odd_vertices": []any{}}},
		{"dag_minimum_chain_cover", blank, al.Inputs{"chain_count": i(0), "chains": []any{}}},
		{"dag_topological_order_count_int", blank, i(1)},
		{"dag_maximum_antichain", blank, al.Inputs{"width": i(0), "antichain": []any{}}},
		{"bipartite_minimum_vertex_cover", al.Inputs{"left": graph50TestIDs("same"), "right": graph50TestIDs("same"), "edges": []any{pair("same", "same")}}, al.Inputs{"left_cover": graph50TestIDs("same"), "right_cover": []any{}, "cover_size": i(1), "matching": []any{pair("same", "same")}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := al.Compiler{Atoms: Registry().Snapshot()}
			got, e := c.Invoke(t.Context(), "graph."+tt.name+"@1.0.0", tt.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v, error %v want %#v", got, e, tt.want)
			}
		})
	}
	large := make([]any, 18)
	for i := range large {
		large[i] = fmt.Sprintf("v%02d", i)
	}
	got, e := graph50TopoCount(t.Context(), graph50TestGraph(large))
	if e != nil || got != int64(6402373705728000) {
		t.Fatalf("18! got %v %v", got, e)
	}
}

func TestGraphDiagnosticsWave50Refusals(t *testing.T) {
	ctx := t.Context()
	edge := func(a, b string) [2]string { return [2]string{a, b} }
	ids := graph50TestIDs("A", "B")
	duplicate := graph50TestGraph(ids, edge("A", "B"), edge("B", "A"))
	cycle := graph50TestGraph(ids, edge("A", "B"), edge("B", "A"))
	unknown := graph50TestGraph(ids, edge("A", "X"))
	self := graph50TestGraph(ids, edge("A", "A"))
	tooMany := make([]any, 129)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("v%d", i)
	}
	tooManyOrders := tooMany[:19]
	longID := graph50TestGraph(graph50TestIDs(strings.Repeat("x", 129)))
	dom := graph50TestGraph(ids)
	dom["start"] = "X"
	badEdge := graph50TestGraph(ids)
	badEdge["edges"] = []any{al.Inputs{"from": "A", "to": "B", "extra": true}}
	tooManyEdges := graph50TestGraph(ids)
	tooManyEdges["edges"] = make([]any, 1025)
	for _, tt := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{graph50Cut, duplicate, al.Conflict},
		{graph50Core, unknown, al.Invalid},
		{graph50Euler, self, al.Invalid},
		{graph50Bipartite, badEdge, al.Invalid},
		{graph50Cut, graph50TestGraph(graph50TestIDs("A", "A")), al.Conflict},
		{graph50Core, graph50TestGraph(graph50TestIDs("A", "")), al.Invalid},
		{graph50Cut, graph50TestGraph(graph50TestIDs("A", "\uFFFD")), al.Invalid},
		{graph50Euler, graph50TestGraph(tooMany), al.Limit},
		{graph50Bipartite, longID, al.Limit},
		{graph50Cut, tooManyEdges, al.Limit},
		{graph50TopoCount, graph50TestGraph(tooManyOrders), al.Limit},
		{graph50ChainCover, cycle, al.Invalid},
		{graph50TopoCount, cycle, al.Invalid},
		{graph50Antichain, cycle, al.Invalid},
		{graph50Dominators, dom, al.Invalid},
		{graph50VertexCover, al.Inputs{"left": ids, "right": ids, "edges": []any{al.Inputs{"left": "A", "right": "X"}}}, al.Invalid},
		{graph50VertexCover, al.Inputs{"left": ids, "right": ids, "edges": []any{al.Inputs{"left": "A", "right": "B"}, al.Inputs{"left": "A", "right": "B"}}}, al.Conflict},
	} {
		if got, e := tt.fn(ctx, tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal %v got %#v %v", tt.code, got, e)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	for _, fn := range []func(context.Context, al.Inputs) (any, error){graph50Cut, graph50Core, graph50Bipartite, graph50Euler, graph50ChainCover, graph50TopoCount, graph50VertexCover, graph50Dominators, graph50Antichain} {
		if got, e := fn(cancelled, al.Inputs{}); got != nil || !al.Is(e, al.Canceled) {
			t.Fatalf("cancel got %#v %v", got, e)
		}
	}
}

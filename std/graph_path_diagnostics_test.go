package std

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"slices"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func graphDiagnosticsNode(id string, d int64) al.Inputs { return al.Inputs{"id": id, "duration": d} }
func graphDiagnosticsEdge(a, b string) al.Inputs        { return al.Inputs{"from": a, "to": b} }

func TestGraphPathDiagnostics(t *testing.T) {
	var r al.Registry
	if err := registerGraphPathDiagnostics(&r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	node, edge := graphDiagnosticsNode, graphDiagnosticsEdge
	slack := func(id string, es, ef, ls, lf, s int64) al.Inputs {
		return al.Inputs{
			"id": id, "earliest_start": es, "earliest_finish": ef, "latest_start": ls, "latest_finish": lf, "slack": s,
		}
	}
	call := func(op string, n, e []any, w any, code al.Code) {
		t.Helper()
		got, err := c.Invoke(context.Background(), "graph."+op+"@1.0.0", al.Inputs{"nodes": n, "edges": e}, al.Limits{Bytes: 4 << 20})
		if code != "" {
			if got != nil || !al.Is(err, code) {
				t.Fatalf("%s wanted %s; got %T (%v)", op, code, got, err)
			}
		} else if err != nil || !reflect.DeepEqual(got, w) {
			t.Fatalf("%s wanted %v; got %v (%v)", op, w, got, err)
		}
	}
	nodes := []any{node("D", 3), node("A", 2), node("C", 1), node("B", 5), node("E", 0)}
	edges := []any{edge("A", "D"), edge("C", "D"), edge("B", "D"), edge("A", "C"), edge("A", "B")}
	want := []any{slack("A", 0, 2, 0, 2, 0), slack("B", 2, 7, 2, 7, 0), slack("C", 2, 3, 6, 7, 4), slack("D", 7, 10, 7, 10, 0), slack("E", 0, 0, 10, 10, 10)}
	for range 2 {
		call("critical_slack_int", nodes, edges, want, "")
		call("transitive_redundancies", nodes, edges, []any{edge("A", "D")}, "")
		slices.Reverse(nodes)
		slices.Reverse(edges)
	}
	call("critical_slack_int", []any{node("B", 2), node("A", 2), node("C", 0)}, []any{edge("A", "C"), edge("B", "C")},
		[]any{slack("A", 0, 2, 0, 2, 0), slack("B", 0, 2, 0, 2, 0), slack("C", 2, 2, 2, 2, 0)}, "")
	call("critical_slack_int", []any{node("A", math.MaxInt64)}, []any{}, []any{slack("A", 0, math.MaxInt64, 0, math.MaxInt64, 0)}, "")
	overflow := []any{node("A", math.MaxInt64), node("B", 1)}
	call("critical_slack_int", overflow, []any{edge("A", "B")}, nil, al.Invalid)
	call("transitive_redundancies", overflow, []any{edge("A", "B")}, []any{}, "")
	call("transitive_redundancies", []any{node("A", 0), node("B", 0), node("C", 0), node("D", 0)},
		[]any{edge("B", "D"), edge("A", "D"), edge("A", "C"), edge("C", "D"), edge("A", "B"), edge("B", "C")},
		[]any{edge("A", "C"), edge("A", "D"), edge("B", "D")}, "")
	for _, op := range []string{"critical_slack_int", "transitive_redundancies"} {
		call(op, []any{}, []any{}, []any{}, "")
		for _, bad := range [][]any{{edge("A", "A")}, {edge("A", "B"), edge("B", "A")}, {edge("A", "B"), edge("A", "B")}, {edge("A", "Z")}} {
			call(op, nodes, bad, nil, al.Invalid)
		}
		call(op, make([]any, dependencyNodeLimit+1), []any{}, nil, al.Invalid) // outer records reject nil rows
		tooMany := make([]any, dependencyNodeLimit+1)
		for i := range tooMany {
			tooMany[i] = node("N", 0)
		}
		call(op, tooMany, []any{}, nil, al.Limit)
	}
}

func BenchmarkGraphTransitiveRedundanciesBound(b *testing.B) {
	const n = dependencyNodeLimit
	nodes := make([]any, n)
	edges := make([]any, 0, dependencyEdgeLimit)
	ids := make([]string, n)
	for i := range n {
		ids[i] = fmt.Sprintf("N%04d", i)
		nodes[i] = graphDiagnosticsNode(ids[i], 0)
	}
	for stride := 1; len(edges) < dependencyEdgeLimit; stride++ {
		for i := 0; i+stride < n && len(edges) < dependencyEdgeLimit; i++ {
			edges = append(edges, graphDiagnosticsEdge(ids[i], ids[i+stride]))
		}
	}
	g, err := parseDependencyGraph(al.Inputs{"nodes": nodes, "edges": edges})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		got := graphRedundantEdges(g)
		if len(got) != dependencyEdgeLimit-(n-1) {
			b.Fatal(len(got))
		}
	}
}

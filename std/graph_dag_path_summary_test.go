package std

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestDAGPathSummary(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	node := func(id string) any { return al.Inputs{"id": id, "duration": int64(7)} }
	edge := func(f, t string) any { return al.Inputs{"from": f, "to": t} }
	run := func(nodes, edges []any, start, target string) (any, error) {
		return c.Invoke(t.Context(), "graph.dag_path_summary_hops@1.0.0", al.Inputs{"nodes": nodes, "edges": edges, "start": start, "target": target}, al.Limits{})
	}
	nodes := []any{node("s"), node("t"), node("a"), node("b"), node("c"), node("other1"), node("other2")}
	edges := []any{edge("s", "t"), edge("s", "a"), edge("s", "b"), edge("a", "t"), edge("b", "c"), edge("c", "t")}
	for _, test := range []struct {
		from, to, count string
		min, max        any
	}{
		{"s", "t", "3", int64(1), int64(3)},
		{"s", "s", "1", int64(0), int64(0)},
		{"t", "s", "0", nil, nil},
	} {
		want := al.Inputs{"path_count": test.count, "min_hops": test.min, "max_hops": test.max}
		if got, err := run(nodes, edges, test.from, test.to); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("summary: %v / %v", got, err)
		}
	}
	for _, tail := range [][]any{{edge("other1", "other2"), edge("other2", "other1")}, {edge("other1", "other1")}, {edge("s", "t")}, {edge("unknown", "t")}} {
		if got, err := run(nodes, append(edges[:len(edges):len(edges)], tail...), "s", "s"); got != nil || !al.Is(err, al.Invalid) {
			t.Fatalf("invalid complete graph: %v / %v", got, err)
		}
	}
	if got, err := run(nodes, edges, "s", "unknown"); got != nil || !al.Is(err, al.Invalid) {
		t.Fatalf("unknown endpoint: %v / %v", got, err)
	}
	wideNodes, wideEdges := []any{node("source"), node("sink")}, []any{}
	prior := []string{"source"}
	for layer := 0; layer < 64; layer++ {
		next := []string{fmt.Sprintf("stage%da", layer), fmt.Sprintf("stage%db", layer)}
		for _, id := range next {
			wideNodes = append(wideNodes, node(id))
			for _, source := range prior {
				wideEdges = append(wideEdges, edge(source, id))
			}
		}
		prior = next
	}
	for _, id := range prior {
		wideEdges = append(wideEdges, edge(id, "sink"))
	}
	want := al.Inputs{"path_count": "18446744073709551616", "min_hops": int64(65), "max_hops": int64(65)}
	if got, err := run(wideNodes, wideEdges, "source", "sink"); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("exact over int64: %v / %v", got, err)
	}
	for len(wideNodes) <= dagPathNodeCap {
		wideNodes = append(wideNodes, node(fmt.Sprintf("isolated%d", len(wideNodes))))
	}
	if got, err := run(wideNodes, wideEdges, "source", "sink"); got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("node cap: %v / %v", got, err)
	}
	wideEdges = make([]any, dagPathEdgeCap+1)
	for i := range wideEdges {
		wideEdges[i] = edge("s", "t")
	}
	if got, err := run(nodes, wideEdges, "s", "s"); got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("edge cap: %v / %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := dagPathSummary(ctx, al.Inputs{"nodes": nodes, "edges": edges, "start": "s", "target": "t"}); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("cancel: %v / %v", got, err)
	}
}

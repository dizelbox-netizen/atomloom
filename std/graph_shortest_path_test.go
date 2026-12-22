package std

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestShortestGraphPathHops(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	node := func(id string) al.Inputs { return al.Inputs{"id": id, "duration": int64(0)} }
	edge := func(a, b string) al.Inputs { return al.Inputs{"from": a, "to": b} }
	call := func(nodes, edges []any, from, to string) (any, error) {
		return c.Invoke(t.Context(), "graph.shortest_path_hops@1.0.0",
			al.Inputs{"nodes": nodes, "edges": edges, "start": from, "target": to}, al.Limits{})
	}
	nodes := []any{node("s"), node("B"), node("a"), node("z"), node("isolated"), node("via")}
	edges := []any{edge("s", "a"), edge("a", "z"), edge("s", "B"), edge("B", "z"),
		edge("z", "s"), edge("s", "s"), edge("a", "via"), edge("via", "z")}
	check := func(nodes, edges []any, target string, path []any, found bool, hops int64) {
		t.Helper()
		got, err := call(nodes, edges, "s", target)
		expected := al.Inputs{"found": found, "path": path, "hops": hops}
		if err != nil || !reflect.DeepEqual(got, expected) {
			t.Fatalf("got %v (%v), want %v", got, err, expected)
		}
	}
	check(nodes, edges, "z", []any{"s", "B", "z"}, true, 2)
	n2, e2 := slices.Clone(nodes), slices.Clone(edges)
	slices.Reverse(n2)
	slices.Reverse(e2)
	check(n2, e2, "z", []any{"s", "B", "z"}, true, 2)
	check(nodes, append(slices.Clone(edges), edge("s", "z")), "z", []any{"s", "z"}, true, 1)
	fullTieNodes := []any{node("s"), node("A"), node("B"), node("a"), node("z"), node("t")}
	fullTieEdges := []any{edge("s", "B"), edge("B", "a"), edge("a", "t"),
		edge("s", "A"), edge("A", "z"), edge("z", "t"), edge("B", "z")}
	check(fullTieNodes, fullTieEdges, "t", []any{"s", "A", "z", "t"}, true, 3)
	check(nodes, edges, "s", []any{"s"}, true, 0)
	check(nodes, edges, "isolated", []any{}, false, 0)

	longNodes := make([]any, dependencyNodeLimit)
	longEdges := make([]any, 0, dependencyNodeLimit-1)
	for i := range longNodes {
		id := fmt.Sprintf("n%d", i)
		longNodes[i] = node(id)
		if i > 0 {
			longEdges = append(longEdges, edge(fmt.Sprintf("n%d", i-1), id))
		}
	}
	got, err := call(longNodes, longEdges, "n0", "n4095")
	if err != nil || len(got.(al.Inputs)["path"].([]any)) != dependencyNodeLimit ||
		got.(al.Inputs)["hops"] != int64(dependencyNodeLimit-1) {
		t.Fatalf("max witness failed: %v", err)
	}
	tooManyEdges := make([]any, dependencyEdgeLimit+1)
	for i := range tooManyEdges {
		tooManyEdges[i] = edge("s", "a")
	}
	for _, tc := range []struct {
		nodes, edges []any
		to           string
		code         al.Code
	}{
		{nodes, edges, "unknown", al.Invalid},
		{nodes, append(slices.Clone(edges), edge("z", "unknown")), "s", al.Invalid},
		{nodes, append(slices.Clone(edges), edges[0]), "s", al.Invalid},
		{append(slices.Clone(nodes), nodes[0]), edges, "s", al.Invalid},
		{append(slices.Clone(longNodes), node("extra")), edges, "s", al.Limit},
		{nodes, tooManyEdges, "s", al.Limit},
	} {
		got, err := call(tc.nodes, tc.edges, "s", tc.to)
		if got != nil || !al.Is(err, tc.code) {
			t.Fatalf("want no result and %s, got %v (%v)", tc.code, got, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := graphShortestPathHops(ctx, nil); got != nil || !al.Is(err, al.Canceled) {
		t.Fatal("canceled graph did not refuse")
	}
}

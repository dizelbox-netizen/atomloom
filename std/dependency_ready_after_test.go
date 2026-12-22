package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestDependencyReadyAfter(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	node := func(id string) al.Inputs { return al.Inputs{"id": id, "duration": int64(3)} }
	edge := func(a, b string) al.Inputs { return al.Inputs{"from": a, "to": b} }
	nodes := []any{node("ship"), node("review"), node("build"), node("design"), node("notify")}
	edges := []any{edge("design", "build"), edge("design", "review"), edge("build", "ship"), edge("review", "ship")}
	call := func(done, links []any) (any, error) {
		return c.Invoke(context.Background(), "graph.ready_after@1.0.0",
			al.Inputs{"nodes": nodes, "edges": links, "completed": done}, al.Limits{})
	}
	for _, tc := range []struct{ done, ready []any }{
		{[]any{}, []any{"design", "notify"}},
		{[]any{"design", "review"}, []any{"build", "notify"}},
		{[]any{"design", "review", "build"}, []any{"notify", "ship"}},
		{[]any{"ship", "build", "review", "design", "notify"}, []any{}},
	} {
		got, e := call(tc.done, edges)
		if e != nil || !reflect.DeepEqual(got, tc.ready) {
			t.Fatal(tc, got, e)
		}
	}
	for _, badState := range [][]any{{"build"}, {"ship", "design"}, {"design", "design"}, {"unknown"}, {int64(1)}} {
		if v, e := call(badState, edges); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	if v, e := call([]any{}, append(edges, edge("ship", "design"))); v != nil || !al.Is(e, al.Invalid) {
		t.Fatal(v, e)
	}
}

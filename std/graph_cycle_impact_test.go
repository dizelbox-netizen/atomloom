package std

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestGraphCycleImpactAtom(t *testing.T) {
	var r al.Registry
	if e := registerGraphCycleImpact(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(nodes, edges []any) (any, error) {
		return c.Invoke(context.Background(), "graph.cycle_impact@1.0.0", al.Inputs{"nodes": nodes, "edges": edges}, al.Limits{Bytes: 4 << 20})
	}
	node := func(id string) al.Inputs { return al.Inputs{"id": id, "duration": int64(2)} }
	edge := func(a, b string) al.Inputs { return al.Inputs{"from": a, "to": b} }
	empty := []any{}
	report := func(c, b, u []any) al.Inputs { return al.Inputs{"cyclic": c, "blocked": b, "unblocked": u} }
	nodes := []any{node("F"), node("C"), node("A"), node("B"), node("E"), node("D")}
	edges := []any{edge("B", "D"), edge("C", "C"), edge("A", "B"), edge("B", "A"), edge("F", "A")}
	want := report([]any{"A", "B", "C"}, []any{"D"}, []any{"E", "F"})
	got, e := call(nodes, edges)
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, e)
	}
	joined := append(slices.Clone(edges), edge("C", "D"), edge("D", "E"), edge("A", "A"), edge("A", "C"))
	got, e = call(nodes, joined)
	if e != nil || !reflect.DeepEqual(got, report([]any{"A", "B", "C"}, []any{"D", "E"}, []any{"F"})) {
		t.Fatal(got, e)
	}
	scrambledNodes, scrambledEdges := slices.Clone(nodes), slices.Clone(edges)
	slices.Reverse(scrambledNodes)
	slices.Reverse(scrambledEdges)
	got, e = call(scrambledNodes, scrambledEdges)
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, e)
	}
	got, e = call(nodes, []any{edge("A", "B"), edge("B", "C")})
	if e != nil || !reflect.DeepEqual(got, report(empty, empty, []any{"A", "B", "C", "D", "E", "F"})) {
		t.Fatal(got, e)
	}
	got, e = call(empty, empty)
	if e != nil || !reflect.DeepEqual(got, report(empty, empty, empty)) {
		t.Fatal(got, e)
	}
	for _, tc := range []struct {
		nodes, edges []any
		code         al.Code
	}{
		{nodes, append(slices.Clone(edges), edge("E", "Missing")), al.Invalid},
		{nodes, append(slices.Clone(edges), edge("Missing", "E")), al.Invalid},
		{nodes, append(slices.Clone(edges), edge("C", "C")), al.Invalid},
		{append(slices.Clone(nodes), node("E")), edges, al.Invalid},
		{nodes, []any{al.Inputs{"from": "A", "to": "B", "direction": "unsupported"}}, al.Invalid},
		{nodes, slices.Repeat([]any{edge("A", "A")}, dependencyEdgeLimit+1), al.Limit},
		{slices.Repeat([]any{node("A")}, dependencyNodeLimit+1), empty, al.Limit},
	} {
		if got, e := call(tc.nodes, tc.edges); got != nil || !al.Is(e, tc.code) {
			t.Fatal(got, e)
		}
	}
	longNodes, longEdges := make([]any, 0, dependencyNodeLimit), make([]any, 0, dependencyNodeLimit)
	for i := 0; i < dependencyNodeLimit; i++ {
		id := fmt.Sprintf("N%04d", i)
		longNodes = append(longNodes, node(id))
		if i > 0 {
			longEdges = append(longEdges, edge(fmt.Sprintf("N%04d", i-1), id))
		}
	}
	longEdges = append(longEdges, edge("N0000", "N0000"))
	got, e = call(longNodes, longEdges)
	if e != nil {
		t.Fatal(e)
	}
	parts := got.(al.Inputs)
	blocked := parts["blocked"].([]any)
	if len(blocked) != dependencyNodeLimit-1 || blocked[0] != "N0001" || blocked[len(blocked)-1] != "N4095" ||
		!reflect.DeepEqual(parts["cyclic"], []any{"N0000"}) || !reflect.DeepEqual(parts["unblocked"], empty) {
		t.Fatal("incorrect bounded downstream traversal")
	}
}

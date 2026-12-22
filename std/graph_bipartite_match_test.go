package std

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestGraphBipartiteMatchAtom(t *testing.T) {
	var r al.Registry
	if e := registerBipartiteMatch(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(l, r, e []any) (any, error) {
		return c.Invoke(t.Context(), "graph.bipartite_match@1.0.0", al.Inputs{"left": l, "right": r, "edges": e}, al.Limits{})
	}
	edge := func(a, b string) al.Inputs { return al.Inputs{"left": a, "right": b} }
	expect := func(l, r, e, pairs, unmatchedL, unmatchedR []any) {
		t.Helper()
		got, err := call(l, r, e)
		want := al.Inputs{"pairs": pairs, "unmatched_left": unmatchedL, "unmatched_right": unmatchedR}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatal(got, err, want)
		}
	}
	empty := []any{}
	l, rr := []any{"é", "c", "b", "a"}, []any{"z", "3", "2", "1"}
	edges := []any{edge("c", "2"), edge("b", "1"), edge("a", "1"), edge("a", "2"), edge("c", "3")}
	pairs := []any{edge("a", "2"), edge("b", "1"), edge("c", "3")}
	expect(l, rr, edges, pairs, []any{"é"}, []any{"z"})
	slices.Reverse(l)
	slices.Reverse(rr)
	slices.Reverse(edges)
	expect(l, rr, edges, pairs, []any{"é"}, []any{"z"})
	expect(empty, empty, empty, empty, empty, empty)
	expect([]any{"b", "a"}, empty, empty, empty, []any{"a", "b"}, empty)
	expect(empty, []any{"c", "a"}, empty, empty, empty, []any{"a", "c"})
	expect([]any{"same"}, []any{"same"}, []any{edge("same", "same")}, []any{edge("same", "same")}, empty, empty)
	expect([]any{"b", "a"}, []any{"2", "1"}, []any{edge("b", "2"), edge("a", "1"), edge("a", "2"), edge("b", "1")}, []any{edge("a", "1"), edge("b", "2")}, empty, empty)
	for _, tc := range []struct {
		l, r, e []any
		code    al.Code
	}{
		{[]any{"x", "x"}, empty, empty, al.Invalid},
		{empty, []any{"x", "x"}, empty, al.Invalid},
		{[]any{""}, empty, empty, al.Invalid},
		{[]any{int64(1)}, empty, empty, al.Invalid},
		{[]any{strings.Repeat("é", 65)}, empty, empty, al.Limit},
		{[]any{"a"}, []any{"b"}, []any{edge("a", "b"), edge("a", "b")}, al.Invalid},
		{[]any{"a"}, []any{"b"}, []any{edge("b", "a")}, al.Invalid},
		{[]any{"a"}, []any{"b"}, []any{al.Inputs{"left": "a", "right": "b", "score": int64(1)}}, al.Invalid},
		{make([]any, bipartiteSideLimit+1), empty, empty, al.Limit},
		{empty, make([]any, bipartiteSideLimit+1), empty, al.Limit},
		{empty, empty, make([]any, bipartiteEdgeLimit+1), al.Limit},
	} {
		if got, e := bipartiteMatch(al.Inputs{"left": tc.l, "right": tc.r, "edges": tc.e}); got != nil || !al.Is(e, tc.code) {
			t.Fatal(got, e, tc.code)
		}
	}
	left, right := make([]any, bipartiteSideLimit), make([]any, bipartiteSideLimit)
	for i := range left {
		left[i], right[i] = fmt.Sprintf("L%03d", i), fmt.Sprintf("R%03d", i)
	}
	dense := make([]any, 0, bipartiteEdgeLimit)
	for i := range 128 {
		for j := range 64 {
			dense = append(dense, edge(left[i].(string), right[j].(string)))
		}
	}
	got, e := call(left, right, dense)
	if e != nil {
		t.Fatal(e)
	}
	out := got.(al.Inputs)
	if len(out["pairs"].([]any)) != 64 || len(out["unmatched_left"].([]any)) != 448 || len(out["unmatched_right"].([]any)) != 448 {
		t.Fatal("wrong cap outcome")
	}
}

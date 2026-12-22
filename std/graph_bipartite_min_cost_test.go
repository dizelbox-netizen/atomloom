package std

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestGraphBipartiteMinCostAtom(t *testing.T) {
	var registry al.Registry
	if e := registerBipartiteMinCost(&registry); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: registry.Snapshot()}
	edge := func(a, b string, cost int64) al.Inputs { return al.Inputs{"left": a, "right": b, "cost": cost} }
	call := func(l, r, e []any) (any, error) {
		return c.Invoke(t.Context(), "graph.bipartite_match_min_cost@1.0.0", al.Inputs{"left": l, "right": r, "edges": e}, al.Limits{})
	}
	expect := func(l, r, e, p, ul, ur []any, total int64) {
		t.Helper()
		got, err := call(l, r, e)
		want := al.Inputs{"pairs": p, "total_cost": total, "unmatched_left": ul, "unmatched_right": ur}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatal(got, err, want)
		}
	}
	empty := []any{}
	a, b := []any{"b", "a"}, []any{"2", "1"}
	edges := []any{edge("a", "1", 1), edge("a", "2", 2), edge("b", "1", 2), edge("b", "2", 90)}
	optimal := []any{edge("a", "2", 2), edge("b", "1", 2)}
	expect(a, b, edges, optimal, empty, empty, 4)
	slices.Reverse(a)
	slices.Reverse(b)
	slices.Reverse(edges)
	expect(a, b, edges, optimal, empty, empty, 4)
	const hi = int64(bipartiteMaxEdgeCost)
	scarce := []any{edge("a", "1", 0), edge("a", "2", hi), edge("b", "1", hi)}
	expect(a, b, scarce, []any{edge("a", "2", hi), edge("b", "1", hi)}, empty, empty, 2*hi)
	ties := []any{edge("b", "2", 0), edge("a", "2", 0), edge("b", "1", 0), edge("a", "1", 0)}
	expect(a, b, ties, []any{edge("a", "1", 0), edge("b", "2", 0)}, empty, empty, 0)
	expect(a, empty, empty, empty, a, empty, 0)
	expect(empty, b, empty, empty, empty, b, 0)
	expect(empty, empty, empty, empty, empty, empty, 0)
	expect([]any{"same"}, []any{"same"}, []any{edge("same", "same", 1)}, []any{edge("same", "same", 1)}, empty, empty, 1)
	for _, x := range []struct {
		l, r, e []any
		code    al.Code
	}{
		{a, b, []any{edge("a", "1", -1)}, al.Invalid}, {a, b, []any{edge("a", "1", hi+1)}, al.Limit},
		{a, b, []any{edge("a", "1", 0), edge("a", "1", 1)}, al.Invalid},
		{a, b, []any{edge("a", "missing", 0)}, al.Invalid},
		{a, b, []any{al.Inputs{"left": "a", "right": "1", "cost": "0"}}, al.Invalid},
		{a, b, []any{al.Inputs{"left": "a", "right": "1", "cost": int64(0), "hint": true}}, al.Invalid},
		{[]any{"b", "b"}, b, empty, al.Invalid}, {a, []any{""}, empty, al.Invalid},
		{make([]any, bipartiteCostSideLimit+1), empty, empty, al.Limit},
		{empty, make([]any, bipartiteCostSideLimit+1), empty, al.Limit},
		{empty, empty, make([]any, bipartiteCostEdgeLimit+1), al.Limit},
	} {
		got, e := bipartiteMinCost(al.Inputs{"left": x.l, "right": x.r, "edges": x.e})
		if got != nil || !al.Is(e, x.code) {
			t.Fatal(got, e, x.code)
		}
	}
	l, r := make([]any, bipartiteCostSideLimit), make([]any, bipartiteCostSideLimit)
	for i := range l {
		l[i], r[i] = fmt.Sprintf("L%03d", i), fmt.Sprintf("R%03d", i)
	}
	full := make([]any, 0, bipartiteCostEdgeLimit)
	for i := range l {
		for j := (i / 32) * 32; j < (i/32+1)*32; j++ {
			full = append(full, edge(l[i].(string), r[j].(string), hi))
		}
	}
	got, e := call(l, r, full)
	if e != nil {
		t.Fatal(e)
	}
	answer := got.(al.Inputs)
	if len(answer["pairs"].([]any)) != 128 || answer["total_cost"] != 128*hi ||
		len(answer["unmatched_left"].([]any)) != 0 || len(answer["unmatched_right"].([]any)) != 0 {
		t.Fatal("unexpected bound result")
	}
}

func TestGraphBipartiteMinCostEightSlotChain(t *testing.T) {
	const n, stepCost = 8, int64(1_000_000_000)
	left, right := make([]any, n), make([]any, n)
	for i := range n {
		left[i], right[i] = fmt.Sprintf("L%d", i), fmt.Sprintf("R%d", i)
	}
	edge := func(l, r int, cost int64) al.Inputs {
		return al.Inputs{"left": left[l], "right": right[r], "cost": cost}
	}
	edges := []any{edge(n-1, 0, 0)}
	for i := range n - 1 {
		edges = append(edges, edge(i, i, 0), edge(i, i+1, stepCost))
	}

	// L7 has only R0, which forces L0 to R1, L1 to R2, and so on.
	// Every perfect matching must use those seven costly edges.
	check := func(l, r, e []any) any {
		t.Helper()
		got, err := bipartiteMinCost(al.Inputs{"left": l, "right": r, "edges": e})
		if err != nil {
			t.Fatal(err)
		}
		out := got.(al.Inputs)
		pairs := out["pairs"].([]any)
		if len(pairs) != n || out["total_cost"] != 7*stepCost ||
			len(out["unmatched_left"].([]any)) != 0 || len(out["unmatched_right"].([]any)) != 0 {
			t.Fatal("wrong full matching objective", out)
		}
		byLeft := make(map[string]al.Inputs, n)
		for _, p := range pairs {
			row := p.(al.Inputs)
			byLeft[row["left"].(string)] = row
		}
		for i := range n {
			cost := stepCost
			if i == n-1 {
				cost = 0
			}
			if want := edge(i, (i+1)%n, cost); !reflect.DeepEqual(byLeft[left[i].(string)], want) {
				t.Fatal("wrong forced pair", byLeft[left[i].(string)], want)
			}
		}
		return got
	}
	original := check(left, right, edges)
	l, r, e := slices.Clone(left), slices.Clone(right), slices.Clone(edges)
	slices.Reverse(l)
	slices.Reverse(r)
	slices.Reverse(e)
	if got := check(l, r, e); !reflect.DeepEqual(got, original) {
		t.Fatal("input order changed deterministic output", got, original)
	}
}

package std

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestGraphListScheduleSimultaneousEndsAndCaps(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(nodes, edges []any, slots int64) (any, error) {
		return c.Invoke(t.Context(), "graph.list_schedule_int@1.0.0", al.Inputs{"nodes": nodes, "edges": edges, "slots": slots}, al.Limits{})
	}
	node := func(id string, d int64) al.Inputs { return al.Inputs{"id": id, "duration": d} }
	edge := func(a, b string) al.Inputs { return al.Inputs{"from": a, "to": b} }
	iv := func(id string, slot, start, end int64) al.Inputs {
		return al.Inputs{"id": id, "slot": slot, "start": start, "end": end}
	}
	nodes := []any{node("z", 2), node("y", 1), node("b", 2), node("a", 2), node("m", 1)}
	edges := []any{edge("b", "y"), edge("a", "z"), edge("b", "m")}
	wanted := []any{iv("a", 1, 0, 2), iv("b", 2, 0, 2), iv("m", 1, 2, 3), iv("y", 2, 2, 3), iv("z", 1, 3, 5)}
	got, e := call(nodes, edges, 2)
	if e != nil || !reflect.DeepEqual(got, al.Inputs{"intervals": wanted, "peak": int64(2), "makespan": int64(5)}) {
		t.Fatal(got, e)
	}
	if got, e = call([]any{}, []any{}, 1); e != nil || !reflect.DeepEqual(got, al.Inputs{"intervals": []any{}, "makespan": int64(0), "peak": int64(0)}) {
		t.Fatal(got, e)
	}
	hi := int64(math.MaxInt64)
	if got, e = call([]any{node("a", hi), node("b", hi)}, []any{}, 2); e != nil ||
		!reflect.DeepEqual(got, al.Inputs{"intervals": []any{iv("a", 1, 0, hi), iv("b", 2, 0, hi)}, "peak": int64(2), "makespan": hi}) {
		t.Fatal(got, e)
	}
	tasks := make([]any, listScheduleMaxNodes)
	for i := range tasks {
		tasks[i] = node(fmt.Sprintf("t%04d", i), 1)
	}
	got, e = call(tasks, []any{}, listScheduleMaxNodes)
	if e != nil || got.(al.Inputs)["peak"] != int64(listScheduleMaxNodes) || len(got.(al.Inputs)["intervals"].([]any)) != listScheduleMaxNodes {
		t.Fatal(e)
	}
	oversizedEdges := make([]any, listScheduleMaxEdges+1)
	for i := range oversizedEdges {
		oversizedEdges[i] = edge("a", "z")
	}
	for _, tc := range []struct {
		n, e  []any
		slots int64
		code  al.Code
	}{
		{append(tasks, node("extra", 1)), []any{}, 1, al.Limit},
		{nodes, oversizedEdges, 1, al.Limit},
		{nodes, edges, 0, al.Invalid}, {nodes, edges, listScheduleMaxNodes + 1, al.Invalid},
		{append(nodes, node("late", 0)), edges, 2, al.Invalid},
		{append(nodes, node("late", -1)), edges, 2, al.Invalid},
		{append(nodes, node("a", 1)), edges, 2, al.Invalid},
		{nodes, append(edges, edge("m", "b")), 2, al.Invalid},
		{nodes, append(edges, edge("missing", "b")), 2, al.Invalid},
		{nodes, append(edges, edge("a", "z")), 2, al.Invalid},
		{[]any{node("a", hi), node("b", 1)}, []any{edge("a", "b")}, 2, al.Invalid},
		{[]any{node("a", hi), node("b", 1)}, []any{}, 1, al.Invalid},
	} {
		if got, e := call(tc.n, tc.e, tc.slots); got != nil || !al.Is(e, tc.code) {
			t.Fatal(got, e, tc.code)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, e := graphListSchedule(ctx, al.Inputs{"nodes": nodes, "edges": edges, "slots": int64(1)}); got != nil || !al.Is(e, al.Canceled) {
		t.Fatal(got, e)
	}
}

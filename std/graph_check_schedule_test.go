package std

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestGraphCheckScheduleExactCountsAndRefusals(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(nodes, edges, intervals []any, slots int64) (any, error) {
		return c.Invoke(t.Context(), "graph.check_schedule_int@1.0.0", al.Inputs{"nodes": nodes, "edges": edges, "intervals": intervals, "slots": slots}, al.Limits{})
	}
	n := func(id string, d int64) al.Inputs { return al.Inputs{"id": id, "duration": d} }
	e := func(a, b string) al.Inputs { return al.Inputs{"from": a, "to": b} }
	iv := func(id string, slot, start, end int64) al.Inputs {
		return al.Inputs{"id": id, "slot": slot, "start": start, "end": end}
	}
	result := func(feasible bool, makespan, peak, d, p, coll int64, exceeded bool) al.Inputs {
		return al.Inputs{"feasible": feasible, "makespan": makespan, "peak": peak, "duration_mismatches": d,
			"precedence_violations": p, "slot_overlap_pairs": coll, "capacity_exceeded": exceeded}
	}
	nodes := []any{n("a", 4), n("b", 4), n("z", 7)}
	edges := []any{e("a", "b")}
	feasible := []any{iv("z", 1, 0, 7), iv("a", 2, 0, 4), iv("b", 2, 4, 8)}
	hi := int64(math.MaxInt64)
	for _, tc := range []struct {
		nodes, edges, intervals []any
		slots                   int64
		want                    al.Inputs
	}{
		{nodes, edges, feasible, 2, result(true, 8, 2, 0, 0, 0, false)},
		{nodes, edges, []any{iv("a", 2, 4, 8), iv("b", 2, 0, 4), iv("z", 1, 0, 7)}, 2, result(false, 8, 2, 0, 1, 0, false)},
		{nodes, edges, []any{iv("a", 1, 0, 4), iv("b", 1, 7, 11), iv("z", 1, 0, 7)}, 2, result(false, 11, 2, 0, 0, 1, false)},
		{nodes, edges, []any{iv("a", 2, 0, 3), iv("b", 2, 3, 7), iv("z", 1, 0, 7)}, 2, result(false, 7, 2, 1, 0, 0, false)},
		{nodes, []any{}, []any{iv("a", 1, 0, 4), iv("b", 1, 0, 4), iv("z", 2, 0, 7)}, 2, result(false, 7, 3, 0, 0, 1, true)},
		{[]any{n("a", hi), n("b", 1)}, []any{}, []any{iv("a", 1, 0, hi), iv("b", 2, hi-1, hi)}, 2, result(true, hi, 2, 0, 0, 0, false)},
		{[]any{}, []any{}, []any{}, 1, result(true, 0, 0, 0, 0, 0, false)},
	} {
		if got, er := call(tc.nodes, tc.edges, tc.intervals, tc.slots); er != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatal(got, er, tc.want)
		}
	}
	denseNodes, densePlan := make([]any, listScheduleMaxNodes), make([]any, listScheduleMaxNodes)
	for i := range denseNodes {
		id := fmt.Sprintf("t%04d", i)
		denseNodes[i], densePlan[i] = n(id, 1), iv(id, 1, 0, 1)
	}
	if got, er := call(denseNodes, []any{}, densePlan, 1024); er != nil || !reflect.DeepEqual(got, result(false, 1, 1024, 0, 0, 523776, false)) {
		t.Fatal(got, er)
	}
	for _, tc := range []struct {
		nodes, edges, intervals []any
		slots                   int64
		code                    al.Code
	}{
		{nodes, edges, feasible, 0, al.Invalid}, {nodes, edges, feasible, 1025, al.Invalid},
		{nodes, edges, feasible[:2], 2, al.Invalid},
		{nodes, edges, []any{feasible[0], feasible[1], feasible[1]}, 2, al.Invalid},
		{nodes, edges, []any{feasible[0], feasible[1], iv("missing", 2, 4, 8)}, 2, al.Invalid},
		{nodes, edges, []any{feasible[0], feasible[1], iv("b", 3, 4, 8)}, 2, al.Invalid},
		{nodes, edges, []any{feasible[0], feasible[1], iv("b", 2, -1, 3)}, 2, al.Invalid},
		{nodes, edges, []any{feasible[0], feasible[1], iv("b", 2, 4, 4)}, 2, al.Invalid},
		{nodes, edges, []any{feasible[0], feasible[1], al.Inputs{"id": "b", "slot": int64(2), "start": int64(4), "end": int64(8), "token": "unused"}}, 2, al.Invalid},
		{[]any{n("a", 0), nodes[1], nodes[2]}, edges, feasible, 2, al.Invalid},
		{nodes, append(edges, e("b", "a")), feasible, 2, al.Invalid},
		{denseNodes, []any{}, append(densePlan, iv("x", 1, 0, 1)), 1, al.Limit},
	} {
		if got, er := call(tc.nodes, tc.edges, tc.intervals, tc.slots); got != nil || !al.Is(er, tc.code) {
			t.Fatal(got, er, tc.code)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, er := graphCheckSchedule(ctx, al.Inputs{"nodes": nodes, "edges": edges, "intervals": feasible, "slots": int64(2)}); got != nil || !al.Is(er, al.Canceled) {
		t.Fatal(got, er)
	}
}

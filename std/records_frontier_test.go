package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestRecordFrontier(t *testing.T) {
	var r al.Registry
	if e := registerRecordFrontier(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(rows []any, goals al.Inputs) (any, error) {
		return c.Invoke(context.Background(), "records.pareto_frontier_int@1.0.0", al.Inputs{"rows": rows, "objectives": goals}, al.Limits{})
	}
	row := func(id string, cost, quality int64) any { return al.Inputs{"id": id, "cost": cost, "quality": quality} }
	goals := al.Inputs{"cost": "min", "quality": "max"}
	cheap, accurate, mid, tie := row("cheap", math.MinInt64, 0), row("accurate", math.MaxInt64, math.MaxInt64),
		row("mid", 3, 4), row("same_metrics", 3, 4)
	in := []any{cheap, row("dominated", 4, 4), accurate, mid, tie, row("worse", math.MaxInt64, math.MinInt64)}
	if got, e := call(in, goals); e != nil || !reflect.DeepEqual(got, []any{cheap, accurate, mid, tie}) {
		t.Fatalf("frontier: %v %v", got, e)
	}
	if got, e := call([]any{}, goals); e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("empty: %v %v", got, e)
	}
	for _, tc := range []struct {
		rows  []any
		goals al.Inputs
		code  al.Code
	}{
		{in, al.Inputs{}, al.Invalid}, {in, al.Inputs{"cost": "unknown"}, al.Invalid},
		{append(in, al.Inputs{"cost": int64(2)}), goals, al.Invalid},
		{append(in, al.Inputs{"cost": int64(2), "quality": "4"}), goals, al.Invalid},
		{make([]any, 0), al.Inputs{"": "min"}, al.Invalid},
		{make([]any, frontierMaxOptions+1), goals, al.Invalid},
	} {
		if got, e := call(tc.rows, tc.goals); got != nil || !al.Is(e, tc.code) {
			t.Fatalf("reject %v: %v %v", tc.code, got, e)
		}
	}
	tooMany := make([]any, frontierMaxOptions+1)
	for i := range tooMany {
		tooMany[i] = cheap
	}
	if v, e := call(tooMany, goals); v != nil || !al.Is(e, al.Limit) {
		t.Fatalf("bound: %v %v", v, e)
	}
}

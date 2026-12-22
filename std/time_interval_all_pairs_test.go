package std

import (
	"context"
	"math"
	"reflect"
	"strconv"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestAllIntervalOverlaps(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(op string, l, r []any) (any, error) {
		return c.Invoke(context.Background(), op+"@1.0.0", al.Inputs{"left": l, "right": r}, al.Limits{})
	}
	const atom = "time.pair_all_interval_overlaps"
	span := func(id string, a, b int64) al.Inputs { return al.Inputs{"id": id, "start": a, "end": b} }
	pair := func(l, r string, a, b, d int64) al.Inputs {
		return al.Inputs{"left_id": l, "right_id": r, "start": a, "end": b, "duration": d}
	}
	left := []any{span("long", -5, 9), span("early", -5, -1), span("nest", 0, 8), span("touch", 9, 10)}
	right := []any{span("past", -8, -5), span("inner", 0, 2), span("wide", 0, 9), span("late", 8, 9)}
	want := []any{pair("long", "inner", 0, 2, 2), pair("long", "wide", 0, 9, 9), pair("long", "late", 8, 9, 1), pair("nest", "inner", 0, 2, 2), pair("nest", "wide", 0, 8, 8)}
	if got, e := call(atom, left, right); e != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, e, want)
	}
	if got, e := call("time.pair_interval_overlaps", left, right); got != nil || !al.Is(e, al.Invalid) {
		t.Fatal(got, e)
	}
	for _, s := range [][]any{[]any{}, []any{span("far", 10, 11)}} {
		if v, e := call(atom, left, s); e != nil || !reflect.DeepEqual(v, []any{}) {
			t.Fatal(v, e)
		}
	}
	const low, high = math.MinInt64, math.MaxInt64
	if v, e := call(atom, []any{span("same", low, -1)}, []any{span("same", low, high)}); e != nil || !reflect.DeepEqual(v, []any{pair("same", "same", low, -1, high)}) {
		t.Fatal(v, e)
	}
	if v, e := call(atom, []any{span("short", low, low+1), span("wide", low, high)}, []any{span("test", low, high)}); v != nil || !al.Is(e, al.Invalid) {
		t.Fatal(v, e)
	}
	for _, bad := range [][]any{
		{span("same", 0, 1), span("same", 1, 2)}, {span("later", 1, 4), span("earlier", 0, 2)}, {span("zero", 0, 0)},
		{al.Inputs{"id": "x", "start": int64(0), "end": int64(1), "other": true}},
	} {
		if v, e := call(atom, []any{}, bad); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	many := func(n int) []any {
		out := make([]any, n)
		for i := range out {
			out[i] = span(strconv.Itoa(i), 0, 1)
		}
		return out
	}
	if v, e := call(atom, many(64), many(64)); e != nil || len(v.([]any)) != intervalAllPairResults {
		t.Fatal(e)
	}
	if v, e := call(atom, many(65), many(64)); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
	if v, e := call(atom, many(intervalAllPairSide+1), []any{}); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
}

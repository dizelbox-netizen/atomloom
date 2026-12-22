package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestTimeGridSplitExact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	row := func(id string, a, b int64) al.Inputs {
		return al.Inputs{"id": id, "start": a, "end": b}
	}
	fragment := func(id string, g, a, b int64) al.Inputs {
		return al.Inputs{"id": id, "bucket_start": g, "start": a, "end": b, "duration": b - a}
	}
	invoke := func(origin, width int64, rows ...any) (any, error) {
		if rows == nil {
			rows = []any{}
		}
		return c.Invoke(t.Context(), "time.split_intervals_by_grid_int@1.0.0",
			al.Inputs{"rows": rows, "origin": origin, "width": width}, al.Limits{})
	}
	for _, tc := range []struct {
		origin, width int64
		rows, want    []any
	}{
		{0, 5, []any{row("z", -3, 8), row("a", 0, 5)}, []any{
			fragment("z", -5, -3, 0), fragment("z", 0, 0, 5), fragment("z", 5, 5, 8), fragment("a", 0, 0, 5),
		}},
		{2, 5, []any{row("a", -4, 2)}, []any{fragment("a", -8, -4, -3), fragment("a", -3, -3, 2)}},
		{math.MinInt64, 1, []any{row("a", math.MaxInt64-1, math.MaxInt64)}, []any{fragment("a", math.MaxInt64-1, math.MaxInt64-1, math.MaxInt64)}},
		{math.MinInt64, math.MaxInt64, []any{row("a", math.MinInt64, -1)}, []any{fragment("a", math.MinInt64, math.MinInt64, -1)}},
		{math.MinInt64, 6148914691236517205, []any{row("full", math.MinInt64, math.MaxInt64)}, []any{fragment("full", math.MinInt64, math.MinInt64, -3074457345618258603), fragment("full", -3074457345618258603, -3074457345618258603, 3074457345618258602), fragment("full", 3074457345618258602, 3074457345618258602, math.MaxInt64)}},
		{0, 5, nil, []any{}},
	} {
		got, err := invoke(tc.origin, tc.width, tc.rows...)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("got %v (%v), want %v", got, err, tc.want)
		}
	}
	got, err := invoke(0, 1, row("exact-cap", 0, 2048))
	if err != nil || len(got.([]any)) != 2048 {
		t.Fatalf("exact cap: %v", err)
	}
	many := make([]any, 129)
	for i := range many {
		many[i] = row("x", 0, 1)
	}
	for _, tc := range []struct {
		origin, width int64
		rows          []any
		code          al.Code
	}{
		{0, 0, nil, al.Invalid},
		{0, 1, []any{row("x", 0, 0)}, al.Invalid},
		{0, 1, []any{row("x", 0, 1), row("x", 2, 3)}, al.Invalid},
		{0, 1, []any{al.Inputs{"id": "q", "start": int64(0), "end": int64(1), "extra": true}}, al.Invalid},
		{0, 1, []any{row(strings.Repeat("a", 129), 0, 1)}, al.Limit},
		{0, 1, many, al.Limit},
		{0, 1, []any{row("passed-first", -1, 0), row("over", 0, 2048)}, al.Limit},
		{0, 5, []any{row("underflow", math.MinInt64, math.MinInt64+1)}, al.Limit},
		{0, 5, []any{row("overflow", math.MaxInt64-1, math.MaxInt64)}, al.Limit},
	} {
		v, e := invoke(tc.origin, tc.width, tc.rows...)
		if v != nil || !al.Is(e, tc.code) {
			t.Fatalf("want no result and %s, got %v (%v)", tc.code, v, e)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	v, e := splitIntervalsByGrid(ctx, nil)
	if v != nil || !al.Is(e, al.Canceled) {
		t.Fatal("canceled input did not fail closed")
	}
}

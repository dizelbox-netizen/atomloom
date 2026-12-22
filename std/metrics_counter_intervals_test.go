package std

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCounterIntervalsExactAndClosed(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	row := func(s string, at, g, v int64) al.Inputs {
		return al.Inputs{"series": s, "at": at, "generation": g, "value": v}
	}
	want := func(s string, at int64, prev any, status string, delta any) al.Inputs {
		return al.Inputs{"series": s, "at": at, "previous_at": prev, "status": status, "delta": delta}
	}
	call := func(gap int64, rows []any) (any, error) {
		return c.Invoke(t.Context(), "metrics.counter_intervals_int@1.0.0",
			al.Inputs{"samples": rows, "max_gap": gap}, al.Limits{})
	}
	samples := []any{
		row("A", math.MinInt64, 0, 0), row("B", math.MinInt64, 0, 5),
		row("A", -1, 0, math.MaxInt64), row("B", math.MaxInt64, 1, 0),
		row("A", 0, 0, math.MaxInt64), row("A", math.MaxInt64, 0, math.MaxInt64),
		row("C", math.MinInt64, 0, 0), row("C", math.MaxInt64, 0, 1),
	}
	expected := []any{
		want("A", math.MinInt64, nil, "baseline", nil), want("B", math.MinInt64, nil, "baseline", nil),
		want("A", -1, int64(math.MinInt64), "observed", int64(math.MaxInt64)),
		want("B", math.MaxInt64, int64(math.MinInt64), "reset", nil),
		want("A", 0, int64(-1), "observed", int64(0)), want("A", math.MaxInt64, int64(0), "observed", int64(0)),
		want("C", math.MinInt64, nil, "baseline", nil), want("C", math.MaxInt64, int64(math.MinInt64), "gap", nil),
	}
	if got, e := call(math.MaxInt64, samples); e != nil || !reflect.DeepEqual(got, expected) {
		t.Fatalf("signed/interleaved receipt: %v (%v)", got, e)
	}
	if got, e := call(1, []any{}); e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("empty receipt: %v (%v)", got, e)
	}
	atCap := make([]any, counterIntervalSampleLimit)
	for i := range atCap {
		atCap[i] = row(fmt.Sprintf("s%d", i%counterIntervalSeriesLimit), int64(i), 0, int64(i))
	}
	if got, e := call(128, atCap); e != nil || len(got.([]any)) != counterIntervalSampleLimit {
		t.Fatalf("exact cap: %v", e)
	}
	series := make([]any, counterIntervalSeriesLimit+1)
	for i := range series {
		series[i] = row(fmt.Sprintf("s%d", i), 0, 0, 0)
	}
	for _, tc := range []struct {
		rows []any
		gap  int64
		code al.Code
	}{
		{[]any{}, 0, al.Invalid},
		{series, 1, al.Limit},
		{append(atCap, row("extra", 0, 0, 0)), 1, al.Limit},
		{[]any{row(strings.Repeat("a", 65), 0, 0, 0)}, 1, al.Limit},
		{[]any{row("A", 10, 0, 0), row("A", 10, 1, 1)}, 1, al.Invalid},
		{[]any{row("A", 10, 1, 0), row("A", 20, 0, 1)}, 1, al.Invalid},
		{[]any{row("A", math.MinInt64, 0, 2), row("B", 0, 0, 0), row("A", math.MaxInt64, 0, 1)}, 1, al.Invalid},
		{[]any{row("A", 10, 0, 0), al.Inputs{"series": "B", "at": int64(0), "generation": int64(0), "value": false}}, 1, al.Invalid},
		{[]any{row("A", 1, -1, 0)}, 1, al.Invalid},
		{[]any{row("A", 1, 0, -1)}, 1, al.Invalid},
	} {
		got, e := call(tc.gap, tc.rows)
		if got != nil || !al.Is(e, tc.code) {
			t.Fatalf("want %s and no output, got %v (%v)", tc.code, got, e)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, e := counterIntervals(ctx, nil); got != nil || !al.Is(e, al.Canceled) {
		t.Fatal("canceled witness must have no result")
	}
}

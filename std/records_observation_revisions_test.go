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

func TestObservationRevisionHistory(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	row := func(k string, o, a, v int64) any {
		return al.Inputs{"key": k, "observed": o, "available": a, "value": v}
	}
	run := func(rows []any, at int64) (any, error) {
		return c.Invoke(t.Context(), "records.observation_revision_history_int@1.0.0", al.Inputs{"rows": rows, "cutoff": at}, al.Limits{})
	}
	rows := []any{row("A", math.MinInt64, 11, 7), row("B", 0, 3, 0), row("A", 0, 10, 8),
		row("A", math.MinInt64, 10, math.MaxInt64), row("A", math.MinInt64, 5, math.MinInt64), row("A", math.MinInt64, 8, math.MinInt64)}
	rec := func(k string, o, a, v int64, pa, pv, d any, s string) any {
		return al.Inputs{"key": k, "observed": o, "available": a, "value": v, "prior_available": pa, "prior_value": pv, "delta": d, "status": s}
	}
	want := []any{rec("A", math.MinInt64, 5, math.MinInt64, nil, nil, nil, "initial"),
		rec("A", math.MinInt64, 8, math.MinInt64, int64(5), int64(math.MinInt64), "0", "repeated"),
		rec("A", math.MinInt64, 10, math.MaxInt64, int64(8), int64(math.MinInt64), "18446744073709551615", "revised"),
		rec("A", 0, 10, 8, nil, nil, nil, "initial"), rec("B", 0, 3, 0, nil, nil, nil, "initial")}
	if got, err := run(rows, 10); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("wrong known chronology: %v / %v", got, err)
	}
	if got, err := run(rows, 2); err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("no known releases: %v / %v", got, err)
	}
	for _, tcase := range []struct {
		tail any
		code al.Code
	}{
		{rows[0], al.Conflict}, {row("unknown", 20, 19, 5), al.Invalid},
		{al.Inputs{"key": "A", "observed": int64(7), "available": int64(99), "value": false}, al.Invalid},
		{row(strings.Repeat("é", 65), 5, 99, 0), al.Limit},
	} {
		if got, err := run(append(rows[:len(rows):len(rows)], tcase.tail), 10); got != nil || !al.Is(err, tcase.code) {
			t.Fatalf("invalid future row accepted: %v / %v", got, err)
		}
	}
	long := make([]any, observationRevisionRows+1)
	for i := range long {
		long[i] = row(fmt.Sprintf("s%04d", i), 0, 0, int64(i))
	}
	if got, err := run(long[:observationRevisionRows], 0); err != nil || len(got.([]any)) != observationRevisionRows {
		t.Fatalf("at row cap: %v", err)
	}
	if got, err := run(long, 0); got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("above row cap: %v / %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := observationRevisionHistory(ctx, al.Inputs{"rows": rows, "cutoff": int64(10)}); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("cancel: %v / %v", got, err)
	}
}

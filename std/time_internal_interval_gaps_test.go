package std

import (
	"context"
	"errors"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestInternalIntervalGaps(t *testing.T) {
	row := func(a, b int64) any { return al.Inputs{"start": a, "end": b} }
	gap := func(a, b, d int64) any { return al.Inputs{"start": a, "end": b, "duration": d} }
	for _, c := range []struct {
		name     string
		in, want []any
		cap      int64
	}{
		{"unsorted nested and touching", []any{row(8, 10), row(1, 3), row(-5, -2), row(0, 1), row(2, 4), row(0, 3)}, []any{gap(-2, 0, 2)}, 4},
		{"min/max gap omitted", []any{row(math.MinInt64, math.MinInt64+1), row(math.MaxInt64-1, math.MaxInt64)}, []any{}, math.MaxInt64},
		{"max exact omitted", []any{row(math.MinInt64, math.MinInt64+1), row(0, 1)}, []any{}, math.MaxInt64},
		{"max minus one returned", []any{row(math.MinInt64, math.MinInt64+1), row(-1, 0)}, []any{gap(math.MinInt64+1, -1, math.MaxInt64-1)}, math.MaxInt64},
		{"max local one ms", []any{row(math.MaxInt64-4, math.MaxInt64-2), row(math.MaxInt64-1, math.MaxInt64)}, []any{gap(math.MaxInt64-2, math.MaxInt64-1, 1)}, 2},
		{"threshold one", []any{row(0, 1), row(2, 3)}, []any{}, 1},
		{"empty", []any{}, []any{}, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, e := (al.Compiler{Atoms: Registry().Snapshot()}).Invoke(context.Background(), "time.internal_interval_gaps@1.0.0", al.Inputs{"intervals": c.in, "shorter_than": c.cap}, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, c.want) {
				t.Fatal(got, e, c.want)
			}
		})
	}
	rows := make([]any, 1025)
	for i := range rows {
		rows[i] = row(0, 1)
	}
	for _, c := range []struct {
		rows []any
		cap  int64
		code al.Code
	}{
		{rows, 2, al.Limit}, {[]any{}, 0, al.Invalid}, {[]any{}, -1, al.Invalid},
		{[]any{row(0, 1), row(2, 2)}, 1, al.Invalid},
		{[]any{al.Inputs{"start": int64(0), "end": int64(1), "id": "not allowed"}}, 1, al.Invalid},
	} {
		got, e := internalIntervalGaps(context.Background(), al.Inputs{"intervals": c.rows, "shorter_than": c.cap})
		if got != nil || al.CodeOf(e) != c.code {
			t.Fatal(got, e, c.code)
		}
	}
	if got, e := internalIntervalGaps(context.Background(), al.Inputs{"intervals": rows[:1024], "shorter_than": int64(1)}); e != nil || len(got.([]any)) != 0 {
		t.Fatal(got, e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, e := internalIntervalGaps(ctx, al.Inputs{"intervals": rows[:1024], "shorter_than": int64(1)}); got != nil || !errors.Is(e, context.Canceled) {
		t.Fatal(got, e)
	}
}

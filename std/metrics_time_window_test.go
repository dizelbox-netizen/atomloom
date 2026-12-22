package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestTrailingTimeStats(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	row := func(t, v int64) al.Inputs { return al.Inputs{"at": t, "value": v} }
	stat := func(t, n, v int64) al.Inputs { return al.Inputs{"at": t, "count": n, "sum": v} }
	call := func(samples []any, w int64) (any, error) {
		return c.Invoke(context.Background(), "metrics.trailing_time_stats_int@1.0.0",
			al.Inputs{"samples": samples, "width": w}, al.Limits{})
	}
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	got, err := call([]any{row(lo, -1), row(lo+1, hi), row(lo+2, 1), row(hi, hi)}, 3)
	want := []any{stat(lo, 1, -1), stat(lo+1, 2, hi-1), stat(lo+2, 3, hi), stat(hi, 1, hi)}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
	got, err = call([]any{row(0, 4), row(3, 5)}, 3)
	if err != nil || !reflect.DeepEqual(got, []any{stat(0, 1, 4), stat(3, 1, 5)}) {
		t.Fatal(got, err)
	}
	// Evicting the first value temporarily puts the accumulator above MaxInt64.
	got, err = call([]any{row(0, -1), row(1, hi), row(2, 1), row(3, -1)}, 3)
	if err != nil || !reflect.DeepEqual(got, []any{stat(0, 1, -1), stat(1, 2, hi-1), stat(2, 3, hi), stat(3, 3, hi)}) {
		t.Fatal(got, err)
	}
	for _, invalid := range [][]any{{row(0, hi), row(1, 1)}, {row(1, 0), row(1, 0)}, {row(2, 0), row(1, 0)}, {al.Inputs{"at": int64(1)}}} {
		if out, e := call(invalid, 3); out != nil || !al.Is(e, al.Invalid) {
			t.Fatal(out, e)
		}
	}
	if out, e := call([]any{}, 0); out != nil || !al.Is(e, al.Invalid) {
		t.Fatal(out, e)
	}
	if out, e := call([]any{}, 1); e != nil || !reflect.DeepEqual(out, []any{}) {
		t.Fatal(out, e)
	}
	tooMany := make([]any, trailingTimeMaxRows+1)
	for i := range tooMany {
		tooMany[i] = row(int64(i), 0)
	}
	if out, e := call(tooMany, 1); out != nil || !al.Is(e, al.Limit) {
		t.Fatal(out, e)
	}
}

package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestFreshValueBandRuns(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	sample := func(t, v int64) any { return al.Inputs{"time": t, "value": v} }
	run := func(rows []any, a, b, age, lo, hi int64) (any, error) {
		return c.Invoke(t.Context(), "metrics.fresh_value_band_runs_int@1.0.0",
			al.Inputs{"samples": rows, "start": a, "end": b, "max_age": age, "low": lo, "high": hi}, al.Limits{})
	}
	r := func(a, b int64, s, n string) any { return al.Inputs{"start": a, "end": b, "status": s, "ticks": n} }
	samples := []any{sample(0, 8), sample(1, 7), sample(5, 9), sample(6, 2), sample(7, 5), sample(11, 1)}
	want := []any{r(-1, 0, "unobserved", "1"), r(0, 3, "above", "3"), r(3, 5, "stale", "2"), r(5, 6, "above", "1"),
		r(6, 9, "within", "3"), r(9, 11, "stale", "2"), r(11, 12, "below", "1")}
	if got, err := run(samples, -1, 12, 2, 2, 5); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("wrong runs: %v / %v", got, err)
	}
	wide := []any{sample(math.MinInt64, math.MinInt64), sample(-1, 0), sample(math.MaxInt64-1, math.MaxInt64)}
	want = []any{r(math.MinInt64, math.MaxInt64, "within", "18446744073709551615")}
	if got, err := run(wide, math.MinInt64, math.MaxInt64, math.MaxInt64, math.MinInt64, math.MaxInt64); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("full extent: %v / %v", got, err)
	}
	if got, err := run([]any{}, 0, 1, 1, 0, 0); err != nil || !reflect.DeepEqual(got, []any{r(0, 1, "unobserved", "1")}) {
		t.Fatalf("empty: %v / %v", got, err)
	}
	for _, bad := range [][]any{{sample(0, 1), sample(0, 2)}, {sample(0, 1), al.Inputs{"time": int64(200), "value": false}}} {
		if got, err := run(bad, 0, 1, 1, 0, 0); got != nil || !al.Is(err, al.Invalid) {
			t.Fatalf("invalid series: %v / %v", got, err)
		}
	}
	if got, err := run(samples, 0, 1, 1, 2, 1); got != nil || !al.Is(err, al.Invalid) {
		t.Fatalf("inverted band: %v / %v", got, err)
	}
	long := make([]any, freshBandSampleCap+1)
	for i := range long {
		long[i] = sample(int64(i), int64(i))
	}
	if got, err := run(long[:freshBandSampleCap], 0, 1, 1, 0, 0); err != nil || got == nil {
		t.Fatalf("sample cap: %v", err)
	}
	if got, err := run(long, 0, 1, 1, 0, 0); got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("over cap: %v / %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := freshBandRuns(ctx, al.Inputs{}); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("cancel: %v / %v", got, err)
	}
}

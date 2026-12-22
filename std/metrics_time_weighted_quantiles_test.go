package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestTimeWeightedQuantiles(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	sample := func(t, x int64) any { return al.Inputs{"time": t, "value": x} }
	p := func(q int64, v any) any { return al.Inputs{"percentile": q, "value": v} }
	run := func(samples []any, from, to, age int64, qs []any) (any, error) {
		return c.Invoke(t.Context(), "metrics.time_weighted_quantiles_int@1.0.0", al.Inputs{"samples": samples, "start": from, "end": to, "max_age": age, "percentiles": qs}, al.Limits{})
	}
	samples := []any{sample(0, 100), sample(1, -5), sample(5, 100), sample(11, 0)}
	want := al.Inputs{"covered_ticks": "8", "uncovered_ticks": "5", "quantiles": []any{
		p(100, int64(100)), p(50, int64(0)), p(37, int64(-5)), p(75, int64(100))}}
	qs := []any{int64(100), int64(50), int64(37), int64(75)}
	if got, err := run(samples, -1, 12, 3, qs); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("wrong weights or order: %v / %v", got, err)
	}
	wide := []any{sample(math.MinInt64, math.MaxInt64), sample(-1, math.MinInt64), sample(math.MaxInt64-1, 0)}
	want = al.Inputs{"covered_ticks": "18446744073709551615", "uncovered_ticks": "0", "quantiles": []any{
		p(100, int64(math.MaxInt64)), p(50, int64(0)), p(49, int64(math.MinInt64))}}
	if got, err := run(wide, math.MinInt64, math.MaxInt64, math.MaxInt64, []any{int64(100), int64(50), int64(49)}); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("whole signed horizon: %v / %v", got, err)
	}
	want = al.Inputs{"covered_ticks": "0", "uncovered_ticks": "1", "quantiles": []any{p(1, nil)}}
	if got, err := run(samples, -1, 0, 3, []any{int64(1)}); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("undefined quantile: %v / %v", got, err)
	}
	for _, bad := range [][]any{{}, {int64(0)}, {int64(101)}, {false}, {int64(1), int64(1)}} {
		if got, err := run(samples, -1, 12, 3, bad); got != nil || !al.Is(err, al.Invalid) {
			t.Fatalf("malformed quantiles: %v / %v", got, err)
		}
	}
	if got, err := run(append(samples, sample(11, 9)), -1, 1, 3, qs); got != nil || !al.Is(err, al.Invalid) {
		t.Fatalf("malformed off-window sample: %v / %v", got, err)
	}
	dense := make([]any, timeWeightedSampleCap+1)
	for i := range dense {
		dense[i] = sample(int64(i), int64(i))
	}
	if got, err := run(dense[:timeWeightedSampleCap], 0, 1, 1, []any{int64(1)}); err != nil || got == nil {
		t.Fatalf("at sample cap: %v", err)
	}
	if got, err := run(dense, 0, 1, 1, qs); got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("sample cap: %v / %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := timeWeightedQuantiles(ctx, al.Inputs{}); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("cancel: %v / %v", got, err)
	}
}

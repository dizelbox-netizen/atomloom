package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCompareAlignedLags(t *testing.T) {
	ctx := context.Background()
	reg := new(al.Registry)
	if err := registerAlignedLags(reg); err != nil {
		t.Fatal(err)
	}
	compiler := al.Compiler{Atoms: reg.Snapshot()}
	row := func(at, v int64) al.Inputs { return al.Inputs{"at": at, "value": v} }
	call := func(left, right, lags []any) (any, error) {
		return compiler.Invoke(ctx, "metrics.compare_aligned_lags_int@1.0.0",
			al.Inputs{"left": left, "right": right, "lags": lags}, al.Limits{})
	}
	left := []any{row(math.MinInt64, math.MaxInt64), row(0, math.MinInt64), row(math.MaxInt64, math.MaxInt64)}
	right := []any{row(math.MinInt64, math.MinInt64), row(-1, 0), row(0, math.MaxInt64), row(math.MaxInt64, math.MinInt64)}
	lags := []any{int64(math.MinInt64), int64(0), int64(math.MaxInt64), int64(1)}
	report := func(lag, paired int64, sum any) al.Inputs {
		return al.Inputs{"lag": lag, "paired": paired, "left_unpaired": 3 - paired,
			"right_unpaired": 4 - paired, "absolute_error_sum": sum}
	}
	want := []any{
		report(math.MinInt64, 2, "9223372036854775807"),
		report(0, 3, "55340232221128654845"),
		report(math.MaxInt64, 2, "9223372036854775807"),
		report(1, 0, nil),
	}
	got, err := call(left, right, lags)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("exact lag results: %v / %v, want %v", got, err, want)
	}
	match, err := call([]any{row(0, 4)}, []any{row(0, 4)}, []any{int64(0)})
	if err != nil || match.([]any)[0].(al.Inputs)["absolute_error_sum"] != "0" {
		t.Fatalf("zero not kept distinct from null: %v / %v", match, err)
	}
	for _, tc := range []struct {
		left, right, lags []any
	}{
		{left, right, []any{}},
		{left, right, []any{int64(0), int64(0)}},
		{left, right, []any{true}},
		{left, []any{row(2, 1), row(1, 2)}, lags},
		{left, []any{row(2, 1), row(2, 2)}, lags},
		{left, []any{row(0, 1), al.Inputs{"at": int64(1), "value": true}}, lags},
		{left, []any{row(0, 1), al.Inputs{"at": int64(1), "value": int64(1), "extra": nil}}, lags},
	} {
		if got, err := call(tc.left, tc.right, tc.lags); got != nil || !al.Is(err, al.Invalid) {
			t.Errorf("bad input did not fail closed: present=%t / %v", got != nil, err)
		}
	}
	maxSeries := make([]any, alignedLagSampleCap+1)
	for i := range maxSeries {
		maxSeries[i] = row(int64(i), 0)
	}
	if got, err := call(maxSeries, right, lags); got != nil || !al.Is(err, al.Limit) {
		t.Errorf("over series limit returned output: %v / %v", got, err)
	}
	fullLags := make([]any, alignedLagCountCap+1)
	for i := range fullLags {
		fullLags[i] = int64(i)
	}
	if got, err := call(left, right, fullLags); got != nil || !al.Is(err, al.Limit) {
		t.Errorf("over lag limit returned output: %v / %v", got, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if got, err := compareAlignedLags(canceled, al.Inputs{"left": left, "right": right, "lags": lags}); got != nil || !al.Is(err, al.Canceled) {
		t.Errorf("cancellation returned output: %v / %v", got, err)
	}
}

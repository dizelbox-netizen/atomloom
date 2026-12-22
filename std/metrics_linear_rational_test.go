package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestLinearRationalSeries(t *testing.T) {
	ctx := context.Background()
	reg := new(al.Registry)
	if err := registerStepSeries(reg); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: reg.Snapshot()}
	call := func(name string, in al.Inputs) (any, error) {
		return c.Invoke(ctx, "metrics.linear_"+name+"_rational_int@1.0.0", in, al.Limits{})
	}
	row := func(at, v int64) al.Inputs { return al.Inputs{"at": at, "value": v} }
	ratio := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	point := func(at int64, status string, value any) al.Inputs {
		return al.Inputs{"at": at, "status": status, "value": value}
	}
	samples := []any{row(0, -2), row(3, 1), row(4, 7), row(12, 9)}
	times := []any{int64(5), int64(1), int64(4), int64(-1), int64(12), int64(1)}
	got, err := call("resample", al.Inputs{"samples": samples, "times": times, "max_gap": int64(3)})
	want := []any{point(5, "gap", nil), point(1, "interpolated", ratio("-1", "1")), point(4, "observed", ratio("7", "1")),
		point(-1, "outside", nil), point(12, "observed", ratio("9", "1")), point(1, "interpolated", ratio("-1", "1"))}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("resample %v / %v; want %v", got, err, want)
	}
	for _, tc := range []struct {
		rows            []any
		start, end, gap int64
		status          string
		value           any
	}{
		{samples, 0, 1, 3, "covered", ratio("-3", "2")},
		{samples, 1, 4, 3, "covered", ratio("4", "1")},
		{samples, 4, 5, 3, "gap", nil},
		{samples, -1, 5, 3, "outside", nil},
		{samples, 4, 12, 8, "covered", ratio("64", "1")},
		{[]any{row(math.MinInt64, 0), row(math.MaxInt64, 0)}, -1, 1, math.MaxInt64, "gap", nil},
		{[]any{row(math.MinInt64, math.MaxInt64), row(-1, math.MaxInt64)}, math.MinInt64, -1, math.MaxInt64,
			"covered", ratio("85070591730234615847396907784232501249", "1")},
	} {
		in := al.Inputs{"samples": tc.rows, "start": tc.start, "end": tc.end, "max_gap": tc.gap}
		got, err := call("integral", in)
		want := al.Inputs{"start": tc.start, "end": tc.end, "status": tc.status, "integral": tc.value}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("integral got %v / %v; want %v", got, err, want)
		}
	}
	extreme := []any{row(-1, math.MinInt64), row(1, math.MaxInt64)}
	if got, e := call("resample", al.Inputs{"samples": extreme, "times": []any{int64(0)}, "max_gap": int64(2)}); e != nil ||
		!reflect.DeepEqual(got, []any{point(0, "interpolated", ratio("-1", "2"))}) {
		t.Errorf("signed midpoint %v / %v", got, e)
	}
	for _, tc := range []struct {
		samples, times []any
		gap            int64
	}{
		{samples, []any{int64(1), false}, 3},
		{samples, times, 0},
		{samples[:1], times, 3},
		{[]any{row(0, 1), row(0, 2)}, times, 3},
		{[]any{row(0, 1), al.Inputs{"at": int64(1), "value": true}}, times, 3},
		{[]any{row(0, 1), al.Inputs{"at": int64(1), "value": int64(7), "extra": true}}, times, 3},
	} {
		if got, e := call("resample", al.Inputs{"samples": tc.samples, "times": tc.times, "max_gap": tc.gap}); got != nil || !al.Is(e, al.Invalid) {
			t.Errorf("malformed resample: %t / %v", got != nil, e)
		}
	}
	if got, e := call("integral", al.Inputs{"samples": samples, "start": int64(2), "end": int64(2), "max_gap": int64(2)}); got != nil || !al.Is(e, al.Invalid) {
		t.Errorf("nonpositive integration width: %t / %v", got != nil, e)
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	if got, e := linearRationalResample(canceled, al.Inputs{"samples": samples, "times": times, "max_gap": int64(3)}); got != nil || !al.Is(e, al.Canceled) {
		t.Errorf("canceled result: %t / %v", got != nil, e)
	}
}

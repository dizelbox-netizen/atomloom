package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestBucketRegularInt(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(start, end, step, width int64, rows ...any) (any, error) {
		if rows == nil {
			rows = []any{}
		}
		return c.Invoke(context.Background(), "metrics.bucket_regular_int@1.0.0", al.Inputs{"start": start, "end": end, "step": step, "width": width, "samples": rows}, al.Limits{})
	}
	s := func(t, v int64) al.Inputs { return al.Inputs{"time": t, "value": v} }
	row := func(a, b, expected, observed int64, status string, stats any) al.Inputs {
		return al.Inputs{"start": a, "end": b, "expected": expected, "observed": observed, "status": status, "stats": stats}
	}
	ms := func(lo, hi, sum int64) al.Inputs { return al.Inputs{"min": lo, "max": hi, "sum": sum} }
	const lo, hi = math.MinInt64, math.MaxInt64
	for _, tc := range []struct {
		start, end, step, width int64
		rows, want              []any
	}{
		{lo, lo + 5, 1, 3, []any{s(lo, hi), s(lo+1, 1), s(lo+2, -1)}, []any{row(lo, lo+3, 3, 3, "complete", ms(-1, hi, hi)), row(lo+3, lo+5, 2, 0, "partial", nil)}},
		{hi - 4, hi, 1, 2, []any{s(hi-1, lo), s(hi-2, 0)}, []any{row(hi-4, hi-2, 2, 0, "gap", nil), row(hi-2, hi, 2, 2, "complete", ms(lo, 0, lo))}},
		{lo, hi, hi, hi, []any{}, []any{row(lo, -1, 1, 0, "gap", nil), row(-1, hi-1, 1, 0, "gap", nil), row(hi-1, hi, 1, 0, "partial", nil)}},
		{-2, 2, 1, 4, []any{s(-2, hi), s(-1, hi)}, []any{row(-2, 2, 4, 2, "gap", nil)}},
	} {
		v, e := call(tc.start, tc.end, tc.step, tc.width, tc.rows...)
		if e != nil || !reflect.DeepEqual(v, tc.want) {
			t.Fatal(v, e, tc.want)
		}
	}
	for _, tc := range []struct {
		start, end, step, width int64
		rows                    []any
		code                    al.Code
	}{
		{0, 4, 1, 2, []any{s(0, 1), s(0, 1)}, al.Conflict},
		{-2, 2, 2, 2, []any{s(-1, 1)}, al.Invalid},
		{-2, 2, 2, 2, []any{s(2, 1)}, al.Invalid},
		{-2, 2, 2, 2, []any{s(-4, 1)}, al.Invalid},
		{0, 4, 2, 3, nil, al.Invalid},
		{0, 0, 1, 1, nil, al.Invalid},
		{0, 2, 1, 2, []any{s(0, hi), s(1, 1)}, al.Invalid},
		{lo, hi, 1, 1, nil, al.Limit},
		{0, timeBucketCountLimit + 1, 1, 1, nil, al.Limit},
		{0, timeBucketSampleLimit + 1, 1, timeBucketSampleLimit, nil, al.Limit},
	} {
		if v, e := call(tc.start, tc.end, tc.step, tc.width, tc.rows...); v != nil || !al.Is(e, tc.code) {
			t.Fatal(v, e, tc.code)
		}
	}
}

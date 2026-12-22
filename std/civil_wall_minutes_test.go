package std

import (
	"context"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

type wallTestCancel struct {
	context.Context
	cancel func()
	checks int
}

func (ctx *wallTestCancel) Err() error {
	ctx.checks++
	if ctx.checks == 3 {
		ctx.cancel()
	}
	return ctx.Context.Err()
}

func TestCivilResolveWallMinutes(t *testing.T) {
	row := func(start, end, offset int64) al.Inputs {
		return al.Inputs{"start_utc_minute": start, "end_utc_minute": end, "offset_minutes": offset}
	}
	req := func(dates, offsets []any, minute int64) al.Inputs {
		return al.Inputs{"dates": dates, "minute_of_day": minute, "utc_offsets": offsets}
	}
	run := func(in al.Inputs) (any, error) {
		return (al.Compiler{Atoms: Registry().Snapshot()}).Invoke(t.Context(), "civil.resolve_wall_minutes@1.0.0", in, al.Limits{})
	}
	date := []any{"1970-01-01"}
	full := []any{row(-1440, 1441, 1440)}
	out := func(status string, candidates []any) []any {
		return []any{al.Inputs{"date": "1970-01-01", "minute_of_day": int64(0), "status": status, "utc_minutes": candidates}}
	}
	for _, tc := range []struct {
		table []any
		want  []any
	}{
		{full, out("unique", []any{int64(-1440)})},
		{[]any{row(-1440, 1441, -1440)}, out("unique", []any{int64(1440)})},
		{[]any{row(-1440, 0, 0), row(0, 1441, 30)}, out("nonexistent", []any{})},
		{[]any{row(-1440, 0, 30), row(0, 1441, 0)}, out("ambiguous", []any{int64(-30), int64(0)})},
		{[]any{row(-1440, 0, 0), row(0, 1441, 0)}, out("unique", []any{int64(0)})},
	} {
		got, e := run(req(date, tc.table, 0))
		if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatal(got, e, tc.want)
		}
	}
	if got, e := run(req([]any{}, full, 0)); e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatal(got, e)
	}
	extra := row(1441, 1500, 0)
	extra["zone"] = "wrong"
	wrong := row(1441, 1500, 0)
	wrong["offset_minutes"] = "0"
	manySegments := []any{row(-1440, 0, 0)}
	for i := int64(0); i < wallMinuteMaxSegments; i++ {
		manySegments = append(manySegments, row(i, i+1, 0))
	}
	supported := append(append([]any{}, manySegments[:wallMinuteMaxSegments-1]...), row(wallMinuteMaxSegments-2, 1441, 0))
	if got, e := run(req(date, supported, 0)); e != nil || !reflect.DeepEqual(got, out("unique", []any{int64(0)})) {
		t.Fatal(got, e)
	}
	manyDates := make([]any, wallMinuteMaxDates+1)
	for i := range manyDates {
		manyDates[i] = civilAt(int64(i)).Format(dateLayout)
	}
	if got, e := run(req(manyDates[:wallMinuteMaxDates], []any{row(-1440, 367*1440, 0)}, 0)); e != nil || len(got.([]any)) != wallMinuteMaxDates {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		in   al.Inputs
		code al.Code
	}{
		{req(date, []any{}, 0), al.Invalid},
		{req(date, []any{row(-1439, 1441, 0)}, 0), al.Invalid},
		{req(date, []any{row(-1440, 1440, 0)}, 0), al.Invalid},
		{req(date, []any{row(-1440, 0, 0), row(1, 1441, 30)}, 0), al.Invalid},
		{req(date, []any{row(-1440, 0, 0), row(-1, 1441, 30)}, 0), al.Invalid},
		{req(date, append(append([]any{}, full...), extra), 0), al.Invalid},
		{req(date, append(append([]any{}, full...), wrong), 0), al.Invalid},
		{req(date, []any{row(-1440, 1441, 1441)}, 0), al.Invalid},
		{req(date, []any{row(-1<<63, 1441, 0)}, 0), al.Invalid},
		{req(date, []any{row(-1440, 1<<63-1, 0)}, 0), al.Invalid},
		{req(date, []any{row(-1440, -10, 20), row(-10, 10, 0), row(10, 1441, -20)}, 0), al.Limit},
		{req([]any{"1970-01-01", "1970-01-01"}, full, 0), al.Invalid},
		{req([]any{"1970-01-01", "1970-02-30"}, full, 0), al.Invalid},
		{req([]any{"1970-1-01"}, full, 0), al.Invalid},
		{req(date, full, 1440), al.Invalid},
		{req(date, full, -1), al.Invalid},
		{req(manyDates, full, 0), al.Limit},
		{req(date, manySegments, 0), al.Limit},
	} {
		if got, e := run(tc.in); got != nil || !al.Is(e, tc.code) {
			t.Fatal(got, e, tc.code)
		}
	}
	for _, d := range []string{"0001-01-01", "9999-12-31"} {
		if got, e := run(req([]any{d}, []any{row(wallMinuteMinUTC, wallMinuteMaxUTCEnd, 0)}, 1439)); e != nil || len(got.([]any)) != 1 {
			t.Fatal(got, e)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	mid := &wallTestCancel{Context: ctx, cancel: cancel}
	if got, e := civilResolveWallMinutes(mid, req([]any{"1970-01-01", "1970-01-02"},
		[]any{row(-1440, 2881, 0)}, 0)); got != nil || !al.Is(e, al.Canceled) || mid.checks != 3 {
		t.Fatal(got, e, mid.checks)
	}
}

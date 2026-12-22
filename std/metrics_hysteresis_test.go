package std_test

import (
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestMetricsHysteresisEvents(t *testing.T) {
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	run := func(samples []any, enter, exit, enterN, exitN, gap int64) (any, error) {
		return c.Invoke(t.Context(), "metrics.hysteresis_events_int@1.0.0", al.Inputs{
			"samples": samples, "enter_threshold": enter, "exit_threshold": exit, "enter_count": enterN, "exit_count": exitN, "max_interval": gap,
		}, al.Limits{})
	}
	s := func(at, v int64) al.Inputs { return al.Inputs{"at": at, "value": v} }
	event := func(at, since int64, active bool) al.Inputs {
		return al.Inputs{"at": at, "since": since, "active": active}
	}
	standard := []any{s(0, 12), s(1, 7), s(3, 10), s(6, 12), s(7, 6), s(8, 3), s(14, 3),
		s(15, 12), s(16, 4), s(19, 3), s(20, 12), s(24, 11), s(25, 10)}
	want := []any{event(6, 3, true), event(19, 16, false), event(25, 24, true)}
	extreme := []any{s(math.MinInt64, math.MaxInt64), s(0, math.MaxInt64), s(math.MaxInt64-1, math.MaxInt64)}
	for _, tc := range []struct {
		name                            string
		input                           []any
		enter, exit, enterN, exitN, gap int64
		want                            []any
	}{
		{"transient-band-signed-gap", standard, 10, 4, 2, 2, 3, want},
		{"signed-extreme-gap-resets", extreme, math.MaxInt64, math.MinInt64, 2, 1, math.MaxInt64, []any{event(math.MaxInt64-1, 0, true)}},
		{"signed-exit", []any{s(math.MinInt64, math.MaxInt64), s(math.MaxInt64, math.MinInt64)}, math.MaxInt64, math.MinInt64, 1, 1, math.MaxInt64,
			[]any{event(math.MinInt64, math.MinInt64, true), event(math.MaxInt64, math.MaxInt64, false)}},
		{"empty", []any{}, 10, 4, 1, 1, 1, []any{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := run(tc.input, tc.enter, tc.exit, tc.enterN, tc.exitN, tc.gap)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatal("unexpected hysteresis events", got, err)
			}
		})
	}
	overflow := make([]any, 4097)
	for i := range overflow {
		value := int64(4)
		if i%2 == 0 {
			value = 10
		}
		overflow[i] = s(int64(i), value)
	}
	many := make([]any, 16385)
	for i := range many {
		many[i] = s(int64(i), 7)
	}
	for _, tc := range []struct {
		rows                            []any
		enter, exit, enterN, exitN, gap int64
		code                            al.Code
	}{
		{[]any{s(1, 11), s(1, 11)}, 10, 4, 1, 1, 3, al.Invalid},
		{[]any{s(2, 11), s(1, 11)}, 10, 4, 1, 1, 3, al.Invalid},
		{[]any{s(1, 11), al.Inputs{"at": int64(2), "value": "unusable"}}, 10, 4, 1, 1, 3, al.Invalid},
		{[]any{s(1, 11), al.Inputs{"at": int64(2), "value": int64(5), "extra": 0}}, 10, 4, 1, 1, 3, al.Invalid},
		{[]any{}, 5, 5, 1, 1, 3, al.Invalid}, {[]any{}, 5, 6, 1, 1, 3, al.Invalid},
		{[]any{}, 5, 4, 0, 1, 3, al.Invalid}, {[]any{}, 5, 4, 1, 0, 3, al.Invalid}, {[]any{}, 5, 4, 1, 1, 0, al.Invalid},
		{[]any{}, 5, 4, 16385, 1, 3, al.Limit}, {many, 10, 4, 1, 1, 3, al.Limit},
		{overflow, 10, 4, 1, 1, 1, al.Limit},
	} {
		out, e := run(tc.rows, tc.enter, tc.exit, tc.enterN, tc.exitN, tc.gap)
		if out != nil || !al.Is(e, tc.code) {
			t.Fatal("hysteresis failed open", tc.code, e)
		}
	}
}

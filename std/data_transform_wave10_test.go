package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTransformWave10Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	cases := []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.group_frequency_table", al.Inputs{"rows": []any{al.Inputs{"g": "a", "c": nil}, al.Inputs{"g": "a"}, al.Inputs{"g": "a", "c": ""}, al.Inputs{"g": "a", "c": ""}}, "group_field": "g", "category_field": "c"}, []any{al.Inputs{"group": "a", "state": "missing", "value": nil, "count": int64(1)}, al.Inputs{"group": "a", "state": "null", "value": nil, "count": int64(1)}, al.Inputs{"group": "a", "state": "value", "value": "", "count": int64(2)}}},
		{"records.group_first_last_change_int", al.Inputs{"rows": []any{al.Inputs{"key": "x", "at": int64(math.MaxInt64), "value": int64(math.MaxInt64)}, al.Inputs{"key": "x", "at": int64(math.MinInt64), "value": int64(math.MinInt64)}}}, []any{al.Inputs{"key": "x", "count": int64(2), "first_ordinal": int64(1), "last_ordinal": int64(0), "first_value": int64(math.MinInt64), "last_value": int64(math.MaxInt64), "delta": "18446744073709551615"}}},
		{"records.group_running_distinct", al.Inputs{"rows": []any{al.Inputs{"key": "x", "item": ""}, al.Inputs{"key": "y", "item": ""}, al.Inputs{"key": "x", "item": ""}, al.Inputs{"key": "x", "item": "a"}}}, []any{al.Inputs{"ordinal": int64(0), "count": int64(1), "first_occurrence": true}, al.Inputs{"ordinal": int64(1), "count": int64(1), "first_occurrence": true}, al.Inputs{"ordinal": int64(2), "count": int64(1), "first_occurrence": false}, al.Inputs{"ordinal": int64(3), "count": int64(2), "first_occurrence": true}}},
		{"records.assign_group_sessions_int", al.Inputs{"rows": []any{al.Inputs{"key": "x", "at": int64(math.MaxInt64)}, al.Inputs{"key": "x", "at": int64(math.MinInt64)}, al.Inputs{"key": "x", "at": int64(math.MinInt64 + 1)}, al.Inputs{"key": "x", "at": int64(math.MinInt64 + 1)}}, "max_gap": int64(1)}, []any{
			al.Inputs{"ordinal": int64(0), "key": "x", "session": int64(1), "session_start": int64(math.MaxInt64)}, al.Inputs{"ordinal": int64(1), "key": "x", "session": int64(0), "session_start": int64(math.MinInt64)}, al.Inputs{"ordinal": int64(2), "key": "x", "session": int64(0), "session_start": int64(math.MinInt64)}, al.Inputs{"ordinal": int64(3), "key": "x", "session": int64(0), "session_start": int64(math.MinInt64)}}},
		{"records.group_interval_integral_int", al.Inputs{"rows": []any{al.Inputs{"key": "x", "start": int64(math.MinInt64), "end": int64(0), "value": int64(-1)}, al.Inputs{"key": "x", "start": int64(0), "end": int64(math.MaxInt64), "value": int64(1)}}}, []any{al.Inputs{"key": "x", "count": int64(2), "covered_duration": "18446744073709551615", "integral": "-1"}}},
		{"records.group_value_shares_int", al.Inputs{"rows": []any{al.Inputs{"key": "x", "value": int64(math.MaxInt64)}, al.Inputs{"key": "x", "value": int64(math.MaxInt64)}, al.Inputs{"key": "y", "value": int64(0)}}}, []any{al.Inputs{"ordinal": int64(0), "group_total": "18446744073709551614", "share": al.Inputs{"numerator": "1", "denominator": "2"}}, al.Inputs{"ordinal": int64(1), "group_total": "18446744073709551614", "share": al.Inputs{"numerator": "1", "denominator": "2"}}, al.Inputs{"ordinal": int64(2), "group_total": "0", "share": nil}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTransformWave10Refusals(t *testing.T) {
	bad := []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{groupFrequencyTable, al.Inputs{"rows": []any{al.Inputs{"g": "a", "c": false}}, "group_field": "g", "category_field": "c"}},
		{groupFirstLastChange, al.Inputs{"rows": []any{al.Inputs{"key": "a", "at": int64(0), "value": int64(1)}, al.Inputs{"key": "a", "at": int64(0), "value": int64(2)}}}},
		{groupRunningDistinct, al.Inputs{"rows": []any{al.Inputs{"key": "a", "item": "\uFFFD"}}}},
		{assignGroupSessions, al.Inputs{"rows": []any{}, "max_gap": int64(-1)}},
		{groupIntervalIntegral, al.Inputs{"rows": []any{al.Inputs{"key": "a", "start": int64(0), "end": int64(2), "value": int64(1)}, al.Inputs{"key": "a", "start": int64(1), "end": int64(3), "value": int64(1)}}}},
		{groupValueShares, al.Inputs{"rows": []any{al.Inputs{"key": "a", "value": int64(-1)}}}},
	}
	for i, tc := range bad {
		if got, e := tc.f(t.Context(), tc.in); got != nil || e == nil {
			t.Fatalf("case %d accepted", i)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if got, e := tc.f(ctx, tc.in); got != nil || !al.Is(e, al.Canceled) {
			t.Fatalf("cancel %d %v", i, e)
		}
	}
}

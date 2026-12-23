package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestDataTransformWave15Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	a := []any{al.Inputs{"key": "a", "members": []any{"x"}}}
	b := []any{al.Inputs{"key": "a", "members": []any{"y"}}}
	delta := []any{al.Inputs{"key": "a", "added": []any{"y"}, "removed": []any{"x"}}}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.diff_membership_sets", al.Inputs{"before": a, "after": b}, delta},
		{"records.apply_membership_deltas", al.Inputs{"base": a, "deltas": delta}, b},
		{"records.cross_tabulate_scalars", al.Inputs{"rows": []any{al.Inputs{"r": false, "c": nil}, al.Inputs{"r": int64(0), "c": nil}, al.Inputs{"r": false, "c": nil}}, "row_field": "r", "column_field": "c"}, []any{al.Inputs{"row": false, "column": nil, "count": int64(2)}, al.Inputs{"row": int64(0), "column": nil, "count": int64(1)}}},
		{"records.group_rolling_extrema_int", al.Inputs{"rows": []any{al.Inputs{"g": "a", "v": int64(2)}, al.Inputs{"g": "a", "v": int64(2)}, al.Inputs{"g": "a", "v": int64(1)}}, "group_field": "g", "value_field": "v", "width": int64(2)}, []any{al.Inputs{"ordinal": int64(0), "min": int64(2), "max": int64(2), "min_ordinal": int64(0), "max_ordinal": int64(0), "window_count": int64(1)}, al.Inputs{"ordinal": int64(1), "min": int64(2), "max": int64(2), "min_ordinal": int64(0), "max_ordinal": int64(0), "window_count": int64(2)}, al.Inputs{"ordinal": int64(2), "min": int64(1), "max": int64(2), "min_ordinal": int64(2), "max_ordinal": int64(1), "window_count": int64(2)}}},
		{"records.group_rolling_change_count", al.Inputs{"rows": []any{al.Inputs{"g": "a", "v": false}, al.Inputs{"g": "a", "v": int64(0)}, al.Inputs{"g": "a", "v": int64(0)}}, "group_field": "g", "value_field": "v", "width": int64(2)}, []any{al.Inputs{"ordinal": int64(0), "change_count": int64(0), "window_count": int64(1)}, al.Inputs{"ordinal": int64(1), "change_count": int64(1), "window_count": int64(2)}, al.Inputs{"ordinal": int64(2), "change_count": int64(0), "window_count": int64(2)}}},
		{"records.group_coalesce_intervals_int", al.Inputs{"intervals": []any{al.Inputs{"key": "a", "start": int64(2), "end": int64(4)}, al.Inputs{"key": "a", "start": int64(0), "end": int64(2)}}}, []any{al.Inputs{"key": "a", "start": int64(0), "end": int64(4), "ordinals": []any{int64(0), int64(1)}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTransformWave15Refusals(t *testing.T) {
	for _, tc := range []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{diffMembershipSets, al.Inputs{"before": []any{al.Inputs{"key": "a", "members": []any{"x", "x"}}}, "after": []any{}}},
		{applyMembershipDeltas, al.Inputs{"base": []any{al.Inputs{"key": "a", "members": []any{"x"}}}, "deltas": []any{al.Inputs{"key": "a", "added": []any{"x"}, "removed": []any{}}}}},
		{crossTabulateScalars, al.Inputs{"rows": []any{al.Inputs{"r": nil}}, "row_field": "r", "column_field": "c"}},
		{groupRollingExtrema, al.Inputs{"rows": []any{al.Inputs{"g": "a", "v": true}}, "group_field": "g", "value_field": "v", "width": int64(1)}},
		{groupRollingChangeCount, al.Inputs{"rows": []any{al.Inputs{"g": "a"}}, "group_field": "g", "value_field": "v", "width": int64(1)}},
		{groupCoalesceIntervals, al.Inputs{"intervals": []any{al.Inputs{"key": "a", "start": int64(2), "end": int64(2)}}}},
	} {
		if got, e := tc.f(t.Context(), tc.in); got != nil || e == nil {
			t.Fatal("accepted invalid input")
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if got, e := tc.f(ctx, tc.in); got != nil || !al.Is(e, al.Canceled) {
			t.Fatalf("cancel: %v", e)
		}
	}
}

package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTransformWave16Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	a := []any{al.Inputs{"key": "a", "start": int64(math.MinInt64), "end": int64(math.MaxInt64)}}
	b := []any{al.Inputs{"key": "a", "start": int64(-1), "end": int64(1)}}
	rows := []any{al.Inputs{"g": "a", "v": int64(2)}, al.Inputs{"g": "b", "v": int64(1)}, al.Inputs{"g": "a", "v": int64(2)}, al.Inputs{"g": "a", "v": int64(0)}}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.match_keyed_interval_overlaps_int", al.Inputs{"left": a, "right": b}, []any{al.Inputs{"left_ordinal": int64(0), "right_ordinal": int64(0), "start": int64(-1), "end": int64(1)}}},
		{"records.subtract_keyed_intervals_int", al.Inputs{"candidates": a, "blockers": b}, []any{al.Inputs{"candidate_ordinal": int64(0), "start": int64(math.MinInt64), "end": int64(-1)}, al.Inputs{"candidate_ordinal": int64(0), "start": int64(1), "end": int64(math.MaxInt64)}}},
		{"records.assign_interval_lanes_int", al.Inputs{"intervals": append(append([]any{}, a...), b...)}, []any{al.Inputs{"ordinal": int64(0), "lane": int64(0)}, al.Inputs{"ordinal": int64(1), "lane": int64(1)}}},
		{"records.group_hysteresis_int", al.Inputs{"rows": rows, "group_field": "g", "value_field": "v", "low": int64(0), "high": int64(2), "initial": false}, []any{al.Inputs{"ordinal": int64(0), "active": true, "changed": true}, al.Inputs{"ordinal": int64(1), "active": false, "changed": false}, al.Inputs{"ordinal": int64(2), "active": true, "changed": false}, al.Inputs{"ordinal": int64(3), "active": false, "changed": true}}},
		{"records.group_value_transition_pairs", al.Inputs{"rows": rows, "group_field": "g", "value_field": "v"}, []any{al.Inputs{"key": "a", "before_ordinal": int64(2), "after_ordinal": int64(3), "before": int64(2), "after": int64(0)}}},
		{"records.group_materialize_value_runs", al.Inputs{"rows": rows, "group_field": "g", "value_field": "v"}, []any{al.Inputs{"key": "a", "value": int64(2), "ordinals": []any{int64(0), int64(2)}}, al.Inputs{"key": "b", "value": int64(1), "ordinals": []any{int64(1)}}, al.Inputs{"key": "a", "value": int64(0), "ordinals": []any{int64(3)}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTransformWave16Refusals(t *testing.T) {
	bad := []any{al.Inputs{"key": "a", "start": int64(2), "end": int64(2)}}
	missing := []any{al.Inputs{"g": "a"}}
	for _, tc := range []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{matchKeyedIntervalOverlaps, al.Inputs{"left": bad, "right": []any{}}},
		{subtractKeyedIntervals, al.Inputs{"candidates": []any{}, "blockers": bad}},
		{assignIntervalLanes, al.Inputs{"intervals": bad}},
		{groupHysteresis, al.Inputs{"rows": []any{}, "group_field": "g", "value_field": "v", "low": int64(1), "high": int64(1), "initial": false}},
		{groupValueTransitionPairs, al.Inputs{"rows": missing, "group_field": "g", "value_field": "v"}},
		{groupMaterializeValueRuns, al.Inputs{"rows": missing, "group_field": "g", "value_field": "v"}},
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

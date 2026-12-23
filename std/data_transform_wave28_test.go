package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTransformWave28Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	a := al.Inputs{"key": "a", "start": int64(0), "end": int64(2)}
	b := al.Inputs{"key": "a", "start": int64(1), "end": int64(3)}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.sweep_keyed_interval_memberships_int", al.Inputs{"intervals": []any{a, b}}, []any{al.Inputs{"key": "a", "start": int64(0), "end": int64(1), "ordinals": []any{int64(0)}}, al.Inputs{"key": "a", "start": int64(1), "end": int64(2), "ordinals": []any{int64(0), int64(1)}}, al.Inputs{"key": "a", "start": int64(2), "end": int64(3), "ordinals": []any{int64(1)}}}},
		{"records.overlay_keyed_interval_priorities_int", al.Inputs{"intervals": []any{al.Inputs{"key": "a", "start": int64(0), "end": int64(2), "priority": int64(-1)}, al.Inputs{"key": "a", "start": int64(0), "end": int64(2), "priority": int64(-1)}}}, []any{al.Inputs{"key": "a", "start": int64(0), "end": int64(2), "winner_ordinal": nil, "priority": int64(-1), "top_count": int64(2)}}},
		{"records.full_join_keyed_interval_timelines_int", al.Inputs{"left": []any{a}, "right": []any{b}}, []any{al.Inputs{"key": "a", "start": int64(0), "end": int64(1), "left_ordinal": int64(0), "right_ordinal": nil}, al.Inputs{"key": "a", "start": int64(1), "end": int64(2), "left_ordinal": int64(0), "right_ordinal": int64(0)}, al.Inputs{"key": "a", "start": int64(2), "end": int64(3), "left_ordinal": nil, "right_ordinal": int64(0)}}},
		{"records.match_keyed_timed_event_patterns_int", al.Inputs{"rows": []any{al.Inputs{"key": "a", "at": int64(0), "token": "x"}, al.Inputs{"key": "a", "at": int64(1), "token": "y"}, al.Inputs{"key": "a", "at": int64(2), "token": "y"}, al.Inputs{"key": "a", "at": int64(4), "token": "z"}}, "pattern": []any{"x", "y", "z"}, "max_gap": int64(2), "max_span": int64(4)}, []any{al.Inputs{"key": "a", "ordinals": []any{int64(0), int64(2), int64(3)}}}},
		{"records.group_time_weighted_categories_int", al.Inputs{"intervals": []any{al.Inputs{"key": "a", "start": int64(math.MinInt64), "end": int64(math.MaxInt64), "value": nil}}}, []any{al.Inputs{"key": "a", "value": nil, "duration": "18446744073709551615", "interval_count": int64(1)}}},
		{"records.fold_grouped_state_machine", al.Inputs{"rows": []any{al.Inputs{"key": "a", "event": "go"}, al.Inputs{"key": "b", "event": "go"}}, "transitions": []any{al.Inputs{"state": "idle", "event": "go", "next": "active"}}, "initial": "idle"}, []any{al.Inputs{"ordinal": int64(0), "key": "a", "before": "idle", "after": "active", "changed": true}, al.Inputs{"ordinal": int64(1), "key": "b", "before": "idle", "after": "active", "changed": true}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTransformWave28Refusals(t *testing.T) {
	a := al.Inputs{"key": "a", "start": int64(0), "end": int64(2)}
	for _, tc := range []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{sweepKeyedIntervalMemberships, al.Inputs{"intervals": []any{al.Inputs{"key": "a", "start": int64(1), "end": int64(1)}}}},
		{overlayKeyedIntervalPriorities, al.Inputs{"intervals": []any{a}}},
		{fullJoinKeyedIntervalTimelines, al.Inputs{"left": []any{a, a}, "right": []any{}}},
		{matchKeyedTimedEventPatterns, al.Inputs{"rows": []any{}, "pattern": []any{}, "max_gap": int64(0), "max_span": int64(0)}},
		{groupTimeWeightedCategories, al.Inputs{"intervals": []any{al.Inputs{"key": "a", "start": int64(0), "end": int64(2), "value": nil}, al.Inputs{"key": "a", "start": int64(1), "end": int64(3), "value": nil}}}},
		{foldGroupedStateMachine, al.Inputs{"rows": []any{al.Inputs{"key": "a", "event": "go"}}, "transitions": []any{}, "initial": "idle"}},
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

package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTemporalWave2Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	cases := []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.audit_event_watermarks_int", al.Inputs{"ticks": []any{int64(math.MaxInt64), int64(math.MinInt64), int64(math.MaxInt64 - 1)}, "allowed_lateness": int64(1)}, []any{
			al.Inputs{"ordinal": int64(0), "prior_highwater": nil, "lag": "0", "state": "first", "highwater": int64(math.MaxInt64)},
			al.Inputs{"ordinal": int64(1), "prior_highwater": int64(math.MaxInt64), "lag": "18446744073709551615", "state": "late", "highwater": int64(math.MaxInt64)},
			al.Inputs{"ordinal": int64(2), "prior_highwater": int64(math.MaxInt64), "lag": "1", "state": "on_time", "highwater": int64(math.MaxInt64)}}},
		{"records.match_lifecycle_ids_int", al.Inputs{"starts": []any{al.Inputs{"id": "b", "at": int64(1)}, al.Inputs{"id": "a", "at": int64(math.MinInt64)}, al.Inputs{"id": "c", "at": int64(2)}}, "ends": []any{al.Inputs{"id": "a", "at": int64(math.MaxInt64)}, al.Inputs{"id": "b", "at": int64(0)}, al.Inputs{"id": "d", "at": int64(1)}}}, []any{
			al.Inputs{"id": "a", "state": "matched", "start_ordinal": int64(1), "end_ordinal": int64(0), "duration": "18446744073709551615"},
			al.Inputs{"id": "b", "state": "reversed", "start_ordinal": int64(0), "end_ordinal": int64(1), "duration": nil},
			al.Inputs{"id": "c", "state": "start_only", "start_ordinal": int64(2), "end_ordinal": nil, "duration": nil},
			al.Inputs{"id": "d", "state": "end_only", "start_ordinal": nil, "end_ordinal": int64(2), "duration": nil}}},
		{"time.source_coverage_histogram_int", al.Inputs{"period": al.Inputs{"start": int64(-1), "end": int64(5)}, "intervals": []any{
			al.Inputs{"source": "A", "start": int64(0), "end": int64(3)}, al.Inputs{"source": "A", "start": int64(1), "end": int64(2)}, al.Inputs{"source": "B", "start": int64(2), "end": int64(4)}}}, []any{
			al.Inputs{"sources": []any{}, "duration": "2"}, al.Inputs{"sources": []any{"A"}, "duration": "2"}, al.Inputs{"sources": []any{"B"}, "duration": "1"}, al.Inputs{"sources": []any{"A", "B"}, "duration": "1"}}},
		{"records.audit_group_cardinality", al.Inputs{"rows": []any{al.Inputs{"key": "x"}, al.Inputs{"key": "x"}, al.Inputs{"key": "z"}}, "rules": []any{al.Inputs{"key": "x", "min": int64(0), "max": int64(1)}, al.Inputs{"key": "y", "min": int64(1), "max": int64(2)}}}, []any{
			al.Inputs{"key": "x", "count": int64(2), "min": int64(0), "max": int64(1), "state": "above"},
			al.Inputs{"key": "y", "count": int64(0), "min": int64(1), "max": int64(2), "state": "below"},
			al.Inputs{"key": "z", "count": int64(1), "min": nil, "max": nil, "state": "unknown_group"}}},
		{"records.reconcile_group_totals_int", al.Inputs{"left": []any{al.Inputs{"key": "x", "value": int64(math.MaxInt64)}, al.Inputs{"key": "x", "value": int64(math.MaxInt64)}, al.Inputs{"key": "y", "value": int64(0)}}, "right": []any{al.Inputs{"key": "x", "value": int64(math.MinInt64)}}}, []any{
			al.Inputs{"key": "x", "left_count": int64(2), "right_count": int64(1), "left_total": "18446744073709551614", "right_total": "-9223372036854775808", "delta": "-27670116110564327422", "state": "different"},
			al.Inputs{"key": "y", "left_count": int64(1), "right_count": int64(0), "left_total": "0", "right_total": nil, "delta": nil, "state": "left_only"}}},
		{"records.audit_state_chain_int", al.Inputs{"rows": []any{al.Inputs{"key": "x", "at": int64(3), "before": "c", "after": "d"}, al.Inputs{"key": "x", "at": int64(1), "before": "a", "after": "b"}, al.Inputs{"key": "x", "at": int64(2), "before": "b", "after": "x"}, al.Inputs{"key": "y", "at": int64(2), "before": "x", "after": "z"}}}, []any{
			al.Inputs{"ordinal": int64(0), "predecessor_ordinal": int64(2), "state": "discontinuous"}, al.Inputs{"ordinal": int64(1), "predecessor_ordinal": nil, "state": "first"},
			al.Inputs{"ordinal": int64(2), "predecessor_ordinal": int64(1), "state": "continuous"}, al.Inputs{"ordinal": int64(3), "predecessor_ordinal": nil, "state": "first"}}},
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
func TestDataTemporalWave2Refusals(t *testing.T) {
	bad := []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{auditEventWatermarks, al.Inputs{"ticks": []any{int64(0)}, "allowed_lateness": int64(-1)}},
		{matchLifecycleIDs, al.Inputs{"starts": []any{al.Inputs{"id": "x", "at": int64(0)}, al.Inputs{"id": "x", "at": int64(0)}}, "ends": []any{}}},
		{sourceCoverageHistogram, al.Inputs{"period": al.Inputs{"start": int64(0), "end": int64(4)}, "intervals": []any{al.Inputs{"source": "A", "start": int64(1), "end": int64(1)}}}},
		{auditGroupCardinality, al.Inputs{"rows": []any{}, "rules": []any{al.Inputs{"key": "x", "min": int64(2), "max": int64(1)}}}},
		{reconcileGroupTotals, al.Inputs{"left": []any{al.Inputs{"key": "x", "value": "1"}}, "right": []any{}}},
		{auditStateChain, al.Inputs{"rows": []any{al.Inputs{"key": "x", "at": int64(1), "before": "a", "after": "b"}, al.Inputs{"key": "x", "at": int64(1), "before": "b", "after": "c"}}}},
	}
	for i, tc := range bad {
		if got, e := tc.f(t.Context(), tc.in); e == nil || got != nil {
			t.Fatalf("case %d accepted", i)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if got, e := tc.f(ctx, tc.in); got != nil || !al.Is(e, al.Canceled) {
			t.Fatalf("case %d cancel %v", i, e)
		}
	}
}

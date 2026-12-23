package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTemporalBatchExact(t *testing.T) {
	obj := func(k string, v any) al.Inputs { return al.Inputs{k: v} }
	cases := []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.audit_arrival_order_int", al.Inputs{"ticks": []any{int64(2), int64(1), int64(2), int64(math.MinInt64)}}, al.Inputs{"count": int64(4), "inversions": int64(4), "tied_pairs": int64(1), "late_to_highwater": int64(2), "first_inversion": al.Inputs{"earlier": int64(0), "later": int64(1)}}},
		{"records.audit_append_prefix", al.Inputs{"before": []any{obj("x", nil), obj("x", int64(1))}, "after": []any{obj("x", nil), obj("x", int64(1)), obj("x", "1")}}, al.Inputs{"state": "appended", "common_prefix": int64(2), "before_count": int64(2), "after_count": int64(3), "appended_count": int64(1), "first_changed_or_missing": nil}},
		{"time.interval_depth_histogram_int", al.Inputs{"period": al.Inputs{"start": int64(math.MinInt64), "end": int64(math.MaxInt64)}, "intervals": []any{al.Inputs{"start": int64(0), "end": int64(2)}, al.Inputs{"start": int64(1), "end": int64(3)}}}, []any{al.Inputs{"depth": int64(0), "duration": "18446744073709551612"}, al.Inputs{"depth": int64(1), "duration": "2"}, al.Inputs{"depth": int64(2), "duration": "1"}}},
		{"records.audit_idempotent_batch", al.Inputs{"baseline": []any{al.Inputs{"id": "a", "payload": nil}}, "batch": []any{al.Inputs{"id": "a", "payload": nil}, al.Inputs{"id": "b", "payload": int64(0)}, al.Inputs{"id": "b", "payload": "0"}, al.Inputs{"id": "b", "payload": int64(0)}}}, al.Inputs{"new": int64(1), "replayed": int64(2), "conflicting": int64(1), "rows": []any{al.Inputs{"ordinal": int64(0), "status": "replayed"}, al.Inputs{"ordinal": int64(1), "status": "new"}, al.Inputs{"ordinal": int64(2), "status": "conflicting"}, al.Inputs{"ordinal": int64(3), "status": "replayed"}}}},
		{"records.audit_revision_forks_int", al.Inputs{"rows": []any{al.Inputs{"key": "a", "version": int64(3), "previous": int64(1)}, al.Inputs{"key": "a", "version": int64(1), "previous": nil}, al.Inputs{"key": "a", "version": int64(2), "previous": int64(1)}, al.Inputs{"key": "a", "version": int64(4), "previous": int64(9)}, al.Inputs{"key": "b", "version": int64(2), "previous": int64(1)}}}, []any{
			al.Inputs{"ordinal": int64(0), "state": "linked", "predecessor_ordinal": int64(1), "successor_count": int64(0), "fork": false},
			al.Inputs{"ordinal": int64(1), "state": "root", "predecessor_ordinal": nil, "successor_count": int64(2), "fork": true},
			al.Inputs{"ordinal": int64(2), "state": "linked", "predecessor_ordinal": int64(1), "successor_count": int64(0), "fork": false},
			al.Inputs{"ordinal": int64(3), "state": "nonincreasing", "predecessor_ordinal": nil, "successor_count": int64(0), "fork": false},
			al.Inputs{"ordinal": int64(4), "state": "missing_predecessor", "predecessor_ordinal": nil, "successor_count": int64(0), "fork": false}}},
		{"records.partition_value_runs", al.Inputs{"rows": []any{al.Inputs{}, al.Inputs{}, obj("v", nil), obj("v", false), obj("v", false), obj("v", nil)}, "field": "v", "kind": "bool"}, []any{
			al.Inputs{"first": int64(0), "end": int64(2), "count": int64(2), "state": "missing", "value": nil},
			al.Inputs{"first": int64(2), "end": int64(3), "count": int64(1), "state": "null", "value": nil},
			al.Inputs{"first": int64(3), "end": int64(5), "count": int64(2), "state": "value", "value": false},
			al.Inputs{"first": int64(5), "end": int64(6), "count": int64(1), "state": "null", "value": nil}}},
	}
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v err %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTemporalBatchRefusals(t *testing.T) {
	bad := []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{auditArrivalOrder, al.Inputs{"ticks": []any{"1"}}}, {auditArrivalOrder, al.Inputs{"ticks": make([]any, 2049)}},
		{auditAppendPrefix, al.Inputs{"before": []any{nil}, "after": []any{}}},
		{intervalDepthHistogram, al.Inputs{"period": al.Inputs{"start": int64(0), "end": int64(5)}, "intervals": []any{al.Inputs{"start": int64(3), "end": int64(2)}}}},
		{auditIdempotentBatch, al.Inputs{"baseline": []any{al.Inputs{"id": "a", "payload": nil}, al.Inputs{"id": "a", "payload": nil}}, "batch": []any{}}},
		{auditIdempotentBatch, al.Inputs{"baseline": []any{}, "batch": []any{al.Inputs{"id": "a", "other": nil}}}},
		{auditRevisionForks, al.Inputs{"rows": []any{al.Inputs{"key": "a", "version": int64(1), "previous": nil}, al.Inputs{"key": "a", "version": int64(1), "previous": nil}}}},
		{auditRevisionForks, al.Inputs{"rows": []any{al.Inputs{"key": "a", "version": int64(1), "previous": "0"}}}},
		{partitionValueRuns, al.Inputs{"rows": []any{al.Inputs{"x": false}}, "field": "x", "kind": "int64"}},
		{partitionValueRuns, al.Inputs{"rows": []any{al.Inputs{"x": "\uFFFD"}}, "field": "x", "kind": "string"}},
	}
	for i, tc := range bad {
		if got, e := tc.f(t.Context(), tc.in); e == nil || got != nil {
			t.Fatalf("case %d returned result", i)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if got, e := tc.f(ctx, tc.in); got != nil || !al.Is(e, al.Canceled) {
			t.Fatalf("case %d canceled %v", i, e)
		}
	}
}

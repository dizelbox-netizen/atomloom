package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTemporalWave4Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	cases := []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.build_keyed_validity_int", al.Inputs{"events": []any{al.Inputs{"key": "x", "at": int64(0)}, al.Inputs{"key": "x", "at": int64(math.MinInt64)}, al.Inputs{"key": "a", "at": int64(1)}}, "end": int64(math.MaxInt64)}, []any{
			al.Inputs{"key": "a", "event_ordinal": int64(2), "start": int64(1), "end": int64(math.MaxInt64)}, al.Inputs{"key": "x", "event_ordinal": int64(1), "start": int64(math.MinInt64), "end": int64(0)}, al.Inputs{"key": "x", "event_ordinal": int64(0), "start": int64(0), "end": int64(math.MaxInt64)}}},
		{"records.match_keyed_interval_containment_int", al.Inputs{"parents": []any{al.Inputs{"key": "x", "start": int64(2), "end": int64(5)}, al.Inputs{"key": "x", "start": int64(0), "end": int64(2)}}, "children": []any{
			al.Inputs{"key": "x", "start": int64(0), "end": int64(2)}, al.Inputs{"key": "x", "start": int64(1), "end": int64(3)}, al.Inputs{"key": "x", "start": int64(5), "end": int64(6)}, al.Inputs{"key": "y", "start": int64(1), "end": int64(2)}}}, []any{
			al.Inputs{"child_ordinal": int64(0), "state": "contained", "parent_ordinal": int64(1)}, al.Inputs{"child_ordinal": int64(1), "state": "crossing", "parent_ordinal": nil}, al.Inputs{"child_ordinal": int64(2), "state": "gap", "parent_ordinal": nil}, al.Inputs{"child_ordinal": int64(3), "state": "unknown_key", "parent_ordinal": nil}}},
		{"records.align_occurrences_by_key", al.Inputs{"left": []any{al.Inputs{"key": "x"}, al.Inputs{"key": "x"}, al.Inputs{"key": "z"}}, "right": []any{al.Inputs{"key": "x"}, al.Inputs{"key": "y"}}}, []any{
			al.Inputs{"key": "x", "left_ordinal": int64(0), "right_ordinal": int64(0)}, al.Inputs{"key": "x", "left_ordinal": int64(1), "right_ordinal": nil}, al.Inputs{"key": "z", "left_ordinal": int64(2), "right_ordinal": nil}, al.Inputs{"key": "y", "left_ordinal": nil, "right_ordinal": int64(1)}}},
		{"records.audit_snapshot_revisions_int", al.Inputs{"before": []any{al.Inputs{"key": "a", "version": int64(0), "payload": false}, al.Inputs{"key": "b", "version": int64(1), "payload": nil}, al.Inputs{"key": "c", "version": int64(2), "payload": nil}}, "after": []any{al.Inputs{"key": "a", "version": int64(0), "payload": int64(0)}, al.Inputs{"key": "c", "version": int64(math.MinInt64), "payload": nil}, al.Inputs{"key": "d", "version": int64(1), "payload": nil}}}, []any{
			al.Inputs{"key": "a", "before_version": int64(0), "after_version": int64(0), "payload_changed": true, "state": "same_version_conflict"}, al.Inputs{"key": "b", "before_version": int64(1), "after_version": nil, "payload_changed": nil, "state": "removed"}, al.Inputs{"key": "c", "before_version": int64(2), "after_version": int64(math.MinInt64), "payload_changed": false, "state": "regression"}, al.Inputs{"key": "d", "before_version": nil, "after_version": int64(1), "payload_changed": nil, "state": "added"}}},
		{"records.audit_bitemporal_cutoff_int", al.Inputs{"rows": []any{
			al.Inputs{"observed": int64(1), "available": int64(0), "decision": int64(1)}, al.Inputs{"observed": int64(1), "available": int64(2), "decision": int64(0)}, al.Inputs{"observed": int64(1), "available": int64(2), "decision": int64(1)}, al.Inputs{"observed": int64(1), "available": int64(2), "decision": int64(2)}}}, []any{al.Inputs{"ordinal": int64(0), "state": "invalid_chronology"}, al.Inputs{"ordinal": int64(1), "state": "future_observation"}, al.Inputs{"ordinal": int64(2), "state": "not_available"}, al.Inputs{"ordinal": int64(3), "state": "eligible"}}},
		{"records.trace_revision_ancestry_int", al.Inputs{"rows": []any{al.Inputs{"key": "x", "version": int64(3), "previous": int64(2)}, al.Inputs{"key": "x", "version": int64(2), "previous": int64(math.MinInt64)}}, "key": "x", "head": int64(3)}, al.Inputs{"path": []any{al.Inputs{"ordinal": int64(0), "version": int64(3)}, al.Inputs{"ordinal": int64(1), "version": int64(2)}}, "state": "missing_predecessor", "stop_version": int64(math.MinInt64)}},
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
func TestDataTemporalWave4Refusals(t *testing.T) {
	bad := []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{buildKeyedValidity, al.Inputs{"events": []any{al.Inputs{"key": "x", "at": int64(0)}, al.Inputs{"key": "x", "at": int64(0)}}, "end": int64(1)}},
		{matchIntervalContainment, al.Inputs{"children": []any{}, "parents": []any{al.Inputs{"key": "x", "start": int64(0), "end": int64(2)}, al.Inputs{"key": "x", "start": int64(1), "end": int64(3)}}}},
		{alignOccurrences, al.Inputs{"left": []any{al.Inputs{"key": int64(0)}}, "right": []any{}}},
		{auditSnapshotRevisions, al.Inputs{"before": []any{al.Inputs{"key": "x", "version": int64(1), "payload": nil}, al.Inputs{"key": "x", "version": int64(2), "payload": nil}}, "after": []any{}}},
		{auditBitemporalCutoff, al.Inputs{"rows": []any{al.Inputs{"observed": int64(1), "available": int64(2), "decision": true}}}},
		{traceRevisionAncestry, al.Inputs{"rows": []any{al.Inputs{"key": "x", "version": int64(1), "previous": nil}, al.Inputs{"key": "x", "version": int64(1), "previous": nil}}, "key": "x", "head": int64(1)}},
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

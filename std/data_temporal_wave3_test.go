package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTemporalWave3Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	cases := []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.audit_ordered_manifest", al.Inputs{"expected": []any{"a", "b", "c"}, "observed": []any{"b", "x", "a", "b", "x"}}, al.Inputs{"matched_unique": int64(2), "unexpected_observations": int64(2), "repeated_observations": int64(2), "inversions": int64(1), "missing": []any{"c"}, "issues": []any{
			al.Inputs{"ordinal": int64(1), "unexpected": true, "repeated": false}, al.Inputs{"ordinal": int64(3), "unexpected": false, "repeated": true}, al.Inputs{"ordinal": int64(4), "unexpected": true, "repeated": true}}}},
		{"records.audit_causal_links_int", al.Inputs{"events": []any{al.Inputs{"id": "a", "at": int64(math.MinInt64)}, al.Inputs{"id": "b", "at": int64(math.MaxInt64)}}, "links": []any{al.Inputs{"from": "a", "to": "b", "min": int64(0), "max": int64(math.MaxInt64)}, al.Inputs{"from": "b", "to": "c", "min": int64(0), "max": int64(1)}}}, []any{al.Inputs{"ordinal": int64(0), "state": "above", "delay": "18446744073709551615"}, al.Inputs{"ordinal": int64(1), "state": "to_missing", "delay": nil}}},
		{"time.quorum_availability_int", al.Inputs{"period": al.Inputs{"start": int64(-1), "end": int64(6)}, "quorum": int64(2), "intervals": []any{
			al.Inputs{"source": "A", "start": int64(0), "end": int64(5)}, al.Inputs{"source": "A", "start": int64(1), "end": int64(4)}, al.Inputs{"source": "B", "start": int64(2), "end": int64(3)}, al.Inputs{"source": "C", "start": int64(3), "end": int64(4)}}}, []any{al.Inputs{"start": int64(2), "end": int64(4)}}},
		{"records.audit_fifo_queue", al.Inputs{"initial": []any{"a", "b"}, "events": []any{al.Inputs{"id": "b", "op": "dequeue"}, al.Inputs{"id": "a", "op": "enqueue"}, al.Inputs{"id": "c", "op": "dequeue"}, al.Inputs{"id": "a", "op": "dequeue"}, al.Inputs{"id": "a", "op": "enqueue"}}}, al.Inputs{"pending": []any{"b", "a"}, "events": []any{
			al.Inputs{"ordinal": int64(0), "state": "out_of_order", "head_before": "a", "pending_count": int64(2)},
			al.Inputs{"ordinal": int64(1), "state": "duplicate_enqueue", "head_before": "a", "pending_count": int64(2)},
			al.Inputs{"ordinal": int64(2), "state": "unknown_dequeue", "head_before": "a", "pending_count": int64(2)},
			al.Inputs{"ordinal": int64(3), "state": "accepted", "head_before": "a", "pending_count": int64(1)},
			al.Inputs{"ordinal": int64(4), "state": "accepted", "head_before": "b", "pending_count": int64(2)}}}},
		{"records.plan_capacity_batches_int", al.Inputs{"costs": []any{int64(math.MaxInt64), int64(0), int64(1), int64(1), int64(0)}, "capacity": int64(math.MaxInt64), "max_count": int64(2)}, []any{
			al.Inputs{"first": int64(0), "end": int64(2), "count": int64(2), "total": int64(math.MaxInt64)},
			al.Inputs{"first": int64(2), "end": int64(4), "count": int64(2), "total": int64(2)},
			al.Inputs{"first": int64(4), "end": int64(5), "count": int64(1), "total": int64(0)}}},
		{"records.audit_cumulative_budget_int", al.Inputs{"initial": int64(math.MaxInt64), "minimum": int64(0), "maximum": int64(math.MaxInt64), "movements": []any{int64(math.MaxInt64), int64(math.MinInt64), int64(math.MinInt64)}}, al.Inputs{"initial_state": "within", "rows": []any{
			al.Inputs{"ordinal": int64(0), "balance": "18446744073709551614", "state": "above"}, al.Inputs{"ordinal": int64(1), "balance": "9223372036854775806", "state": "within"}, al.Inputs{"ordinal": int64(2), "balance": "-2", "state": "below"}}, "final_balance": "-2", "violations": int64(2)}},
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
func TestDataTemporalWave3Refusals(t *testing.T) {
	bad := []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{auditOrderedManifest, al.Inputs{"expected": []any{"a", "a"}, "observed": []any{}}},
		{auditCausalLinks, al.Inputs{"events": []any{}, "links": []any{al.Inputs{"from": "a", "to": "a", "min": int64(0), "max": int64(1)}}}},
		{quorumAvailability, al.Inputs{"period": al.Inputs{"start": int64(0), "end": int64(4)}, "intervals": []any{}, "quorum": int64(0)}},
		{auditFIFOQueue, al.Inputs{"initial": []any{"a", "a"}, "events": []any{}}},
		{auditFIFOQueue, al.Inputs{"initial": []any{}, "events": []any{al.Inputs{"id": "a", "op": "other"}}}},
		{planCapacityBatches, al.Inputs{"costs": []any{int64(6)}, "capacity": int64(5), "max_count": int64(1)}},
		{auditCumulativeBudget, al.Inputs{"initial": int64(0), "minimum": int64(2), "maximum": int64(1), "movements": []any{}}},
	}
	for i, tc := range bad {
		if got, e := tc.f(t.Context(), tc.in); e == nil || got != nil {
			t.Fatalf("bad case %d accepted", i)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if got, e := tc.f(ctx, tc.in); got != nil || !al.Is(e, al.Canceled) {
			t.Fatalf("cancel case %d %v", i, e)
		}
	}
}

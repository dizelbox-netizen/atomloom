package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestDataTransformWave22Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	a := al.Inputs{"key": "a", "count": int64(1), "sum": "-1", "sum_squares": "1", "min": int64(-1), "max": int64(-1)}
	b := al.Inputs{"key": "a", "count": int64(1), "sum": "3", "sum_squares": "9", "min": int64(3), "max": int64(3)}
	merged := al.Inputs{"key": "a", "count": int64(2), "sum": "2", "sum_squares": "10", "min": int64(-1), "max": int64(3)}
	costs := []any{al.Inputs{"key": "a", "cost": int64(1)}, al.Inputs{"key": "b", "cost": int64(2)}, al.Inputs{"key": "a", "cost": int64(2)}}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.build_group_moment_states_int", al.Inputs{"rows": []any{al.Inputs{"key": "a", "value": int64(-1)}, al.Inputs{"key": "a", "value": int64(3)}}}, []any{merged}},
		{"records.merge_group_moment_states_int", al.Inputs{"states": []any{a, b}}, []any{merged}},
		{"records.finalize_group_moment_states_int", al.Inputs{"states": []any{merged}}, []any{al.Inputs{"key": "a", "count": int64(2), "min": int64(-1), "max": int64(3), "mean_numerator": "1", "mean_denominator": "1", "variance_numerator": "4", "variance_denominator": "1"}}},
		{"records.merge_group_frequency_tables_int", al.Inputs{"rows": []any{al.Inputs{"key": "a", "value": nil, "count": int64(1)}, al.Inputs{"key": "a", "value": false, "count": int64(2)}, al.Inputs{"key": "a", "value": nil, "count": int64(3)}}}, []any{al.Inputs{"key": "a", "value": nil, "count": int64(4)}, al.Inputs{"key": "a", "value": false, "count": int64(2)}}},
		{"records.assign_cost_balanced_group_shards_int", al.Inputs{"rows": costs, "shard_count": int64(2)}, []any{al.Inputs{"key": "a", "shard": int64(0), "cost": "3", "load_after": "3", "ordinals": []any{int64(0), int64(2)}}, al.Inputs{"key": "b", "shard": int64(1), "cost": "2", "load_after": "2", "ordinals": []any{int64(1)}}}},
		{"records.plan_atomic_group_batches_int", al.Inputs{"rows": costs, "capacity": int64(4)}, []any{al.Inputs{"batch": int64(0), "cost": int64(3), "keys": []any{"a"}, "ordinals": []any{int64(0), int64(2)}}, al.Inputs{"batch": int64(1), "cost": int64(2), "keys": []any{"b"}, "ordinals": []any{int64(1)}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTransformWave22Refusals(t *testing.T) {
	bad := al.Inputs{"key": "a", "count": int64(1), "sum": "01", "sum_squares": "1", "min": int64(1), "max": int64(1)}
	for _, tc := range []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{buildGroupMomentStates, al.Inputs{"rows": []any{al.Inputs{"key": "a", "value": true}}}},
		{mergeGroupMomentStates, al.Inputs{"states": []any{bad}}},
		{finalizeGroupMomentStates, al.Inputs{"states": []any{bad}}},
		{mergeGroupFrequencyTables, al.Inputs{"rows": []any{al.Inputs{"key": "a", "value": nil, "count": int64(0)}}}},
		{assignCostBalancedGroupShards, al.Inputs{"rows": []any{al.Inputs{"key": "a", "cost": int64(-1)}}, "shard_count": int64(1)}},
		{planAtomicGroupBatches, al.Inputs{"rows": []any{al.Inputs{"key": "a", "cost": int64(2)}}, "capacity": int64(1)}},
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

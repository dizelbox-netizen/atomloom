package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTransformWave32Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	table := al.Inputs{"edges": []any{int64(0), int64(2)}, "states": []any{al.Inputs{"key": "a", "counts": []any{int64(1), int64(1), int64(1)}, "total": int64(3)}}}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.rollup_grouping_sets_int", al.Inputs{"rows": []any{al.Inputs{"g": nil, "x": int64(math.MaxInt64)}, al.Inputs{"g": nil, "x": int64(1)}}, "groupings": []any{[]any{"g"}, []any{}}, "value_field": "x"}, []any{al.Inputs{"fields": []any{"g"}, "key": []any{nil}, "count": int64(2), "sum": "9223372036854775808"}, al.Inputs{"fields": []any{}, "key": []any{}, "count": int64(2), "sum": "9223372036854775808"}}},
		{"records.group_ratio_of_sums_int", al.Inputs{"rows": []any{al.Inputs{"key": "a", "numerator": int64(1), "denominator": int64(2)}, al.Inputs{"key": "a", "numerator": int64(2), "denominator": int64(4)}}}, []any{al.Inputs{"key": "a", "count": int64(2), "numerator_sum": "3", "denominator_sum": "6", "ratio": al.Inputs{"numerator": "1", "denominator": "2"}}}},
		{"records.merge_group_distinct_states", al.Inputs{"states": []any{al.Inputs{"key": "a", "values": []any{nil, false}}, al.Inputs{"key": "a", "values": []any{false, int64(0)}}}}, []any{al.Inputs{"key": "a", "values": []any{nil, false, int64(0)}}}},
		{"records.build_group_histogram_states_int", al.Inputs{"rows": []any{al.Inputs{"key": "a", "value": int64(-1)}, al.Inputs{"key": "a", "value": int64(0)}, al.Inputs{"key": "a", "value": int64(2)}}, "edges": []any{int64(0), int64(2)}}, table},
		{"records.merge_group_histogram_states_int", al.Inputs{"tables": []any{table, table}}, al.Inputs{"edges": []any{int64(0), int64(2)}, "states": []any{al.Inputs{"key": "a", "counts": []any{int64(2), int64(2), int64(2)}, "total": int64(6)}}}},
		{"records.coarsen_group_histogram_states_int", al.Inputs{"table": table, "edges": []any{int64(2)}}, al.Inputs{"edges": []any{int64(2)}, "states": []any{al.Inputs{"key": "a", "counts": []any{int64(2), int64(1)}, "total": int64(3)}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTransformWave32Refusals(t *testing.T) {
	table := al.Inputs{"edges": []any{int64(0)}, "states": []any{al.Inputs{"key": "a", "counts": []any{int64(1), int64(1)}, "total": int64(2)}}}
	for _, tc := range []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{rollupGroupingSets, al.Inputs{"rows": []any{al.Inputs{"x": int64(1)}}, "groupings": []any{[]any{"missing"}}, "value_field": "x"}},
		{groupRatioOfSums, al.Inputs{"rows": []any{al.Inputs{"key": "a", "numerator": int64(1), "denominator": int64(-1)}}}},
		{mergeGroupDistinctStates, al.Inputs{"states": []any{al.Inputs{"key": "a", "values": []any{nil, nil}}}}},
		{buildGroupHistogramStates, al.Inputs{"rows": []any{}, "edges": []any{int64(0), int64(0)}}},
		{mergeGroupHistogramStates, al.Inputs{"tables": []any{table, al.Inputs{"edges": []any{}, "states": []any{}}}}},
		{coarsenGroupHistogramStates, al.Inputs{"table": table, "edges": []any{int64(1)}}},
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

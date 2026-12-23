package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTransformWave25Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	ref := al.Inputs{"total": int64(3), "bins": []any{al.Inputs{"value": int64(-1), "count": int64(1)}, al.Inputs{"value": int64(0), "count": int64(2)}}}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.score_explicit_linear_models_int", al.Inputs{"rows": []any{al.Inputs{"x": int64(math.MaxInt64)}}, "models": []any{al.Inputs{"name": "m", "intercept": int64(1), "terms": []any{al.Inputs{"field": "x", "coefficient": int64(2)}}}}}, []any{al.Inputs{"ordinal": int64(0), "model": "m", "score": "18446744073709551615"}}},
		{"records.match_weighted_numeric_neighbors_int", al.Inputs{"left": []any{al.Inputs{"x": int64(0)}}, "right": []any{al.Inputs{"x": int64(-1)}, al.Inputs{"x": int64(1)}}, "fields": []any{al.Inputs{"field": "x", "weight": int64(2)}}, "limit": int64(1)}, []any{al.Inputs{"left_ordinal": int64(0), "right_ordinal": int64(0), "rank": int64(0), "distance_squared": "2"}}},
		{"records.fit_empirical_cdf_table_int", al.Inputs{"rows": []any{al.Inputs{"x": int64(0)}, al.Inputs{"x": int64(-1)}, al.Inputs{"x": int64(0)}}, "field": "x"}, ref},
		{"records.apply_empirical_cdf_table_int", al.Inputs{"rows": []any{al.Inputs{"x": int64(0)}, al.Inputs{"x": int64(1)}}, "field": "x", "reference": ref}, []any{al.Inputs{"ordinal": int64(0), "less": int64(1), "equal": int64(2), "total": int64(3)}, al.Inputs{"ordinal": int64(1), "less": int64(3), "equal": int64(0), "total": int64(3)}}},
		{"records.materialize_pairwise_complete_samples_int", al.Inputs{"rows": []any{al.Inputs{"x": nil, "y": int64(1)}, al.Inputs{"x": int64(0), "y": int64(2)}}, "pairs": []any{al.Inputs{"left_field": "x", "right_field": "y"}}}, []any{al.Inputs{"left_field": "x", "right_field": "y", "samples": []any{al.Inputs{"ordinal": int64(1), "left": int64(0), "right": int64(2)}}, "excluded_count": int64(1)}}},
		{"records.build_group_cross_moment_states_int", al.Inputs{"rows": []any{al.Inputs{"key": "a", "left": int64(-2), "right": int64(3)}, al.Inputs{"key": "a", "left": int64(1), "right": int64(0)}}}, []any{al.Inputs{"key": "a", "count": int64(2), "sum_left": "-1", "sum_right": "3", "sum_left_squares": "5", "sum_right_squares": "9", "sum_cross": "-6"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTransformWave25Refusals(t *testing.T) {
	for _, tc := range []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{scoreExplicitLinearModels, al.Inputs{"rows": []any{}, "models": []any{}}},
		{matchWeightedNumericNeighbors, al.Inputs{"left": []any{}, "right": []any{}, "fields": []any{al.Inputs{"field": "x", "weight": int64(0)}}, "limit": int64(1)}},
		{fitEmpiricalCDFTable, al.Inputs{"rows": []any{}, "field": "x"}},
		{applyEmpiricalCDFTable, al.Inputs{"rows": []any{}, "field": "x", "reference": al.Inputs{"total": int64(2), "bins": []any{al.Inputs{"value": int64(0), "count": int64(1)}}}}},
		{materializePairwiseCompleteSamples, al.Inputs{"rows": []any{al.Inputs{"x": nil, "y": true}}, "pairs": []any{al.Inputs{"left_field": "x", "right_field": "y"}}}},
		{buildGroupCrossMomentStates, al.Inputs{"rows": []any{al.Inputs{"key": "a", "left": nil, "right": int64(1)}}}},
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

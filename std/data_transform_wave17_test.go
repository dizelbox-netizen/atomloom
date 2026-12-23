package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTransformWave17Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	weights := []any{al.Inputs{"source": "a", "weight": int64(2)}, al.Inputs{"source": "b", "weight": int64(1)}}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.resolve_weighted_scalar_votes", al.Inputs{"rows": []any{al.Inputs{"key": "x", "source": "a", "value": nil}, al.Inputs{"key": "x", "source": "b", "value": false}}, "weights": weights, "min_weight": int64(2)}, []any{al.Inputs{"key": "x", "resolved": true, "value": nil, "best_weight": int64(2), "observed_weight": int64(3), "tied": false}}},
		{"records.source_overlap_matrix", al.Inputs{"rows": []any{al.Inputs{"key": "x", "source": "a"}, al.Inputs{"key": "x", "source": "b"}, al.Inputs{"key": "y", "source": "b"}}, "sources": []any{"a", "b"}}, []any{al.Inputs{"left_source": "a", "right_source": "b", "left_count": int64(1), "right_count": int64(2), "intersection": int64(1), "union": int64(2)}}},
		{"records.match_weighted_field_evidence", al.Inputs{"left": []any{al.Inputs{"a": nil, "b": false}}, "right": []any{al.Inputs{"a": nil, "b": int64(0)}}, "fields": []any{al.Inputs{"field": "a", "weight": int64(2)}, al.Inputs{"field": "b", "weight": int64(1)}}, "min_weight": int64(2)}, []any{al.Inputs{"left_ordinal": int64(0), "right_ordinal": int64(0), "matched_weight": int64(2), "comparable_weight": int64(3), "matched_fields": []any{"a"}}}},
		{"records.match_mutual_best_pairs_int", al.Inputs{"pairs": []any{al.Inputs{"left_ordinal": int64(0), "right_ordinal": int64(0), "score": int64(2)}, al.Inputs{"left_ordinal": int64(0), "right_ordinal": int64(1), "score": int64(1)}}}, []any{al.Inputs{"pair_ordinal": int64(0), "left_ordinal": int64(0), "right_ordinal": int64(0), "score": int64(2)}}},
		{"records.group_field_presence_patterns", al.Inputs{"rows": []any{al.Inputs{"g": "a", "x": nil}, al.Inputs{"g": "a", "x": nil}, al.Inputs{"g": "a", "x": false}}, "group_field": "g", "fields": []any{"x", "y"}}, []any{al.Inputs{"key": "a", "pattern": "NM", "count": int64(2)}, al.Inputs{"key": "a", "pattern": "VM", "count": int64(1)}}},
		{"records.keyed_numeric_change_vectors_int", al.Inputs{"before": []any{al.Inputs{"id": "a", "x": int64(math.MinInt64)}}, "after": []any{al.Inputs{"id": "a", "x": int64(math.MaxInt64)}}, "key_field": "id", "fields": []any{"x"}}, []any{al.Inputs{"key": "a", "changes": []any{al.Inputs{"field": "x", "before": int64(math.MinInt64), "after": int64(math.MaxInt64), "delta": "18446744073709551615"}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTransformWave17Refusals(t *testing.T) {
	for _, tc := range []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{resolveWeightedScalarVotes, al.Inputs{"rows": []any{}, "weights": []any{al.Inputs{"source": "a", "weight": int64(0)}}, "min_weight": int64(1)}},
		{sourceOverlapMatrix, al.Inputs{"rows": []any{al.Inputs{"key": "x", "source": "missing"}}, "sources": []any{"a", "b"}}},
		{matchWeightedFieldEvidence, al.Inputs{"left": []any{al.Inputs{"x": []any{}}}, "right": []any{}, "fields": []any{al.Inputs{"field": "x", "weight": int64(1)}}, "min_weight": int64(1)}},
		{matchMutualBestPairs, al.Inputs{"pairs": []any{al.Inputs{"left_ordinal": int64(-1), "right_ordinal": int64(0), "score": int64(1)}}}},
		{groupFieldPresencePatterns, al.Inputs{"rows": []any{}, "group_field": "g", "fields": []any{"x", "x"}}},
		{keyedNumericChangeVectors, al.Inputs{"before": []any{al.Inputs{"id": "a", "x": int64(1)}}, "after": []any{al.Inputs{"id": "b", "x": int64(1)}}, "key_field": "id", "fields": []any{"x"}}},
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

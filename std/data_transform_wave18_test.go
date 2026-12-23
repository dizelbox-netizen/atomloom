package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTransformWave18Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	scores := []any{al.Inputs{"case": "c", "variant": "a", "score": int64(math.MinInt64)}, al.Inputs{"case": "c", "variant": "b", "score": int64(math.MaxInt64)}}
	cs := []any{"c"}
	vs := []any{"a", "b"}
	row := al.Inputs{"id": "x", "g": "a"}
	ref := al.Inputs{"ordinal": int64(0), "row": row}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.materialize_experiment_grid_int", al.Inputs{"rows": scores[:1], "cases": cs, "variants": vs}, []any{al.Inputs{"case": "c", "variant": "a", "present": true, "score": int64(math.MinInt64)}, al.Inputs{"case": "c", "variant": "b", "present": false, "score": nil}}},
		{"records.pair_experiment_scores_int", al.Inputs{"rows": scores, "cases": cs, "left": "a", "right": "b"}, []any{al.Inputs{"case": "c", "left": int64(math.MinInt64), "right": int64(math.MaxInt64)}}},
		{"records.compare_experiment_win_matrix_int", al.Inputs{"rows": scores, "cases": cs, "variants": vs, "higher_is_better": true}, []any{al.Inputs{"left_variant": "a", "right_variant": "b", "wins": int64(0), "ties": int64(0), "losses": int64(1), "missing": int64(0)}}},
		{"records.case_regret_vectors_int", al.Inputs{"rows": scores, "cases": cs, "variants": vs, "higher_is_better": true}, []any{al.Inputs{"case": "c", "variant": "a", "score": int64(math.MinInt64), "best": int64(math.MaxInt64), "regret": "18446744073709551615"}, al.Inputs{"case": "c", "variant": "b", "score": int64(math.MaxInt64), "best": int64(math.MaxInt64), "regret": "0"}}},
		{"records.materialize_group_fold_split", al.Inputs{"rows": []any{row}, "assignments": []any{al.Inputs{"group": "a", "fold": int64(1)}}, "group_field": "g", "holdout_fold": int64(1)}, al.Inputs{"train": []any{}, "holdout": []any{ref}}},
		{"records.select_stratified_quota_sample", al.Inputs{"rows": []any{row}, "quotas": []any{al.Inputs{"stratum": "a", "count": int64(1)}}, "id_field": "id", "stratum_field": "g", "namespace": "test"}, []any{ref}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTransformWave18Refusals(t *testing.T) {
	for _, tc := range []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{materializeExperimentGrid, al.Inputs{"rows": []any{al.Inputs{"case": "missing", "variant": "a", "score": int64(1)}}, "cases": []any{"c"}, "variants": []any{"a"}}},
		{pairExperimentScores, al.Inputs{"rows": []any{}, "cases": []any{"c"}, "left": "a", "right": "b"}},
		{compareExperimentWinMatrix, al.Inputs{"rows": []any{}, "cases": []any{"c"}, "variants": []any{"a", "a"}, "higher_is_better": true}},
		{caseRegretVectors, al.Inputs{"rows": []any{al.Inputs{"case": "c", "variant": "a", "score": true}}, "cases": []any{"c"}, "variants": []any{"a"}, "higher_is_better": true}},
		{materializeGroupFoldSplit, al.Inputs{"rows": []any{al.Inputs{"g": "a"}}, "assignments": []any{}, "group_field": "g", "holdout_fold": int64(1)}},
		{selectStratifiedQuotaSample, al.Inputs{"rows": []any{}, "quotas": []any{al.Inputs{"stratum": "a", "count": int64(1)}}, "id_field": "id", "stratum_field": "g", "namespace": "test"}},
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

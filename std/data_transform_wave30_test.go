package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestDataTransformWave30Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	ts := []any{al.Inputs{"items": []any{"b", "a"}}, al.Inputs{"items": []any{"a"}}}
	ratio := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.enumerate_frequent_itemsets_int", al.Inputs{"transactions": ts, "max_size": int64(2), "min_support": int64(1)}, []any{al.Inputs{"items": []any{"a"}, "support": int64(2)}, al.Inputs{"items": []any{"b"}, "support": int64(1)}, al.Inputs{"items": []any{"a", "b"}, "support": int64(1)}}},
		{"records.evaluate_itemset_association_rules_int", al.Inputs{"transactions": ts, "rules": []any{al.Inputs{"antecedent": []any{"a"}, "consequent": []any{"b"}}}}, []any{al.Inputs{"ordinal": int64(0), "antecedent_count": int64(2), "consequent_count": int64(1), "joint_count": int64(1), "total": int64(2), "support": ratio("1", "2"), "confidence": ratio("1", "2"), "lift": ratio("1", "1")}}},
		{"records.build_itemset_inclusion_edges", al.Inputs{"sets": []any{al.Inputs{"name": "a", "items": []any{}}, al.Inputs{"name": "b", "items": []any{"x"}}, al.Inputs{"name": "c", "items": []any{"x", "y"}}}}, []any{al.Inputs{"subset": "a", "superset": "b", "subset_ordinal": int64(0), "superset_ordinal": int64(1)}, al.Inputs{"subset": "b", "superset": "c", "subset_ordinal": int64(1), "superset_ordinal": int64(2)}}},
		{"records.select_diverse_itemset_coverage_int", al.Inputs{"rows": ts, "weights": []any{al.Inputs{"item": "a", "weight": int64(2)}, al.Inputs{"item": "b", "weight": int64(1)}}, "limit": int64(2)}, []any{al.Inputs{"ordinal": int64(0), "marginal_weight": "3", "new_items": []any{"a", "b"}, "covered_count": int64(2)}}},
		{"records.compute_itemset_closures", al.Inputs{"transactions": ts, "queries": []any{[]any{"b"}, []any{"c"}}}, []any{al.Inputs{"ordinal": int64(0), "support": int64(1), "closure": []any{"a", "b"}}, al.Inputs{"ordinal": int64(1), "support": int64(0), "closure": nil}}},
		{"records.compare_itemset_support_int", al.Inputs{"left": ts, "right": []any{al.Inputs{"items": []any{"b"}}}, "queries": []any{[]any{"b"}}}, []any{al.Inputs{"ordinal": int64(0), "left_count": int64(1), "right_count": int64(1), "left_total": int64(2), "right_total": int64(1), "difference": ratio("1", "2")}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTransformWave30Refusals(t *testing.T) {
	for _, tc := range []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{enumerateFrequentItemsets, al.Inputs{"transactions": []any{al.Inputs{"items": []any{"a", "a"}}}, "max_size": int64(2), "min_support": int64(1)}},
		{evaluateItemsetAssociationRules, al.Inputs{"transactions": []any{al.Inputs{"items": []any{"a"}}}, "rules": []any{al.Inputs{"antecedent": []any{"a"}, "consequent": []any{"a"}}}}},
		{buildItemsetInclusionEdges, al.Inputs{"sets": []any{al.Inputs{"name": "a", "items": []any{}}, al.Inputs{"name": "b", "items": []any{}}}}},
		{selectDiverseItemsetCoverage, al.Inputs{"rows": []any{al.Inputs{"items": []any{"a"}}}, "weights": []any{}, "limit": int64(1)}},
		{computeItemsetClosures, al.Inputs{"transactions": []any{}, "queries": []any{[]any{"a"}, []any{"a"}}}},
		{compareItemsetSupport, al.Inputs{"left": []any{}, "right": []any{}, "queries": []any{}}},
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

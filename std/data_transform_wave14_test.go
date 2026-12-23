package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestDataTransformWave14Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	r := al.Inputs{"id": "a", "v": nil}
	s := al.Inputs{"id": "a", "v": false}
	p := al.Inputs{"key": "a", "field": "v", "before": wave14Cell(nil, true), "after": wave14Cell(false, true)}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.build_checked_field_patches", al.Inputs{"before": []any{r}, "after": []any{s}, "key_field": "id"}, []any{p}},
		{"records.invert_checked_field_patches", al.Inputs{"patches": []any{p}, "key_field": "id"}, []any{al.Inputs{"key": "a", "field": "v", "before": wave14Cell(false, true), "after": wave14Cell(nil, true)}}},
		{"records.expand_match_pairs", al.Inputs{"left": []any{r}, "right": []any{s}, "pairs": []any{al.Inputs{"left_ordinal": int64(0), "right_ordinal": int64(0)}}}, []any{al.Inputs{"ordinal": int64(0), "left_ordinal": int64(0), "right_ordinal": int64(0), "left": r, "right": s}}},
		{"records.factor_representative_rows", al.Inputs{"rows": []any{r, s, r}}, al.Inputs{"representatives": []any{r, s}, "mapping": []any{int64(0), int64(1), int64(0)}}},
		{"records.expand_representative_rows", al.Inputs{"representatives": []any{r, s}, "mapping": []any{int64(0), int64(1), int64(0)}}, []any{r, s, r}},
		{"records.group_rolling_distinct_count", al.Inputs{"rows": []any{r, s, r}, "group_field": "id", "value_field": "v", "width": int64(2)}, []any{al.Inputs{"ordinal": int64(0), "count": int64(1), "window_count": int64(1)}, al.Inputs{"ordinal": int64(1), "count": int64(2), "window_count": int64(2)}, al.Inputs{"ordinal": int64(2), "count": int64(2), "window_count": int64(2)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTransformWave14Refusals(t *testing.T) {
	for _, tc := range []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{buildCheckedFieldPatches, al.Inputs{"before": []any{al.Inputs{"id": "a"}}, "after": []any{}, "key_field": "id"}},
		{invertCheckedFieldPatches, al.Inputs{"patches": []any{al.Inputs{"key": "a", "field": "id", "before": wave14Cell(nil, false), "after": wave14Cell(nil, true)}}, "key_field": "id"}},
		{expandMatchPairs, al.Inputs{"left": []any{}, "right": []any{}, "pairs": []any{al.Inputs{"left_ordinal": int64(0), "right_ordinal": int64(0)}}}},
		{factorRepresentativeRows, al.Inputs{"rows": []any{nil}}},
		{expandRepresentativeRows, al.Inputs{"representatives": []any{al.Inputs{"x": int64(1)}}, "mapping": []any{}}},
		{groupRollingDistinctCount, al.Inputs{"rows": []any{al.Inputs{"g": "a"}}, "group_field": "g", "value_field": "v", "width": int64(1)}},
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

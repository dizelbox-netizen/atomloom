package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTransformWave6Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	a, b, d := al.Inputs{"x": nil}, al.Inputs{"x": false}, al.Inputs{"x": int64(0)}
	r1, r2, r3 := al.Inputs{"g": "b", "s": int64(math.MaxInt64)}, al.Inputs{"g": "a", "s": int64(1)}, al.Inputs{"g": "a", "s": int64(1), "id": "second"}
	p := al.Inputs{"id": "a"}
	ch := al.Inputs{"p": "a", "v": nil}
	orphan := al.Inputs{"p": "z"}
	cases := []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.materialize_ordinal_alignment", al.Inputs{"left": []any{a, b}, "right": []any{d}, "pairs": []any{al.Inputs{"left_ordinal": int64(1), "right_ordinal": int64(0)}, al.Inputs{"left_ordinal": int64(0), "right_ordinal": nil}}}, []any{
			al.Inputs{"left_ordinal": int64(1), "right_ordinal": int64(0), "left": b, "right": d}, al.Inputs{"left_ordinal": int64(0), "right_ordinal": nil, "left": a, "right": nil}}},
		{"records.factor_common_fields", al.Inputs{"rows": []any{al.Inputs{"a": nil, "b": false, "c": int64(1)}, al.Inputs{"a": nil, "b": int64(0), "c": int64(1)}}}, al.Inputs{"shared": al.Inputs{"a": nil, "c": int64(1)}, "residual": []any{al.Inputs{"b": false}, al.Inputs{"b": int64(0)}}}},
		{"records.top_per_group_int", al.Inputs{"rows": []any{r1, r2, r3}, "group_field": "g", "score_field": "s", "limit": int64(1)}, []any{
			al.Inputs{"group": "a", "rank": int64(1), "ordinal": int64(1), "row": r2}, al.Inputs{"group": "b", "rank": int64(1), "ordinal": int64(0), "row": r1}}},
		{"records.interleave_batches", al.Inputs{"batches": []any{al.Inputs{"source": "a", "rows": []any{a, b}}, al.Inputs{"source": "b", "rows": []any{d}}}}, []any{
			al.Inputs{"source": "a", "ordinal": int64(0), "row": a}, al.Inputs{"source": "b", "ordinal": int64(0), "row": d}, al.Inputs{"source": "a", "ordinal": int64(1), "row": b}}},
		{"records.merge_sorted_runs_int", al.Inputs{"runs": []any{[]any{r2, r1}, []any{r3}}, "field": "s"}, []any{
			al.Inputs{"run_ordinal": int64(0), "row_ordinal": int64(0), "row": r2}, al.Inputs{"run_ordinal": int64(1), "row_ordinal": int64(0), "row": r3}, al.Inputs{"run_ordinal": int64(0), "row_ordinal": int64(1), "row": r1}}},
		{"records.nest_children_by_key", al.Inputs{"parents": []any{p}, "children": []any{orphan, ch}, "parent_key": "id", "child_key": "p"}, al.Inputs{"parents": []any{al.Inputs{"ordinal": int64(0), "row": p, "children": []any{al.Inputs{"ordinal": int64(1), "row": ch}}}}, "orphans": []any{al.Inputs{"ordinal": int64(0), "row": orphan}}}},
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
func TestDataTransformWave6Refusals(t *testing.T) {
	bad := []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{materializeOrdinalAlignment, al.Inputs{"left": []any{al.Inputs{}}, "right": []any{}, "pairs": []any{}}},
		{materializeOrdinalAlignment, al.Inputs{"left": []any{al.Inputs{}}, "right": []any{}, "pairs": []any{al.Inputs{"left_ordinal": int64(0), "right_ordinal": nil}, al.Inputs{"left_ordinal": int64(0), "right_ordinal": nil}}}},
		{factorCommonFields, al.Inputs{"rows": []any{nil}}},
		{topPerGroup, al.Inputs{"rows": []any{al.Inputs{"g": "x", "s": true}}, "group_field": "g", "score_field": "s", "limit": int64(1)}},
		{interleaveBatches, al.Inputs{"batches": []any{al.Inputs{"source": "x", "rows": []any{}}, al.Inputs{"source": "x", "rows": []any{}}}}},
		{mergeSortedRuns, al.Inputs{"runs": []any{[]any{al.Inputs{"x": int64(2)}, al.Inputs{"x": int64(1)}}}, "field": "x"}},
		{nestChildrenByKey, al.Inputs{"parents": []any{al.Inputs{"id": "a"}, al.Inputs{"id": "a"}}, "children": []any{}, "parent_key": "id", "child_key": "p"}},
	}
	for i, tc := range bad {
		if got, e := tc.f(t.Context(), tc.in); got != nil || e == nil {
			t.Fatalf("case %d accepted", i)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if got, e := tc.f(ctx, tc.in); got != nil || !al.Is(e, al.Canceled) {
			t.Fatalf("cancel %d %v", i, e)
		}
	}
}

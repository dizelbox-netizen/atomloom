package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTransformWave13Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	cell := func(p bool, v any) al.Inputs { return al.Inputs{"present": p, "value": v} }
	cases := []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.range_join_int", al.Inputs{"points": []any{al.Inputs{"key": "x", "at": int64(1)}, al.Inputs{"key": "x", "at": int64(2)}}, "ranges": []any{al.Inputs{"key": "x", "start": int64(0), "end": int64(2)}, al.Inputs{"key": "x", "start": int64(1), "end": int64(3)}}}, []any{al.Inputs{"point_ordinal": int64(0), "range_ordinal": int64(0)}, al.Inputs{"point_ordinal": int64(0), "range_ordinal": int64(1)}, al.Inputs{"point_ordinal": int64(1), "range_ordinal": int64(1)}}},
		{"records.join_nearest_keyed_int", al.Inputs{"left": []any{al.Inputs{"key": "x", "at": int64(0)}, al.Inputs{"key": "x", "at": int64(math.MinInt64)}}, "right": []any{al.Inputs{"key": "x", "at": int64(1)}, al.Inputs{"key": "x", "at": int64(-1)}, al.Inputs{"key": "x", "at": int64(-1)}}, "tolerance": int64(1)}, []any{al.Inputs{"left_ordinal": int64(0), "right_ordinal": int64(1), "distance": int64(1)}, al.Inputs{"left_ordinal": int64(1), "right_ordinal": nil, "distance": nil}}},
		{"records.match_scalar_templates", al.Inputs{"rows": []any{al.Inputs{"x": nil}, al.Inputs{}, al.Inputs{"x": false}, al.Inputs{"x": int64(0)}}, "templates": []any{al.Inputs{"x": nil}, al.Inputs{}, al.Inputs{"x": false}}}, []any{
			al.Inputs{"row_ordinal": int64(0), "template_ordinal": int64(0)}, al.Inputs{"row_ordinal": int64(0), "template_ordinal": int64(1)}, al.Inputs{"row_ordinal": int64(1), "template_ordinal": int64(1)}, al.Inputs{"row_ordinal": int64(2), "template_ordinal": int64(1)}, al.Inputs{"row_ordinal": int64(2), "template_ordinal": int64(2)}, al.Inputs{"row_ordinal": int64(3), "template_ordinal": int64(1)}}},
		{"records.classify_integer_rules", al.Inputs{"rows": []any{al.Inputs{"x": int64(1)}, al.Inputs{"x": int64(3)}, al.Inputs{"x": int64(5)}}, "rules": []any{al.Inputs{"name": "first", "conditions": []any{al.Inputs{"field": "x", "min": int64(0), "max": int64(2)}}}, al.Inputs{"name": "second", "conditions": []any{al.Inputs{"field": "x", "min": int64(1), "max": int64(4)}}}}}, []any{
			al.Inputs{"ordinal": int64(0), "rule": "first", "rule_ordinal": int64(0)}, al.Inputs{"ordinal": int64(1), "rule": "second", "rule_ordinal": int64(1)}, al.Inputs{"ordinal": int64(2), "rule": nil, "rule_ordinal": nil}}},
		{"records.match_tag_sets", al.Inputs{"left": []any{al.Inputs{"tags": []any{"a", "b"}}, al.Inputs{"tags": []any{}}}, "right": []any{al.Inputs{"tags": []any{"a"}}, al.Inputs{"tags": []any{}}}, "numerator": int64(1), "denominator": int64(2)}, []any{al.Inputs{"left_ordinal": int64(0), "right_ordinal": int64(0), "intersection": int64(1), "union": int64(2)}, al.Inputs{"left_ordinal": int64(1), "right_ordinal": int64(1), "intersection": int64(0), "union": int64(0)}}},
		{"records.apply_checked_field_patches", al.Inputs{"base": []any{al.Inputs{"id": "x", "v": nil, "other": false}}, "key_field": "id", "patches": []any{
			al.Inputs{"key": "x", "field": "v", "before": cell(true, nil), "after": cell(false, nil)}, al.Inputs{"key": "x", "field": "v", "before": cell(false, nil), "after": cell(true, int64(0))}}}, []any{al.Inputs{"id": "x", "v": int64(0), "other": false}}},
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
func TestDataTransformWave13Refusals(t *testing.T) {
	bad := []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{rangeJoin, al.Inputs{"points": []any{}, "ranges": []any{al.Inputs{"key": "x", "start": int64(1), "end": int64(1)}}}},
		{joinNearestKeyed, al.Inputs{"left": []any{}, "right": []any{}, "tolerance": int64(-1)}},
		{matchScalarTemplates, al.Inputs{"rows": []any{}, "templates": []any{al.Inputs{"x": []any{}}}}},
		{classifyIntegerRules, al.Inputs{"rows": []any{al.Inputs{}}, "rules": []any{al.Inputs{"name": "x", "conditions": []any{al.Inputs{"field": "v", "min": int64(0), "max": int64(1)}}}}}},
		{matchTagSets, al.Inputs{"left": []any{al.Inputs{"tags": []any{"a", "a"}}}, "right": []any{}, "numerator": int64(1), "denominator": int64(2)}},
		{applyCheckedFieldPatches, al.Inputs{"base": []any{al.Inputs{"id": "x", "v": nil}}, "key_field": "id", "patches": []any{al.Inputs{"key": "x", "field": "v", "before": al.Inputs{"present": false, "value": nil}, "after": al.Inputs{"present": true, "value": int64(0)}}}}},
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
func TestCheckedFieldPatchInputUnchanged(t *testing.T) {
	base := []any{al.Inputs{"id": "x", "v": nil}}
	patches := []any{al.Inputs{"key": "x", "field": "v", "before": al.Inputs{"present": true, "value": nil}, "after": al.Inputs{"present": true, "value": false}},
		al.Inputs{"key": "x", "field": "v", "before": al.Inputs{"present": true, "value": int64(0)}, "after": al.Inputs{"present": false, "value": nil}}}
	if got, e := applyCheckedFieldPatches(t.Context(), al.Inputs{"base": base, "key_field": "id", "patches": patches}); got != nil || e == nil {
		t.Fatal("late conflict accepted")
	}
	if base[0].(al.Inputs)["v"] != nil {
		t.Fatal("base mutated")
	}
}

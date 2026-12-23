package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestDataTransformWave29Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	rows := []any{al.Inputs{"a": al.Inputs{"b": nil, "c": false}}, al.Inputs{}}
	cols := []any{al.Inputs{"name": "b", "path": []any{"a", "b"}}}
	packed := al.Inputs{"columns": cols, "rows": []any{al.Inputs{"residual": al.Inputs{"a": al.Inputs{"c": false}}, "cells": []any{al.Inputs{"present": true, "value": nil}}}, al.Inputs{"residual": al.Inputs{}, "cells": []any{al.Inputs{"present": false, "value": nil}}}}}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.extract_nested_object_columns", al.Inputs{"rows": rows, "columns": cols}, packed},
		{"records.restore_nested_object_columns", al.Inputs{"data": packed}, rows},
		{"records.partition_scalar_collections", al.Inputs{"rows": []any{al.Inputs{"x": []any{nil}}, al.Inputs{"x": []any{}}, al.Inputs{"x": nil}}, "field": "x", "needles": []any{nil}, "mode": "any"}, al.Inputs{"matched": []any{al.Inputs{"ordinal": int64(0), "row": al.Inputs{"x": []any{nil}}}}, "unmatched": []any{al.Inputs{"ordinal": int64(1), "row": al.Inputs{"x": []any{}}}}, "unknown": []any{al.Inputs{"ordinal": int64(2), "row": al.Inputs{"x": nil}, "reason": "null"}}}},
		{"records.group_array_category_counts", al.Inputs{"rows": []any{al.Inputs{"g": "a", "x": []any{false, false, int64(0)}}, al.Inputs{"g": "a", "x": []any{false}}}, "group_field": "g", "array_field": "x"}, []any{al.Inputs{"key": "a", "value": false, "occurrences": int64(3), "row_count": int64(2)}, al.Inputs{"key": "a", "value": int64(0), "occurrences": int64(1), "row_count": int64(1)}}},
		{"records.align_nested_child_arrays", al.Inputs{"rows": []any{al.Inputs{"a": []any{al.Inputs{"id": nil}}, "b": []any{al.Inputs{"id": int64(0)}}}}, "left_array": "a", "right_array": "b", "left_fields": []any{"id"}, "right_fields": []any{"id"}}, []any{al.Inputs{"parent_ordinal": int64(0), "left_ordinal": int64(0), "right_ordinal": nil, "left": al.Inputs{"id": nil}, "right": nil}, al.Inputs{"parent_ordinal": int64(0), "left_ordinal": nil, "right_ordinal": int64(0), "left": nil, "right": al.Inputs{"id": int64(0)}}}},
		{"records.flatten_rectangular_tensor_field_int", al.Inputs{"rows": []any{al.Inputs{"x": []any{[]any{int64(1), int64(2)}, []any{int64(3), int64(4)}}}}, "field": "x", "shape": []any{int64(2), int64(2)}}, []any{al.Inputs{"ordinal": int64(0), "values": []any{int64(1), int64(2), int64(3), int64(4)}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTransformWave29Refusals(t *testing.T) {
	cols := []any{al.Inputs{"name": "b", "path": []any{"a", "b"}}}
	for _, tc := range []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{extractNestedObjectColumns, al.Inputs{"rows": []any{al.Inputs{"a": nil}}, "columns": cols}},
		{restoreNestedObjectColumns, al.Inputs{"data": al.Inputs{"columns": cols, "rows": []any{al.Inputs{"residual": al.Inputs{}, "cells": []any{al.Inputs{"present": true, "value": nil}}}}}}},
		{partitionScalarCollections, al.Inputs{"rows": []any{al.Inputs{"x": []any{al.Inputs{}}}}, "field": "x", "needles": []any{}, "mode": "all"}},
		{groupArrayCategoryCounts, al.Inputs{"rows": []any{al.Inputs{"g": "a"}}, "group_field": "g", "array_field": "x"}},
		{alignNestedChildArrays, al.Inputs{"rows": []any{al.Inputs{"a": []any{al.Inputs{"id": nil}, al.Inputs{"id": nil}}, "b": []any{}}}, "left_array": "a", "right_array": "b", "left_fields": []any{"id"}, "right_fields": []any{"id"}}},
		{flattenRectangularTensorField, al.Inputs{"rows": []any{al.Inputs{"x": []any{true}}}, "field": "x", "shape": []any{int64(1)}}},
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

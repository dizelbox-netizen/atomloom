package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTransformWave12Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	ca := al.Inputs{"field": "a", "ordinals": []any{int64(1)}, "values": []any{nil}}
	cb := al.Inputs{"field": "b", "ordinals": []any{int64(0)}, "values": []any{false}}
	r := al.Inputs{"t": int64(1)}
	cases := []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.reassemble_parallel_arrays", al.Inputs{"rows": []any{al.Inputs{"row_ordinal": int64(1), "element_ordinal": int64(0), "values": al.Inputs{"a": nil, "b": false}}}, "row_count": int64(3), "fields": []any{"a", "b"}}, []any{al.Inputs{"a": []any{}, "b": []any{}}, al.Inputs{"a": []any{nil}, "b": []any{false}}, al.Inputs{"a": []any{}, "b": []any{}}}},
		{"records.reassemble_interval_pieces_int", al.Inputs{"pieces": []any{al.Inputs{"interval_ordinal": int64(0), "piece": int64(0), "start": int64(math.MinInt64), "end": int64(0)}, al.Inputs{"interval_ordinal": int64(0), "piece": int64(1), "start": int64(0), "end": int64(math.MaxInt64)}, al.Inputs{"interval_ordinal": int64(1), "piece": int64(0), "start": int64(1), "end": int64(2)}}}, []any{al.Inputs{"start": int64(math.MinInt64), "end": int64(math.MaxInt64)}, al.Inputs{"start": int64(1), "end": int64(2)}}},
		{"records.unfactor_common_fields", al.Inputs{"data": al.Inputs{"shared": al.Inputs{"x": nil}, "residual": []any{al.Inputs{"y": false}, al.Inputs{}}}}, []any{al.Inputs{"x": nil, "y": false}, al.Inputs{"x": nil}}},
		{"records.merge_sparse_column_tables", al.Inputs{"tables": []any{al.Inputs{"row_count": int64(2), "columns": []any{ca}}, al.Inputs{"row_count": int64(2), "columns": []any{cb}}}}, al.Inputs{"row_count": int64(2), "columns": []any{ca, cb}}},
		{"records.pivot_sum_int", al.Inputs{"rows": []any{al.Inputs{"key": "x", "column": "A", "value": int64(math.MaxInt64)}, al.Inputs{"key": "x", "column": "A", "value": int64(math.MaxInt64)}, al.Inputs{"key": "x", "column": "B", "value": int64(0)}}, "columns": []any{"B", "A", "C"}}, []any{al.Inputs{"key": "x", "cells": []any{al.Inputs{"column": "B", "count": int64(1), "sum": "0"}, al.Inputs{"column": "A", "count": int64(2), "sum": "18446744073709551614"}, al.Inputs{"column": "C", "count": int64(0), "sum": nil}}}}},
		{"records.select_rows_in_windows_int", al.Inputs{"rows": []any{r}, "field": "t", "windows": []any{al.Inputs{"start": int64(0), "end": int64(2)}, al.Inputs{"start": int64(1), "end": int64(3)}, al.Inputs{"start": int64(0), "end": int64(1)}}}, []any{
			al.Inputs{"window_ordinal": int64(0), "rows": []any{al.Inputs{"ordinal": int64(0), "row": r}}}, al.Inputs{"window_ordinal": int64(1), "rows": []any{al.Inputs{"ordinal": int64(0), "row": r}}}, al.Inputs{"window_ordinal": int64(2), "rows": []any{}}}},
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
func TestDataTransformWave12Refusals(t *testing.T) {
	bad := []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{reassembleParallelArrays, al.Inputs{"rows": []any{al.Inputs{"row_ordinal": int64(0), "element_ordinal": int64(1), "values": al.Inputs{"a": nil}}}, "row_count": int64(1), "fields": []any{"a"}}},
		{reassembleIntervalPieces, al.Inputs{"pieces": []any{al.Inputs{"interval_ordinal": int64(0), "piece": int64(0), "start": int64(0), "end": int64(1)}, al.Inputs{"interval_ordinal": int64(0), "piece": int64(1), "start": int64(2), "end": int64(3)}}}},
		{unfactorCommonFields, al.Inputs{"data": al.Inputs{"shared": al.Inputs{"x": nil}, "residual": []any{al.Inputs{"x": nil}}}}},
		{mergeSparseColumnTables, al.Inputs{"tables": []any{al.Inputs{"row_count": int64(0), "columns": []any{}}, al.Inputs{"row_count": int64(1), "columns": []any{}}}}},
		{pivotSum, al.Inputs{"rows": []any{al.Inputs{"key": "x", "column": "B", "value": int64(1)}}, "columns": []any{"A"}}},
		{selectRowsInWindows, al.Inputs{"rows": []any{}, "field": "x", "windows": []any{al.Inputs{"start": int64(1), "end": int64(1)}}}},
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

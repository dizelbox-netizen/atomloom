package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTransformWave5Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	cases := []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.cartesian_dimensions", al.Inputs{"dimensions": []any{al.Inputs{"name": "x", "values": []any{int64(0), false}}, al.Inputs{"name": "y", "values": []any{nil, ""}}}}, []any{
			al.Inputs{"x": int64(0), "y": nil}, al.Inputs{"x": int64(0), "y": ""}, al.Inputs{"x": false, "y": nil}, al.Inputs{"x": false, "y": ""}}},
		{"records.merge_sparse_fragments", al.Inputs{"rows": []any{al.Inputs{"key": "b", "fields": al.Inputs{"x": nil}}, al.Inputs{"key": "a", "fields": al.Inputs{}}, al.Inputs{"key": "b", "fields": al.Inputs{"x": nil, "y": false}}}}, []any{al.Inputs{"key": "a", "fields": al.Inputs{}}, al.Inputs{"key": "b", "fields": al.Inputs{"x": nil, "y": false}}}},
		{"records.materialize_sequence_grid_int", al.Inputs{"first": int64(math.MaxInt64 - 2), "last": int64(math.MaxInt64), "rows": []any{al.Inputs{"sequence": int64(math.MaxInt64), "payload": nil}, al.Inputs{"sequence": int64(math.MaxInt64 - 2), "payload": false}}}, []any{
			al.Inputs{"sequence": int64(math.MaxInt64 - 2), "present": true, "payload": false}, al.Inputs{"sequence": int64(math.MaxInt64 - 1), "present": false, "payload": nil}, al.Inputs{"sequence": int64(math.MaxInt64), "present": true, "payload": nil}}},
		{"records.explode_parallel_arrays", al.Inputs{"rows": []any{al.Inputs{"x": []any{int64(0), nil}, "y": []any{true, false}, "ignore": int64(1)}, al.Inputs{"x": []any{}, "y": []any{}}}, "fields": []any{"x", "y"}}, []any{
			al.Inputs{"row_ordinal": int64(0), "element_ordinal": int64(0), "values": al.Inputs{"x": int64(0), "y": true}}, al.Inputs{"row_ordinal": int64(0), "element_ordinal": int64(1), "values": al.Inputs{"x": nil, "y": false}}}},
		{"records.scatter_by_ordinal", al.Inputs{"rows": []any{al.Inputs{"ordinal": int64(2), "value": false}, al.Inputs{"ordinal": int64(0), "value": nil}}, "size": int64(3)}, []any{
			al.Inputs{"ordinal": int64(0), "present": true, "value": nil}, al.Inputs{"ordinal": int64(1), "present": false, "value": nil}, al.Inputs{"ordinal": int64(2), "present": true, "value": false}}},
		{"records.split_intervals_by_boundaries_int", al.Inputs{"intervals": []any{al.Inputs{"start": int64(math.MinInt64), "end": int64(math.MaxInt64)}, al.Inputs{"start": int64(0), "end": int64(1)}}, "boundaries": []any{int64(math.MinInt64), int64(0), int64(math.MaxInt64)}}, []any{
			al.Inputs{"interval_ordinal": int64(0), "piece": int64(0), "start": int64(math.MinInt64), "end": int64(0)}, al.Inputs{"interval_ordinal": int64(0), "piece": int64(1), "start": int64(0), "end": int64(math.MaxInt64)}, al.Inputs{"interval_ordinal": int64(1), "piece": int64(0), "start": int64(0), "end": int64(1)}}},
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
func TestDataTransformWave5Refusals(t *testing.T) {
	bad := []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{cartesianDimensions, al.Inputs{"dimensions": []any{al.Inputs{"name": "x", "values": []any{int64(0), int64(0)}}}}},
		{mergeSparseFragments, al.Inputs{"rows": []any{al.Inputs{"key": "x", "fields": al.Inputs{"a": nil}}, al.Inputs{"key": "x", "fields": al.Inputs{"a": int64(0)}}}}},
		{materializeSequenceGrid, al.Inputs{"first": int64(math.MinInt64), "last": int64(math.MaxInt64), "rows": []any{}}},
		{materializeSequenceGrid, al.Inputs{"first": int64(0), "last": int64(1), "rows": []any{al.Inputs{"sequence": int64(0), "payload": nil}, al.Inputs{"sequence": int64(0), "payload": nil}}}},
		{explodeParallelArrays, al.Inputs{"rows": []any{al.Inputs{"a": []any{int64(0)}, "b": []any{}}}, "fields": []any{"a", "b"}}},
		{scatterByOrdinal, al.Inputs{"rows": []any{al.Inputs{"ordinal": int64(1), "value": nil}}, "size": int64(1)}},
		{splitIntervalsByBoundaries, al.Inputs{"intervals": []any{}, "boundaries": []any{int64(0), int64(0)}}},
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
func TestDataTransformWave5Caps(t *testing.T) {
	values := make([]any, 64)
	for i := range values {
		values[i] = int64(i)
	}
	dims := []any{al.Inputs{"name": "a", "values": values}, al.Inputs{"name": "b", "values": values}}
	if v, e := cartesianDimensions(t.Context(), al.Inputs{"dimensions": dims}); e != nil || len(v.([]any)) != 4096 {
		t.Fatalf("exact grid cap %v", e)
	}
	dims = append(dims, al.Inputs{"name": "c", "values": []any{int64(0), int64(1)}})
	if v, e := cartesianDimensions(t.Context(), al.Inputs{"dimensions": dims}); e == nil || v != nil {
		t.Fatal("grid overflow")
	}
	if v, e := materializeSequenceGrid(t.Context(), al.Inputs{"first": int64(math.MaxInt64 - 4095), "last": int64(math.MaxInt64), "rows": []any{}}); e != nil || len(v.([]any)) != 4096 {
		t.Fatalf("exact sequence cap %v", e)
	}
	if v, e := materializeSequenceGrid(t.Context(), al.Inputs{"first": int64(math.MaxInt64 - 4096), "last": int64(math.MaxInt64), "rows": []any{}}); e == nil || v != nil {
		t.Fatal("sequence overflow")
	}
}

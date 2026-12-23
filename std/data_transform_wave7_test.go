package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTransformWave7Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	a, b, d := al.Inputs{"x": nil}, al.Inputs{"x": false}, al.Inputs{}
	table := al.Inputs{"row_count": int64(3), "columns": []any{al.Inputs{"field": "x", "ordinals": []any{int64(0), int64(1)}, "values": []any{nil, false}}, al.Inputs{"field": "y", "ordinals": []any{}, "values": []any{}}}}
	cases := []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.gather_ordinal_plan", al.Inputs{"rows": []any{a, b}, "ordinals": []any{int64(1), int64(0), int64(1)}}, []any{
			al.Inputs{"draw_ordinal": int64(0), "source_ordinal": int64(1), "row": b}, al.Inputs{"draw_ordinal": int64(1), "source_ordinal": int64(0), "row": a}, al.Inputs{"draw_ordinal": int64(2), "source_ordinal": int64(1), "row": b}}},
		{"records.partition_ordinal_mask", al.Inputs{"rows": []any{a, b, d}, "mask": []any{false, true, false}}, al.Inputs{"selected": []any{al.Inputs{"ordinal": int64(1), "row": b}}, "rejected": []any{al.Inputs{"ordinal": int64(0), "row": a}, al.Inputs{"ordinal": int64(2), "row": d}}}},
		{"records.compress_equal_runs", al.Inputs{"rows": []any{a, a, b, a}}, []any{al.Inputs{"count": int64(2), "row": a}, al.Inputs{"count": int64(1), "row": b}, al.Inputs{"count": int64(1), "row": a}}},
		{"records.expand_equal_runs", al.Inputs{"runs": []any{al.Inputs{"count": int64(2), "row": a}, al.Inputs{"count": int64(1), "row": b}, al.Inputs{"count": int64(1), "row": a}}}, []any{a, a, b, a}},
		{"records.partition_by_time_boundaries_int", al.Inputs{"rows": []any{al.Inputs{"at": int64(math.MaxInt64)}, al.Inputs{"at": int64(math.MinInt64)}, al.Inputs{"at": int64(0)}}, "field": "at", "boundaries": []any{int64(math.MinInt64), int64(0), int64(math.MaxInt64)}}, []any{
			al.Inputs{"bucket": int64(0), "start": nil, "end": int64(math.MinInt64), "rows": []any{}},
			al.Inputs{"bucket": int64(1), "start": int64(math.MinInt64), "end": int64(0), "rows": []any{al.Inputs{"ordinal": int64(1), "row": al.Inputs{"at": int64(math.MinInt64)}}}},
			al.Inputs{"bucket": int64(2), "start": int64(0), "end": int64(math.MaxInt64), "rows": []any{al.Inputs{"ordinal": int64(2), "row": al.Inputs{"at": int64(0)}}}},
			al.Inputs{"bucket": int64(3), "start": int64(math.MaxInt64), "end": nil, "rows": []any{al.Inputs{"ordinal": int64(0), "row": al.Inputs{"at": int64(math.MaxInt64)}}}}}},
		{"records.to_sparse_columns", al.Inputs{"rows": []any{a, b, d}, "fields": []any{"x", "y"}}, table},
		{"records.from_sparse_columns", al.Inputs{"table": table}, []any{a, b, d}},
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
func TestDataTransformWave7Refusals(t *testing.T) {
	bad := []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{gatherOrdinalPlan, al.Inputs{"rows": []any{al.Inputs{}}, "ordinals": []any{int64(1)}}},
		{partitionOrdinalMask, al.Inputs{"rows": []any{al.Inputs{}}, "mask": []any{int64(1)}}},
		{compressEqualRuns, al.Inputs{"rows": []any{nil}}},
		{expandEqualRuns, al.Inputs{"runs": []any{al.Inputs{"count": int64(4097), "row": al.Inputs{}}}}},
		{expandEqualRuns, al.Inputs{"runs": []any{al.Inputs{"count": int64(1), "row": al.Inputs{}}, al.Inputs{"count": int64(1), "row": al.Inputs{}}}}},
		{partitionTimeBoundaries, al.Inputs{"rows": []any{}, "field": "t", "boundaries": []any{int64(1), int64(1)}}},
		{toSparseColumns, al.Inputs{"rows": []any{}, "fields": []any{"a", "a"}}},
		{fromSparseColumns, al.Inputs{"table": al.Inputs{"row_count": int64(2), "columns": []any{al.Inputs{"field": "x", "ordinals": []any{int64(1), int64(1)}, "values": []any{nil, nil}}}}}},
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
	if v, e := expandEqualRuns(t.Context(), al.Inputs{"runs": []any{al.Inputs{"count": int64(4096), "row": al.Inputs{}}}}); e != nil || len(v.([]any)) != 4096 {
		t.Fatalf("exact cap %v", e)
	}
}

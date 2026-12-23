package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTransformWave23Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	child := al.Inputs{"id": "c", "parent": "r", "record": al.Inputs{"amount": int64(math.MaxInt64)}}
	root := al.Inputs{"id": "r", "parent": nil, "record": al.Inputs{"amount": int64(math.MaxInt64)}}
	rows := []any{child, root}
	nested := []any{al.Inputs{"id": "r", "ordinal": int64(1), "record": root["record"], "children": []any{al.Inputs{"id": "c", "ordinal": int64(0), "record": child["record"], "children": []any{}}}}}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.build_nested_record_forest", al.Inputs{"rows": rows}, nested},
		{"records.flatten_nested_record_forest", al.Inputs{"forest": nested}, rows},
		{"records.materialize_record_tree_paths", al.Inputs{"rows": rows}, []any{al.Inputs{"ordinal": int64(0), "id": "c", "depth": int64(1), "path": []any{"r", "c"}}, al.Inputs{"ordinal": int64(1), "id": "r", "depth": int64(0), "path": []any{"r"}}}},
		{"records.aggregate_record_tree_subtotals_int", al.Inputs{"rows": rows, "amount_field": "amount"}, []any{al.Inputs{"ordinal": int64(0), "id": "c", "subtotal": "9223372036854775807", "node_count": int64(1)}, al.Inputs{"ordinal": int64(1), "id": "r", "subtotal": "18446744073709551614", "node_count": int64(2)}}},
		{"records.index_record_tree_preorder", al.Inputs{"rows": rows}, []any{al.Inputs{"ordinal": int64(0), "id": "c", "depth": int64(1), "preorder": int64(1), "subtree_end": int64(2)}, al.Inputs{"ordinal": int64(1), "id": "r", "depth": int64(0), "preorder": int64(0), "subtree_end": int64(2)}}},
		{"records.extract_record_tree_subforest", al.Inputs{"rows": rows, "roots": []any{"c"}}, []any{al.Inputs{"id": "c", "parent": nil, "record": child["record"]}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTransformWave23Refusals(t *testing.T) {
	bad := []any{al.Inputs{"id": "a", "parent": "b", "record": al.Inputs{}}, al.Inputs{"id": "b", "parent": "a", "record": al.Inputs{}}}
	good := []any{al.Inputs{"id": "a", "parent": nil, "record": al.Inputs{}}, al.Inputs{"id": "b", "parent": "a", "record": al.Inputs{}}}
	for _, tc := range []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{buildNestedRecordForest, al.Inputs{"rows": bad}},
		{flattenNestedRecordForest, al.Inputs{"forest": []any{al.Inputs{"id": "a", "ordinal": int64(1), "record": al.Inputs{}, "children": []any{}}}}},
		{materializeRecordTreePaths, al.Inputs{"rows": bad}},
		{aggregateRecordTreeSubtotals, al.Inputs{"rows": good, "amount_field": "missing"}},
		{indexRecordTreePreorder, al.Inputs{"rows": bad}},
		{extractRecordTreeSubforest, al.Inputs{"rows": good, "roots": []any{"a", "b"}}},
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

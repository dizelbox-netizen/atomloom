package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTransformWave24Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	good := al.Inputs{"x": int64(0)}
	bad := al.Inputs{"x": nil, "z": false}
	sparse := al.Inputs{"features": []any{"f", "g"}, "rows": []any{al.Inputs{"ordinal": int64(0), "true": []any{int64(0)}, "missing": []any{int64(1)}}}}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.partition_by_field_contract", al.Inputs{"rows": []any{good, bad}, "rules": []any{al.Inputs{"field": "x", "kind": "int64", "required": true, "nullable": false}}, "allow_extra": false}, al.Inputs{"accepted": []any{al.Inputs{"ordinal": int64(0), "row": good}}, "rejected": []any{al.Inputs{"ordinal": int64(1), "row": bad, "issues": []any{al.Inputs{"field": "x", "code": "null"}, al.Inputs{"field": "z", "code": "extra"}}}}}},
		{"records.parse_canonical_scalar_columns", al.Inputs{"rows": []any{al.Inputs{"x": "9223372036854775807", "b": "false"}}, "rules": []any{al.Inputs{"field": "x", "kind": "int64", "nullable": false}, al.Inputs{"field": "b", "kind": "bool", "nullable": false}}}, []any{al.Inputs{"x": int64(math.MaxInt64), "b": false}}},
		{"records.convert_affine_integer_fields", al.Inputs{"rows": []any{al.Inputs{"x": int64(math.MaxInt64)}}, "rules": []any{al.Inputs{"field": "x", "numerator": int64(2), "offset": int64(0), "denominator": int64(2)}}}, []any{al.Inputs{"x": int64(math.MaxInt64)}}},
		{"records.materialize_sparse_indicator_features", al.Inputs{"rows": []any{al.Inputs{"x": nil}}, "features": []any{al.Inputs{"name": "f", "field": "x", "value": nil}, al.Inputs{"name": "g", "field": "y", "value": false}}}, sparse},
		{"records.expand_sparse_indicator_features", al.Inputs{"data": sparse}, []any{al.Inputs{"ordinal": int64(0), "values": al.Inputs{"f": true, "g": nil}}}},
		{"records.match_compound_reference_ordinals", al.Inputs{"parents": []any{al.Inputs{"a": nil, "b": false}}, "children": []any{al.Inputs{"x": nil, "y": false}, al.Inputs{"x": nil, "y": int64(0)}}, "parent_fields": []any{"a", "b"}, "child_fields": []any{"x", "y"}}, []any{al.Inputs{"child_ordinal": int64(0), "parent_ordinal": int64(0)}, al.Inputs{"child_ordinal": int64(1), "parent_ordinal": nil}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTransformWave24Refusals(t *testing.T) {
	for _, tc := range []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{partitionByFieldContract, al.Inputs{"rows": []any{}, "rules": []any{al.Inputs{"field": "x", "kind": "unknown", "required": true, "nullable": false}}, "allow_extra": true}},
		{parseCanonicalScalarColumns, al.Inputs{"rows": []any{al.Inputs{"x": "01"}}, "rules": []any{al.Inputs{"field": "x", "kind": "int64", "nullable": false}}}},
		{convertAffineIntegerFields, al.Inputs{"rows": []any{al.Inputs{"x": int64(1)}}, "rules": []any{al.Inputs{"field": "x", "numerator": int64(1), "offset": int64(0), "denominator": int64(2)}}}},
		{materializeSparseIndicatorFeatures, al.Inputs{"rows": []any{}, "features": []any{}}},
		{expandSparseIndicatorFeatures, al.Inputs{"data": al.Inputs{"features": []any{"f"}, "rows": []any{al.Inputs{"ordinal": int64(0), "true": []any{int64(0)}, "missing": []any{int64(0)}}}}}},
		{matchCompoundReferenceOrdinals, al.Inputs{"parents": []any{al.Inputs{"a": nil}, al.Inputs{"a": nil}}, "children": []any{}, "parent_fields": []any{"a"}, "child_fields": []any{"x"}}},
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

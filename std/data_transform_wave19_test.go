package std

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestDataTransformWave19Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	edge := []any{al.Inputs{"from": int64(0), "to": int64(0)}}
	r := al.Inputs{"x": nil}
	rows := []any{r, al.Inputs{"x": false}, r}
	h := sha256.Sum256([]byte("atomloom:selected-fields:v1\x00" + `[{"field":"x","present":true,"value":null}]`))
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.compose_ordinal_lineage", al.Inputs{"first": edge, "second": edge, "source_count": int64(1), "middle_count": int64(1), "target_count": int64(1)}, []any{al.Inputs{"source": int64(0), "middle": int64(0), "target": int64(0)}}},
		{"records.propagate_lineage_labels", al.Inputs{"labels": []any{nil}, "links": edge, "target_count": int64(2)}, []any{al.Inputs{"target_ordinal": int64(0), "sources": []any{int64(0)}, "labels": []any{nil}}, al.Inputs{"target_ordinal": int64(1), "sources": []any{}, "labels": []any{}}}},
		{"records.partition_json_byte_batches", al.Inputs{"rows": []any{al.Inputs{}, al.Inputs{}}, "max_bytes": int64(4)}, []any{al.Inputs{"start_ordinal": int64(0), "end_ordinal": int64(1), "json_bytes": int64(4), "rows": []any{al.Inputs{}}}, al.Inputs{"start_ordinal": int64(1), "end_ordinal": int64(2), "json_bytes": int64(4), "rows": []any{al.Inputs{}}}}},
		{"records.fingerprint_selected_fields", al.Inputs{"rows": []any{r}, "fields": []any{"x"}}, []any{al.Inputs{"ordinal": int64(0), "sha256": hex.EncodeToString(h[:])}}},
		{"records.find_compound_key_collisions", al.Inputs{"rows": rows, "fields": []any{"x"}}, []any{al.Inputs{"key": []any{nil}, "ordinals": []any{int64(0), int64(2)}}}},
		{"records.profile_functional_dependencies", al.Inputs{"rows": []any{al.Inputs{"x": "a", "y": nil}, al.Inputs{"x": "a", "y": false}}, "determinants": []any{"x"}, "dependents": []any{"y"}}, []any{al.Inputs{"determinant": []any{"a"}, "first_dependent": []any{nil}, "first_ordinal": int64(0), "first_conflict_ordinal": int64(1), "count": int64(2), "distinct_dependents": int64(2)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTransformWave19Refusals(t *testing.T) {
	for _, tc := range []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{composeOrdinalLineage, al.Inputs{"first": []any{al.Inputs{"from": int64(1), "to": int64(0)}}, "second": []any{}, "source_count": int64(1), "middle_count": int64(1), "target_count": int64(1)}},
		{propagateLineageLabels, al.Inputs{"labels": []any{al.Inputs{}}, "links": []any{}, "target_count": int64(0)}},
		{partitionJSONByteBatches, al.Inputs{"rows": []any{al.Inputs{"x": "a"}}, "max_bytes": int64(4)}},
		{fingerprintSelectedFields, al.Inputs{"rows": []any{}, "fields": []any{"x", "x"}}},
		{findCompoundKeyCollisions, al.Inputs{"rows": []any{al.Inputs{}}, "fields": []any{"x"}}},
		{profileFunctionalDependencies, al.Inputs{"rows": []any{}, "determinants": []any{"x"}, "dependents": []any{"x"}}},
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

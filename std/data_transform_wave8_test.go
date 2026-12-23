package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTransformWave8Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	row := al.Inputs{"a": nil, "b": false, "c": int64(0)}
	packed := al.Inputs{"a": nil, "extra": al.Inputs{"b": false, "c": int64(0)}}
	a, b, d := al.Inputs{"x": int64(1)}, al.Inputs{}, al.Inputs{"x": nil}
	keyRow := al.Inputs{"s": "a|b<&", "n": int64(math.MinInt64), "b": false, "z": nil}
	fields, kinds := []any{"s", "n", "b", "z"}, []any{"string", "int64", "bool", "null"}
	key := "[\"a|b\\u003c\\u0026\",-9223372036854775808,false,null]"
	cases := []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.rename_fields_simultaneous", al.Inputs{"rows": []any{row}, "mappings": []any{al.Inputs{"from": "a", "to": "b"}, al.Inputs{"from": "b", "to": "a"}, al.Inputs{"from": "missing", "to": "new"}}}, []any{al.Inputs{"a": false, "b": nil, "c": int64(0)}}},
		{"records.pack_extra_fields", al.Inputs{"rows": []any{row}, "fields": []any{"a", "missing"}, "extras_field": "extra"}, []any{packed}},
		{"records.unpack_extra_fields", al.Inputs{"rows": []any{packed}, "extras_field": "extra"}, []any{row}},
		{"records.enumerate_row_windows", al.Inputs{"rows": []any{a, b, d}, "width": int64(2), "stride": int64(1)}, []any{al.Inputs{"first": int64(0), "end": int64(2), "rows": []any{a, b}}, al.Inputs{"first": int64(1), "end": int64(3), "rows": []any{b, d}}}},
		{"records.encode_compound_keys", al.Inputs{"rows": []any{keyRow}, "fields": fields, "kinds": kinds}, []any{key}},
		{"records.decode_compound_keys", al.Inputs{"keys": []any{key}, "fields": fields, "kinds": kinds}, []any{keyRow}},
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
func TestDataTransformWave8Refusals(t *testing.T) {
	bad := []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{renameFieldsSimultaneous, al.Inputs{"rows": []any{al.Inputs{"a": nil, "b": nil}}, "mappings": []any{al.Inputs{"from": "a", "to": "b"}}}},
		{packExtraFields, al.Inputs{"rows": []any{al.Inputs{"extra": nil}}, "fields": []any{}, "extras_field": "extra"}},
		{unpackExtraFields, al.Inputs{"rows": []any{al.Inputs{"x": nil, "extra": al.Inputs{"x": nil}}}, "extras_field": "extra"}},
		{enumerateRowWindows, al.Inputs{"rows": []any{}, "width": int64(0), "stride": int64(1)}},
		{encodeCompoundKeys, al.Inputs{"rows": []any{al.Inputs{"x": true}}, "fields": []any{"x"}, "kinds": []any{"int64"}}},
		{encodeCompoundKeys, al.Inputs{"rows": []any{al.Inputs{}}, "fields": []any{"x"}, "kinds": []any{"null"}}},
		{decodeCompoundKeys, al.Inputs{"keys": []any{"[1e0]"}, "fields": []any{"x"}, "kinds": []any{"int64"}}},
		{decodeCompoundKeys, al.Inputs{"keys": []any{"[ 1]"}, "fields": []any{"x"}, "kinds": []any{"int64"}}},
		{decodeCompoundKeys, al.Inputs{"keys": []any{"[null]"}, "fields": []any{"x"}, "kinds": []any{"bool"}}},
		{decodeCompoundKeys, al.Inputs{"keys": []any{"[\"\\ud800\"]"}, "fields": []any{"x"}, "kinds": []any{"string"}}},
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

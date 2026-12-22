package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestTypedCSVExport(t *testing.T) {
	var r al.Registry
	if e := registerCSVSchema(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	ctx := context.Background()
	invoke := func(name string, in al.Inputs) (any, error) {
		return c.Invoke(ctx, "csv."+name+"@1.0.0", in, al.Limits{})
	}
	for _, tc := range []struct {
		rows, columns []any
		schema        al.Inputs
		want          string
	}{
		{[]any{al.Inputs{"a": ""}, al.Inputs{"a": "again"}}, []any{"a"}, al.Inputs{"a": "string"}, "\"a\"\n\"\"\n\"again\"\n"},
		{[]any{al.Inputs{"n": int64(math.MinInt64), "label": "Киров, \"ряд\"\nдва", "ready": true}},
			[]any{"n", "label", "ready"}, al.Inputs{"n": "int64", "label": "string", "ready": "bool"},
			"\"n\",\"label\",\"ready\"\n\"-9223372036854775808\",\"Киров, \"\"ряд\"\"\nдва\",\"true\"\n"},
		{[]any{}, []any{"a"}, al.Inputs{"a": "bool"}, "\"a\"\n"},
	} {
		csv, e := invoke("export_typed", al.Inputs{"rows": tc.rows, "columns": tc.columns, "schema": tc.schema})
		if e != nil || csv != tc.want {
			t.Fatalf("got %q, want %q (%v)", csv, tc.want, e)
		}
		v, e := invoke("decode_typed", al.Inputs{"text": csv, "schema": tc.schema})
		if e != nil || !reflect.DeepEqual(v, tc.rows) {
			t.Fatalf("roundtrip: %#v vs %#v: %v", v, tc.rows, e)
		}
	}
	for _, tc := range []struct {
		row  al.Inputs
		code al.Code
	}{
		{al.Inputs{"a": true}, al.Invalid},
		{al.Inputs{"a": "read\r\nline"}, al.Invalid},
		{al.Inputs{"a": "safe", "extra": "do not drop"}, al.Invalid},
		{al.Inputs{"a": "\u00a0\ufeff=example"}, al.Denied},
		{al.Inputs{"a": strings.Repeat("a", csvSchemaCellBytes+1)}, al.Limit},
	} {
		v, e := invoke("export_typed", al.Inputs{"rows": []any{tc.row}, "columns": []any{"a"}, "schema": al.Inputs{"a": "string"}})
		if v != nil || !al.Is(e, tc.code) {
			t.Fatalf("want %v, got %v", tc.code, e)
		}
	}
}

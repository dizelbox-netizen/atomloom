package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCSVSchemaAtoms(t *testing.T) {
	var r al.Registry
	if e := registerCSVSchema(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	const csvText = "item,units,active\r\n\"多行, label\r\n continued\",9223372036854775807,true\r\n\r\n,-9223372036854775808,false\r\n"
	columns := []any{"item", "units", "active"}
	typed := al.Inputs{"item": "string", "units": "int64", "active": "bool"}
	inspect := func(s string) al.Inputs { return al.Inputs{"text": s} }
	require := func(s string, columns []any) al.Inputs { return al.Inputs{"text": s, "columns": columns} }
	decode := func(s string, schema al.Inputs) al.Inputs { return al.Inputs{"text": s, "schema": schema} }
	for _, tc := range []struct {
		op   string
		in   al.Inputs
		want any
		code al.Code
	}{
		{"inspect", inspect(csvText), al.Inputs{"columns": columns, "rows": int64(2)}, ""},
		{"inspect", inspect(" item,units\n"), al.Inputs{"columns": []any{" item", "units"}, "rows": int64(0)}, ""},
		{"inspect", inspect("a,a\n"), nil, al.Invalid},
		{"inspect", inspect("a,b\na\n"), nil, al.Invalid},
		{"inspect", inspect("a\n\"malformed"), nil, al.Invalid},
		{"inspect", inspect(strings.Repeat("a", csvSchemaInputBytes+1)), nil, al.Limit},
		{"inspect", inspect("a\n" + strings.Repeat("x\n", csvSchemaRows+1)), nil, al.Limit},
		{"inspect", inspect("a\n" + strings.Repeat("x", csvSchemaCellBytes+1)), nil, al.Limit},
		{"require_header", require(csvText, columns), csvText, ""},
		{"require_header", require(csvText, []any{"units", "item", "active"}), nil, al.Invalid},
		{"require_header", require("item,units,active\n\"malformed", columns), nil, al.Invalid},
		{"decode_typed", decode(csvText, typed), []any{al.Inputs{"item": "多行, label\n continued", "units": int64(math.MaxInt64), "active": true}, al.Inputs{"item": "", "units": int64(math.MinInt64), "active": false}}, ""},
		{"decode_typed", decode("n\n", al.Inputs{"n": "int64"}), []any{}, ""},
		{"decode_typed", decode("n\n1", al.Inputs{"n": "float64"}), nil, al.Invalid},
		{"decode_typed", decode("n\n01", al.Inputs{"n": "int64"}), nil, al.Invalid},
		{"decode_typed", decode("n\n+1", al.Inputs{"n": "int64"}), nil, al.Invalid},
		{"decode_typed", decode("n\n-0", al.Inputs{"n": "int64"}), nil, al.Invalid},
		{"decode_typed", decode("n\n9223372036854775808", al.Inputs{"n": "int64"}), nil, al.Invalid},
		{"decode_typed", decode("n\nTrue", al.Inputs{"n": "bool"}), nil, al.Invalid},
		{"decode_typed", decode(csvText, al.Inputs{"item": "string", "units": "int64", "unseen": "bool"}), nil, al.Invalid},
		{"decode_typed", decode(strings.Repeat("k", 128)+"\n"+strings.Repeat("x\n", 10000), al.Inputs{strings.Repeat("k", 128): "string"}), nil, al.Limit},
	} {
		got, e := c.Invoke(context.Background(), "csv."+tc.op+"@1.0.0", tc.in, al.Limits{Bytes: 4 << 20})
		if tc.code != "" {
			if !al.Is(e, tc.code) || got != nil {
				t.Fatalf("%s: want %s; got %T %v", tc.op, tc.code, got, e)
			}
		} else if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s: want %v; got %v (%v)", tc.op, tc.want, got, e)
		}
	}
}

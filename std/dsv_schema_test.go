package std

import (
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestDelimitedTypedRoundTrip(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	run := func(op string, in al.Inputs) (any, error) {
		t.Helper()
		return c.Invoke(t.Context(), op+"@1.0.0", in, al.Limits{})
	}
	schema := al.Inputs{"id": "int64", "note": "string", "ok": "bool"}
	values := []any{
		al.Inputs{"id": int64(math.MaxInt64), "note": "строка\tотчёта\n«да»; \"ключ\"", "ok": true},
		al.Inputs{"id": int64(math.MinInt64), "note": "", "ok": false},
	}
	header := []any{"id", "note", "ok"}
	for _, d := range []struct{ name, separator string }{{"tab", "\t"}, {"semicolon", ";"}, {"comma", ","}} {
		encoded, err := run("dsv.export_typed", al.Inputs{"schema": schema, "rows": values, "columns": header, "delimiter": d.name})
		if err != nil || encoded.(string)[:11] != "\"id\""+d.separator+"\"note\"" {
			t.Fatalf("%s: %v %v", d.name, encoded, err)
		}
		args := al.Inputs{"schema": schema, "text": encoded, "delimiter": d.name}
		decoded, err := run("dsv.decode_typed", args)
		if err != nil || !reflect.DeepEqual(decoded, values) {
			t.Fatalf("%s: %v %v", d.name, decoded, err)
		}
		args["delimiter"] = "|"
		if _, err := run("dsv.decode_typed", args); !al.Is(err, al.Invalid) {
			t.Fatal(err)
		}
	}
	for _, text := range []string{"id;note;ok\n01;row;true", "id;id;ok\n1;row;true", "id;note;ok\n1;row;TRUE", "id;note;ok\n1;row"} {
		if _, err := run("dsv.decode_typed", al.Inputs{"schema": schema, "text": text, "delimiter": "semicolon"}); !al.Is(err, al.Invalid) {
			t.Fatal(text, err)
		}
	}
	risky := []any{al.Inputs{"id": int64(1), "note": "=1+1", "ok": true}}
	if _, err := run("dsv.export_typed", al.Inputs{"schema": schema, "rows": risky, "columns": header, "delimiter": "tab"}); !al.Is(err, al.Denied) {
		t.Fatal(err)
	}
}

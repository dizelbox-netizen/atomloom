package std

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestDSVDelimiterAudit(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(i al.Inputs) (any, error) {
		return c.Invoke(context.Background(), "dsv.audit_delimiters@1.0.0", i, al.Limits{})
	}
	read := func(name string) al.Inputs {
		b, e := os.ReadFile("../examples/dsv-delimiter-audit/" + name)
		if e != nil {
			t.Fatal(e)
		}
		x, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return x.(al.Inputs)
	}
	got, e := call(read("input.json"))
	if e != nil || !reflect.DeepEqual(got, read("expected.json")["audit"]) {
		t.Fatal(got, e)
	}
	cand := func(del string, rows any, ok bool, reason string) al.Inputs {
		return al.Inputs{"delimiter": del, "rows": rows, "valid": ok, "reason": reason}
	}
	single := func(s string) al.Inputs {
		return al.Inputs{"text": s, "columns": []any{"Город"}, "schema": al.Inputs{"Город": "string"}, "candidates": []any{"comma", "tab", "semicolon"}}
	}
	got, e = call(single("Город\n\"Киров\"\n\nИскра\n"))
	if e != nil || !reflect.DeepEqual(got, al.Inputs{"status": "ambiguous", "candidates": []any{cand("comma", int64(2), true, "ok"), cand("tab", int64(2), true, "ok"), cand("semicolon", int64(2), true, "ok")}}) {
		t.Fatal(got, e)
	}
	for _, tc := range []struct {
		text, reason string
		valid        bool
		rows         any
	}{
		{"Город;Цена\n", "ok", true, int64(0)},
		{"Цена;Город\n1;Киров", "header", false, nil},
		{"Город;Цена\nКиров;3\nИскра;", "cell_type", false, nil},
		{"Город;Цена\nКиров;3\nИскра;05", "cell_type", false, nil},
		{"Город;Цена\nКиров;3\nИскра;9223372036854775808", "cell_type", false, nil},
		{"Город;Цена\nКиров;3\nИскра", "syntax", false, nil},
		{"Город;Цена\nКиров;3\n\"Искра;5", "syntax", false, nil},
		{"Город;Цена\n" + strings.Repeat("x", csvSchemaCellBytes+1) + ";1", "limit", false, nil},
	} {
		i := al.Inputs{"text": tc.text, "columns": []any{"Город", "Цена"}, "schema": al.Inputs{"Город": "string", "Цена": "int64"}, "candidates": []any{"semicolon"}}
		wanted := "none"
		if tc.valid {
			wanted = "unique"
		}
		got, e := call(i)
		if e != nil || !reflect.DeepEqual(got, al.Inputs{"status": wanted, "candidates": []any{cand("semicolon", tc.rows, tc.valid, tc.reason)}}) {
			t.Fatal(tc.reason, got, e)
		}
	}
	for _, tc := range []struct {
		field string
		value any
		code  al.Code
	}{
		{"columns", []any{"Город", "Город"}, al.Invalid},
		{"schema", al.Inputs{"Город": "number"}, al.Invalid},
		{"schema", al.Inputs{"other": "string"}, al.Invalid},
		{"candidates", []any{"comma", "comma"}, al.Invalid},
		{"candidates", []any{"COMMA"}, al.Invalid},
		{"candidates", []any{}, al.Invalid},
		{"text", strings.Repeat("x", csvSchemaInputBytes+1), al.Limit},
	} {
		in := single("Город\n")
		in[tc.field] = tc.value
		if got, e := call(in); got != nil || !al.Is(e, tc.code) {
			t.Fatal(tc.field, got, e)
		}
	}
}

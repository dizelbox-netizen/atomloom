package std

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestXLSXTypedReport(t *testing.T) {
	r := new(al.Registry)
	if err := registerXLSXText(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	schema := func(name, kind string) al.Inputs { return al.Inputs{"name": name, "kind": kind} }
	columns := []any{schema("code", "string"), schema("qty", "int64"), schema("ok", "bool"), schema("note", "string")}
	rows := []any{
		al.Inputs{"code": "0007", "qty": int64(0), "ok": false, "note": ""},
		al.Inputs{"code": "=1+2", "qty": xlsxTypedMaxInteger, "ok": true, "note": " Ю\n& "},
		al.Inputs{"code": "0008", "qty": -xlsxTypedMaxInteger, "ok": nil, "note": nil},
		al.Inputs{"code": nil, "qty": nil, "ok": nil, "note": nil},
	}
	call := func(cols, rows []any) (any, error) {
		return c.Invoke(context.Background(), "worksheet.encode_xlsx_typed@1.0.0",
			al.Inputs{"sheet": "Сверка", "columns": cols, "rows": rows}, al.Limits{})
	}
	value, err := call(columns, rows)
	if err != nil {
		t.Fatal(err)
	}
	repeat, err := call(columns, rows)
	if err != nil || value != repeat {
		t.Fatal("unstable archive")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(value.(string))
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(archive.File) != 5 {
		t.Fatalf("invalid fixed ZIP: %v", err)
	}
	f, err := archive.Open("xl/worksheets/sheet1.xml")
	if err != nil {
		t.Fatal(err)
	}
	node, err := io.ReadAll(f)
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{
		`r="A2" t="inlineStr"><is><t xml:space="preserve">0007</t>`,
		`r="B2" t="n"><v>0</v>`, `r="C2" t="b"><v>0</v>`,
		`r="D2" t="inlineStr"><is><t xml:space="preserve"></t>`,
		`r="A3" t="inlineStr"><is><t xml:space="preserve">=1+2</t>`,
		`r="B3" t="n"><v>999999999999999</v>`, `r="B4" t="n"><v>-999999999999999</v>`,
		`r="C3" t="b"><v>1</v>`, ` Ю&#xA;&amp; `, `<row r="5"></row>`,
	} {
		if !bytes.Contains(node, []byte(token)) {
			t.Errorf("missing expected XML token: %s", token)
		}
	}
	for _, absent := range []string{`r="C4"`, `r="D4"`, `<f>`, `<hyperlink`, `<drawing`} {
		if bytes.Contains(node, []byte(absent)) {
			t.Errorf("unexpected XML token: %s", absent)
		}
	}
	for _, item := range []struct {
		cols, rows []any
		code       al.Code
	}{
		{[]any{schema("code", "null")}, []any{}, al.Invalid},
		{[]any{al.Inputs{"name": "code", "kind": "string", "extra": false}}, []any{}, al.Invalid},
		{[]any{schema("code", "string"), schema("code", "int64")}, []any{}, al.Invalid},
		{columns, append(append([]any{}, rows...), al.Inputs{"code": "x", "qty": int64(1), "ok": true, "extra": nil}), al.Invalid},
		{columns, []any{al.Inputs{"code": "x", "qty": true, "ok": false, "note": ""}}, al.Invalid},
		{columns, []any{al.Inputs{"code": "x", "qty": int64(1), "ok": int64(0), "note": ""}}, al.Invalid},
		{columns, []any{al.Inputs{"code": "x", "qty": xlsxTypedMaxInteger + 1, "ok": false, "note": ""}}, al.Invalid},
		{columns, []any{al.Inputs{"code": "x", "qty": -xlsxTypedMaxInteger - 1, "ok": false, "note": ""}}, al.Invalid},
		{columns, []any{al.Inputs{"code": "x", "qty": int64(0), "ok": false, "note": "_X0041_"}}, al.Invalid},
		{columns, []any{al.Inputs{"code": "x", "qty": int64(0), "ok": false, "note": strings.Repeat("x", xlsxTextMaxCellBytes+1)}}, al.Limit},
	} {
		if v, e := call(item.cols, item.rows); v != nil || !al.Is(e, item.code) {
			t.Fatalf("expected no archive and %s, got present=%t %v", item.code, v != nil, e)
		}
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if v, e := encodeXLSXTyped(cancelled, al.Inputs{"sheet": "x", "columns": columns, "rows": rows}); v != nil || !al.Is(e, al.Canceled) {
		t.Fatalf("expected no archive on cancellation, got present=%t %v", v != nil, e)
	}

	// Both profiles retain byte-identical packaging for their common text subset.
	allText := []any{al.Inputs{"value": "=1+2"}, al.Inputs{"value": ""}, al.Inputs{"value": nil}}
	typed, err := call([]any{schema("value", "string")}, allText)
	if err != nil {
		t.Fatal(err)
	}
	old, err := c.Invoke(context.Background(), "worksheet.encode_xlsx_text@1.0.0",
		al.Inputs{"sheet": "Сверка", "columns": []any{"value"}, "rows": allText}, al.Limits{})
	if err != nil || old != typed {
		t.Fatalf("text-only byte parity failed: %v", err)
	}
}

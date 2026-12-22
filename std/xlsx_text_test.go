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

func TestXLSXTextReport(t *testing.T) {
	r := new(al.Registry)
	if e := registerXLSXText(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(sheet string, cols, rows []any) (any, error) {
		if rows == nil {
			rows = []any{}
		}
		return c.Invoke(context.Background(), "worksheet.encode_xlsx_text@1.0.0",
			al.Inputs{"sheet": sheet, "columns": cols, "rows": rows}, al.Limits{})
	}
	heads := []any{"code", "note", "blank"}
	rows := []any{al.Inputs{"code": "0009007199254740993", "note": "=1+2", "blank": ""}, al.Inputs{"code": "x", "note": " & <\t\n ", "blank": nil}}
	v, e := call("Сверка", heads, rows)
	if e != nil {
		t.Fatal(e)
	}
	again, e := call("Сверка", heads, rows)
	if e != nil || v != again {
		t.Fatal("nondeterministic archive")
	}
	raw, e := base64.StdEncoding.DecodeString(v.(string))
	if e != nil {
		t.Fatal(e)
	}
	archive, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if e != nil || len(archive.File) != 5 {
		t.Fatalf("fixture zip %v", e)
	}
	f, e := archive.Open("xl/worksheets/sheet1.xml")
	if e != nil {
		t.Fatal(e)
	}
	xml, e := io.ReadAll(f)
	f.Close()
	if e != nil {
		t.Fatal(e)
	}
	for _, token := range []string{`<c r="A2" t="inlineStr"><is><t xml:space="preserve">0009007199254740993</t>`, `>=1+2</t>`, `<c r="C2" t="inlineStr"><is><t xml:space="preserve"></t>`, `&amp; &lt;&#x9;&#xA; `} {
		if !bytes.Contains(xml, []byte(token)) {
			t.Fatalf("missing %s in %s", token, xml)
		}
	}
	for _, token := range []string{`r="C3"`, `<f>`, `hyperlink`} {
		if bytes.Contains(xml, []byte(token)) {
			t.Fatalf("unexpected %s", token)
		}
	}
	refuse := func(code al.Code, s string, cols, rows []any) {
		t.Helper()
		if v, e := call(s, cols, rows); v != nil || !al.Is(e, code) {
			t.Fatalf("expected %s, got present=%t/%v", code, v != nil, e)
		}
	}
	for _, bad := range []string{"", "Bad/Name", "'Bad", "Bad'", "_x000a_", strings.Repeat("😀", 16), "Tab\tName", "History", "history", "HISTORY", "HiStOrY"} {
		refuse(al.Invalid, bad, heads, rows)
	}
	if _, e := call(strings.Repeat("😀", 15)+"a", heads, nil); e != nil {
		t.Fatalf("31 UTF16 units rejected: %v", e)
	}
	refuse(al.Invalid, "Sheet", []any{"same", "same"}, nil)
	refuse(al.Invalid, "Sheet", heads, []any{al.Inputs{"code": "x", "note": "x", "extra": nil}})
	refuse(al.Invalid, "Sheet", heads, []any{al.Inputs{"code": "x", "note": "x"}})
	for _, value := range []any{int64(1), true, "_x0041_", "_X005f_", "bad\x00", "bad\r", "bad\ufffe"} {
		refuse(al.Invalid, "Sheet", heads, []any{al.Inputs{"code": "x", "note": value, "blank": nil}})
	}
	refuse(al.Limit, "Sheet", heads, []any{al.Inputs{"code": "x", "note": strings.Repeat("a", 32769), "blank": nil}})
	byteCap := strings.Repeat("a", 32767)
	runeBytesCap := strings.Repeat("é", 16383) + "a"
	lineCap := strings.Repeat("a\n", 253)
	for _, exact := range []string{byteCap, runeBytesCap, lineCap} {
		if value, e := call("Sheet", []any{exact}, []any{al.Inputs{exact: exact}}); e != nil || value == nil {
			t.Fatalf("exact cell boundary rejected: %v", e)
		}
	}
	for _, tooLong := range []string{byteCap + "x", runeBytesCap + "x", lineCap + "\n"} {
		refuse(al.Limit, "Sheet", []any{tooLong}, nil)
		refuse(al.Limit, "Sheet", []any{"body"}, []any{al.Inputs{"body": tooLong}})
	}

	escaped := []any{}
	for i := 0; i < 8; i++ {
		escaped = append(escaped, al.Inputs{"id": strings.Repeat("&", 30<<10)})
	}
	refuse(al.Limit, "Sheet", []any{"id"}, escaped)
}

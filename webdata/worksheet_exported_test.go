package webdata

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestWorksheetExportedCellsAndStrings(t *testing.T) {
	var r al.Registry
	if e := registerWorksheetExported(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op string, i al.Inputs) (any, error) {
		return c.Invoke(context.Background(), "worksheet."+op+"@1.0.0", i, al.Limits{})
	}
	const decl = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`
	const ssHead = `<sst xmlns="` + worksheetNS + `" count="5" uniqueCount="3">`
	s1 := `<si><t xml:space="preserve">0009007199254740993</t></si>`
	s2 := `<si><t> Дом &amp; 🚦&#13; </t></si>`
	s3 := `<si><t/></si>`
	ss := decl + ssHead + s1 + s2 + s3 + `</sst>`
	table, e := call("decode_shared_strings", al.Inputs{"text": ss})
	if e != nil || !reflect.DeepEqual(table, []any{"0009007199254740993", " Дом & 🚦\r ", ""}) {
		t.Fatal(table, e)
	}
	const begin = `<worksheet xmlns="` + worksheetNS + `"><dimension ref="A1:G2"/><sheetData><row r="2" customFormat="false" ht="12.8">`
	const end = `</row></sheetData><headerFooter differentFirst="false"><oddHeader>&amp;C &amp;P</oddHeader></headerFooter></worksheet>`
	cells := `<c r="A2" s="0" t="s"><v>0</v></c><c r="B2" t="s"><v>1</v></c><c r="C2" t="n"><v>0</v></c><c r="D2" t="s"><v>2</v></c><c r="F2" t="b"><v>0</v></c><c r="G2"><v>-9223372036854775808</v></c>`
	out, e := call("decode_exported_cells", al.Inputs{"text": decl + begin + cells + end, "shared_strings": table})
	row := func(col int64, addr, kind string, value any) al.Inputs {
		return al.Inputs{"row": int64(2), "column": col, "address": addr, "kind": kind, "value": value}
	}
	want := []any{row(1, "A2", "string", "0009007199254740993"), row(2, "B2", "string", " Дом & 🚦\r "), row(3, "C2", "int64", int64(0)), row(4, "D2", "string", ""), row(6, "F2", "bool", false), row(7, "G2", "int64", int64(math.MinInt64))}
	if e != nil || !reflect.DeepEqual(out, want) {
		t.Fatal(out, e, want)
	}
	for _, bad := range []string{
		strings.Replace(ss, `uniqueCount="3"`, `uniqueCount="4"`, 1),
		strings.Replace(ss, `count="5"`, `count="2"`, 1),
		strings.Replace(ss, s1, `<si><r><t>rich</t></r></si>`, 1),
		strings.Replace(ss, s1, `<si><t xml:space="default">test</t></si>`, 1),
		strings.Replace(ss, "<si>", "<?unsafe a?><si>", 1),
		`<!DOCTYPE sst>` + ssHead + s1 + s2 + s3 + `</sst>`,
	} {
		if v, e := call("decode_shared_strings", al.Inputs{"text": bad}); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	for _, bad := range []string{
		strings.Replace(cells, `s="0"`, `s="1"`, 1), strings.Replace(cells, `<v>0</v>`, `<v>3</v>`, 1),
		strings.Replace(cells, `<v>0</v>`, `<v>00</v>`, 1), strings.Replace(cells, `<v>0</v>`, `<f>1</f><v>0</v>`, 1),
		strings.Replace(cells, `t="n"`, `t="d"`, 1), strings.Replace(cells, `<v>-9223372036854775808</v>`, `<v>1.5</v>`, 1),
	} {
		if v, e := call("decode_exported_cells", al.Inputs{"text": begin + bad + end, "shared_strings": table}); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	for _, bad := range []al.Inputs{
		{"text": begin + cells + end, "shared_strings": []any{}},
		{"text": begin + cells + end, "shared_strings": []any{int64(1)}},
		{"text": strings.Replace(begin, "<sheetData>", "<hyperlinks/><sheetData>", 1) + cells + end, "shared_strings": table},
		{"text": strings.Replace(begin, `customFormat="false"`, `customFormat="true"`, 1) + cells + end, "shared_strings": table},
	} {
		if v, e := call("decode_exported_cells", bad); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	if v, e := call("decode_exported_cells", al.Inputs{"text": begin + cells + end, "shared_strings": []any{strings.Repeat("x", worksheetCellBytes+1)}}); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
}

func TestWorksheetExportedInertPagination(t *testing.T) {
	var r al.Registry
	if e := registerWorksheetExported(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	check := func(attrs string) (any, error) {
		src := `<worksheet xmlns="` + worksheetNS + `"><sheetData><row r="1"><c r="A1" t="n"><v>5</v></c></row></sheetData><pageSetup ` + attrs + `/></worksheet>`
		return c.Invoke(context.Background(), "worksheet.decode_exported_cells@1.0.0",
			al.Inputs{"text": src, "shared_strings": []any{}}, al.Limits{})
	}
	want := []any{al.Inputs{"row": int64(1), "column": int64(1), "address": "A1", "kind": "int64", "value": int64(5)}}
	for _, attrs := range []string{
		`orientation="portrait"`, `firstPageNumber="1" useFirstPageNumber="true"`,
		`useFirstPageNumber="false" firstPageNumber="65535"`,
	} {
		if got, e := check(attrs); e != nil || !reflect.DeepEqual(got, want) {
			t.Fatal(got, e)
		}
	}
	for _, attrs := range []string{
		`firstPageNumber="1"`, `useFirstPageNumber="true"`, `firstPageNumber="" useFirstPageNumber="true"`,
		`firstPageNumber="0" useFirstPageNumber="true"`, `firstPageNumber="-2" useFirstPageNumber="true"`,
		`firstPageNumber="01" useFirstPageNumber="true"`, `firstPageNumber="65536" useFirstPageNumber="true"`,
		`firstPageNumber="18446744073709551616" useFirstPageNumber="true"`,
		`firstPageNumber="1" useFirstPageNumber="1"`, `firstPageNumber="1" useFirstPageNumber="TRUE"`,
		`firstPageNumber="1" useFirstPageNumber="true" unknown="ignored-never"`,
	} {
		if got, e := check(attrs); got != nil || !al.Is(e, al.Invalid) {
			t.Fatal(attrs, got, e)
		}
	}
}

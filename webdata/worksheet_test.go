package webdata

import (
	"context"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

const worksheetStart = `<worksheet xmlns="` + worksheetNS + `"><sheetData>`
const worksheetEnd = `</sheetData></worksheet>`

func TestWorksheetDecodeSparse(t *testing.T) {
	var registry al.Registry
	if e := registerWorksheet(&registry); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: registry.Snapshot()}
	call := func(doc string) (any, error) {
		return c.Invoke(context.Background(), "worksheet.decode_sparse@1.0.0", al.Inputs{"text": doc}, al.Limits{})
	}
	observe := func(r, c int64, id, kind string, value any) al.Inputs {
		return al.Inputs{"row": r, "column": c, "address": id, "kind": kind, "value": value}
	}
	doc := worksheetStart + `<row r="2"><c r="A2"><v>-9223372036854775808</v></c><c r="C2" t="inlineStr"><is><t xml:space="preserve"> Киров 🚦 &amp;` + "\r\n" + `&#13; literal </t></is></c><c r="AA2" t="b"><v>0</v></c></row><row r="9"><c r="B9" t="inlineStr"><is><t/></is></c></row><row r="1048576"><c r="XFD1048576" t="n"><v>9223372036854775807</v></c></row>` + worksheetEnd
	want := []any{
		observe(2, 1, "A2", "int64", int64(math.MinInt64)),
		observe(2, 3, "C2", "string", " Киров 🚦 &\n\r literal "),
		observe(2, 27, "AA2", "bool", false),
		observe(9, 2, "B9", "string", ""),
		observe(1048576, 16384, "XFD1048576", "int64", int64(math.MaxInt64)),
	}
	got, e := call(doc)
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, e, want)
	}
	prefixed := `<m:worksheet xmlns:m="` + worksheetNS + `"><m:sheetData><m:row r="1"><m:c r="B1" t="b"><m:v>1</m:v></m:c></m:row></m:sheetData></m:worksheet>`
	if got, e := call(prefixed); e != nil || !reflect.DeepEqual(got, []any{observe(1, 2, "B1", "bool", true)}) {
		t.Fatal(got, e)
	}
	cell := `<c r="A2"><v>1</v></c>`
	row := func(s string) string { return `<row r="2">` + s + `</row>` }
	for _, bad := range []string{
		`<worksheet><sheetData/></worksheet>`,
		worksheetStart + row(`<c xmlns="" r="A2"><v>1</v></c>`) + worksheetEnd,
		worksheetStart + row(`<c r="A2" r="B2"><v>1</v></c>`) + worksheetEnd,
		worksheetStart + row(`<c r="A2" s="0"><v>1</v></c>`) + worksheetEnd,
		worksheetStart + row(`<c r="A2"><f>1</f><v>1</v></c>`) + worksheetEnd,
		worksheetStart + row(`<c r="A2" t="s"><v>1</v></c>`) + worksheetEnd,
		worksheetStart + row(`<c r="A2" t="inlineStr"><is><t xml:space="default">x</t></is></c>`) + worksheetEnd,
		worksheetStart + row(`<c r="A2" t="inlineStr"><is><r><t>x</t></r></is></c>`) + worksheetEnd,
		worksheetStart + row(`<c r="A2" t="b"><v>true</v></c>`) + worksheetEnd,
		worksheetStart + row(`<c r="A2"><v>+1</v></c>`) + worksheetEnd,
		worksheetStart + row(`<c r="A2"><v>1.2</v></c>`) + worksheetEnd,
		worksheetStart + row(`<c r="A2"><v>9223372036854775808</v></c>`) + worksheetEnd,
		worksheetStart + row(`<c r="XFE2"><v>1</v></c>`) + worksheetEnd,
		worksheetStart + row(`<c r="A02"><v>1</v></c>`) + worksheetEnd,
		worksheetStart + row(`<c r="a2"><v>1</v></c>`) + worksheetEnd,
		worksheetStart + row(`<c r="A3"><v>1</v></c>`) + worksheetEnd,
		worksheetStart + row(cell+cell) + worksheetEnd,
		worksheetStart + row(`<c r="B2"><v>0</v></c>`+cell) + worksheetEnd,
		worksheetStart + row(cell) + row(cell) + worksheetEnd,
		worksheetStart + row(" "+cell) + worksheetEnd,
		worksheetStart + row(`<c r="A2" xmlns:x="urn:fixture" x:id="r"><v>1</v></c>`) + worksheetEnd,
		`<?xml version="1.0"?>` + doc,
		`<!DOCTYPE worksheet>` + doc,
		`<!--comment-->` + doc,
	} {
		if v, e := call(bad); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(bad, v, e)
		}
	}
	var many strings.Builder
	for j := 1; j <= worksheetRowNodes+1; j++ {
		many.WriteString(`<row r="` + strconv.Itoa(j) + `"/>`)
	}
	for _, bad := range []string{
		worksheetStart + many.String() + worksheetEnd,
		worksheetStart + row(`<c r="A2" t="inlineStr"><is><t>`+strings.Repeat("x", worksheetCellBytes+1)+`</t></is></c>`) + worksheetEnd,
		strings.Repeat("a", worksheetBytes+1),
	} {
		if v, e := call(bad); v != nil || !al.Is(e, al.Limit) {
			t.Fatal(v, e)
		}
	}
}

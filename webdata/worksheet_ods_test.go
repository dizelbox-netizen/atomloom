package webdata

import (
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func odsTestDocument(contents string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>` +
		`<o:document-content xmlns:o="` + odsOffice + `" xmlns:t="` + odsTable + `" xmlns:p="` + odsText + `" xmlns:c="` + odsCalc +
		`" xmlns:x="http://www.w3.org/1999/xlink" o:version="1.3"><o:body><o:spreadsheet>` + contents +
		`</o:spreadsheet></o:body></o:document-content>`
}

func TestSavedODSCells(t *testing.T) {
	const name = "worksheet.decode_ods_cells@1.0.0"
	r := new(al.Registry)
	if err := registerWorksheetODS(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	spec, ok := c.Atoms.Lookup(name)
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 || spec.Output != al.Records ||
		!reflect.DeepEqual(spec.Inputs, al.Ports{"text": al.String, "sheet": al.String, "row_limit": al.Int, "column_limit": al.Int}) {
		t.Fatal("unexpected ODS contract")
	}
	table := func(rows string) string { return `<t:table t:name="Selected">` + rows + `</t:table>` }
	row := func(cells string) string { return `<t:table-row>` + cells + `</t:table-row>` }
	call := func(raw string, rows, cols int64) (any, error) {
		return c.Invoke(t.Context(), name, al.Inputs{"text": raw, "sheet": "Selected", "row_limit": rows, "column_limit": cols}, al.Limits{})
	}
	cell := func(r, c int64, a, k string, v any) al.Inputs {
		return al.Inputs{"row": r, "column": c, "address": a, "kind": k, "value": v}
	}
	source := odsTestDocument(`<t:table t:name="Other"><t:table-row><t:table-cell t:formula="unused"/></t:table-row></t:table>` +
		table(row(`<t:table-cell t:number-columns-repeated="2"/><t:table-cell o:value-type="string" c:value-type="string"><p:p>00042 &amp; x</p:p></t:table-cell>`)+
			`<t:table-row t:number-rows-repeated="2"><t:table-cell t:number-columns-repeated="2" o:value-type="boolean" o:boolean-value="false"/>`+
			`<t:table-cell o:value-type="float" o:value="-9007199254740991"><p:p>display is not read as numeric</p:p></t:table-cell>`+
			`<t:table-cell o:value-type="string" o:string-value=""><p:p/></t:table-cell></t:table-row>`))
	got, err := call(source, 2, 4)
	want := []any{cell(1, 3, "C1", "string", "00042 & x"), cell(2, 1, "A2", "bool", false), cell(2, 2, "B2", "bool", false),
		cell(2, 3, "C2", "int64", int64(-9007199254740991)), cell(2, 4, "D2", "string", "")}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v %v; want %#v", got, err, want)
	}
	got, err = call(odsTestDocument(table(row(`<t:table-cell t:number-columns-repeated="127"/><t:table-cell o:value-type="float" o:value="9007199254740991"/>`))), 1, 128)
	if err != nil || !reflect.DeepEqual(got, []any{cell(1, 128, "DX1", "int64", int64(odsSafeInteger))}) {
		t.Fatalf("column 128: %#v %v", got, err)
	}

	refuse := func(raw string, code al.Code, rows, cols int64) {
		t.Helper()
		got, err := call(raw, rows, cols)
		if got != nil || !al.Is(err, code) || strings.Contains(err.Error(), "nondiagnostic-marker") {
			t.Fatalf("expected atomic %s, got %#v %v", code, got, err)
		}
	}
	for _, bad := range []string{
		`<t:table-cell t:formula="nondiagnostic-marker" o:value-type="float" o:value="2"/>`,
		`<t:table-cell t:number-rows-spanned="1" o:value-type="float" o:value="1"/>`,
		`<t:covered-table-cell/>`, `<t:table-cell o:value-type="boolean" o:value="0"/>`,
		`<t:table-cell o:value-type="boolean" o:boolean-value="1"/>`,
		`<t:table-cell o:value-type="float" c:value-type="boolean" o:value="1"/>`,
		`<t:table-cell o:value-type="float" o:value="9007199254740992"/>`,
		`<t:table-cell o:value-type="float" o:value="-9007199254740992"/>`,
		`<t:table-cell o:value-type="float" o:value="2.5"/>`, `<t:table-cell o:value-type="float" o:value="1E2"/>`,
		`<t:table-cell o:value-type="string"><p:p><p:a x:href="https://example.test/">ref</p:a></p:p></t:table-cell>`,
		`<t:table-cell o:value-type="date" o:date-value="2026-01-01"/>`,
		`<t:table-cell o:value-type="string" o:string-value="a"><p:p>b</p:p></t:table-cell>`,
		`<t:table-cell o:value-type="string" o:value-type="string" o:string-value="a"/>`,
		`<t:table-cell t:number-columns-repeated="0"/>`, `<t:table-cell t:number-columns-repeated="-1"/>`,
		`<t:table-cell xmlns:t="urn:example:shadow" o:value-type="float" o:value="1"/>`,
	} {
		refuse(odsTestDocument(table(row(bad))), al.Invalid, 4, 4)
	}
	refuse(odsTestDocument(table(row(`<t:table-cell t:number-columns-repeated="16385"/>`))), al.Limit, 4, 4)
	refuse(odsTestDocument(table(`<t:table-row t:number-rows-repeated="18446744073709551616"/>`)), al.Limit, 4, 4)
	refuse(odsTestDocument(table(row(`<t:table-cell/>`))+table(row(`<t:table-cell/>`))), al.Invalid, 4, 4)
	refuse(strings.Replace(source, "<o:document-content", `<!DOCTYPE x [<!ENTITY x "nondiagnostic-marker">]><o:document-content`, 1), al.Invalid, 4, 4)
	refuse(odsTestDocument(table(`<t:table-row t:number-rows-repeated="33"><t:table-cell t:number-columns-repeated="128" o:value-type="float" o:value="0"/></t:table-row>`)), al.Limit, 256, 128)
	refuse(odsTestDocument(table(`<t:table-row t:number-rows-repeated="128"><t:table-cell o:value-type="string" o:string-value="`+strings.Repeat("x", 4096)+`"/></t:table-row>`)), al.Limit, 256, 128)
	refuse(strings.Repeat(" ", odsMaxBytes+1), al.Limit, 4, 4)
	refuse(source, al.Invalid, 257, 4)
	refuse(source, al.Invalid, 4, 129)
	// Information outside the requested top-left window is not admitted or emitted.
	outside := odsTestDocument(table(row(`<t:table-cell/><t:table-cell t:formula="not-inspected"/>`)))
	if got, err := call(outside, 1, 1); err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("window: %#v %v", got, err)
	}
}

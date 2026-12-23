package std

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

// A deterministic cancellation point avoids a timing-dependent goroutine test.
type wordMLCancelAfter struct {
	context.Context
	remaining int
}

func (c *wordMLCancelAfter) Err() error {
	c.remaining--
	if c.remaining <= 0 {
		return context.Canceled
	}
	return nil
}

func TestWordMLDirectBodyTableCells(t *testing.T) {
	const name = "wordml.direct_body_table_cells@1.0.0"
	r := new(al.Registry)
	if err := registerWordML(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	spec, ok := c.Atoms.Lookup(name)
	if !ok || spec.Effect != al.Pure || spec.Output != al.Records || len(spec.Capabilities) != 0 || !reflect.DeepEqual(spec.Inputs, al.Ports{"text": al.String}) {
		t.Fatal("wrong WordML table descriptor")
	}
	call := func(text string) (any, error) {
		return c.Invoke(t.Context(), name, al.Inputs{"text": text}, al.Limits{})
	}
	wrap := func(body string) string {
		return `<w:document xmlns:w="` + wordMLNS + `"><w:body>` + body + `</w:body></w:document>`
	}
	cell := func(text string) string { return `<w:tc><w:p><w:r><w:t>` + text + `</w:t></w:r></w:p></w:tc>` }
	row := func(cells string) string { return "<w:tr>" + cells + "</w:tr>" }
	tbl := func(rows string) string { return "<w:tbl>" + rows + "</w:tbl>" }
	grid := `<w:tblGrid><w:gridCol w:w="1000"/><w:gridCol w:w="2000"/></w:tblGrid>`
	tc1 := `<w:tc><w:tcPr><w:tcW w:type="dxa" w:w="1000"/></w:tcPr><w:p><w:r><w:t>0007</w:t></w:r></w:p></w:tc>`
	tc2 := `<w:tc><w:p/></w:tc>`
	tc3 := `<w:tc><w:p><w:r><w:t xml:space="preserve"> А &amp; </w:t><w:tab/><w:t>B</w:t><w:br/><w:t>C</w:t><w:cr/></w:r></w:p><w:p/><w:p><w:r><w:t>tail</w:t></w:r></w:p></w:tc>`
	plain := `<w:p><w:r><w:t>Outside table</w:t></w:r></w:p>`
	sample := `<?xml version="1.0" encoding="UTF-8"?>` + wrap(plain+tbl(`<w:tblPr><w:tblW w:type="auto" w:w="0"/></w:tblPr>`+grid+row(tc1+tc2)+row(tc3+cell("last")))+plain+tbl(row(cell("second table")))+`<w:sectPr/>`)
	record := func(table, row, column int64, paras []any, text string) al.Inputs {
		return al.Inputs{"id": fmt.Sprintf("%d:%d:%d", table, row, column), "table": table, "row": row, "column": column, "paragraphs": paras, "text": text}
	}
	want := []any{
		record(0, 0, 0, []any{"0007"}, "0007"),
		record(0, 0, 1, []any{""}, ""),
		record(0, 1, 0, []any{" А & \tB\nC\n", "", "tail"}, " А & \tB\nC\n\n\ntail"),
		record(0, 1, 1, []any{"last"}, "last"),
		record(1, 0, 0, []any{"second table"}, "second table"),
	}
	if got, err := call(sample); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected table result %#v %v", got, err)
	}
	if got, err := call(wrap(plain)); err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("valid no-table document %#v %v", got, err)
	}
	// Prefix aliases, default namespace and valid explicit xml binding all
	// resolve to the same plain WordML grammar. Default undeclaration on
	// a prefixed element is valid; it does not alter the prefixed names.
	alias := `<document xmlns="` + wordMLNS + `" xmlns:v="` + wordMLNS + `" xmlns:xml="` + wordMLXMLURI + `"><body><v:tbl><v:tr><v:tc xmlns=""><v:p><v:r><v:t xml:space="preserve"> X </v:t></v:r></v:p></v:tc></v:tr></v:tbl></body></document>`
	if got, err := call(alias); err != nil || !reflect.DeepEqual(got, []any{record(0, 0, 0, []any{" X "}, " X ")}) {
		t.Fatalf("valid default/alias/xml namespace declarations refused: %#v %v", got, err)
	}
	// Old paragraph profile remains exactly fail-closed for tables.
	if got, err := c.Invoke(t.Context(), "wordml.direct_body_paragraphs@1.0.0", al.Inputs{"text": sample}, al.Limits{}); got != nil || !al.Is(err, al.Invalid) {
		t.Fatal("old paragraph profile accepted a table")
	}
	// Direct body paragraphs are deliberately not returned, but are still checked.
	invalid := func(raw string, code al.Code) {
		t.Helper()
		if got, err := call(raw); got != nil || !al.Is(err, code) {
			t.Fatalf("want %s, got %#v %v", code, got, err)
		}
	}
	for _, body := range []string{
		tbl(""), tbl(row("")), tbl(row("<w:tc/>")),
		tbl(row(cell("x")+cell("y")) + row(cell("z"))), tbl(grid + row(cell("x"))),
		tbl("<w:tblGrid/>" + row(cell("x"))), tbl(`<w:tblGrid><w:gridCol w:w="0"/></w:tblGrid>` + row(cell("x"))),
		tbl(`<w:tblGrid><w:gridCol w:w="01"/></w:tblGrid>` + row(cell("x"))),
		tbl(row(cell("x")) + grid), tbl(grid + grid + row(cell("x")+cell("y"))),
		tbl(row(`<w:tc><w:tcPr><w:gridSpan w:val="2"/></w:tcPr><w:p/></w:tc>`)),
		tbl(row(`<w:tc><w:tcPr><w:vMerge/></w:tcPr><w:p/></w:tc>`)),
		tbl(row(`<w:tc><w:tcPr><w:hMerge/></w:tcPr><w:p/></w:tc>`)),
		tbl(row(`<w:trPr><w:gridBefore w:val="1"/></w:trPr>` + cell("x"))),
		tbl(row(`<w:tc><w:p/>` + tbl(row(cell("nested"))) + `</w:tc>`)),
		tbl(row(`<w:tc><w:p/><w:tcPr/></w:tc>`)),
		tbl(row(`<w:tc><w:tcPr><w:tcW w:type="dxa" w:w="1" w:w="2"/></w:tcPr><w:p/></w:tc>`)),
		tbl(row(`<w:tc><w:tcPr><w:tcW w:type="pct" w:w="5000"/></w:tcPr><w:p/></w:tc>`)),
		tbl(`<w:tblPr><w:tblW w:type="auto" w:w="1"/></w:tblPr>` + row(cell("x"))),
		tbl(row(`<w:tc><w:p><w:ins><w:r><w:t>hidden</w:t></w:r></w:ins></w:p></w:tc>`)),
		tbl(row(`<w:tc><w:p><w:r><w:instrText>field</w:instrText></w:r></w:p></w:tc>`)),
		tbl(row(`<w:tc><w:p><w:r><w:drawing/></w:r></w:p></w:tc>`)),
		tbl(row(`<w:tc><w:p><w:r><w:t><t xmlns="urn:foreign">hidden</t></w:t></w:r></w:p></w:tc>`)),
		tbl(row(`<w:tc><w:p><w:r><w:br w:type="page"/></w:r></w:p></w:tc>`)),
		tbl(row(cell("x"))) + `<w:p><w:r><w:instrText>bad outside</w:instrText></w:r></w:p>`,
		`<w:sectPr/>` + tbl(row(cell("x"))),
		tbl(row(cell("x"))) + `<w:sectPr/><w:p/>`,
		tbl(row(`<w:tc>hidden<w:p/></w:tc>`)),
		tbl(row(`<w:tc><w:p><w:r><w:t>&unknown;</w:t></w:r></w:p></w:tc>`)),
		tbl(row(`<w:tc><w:p><w:r><w:t xml:space="preserve" xml:space="default">duplicate</w:t></w:r></w:p></w:tc>`)),
	} {
		invalid(wrap(body), al.Invalid)
	}
	for _, declaration := range []string{
		`xmlns:xml="urn:bad"`, `xmlns:xmlns="urn:bad"`, `xmlns:q=""`,
		`xmlns:q="` + wordMLXMLURI + `"`, `xmlns="` + wordMLXMLURI + `"`,
		`xmlns:q="` + wordMLXMLNSURI + `"`, `xmlns="` + wordMLXMLNSURI + `"`,
		`xmlns:q="xmlns"`, `xmlns="xmlns"`,
	} {
		raw := strings.Replace(wrap(tbl(row(cell("x")))), `<w:document `, `<w:document `+declaration+` `, 1)
		invalid(raw, al.Invalid)
		// The declaration check also applies after a valid first table.
		late := wrap(tbl(row(cell("x"))) + `<w:p ` + declaration + `/>`)
		invalid(late, al.Invalid)
	}
	// Actual foreign attributes disguised by a declaration-marker alias,
	// including declaration appearing after the attribute in the same tag.
	for _, body := range []string{
		tbl(row(`<w:tc xmlns:q="xmlns" q:forbidden="hidden"><w:p/></w:tc>`)),
		tbl(row(`<w:tc q:forbidden="hidden" xmlns:q="xmlns"><w:p/></w:tc>`)),
		tbl(row(`<w:tc xmlns:q="xml" q:forbidden="hidden"><w:p/></w:tc>`)),
		tbl(row(`<w:tc q:xmlns="hidden"><w:p/></w:tc>`)),
		tbl(row(`<w:tc xmlns:q="" q:xmlns="hidden"><w:p/></w:tc>`)),
	} {
		invalid(wrap(body), al.Invalid)
	}
	for _, raw := range []string{`<!DOCTYPE x>` + wrap(tbl(row(cell("x")))), wrap(tbl(row(cell("x")))) + wrap(""), wrap("<w:tbl><w:tr>"), wrap(plain) + "hidden"} {
		invalid(raw, al.Invalid)
	}
	for _, body := range []string{
		strings.Repeat(tbl(row(cell("x"))), wordMLTableLimit+1),
		tbl(row(strings.Repeat(cell("x"), wordMLTableColumns+1))),
		tbl(strings.Repeat(row(strings.Repeat("<w:tc><w:p/></w:tc>", 64)), 32)) + tbl(row(cell("extra"))),
		tbl(row(cell(strings.Repeat("x", wordMLTableCellBytes+1)))),
		tbl(row(`<w:tc><w:p><w:r><w:t>` + strings.Repeat("x", wordMLTableCellBytes) + `</w:t></w:r></w:p><w:p/></w:tc>`)),
		// Quotes are plain XML text yet escaped in both copies of JSON text;
		// this stays below input cap but exceeds actual serialized output cap.
		tbl(row(strings.Repeat(cell(strings.Repeat("\"", 10000)), 14))),
		strings.Repeat("<!---->", 32769),
	} {
		invalid(wrap(body), al.Limit)
	}
	// Exact table, column, cell and per-cell text caps (separate cases).
	for _, body := range []string{
		strings.Repeat(tbl(row(cell("x"))), wordMLTableLimit),
		tbl(row(strings.Repeat(cell("x"), wordMLTableColumns))),
		tbl(strings.Repeat(row(strings.Repeat("<w:tc><w:p/></w:tc>", 64)), 32)),
		tbl(row(cell(strings.Repeat("x", wordMLTableCellBytes)))),
	} {
		if got, err := call(wrap(body)); err != nil || len(got.([]any)) == 0 {
			t.Fatalf("exact cap rejected %v", err)
		}
	}
	partial := newWordMLTableState()
	timed := &wordMLCancelAfter{Context: context.Background(), remaining: 50}
	got, err := wordMLParseBody(timed, sample, partial)
	if got != nil || !al.Is(err, al.Canceled) || len(partial.cells) == 0 {
		t.Fatal("mid-stream cancellation must discard already parsed cells")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := wordMLParseBody(ctx, sample, newWordMLTableState()); got != nil || !al.Is(err, al.Canceled) {
		t.Fatal("canceled table parse produced output")
	}
}

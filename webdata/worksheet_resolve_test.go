package webdata

import (
	"context"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestWorksheetResolveMember(t *testing.T) {
	var r al.Registry
	if e := registerWorksheetResolve(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(w, b, s string) (any, error) {
		return c.Invoke(context.Background(), "worksheet.resolve_member@1.0.0", al.Inputs{"workbook": w, "relationships": b, "sheet": s}, al.Limits{})
	}
	const ns = worksheetNS
	const decl = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`
	const head = `<workbook xmlns="` + ns + `" xmlns:r="` + officeRelationshipNS + `">`
	const first = `<sheet name="Другой лист" sheetId="1" state="visible" r:id="rId7"/>`
	const selected = `<sheet name="Сверка" sheetId="2" r:id="rId4"/>`
	const meta = `<fileVersion appName="Calc" lowestEdited="4"/><workbookPr backupFile="false" showObjects="all" date1904="false"/><workbookProtection/><bookViews><workbookView showSheetTabs="true" activeTab="0"/></bookViews>`
	const end = `<calcPr iterateCount="100" refMode="A1"/><extLst><ext xmlns:loext="` + calcExtensionNS + `" uri="` + calcExtensionURI + `"><loext:extCalcPr stringRefSyntax="CalcA1ExcelA1"/></ext></extLst></workbook>`
	w := decl + "\n" + head + meta + "<sheets>" + first + selected + "</sheets>" + end
	const relHead = `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="` + packageRelationshipNS + `">`
	const relEnd = "</Relationships>"
	rel := func(id, typ, target string) string {
		return `<Relationship Id="` + id + `" Type="` + officeRelationshipNS + "/" + typ + `" Target="` + target + `"/>`
	}
	b := relHead + rel("rId4", "worksheet", "worksheets/review.xml") + rel("rId1", "styles", "styles.xml") + rel("rId7", "worksheet", "worksheets/not-by-order.xml") + relEnd
	if v, e := call(w, b, "Сверка"); e != nil || v != "xl/worksheets/review.xml" {
		t.Fatal(v, e)
	}
	for _, tc := range []struct {
		work, rels, name string
		code             al.Code
	}{
		{w, b, "сверка", al.Invalid},
		{w, b, "Missing", al.Invalid},
		{strings.Replace(w, "r:id=\"rId4\"", "id=\"rId4\"", 1), b, "Сверка", al.Invalid},
		{strings.Replace(w, selected, strings.Replace(selected, `sheetId="2"`, `sheetId="1"`, 1), 1), b, "Сверка", al.Conflict},
		{strings.Replace(w, selected, strings.Replace(selected, "Сверка", "другой лист", 1), 1), b, "Сверка", al.Conflict},
		{strings.Replace(w, selected, strings.Replace(selected, "rId4", "rId7", 1), 1), b, "Сверка", al.Conflict},
		{strings.Replace(w, "<sheets>", "<unknown/><sheets>", 1), b, "Сверка", al.Invalid},
		{strings.Replace(w, "<sheets>", "<sheets><!---->", 1), b, "Сверка", al.Invalid},
		{strings.Replace(w, "<sheets>", "<?arbitrary a?><sheets>", 1), b, "Сверка", al.Invalid},
		{strings.Replace(w, "<sheets>", "<!DOCTYPE workbook><sheets>", 1), b, "Сверка", al.Invalid},
		{strings.Replace(w, "UTF-8", "UTF-16", 1), b, "Сверка", al.Invalid},
		{w, strings.Replace(b, `Id="rId7"`, `Id="rId4"`, 1), "Сверка", al.Conflict},
		{w, strings.Replace(b, "worksheets/not-by-order.xml", "worksheets/Review.xml", 1), "Сверка", al.Conflict},
		{w, strings.Replace(b, `Target="worksheets/review.xml"`, `TargetMode="External" Target="worksheets/review.xml"`, 1), "Сверка", al.Invalid},
		{w, strings.Replace(b, packageRelationshipNS, ns, 1), "Сверка", al.Invalid},
		{w, strings.Replace(b, rel("rId4", "worksheet", "worksheets/review.xml"), rel("rId4", "styles", "theme.xml"), 1), "Сверка", al.Invalid},
		{w, strings.Replace(b, rel("rId4", "worksheet", "worksheets/review.xml"), "", 1), "Сверка", al.Invalid},
		{strings.Repeat("x", workbookResolverBytes+1), b, "Сверка", al.Limit},
	} {
		if v, e := call(tc.work, tc.rels, tc.name); v != nil || !al.Is(e, tc.code) {
			t.Fatal(v, e, tc)
		}
	}
	for _, target := range []string{"../worksheets/review.xml", "worksheets/../review.xml", "https://example.invalid/review.xml", "/xl/worksheets/review.xml", "worksheets/a%2Fb.xml", "worksheets/a.xml?x", "worksheets/a.xml#x", "worksheets\\a.xml", "worksheets/con.xml", "worksheets//a.xml"} {
		if v, e := call(w, strings.Replace(b, "worksheets/review.xml", target, 1), "Сверка"); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(target, v, e)
		}
	}
}

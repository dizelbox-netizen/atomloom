package webdata

import (
	"context"
	"encoding/json"
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
)

const worksheetSharedLimit = 2048

type worksheetExportProfile struct{ shared []string }

func registerWorksheetExported(r *al.Registry) error {
	if e := r.Register(al.Func{
		Descriptor: al.Spec{Name: "worksheet.decode_shared_strings", Version: "1.0.0", Inputs: al.Ports{"text": al.String}, Output: al.Array, Effect: al.Pure},
		Apply:      func(_ context.Context, i al.Inputs) (any, error) { return decodeWorksheetShared(i["text"].(string)) },
	}); e != nil {
		return e
	}
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "worksheet.decode_exported_cells", Version: "1.0.0", Inputs: al.Ports{"text": al.String, "shared_strings": al.Array}, Output: al.Records, Effect: al.Pure},
		Apply: func(_ context.Context, i al.Inputs) (any, error) {
			return decodeWorksheetExported(i["text"].(string), i["shared_strings"].([]any))
		},
	})
}

func worksheetUnsigned(s string) (uint64, bool) {
	if len(s) == 0 || len(s) > 20 {
		return 0, false
	}
	n, e := strconv.ParseUint(s, 10, 64)
	return n, e == nil && strconv.FormatUint(n, 10) == s
}

func addWorksheetTableBytes(size *int, i int, s string) error {
	if len(s) > worksheetCellBytes {
		return xmlLimit()
	}
	b, e := json.Marshal(s)
	if e != nil {
		return xmlBad()
	}
	*size += len(b)
	if i > 0 {
		*size++
	}
	if *size > worksheetResultBytes {
		return xmlLimit()
	}
	return nil
}

func parseWorksheetExportPart(s string) (*xn, error) {
	if len(s) > worksheetBytes {
		return nil, xmlLimit()
	}
	return parseStrictOfficePart(s)
}

func decodeWorksheetShared(text string) (any, error) {
	root, e := parseWorksheetExportPart(text)
	if e != nil {
		return nil, e
	}
	if !worksheetName(root, "sst") || !worksheetWhitespace(root) || !workbookAttrs(root, "count uniqueCount") {
		return nil, xmlBad()
	}
	if len(root.kids) > worksheetSharedLimit {
		return nil, xmlLimit()
	}
	for _, a := range root.a {
		n, ok := worksheetUnsigned(a.Value)
		if !ok || n < uint64(len(root.kids)) || a.Name.Local == "uniqueCount" && n != uint64(len(root.kids)) {
			return nil, xmlBad()
		}
	}
	out := make([]any, 0, len(root.kids))
	size := 2
	for _, n := range root.kids {
		if !worksheetName(n, "si") || len(n.a) != 0 || len(n.kids) != 1 || !worksheetWhitespace(n) {
			return nil, xmlBad()
		}
		value, e := worksheetPlainText(n.kids[0])
		if e != nil {
			return nil, e
		}
		if e = addWorksheetTableBytes(&size, len(out), value); e != nil {
			return nil, e
		}
		out = append(out, value)
	}
	return out, nil
}

func worksheetExportedRowNumber(n *xn) string {
	if !workbookAttrs(n, "r customFormat ht hidden customHeight outlineLevel collapsed") {
		return ""
	}
	num := ""
	for _, a := range n.a {
		switch a.Name.Local {
		case "r":
			num = a.Value
		case "customFormat", "customHeight", "hidden", "collapsed":
			if a.Value != "false" {
				return ""
			}
		case "outlineLevel":
			if a.Value != "0" {
				return ""
			}
		}
	}
	return num
}

func worksheetMetaChild(n *xn, local, attrs string) bool {
	return len(n.kids) == 1 && worksheetWhitespace(n) && worksheetName(n.kids[0], local) && workbookLeaf(n.kids[0], attrs)
}

func worksheetPageSetup(n *xn) bool {
	if !workbookLeaf(n, "paperSize scale fitToWidth fitToHeight pageOrder orientation blackAndWhite draft cellComments horizontalDpi verticalDpi copies firstPageNumber useFirstPageNumber") {
		return false
	}
	number, use := "", ""
	hasNumber, hasUse := false, false
	for _, a := range n.a {
		switch a.Name.Local {
		case "firstPageNumber":
			number, hasNumber = a.Value, true
		case "useFirstPageNumber":
			use, hasUse = a.Value, true
		}
	}
	if !hasNumber && !hasUse {
		return true
	}
	page, ok := worksheetUnsigned(number)
	return hasNumber && hasUse && ok && page > 0 && page <= 65535 && (use == "true" || use == "false")
}

func worksheetInertMetadata(n *xn) bool {
	switch n.name.Local {
	case "sheetPr":
		return workbookAttrs(n, "filterMode") && worksheetMetaChild(n, "pageSetUpPr", "fitToPage")
	case "dimension":
		return workbookLeaf(n, "ref")
	case "sheetFormatPr":
		return workbookLeaf(n, "defaultColWidth defaultRowHeight customHeight zeroHeight outlineLevelRow outlineLevelCol")
	case "printOptions":
		return workbookLeaf(n, "headings gridLines gridLinesSet horizontalCentered verticalCentered")
	case "pageMargins":
		return workbookLeaf(n, "left right top bottom header footer")
	case "pageSetup":
		return worksheetPageSetup(n)
	case "sheetViews":
		if len(n.a) != 0 || len(n.kids) != 1 || !worksheetWhitespace(n) {
			return false
		}
		v := n.kids[0]
		return worksheetName(v, "sheetView") && workbookAttrs(v, "showFormulas showGridLines showRowColHeaders showZeros rightToLeft tabSelected showOutlineSymbols defaultGridColor view topLeftCell colorId zoomScale zoomScaleNormal zoomScalePageLayoutView workbookViewId") && worksheetMetaChild(v, "selection", "pane activeCell activeCellId sqref")
	case "headerFooter":
		if !workbookAttrs(n, "differentFirst differentOddEven") || !worksheetWhitespace(n) || len(n.kids) > 2 {
			return false
		}
		seen := map[string]bool{}
		for _, item := range n.kids {
			if !(worksheetName(item, "oddHeader") || worksheetName(item, "oddFooter")) || len(item.a) != 0 || len(item.kids) != 0 || item.text.Len() > 256 || seen[item.name.Local] {
				return false
			}
			seen[item.name.Local] = true
		}
		return true
	}
	return false
}

func decodeWorksheetExported(text string, rawShared []any) (any, error) {
	if len(rawShared) > worksheetSharedLimit || len(text) > worksheetBytes {
		return nil, xmlLimit()
	}
	shared := make([]string, 0, len(rawShared))
	size := 2
	for i, v := range rawShared {
		s, ok := v.(string)
		if !ok {
			return nil, xmlBad()
		}
		if e := addWorksheetTableBytes(&size, i, s); e != nil {
			return nil, e
		}
		shared = append(shared, s)
	}
	root, e := parseWorksheetExportPart(text)
	if e != nil {
		return nil, e
	}
	if !worksheetName(root, "worksheet") || len(root.a) != 0 || !worksheetWhitespace(root) {
		return nil, xmlBad()
	}
	var sheet *xn
	seen := map[string]bool{}
	for _, n := range root.kids {
		if n.name.Space != worksheetNS || seen[n.name.Local] {
			return nil, xmlBad()
		}
		seen[n.name.Local] = true
		if n.name.Local == "sheetData" {
			sheet = n
		} else if !worksheetInertMetadata(n) {
			return nil, xmlBad()
		}
	}
	if sheet == nil {
		return nil, xmlBad()
	}
	return decodeWorksheetRows(sheet, &worksheetExportProfile{shared})
}

package webdata

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	worksheetNS          = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	worksheetBytes       = 256 << 10
	worksheetRowNodes    = 512
	worksheetCells       = 2048
	worksheetCellBytes   = 8 << 10
	worksheetResultBytes = 512 << 10
	worksheetLastColumn  = 16384
	worksheetLastRow     = 1048576
)

func registerWorksheet(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "worksheet.decode_sparse", Version: "1.0.0", Inputs: al.Ports{"text": al.String}, Output: al.Records, Effect: al.Pure},
		Apply:      func(_ context.Context, i al.Inputs) (any, error) { return decodeWorksheet(i["text"].(string)) },
	})
}

func worksheetName(n *xn, local string) bool {
	return n.name == (xml.Name{Space: worksheetNS, Local: local})
}
func worksheetWhitespace(n *xn) bool { return strings.Trim(n.text.String(), " \t\n\r") == "" }
func worksheetRowNumber(s string) (int64, bool) {
	if len(s) == 0 || len(s) > 7 || s[0] == '0' {
		return 0, false
	}
	var n int64
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int64(c-'0')
	}
	return n, n > 0 && n <= worksheetLastRow
}

func worksheetAddress(s string) (int64, int64, bool) {
	var col int64
	at := 0
	for at < len(s) && s[at] >= 'A' && s[at] <= 'Z' {
		if at == 3 {
			return 0, 0, false
		}
		col = col*26 + int64(s[at]-'A'+1)
		at++
	}
	row, ok := worksheetRowNumber(s[at:])
	return row, col, ok && col > 0 && col <= worksheetLastColumn
}

func worksheetCell(n *xn, row, previous int64, profile *worksheetExportProfile) (al.Inputs, int64, error) {
	if !worksheetName(n, "c") || !worksheetWhitespace(n) || len(n.kids) != 1 {
		return nil, 0, xmlBad()
	}
	addr, typ := "", "n"
	for _, a := range n.a {
		if a.Name.Space != "" {
			return nil, 0, xmlBad()
		}
		switch a.Name.Local {
		case "r":
			addr = a.Value
		case "t":
			typ = a.Value
		case "s":
			if profile == nil || a.Value != "0" {
				return nil, 0, xmlBad()
			}
		default:
			return nil, 0, xmlBad()
		}
	}
	r, col, ok := worksheetAddress(addr)
	if !ok || r != row || col <= previous {
		return nil, 0, xmlBad()
	}
	leaf := n.kids[0]
	kind := ""
	var value any
	switch typ {
	case "s":
		if profile == nil || !worksheetName(leaf, "v") || len(leaf.a) != 0 || len(leaf.kids) != 0 {
			return nil, 0, xmlBad()
		}
		index, ok := worksheetUnsigned(leaf.text.String())
		if !ok || index >= uint64(len(profile.shared)) {
			return nil, 0, xmlBad()
		}
		kind, value = "string", profile.shared[index]
	case "n", "b":
		if !worksheetName(leaf, "v") || len(leaf.a) != 0 || len(leaf.kids) != 0 {
			return nil, 0, xmlBad()
		}
		raw := leaf.text.String()
		if len(raw) > worksheetCellBytes {
			return nil, 0, xmlLimit()
		}
		if typ == "n" {
			if len(raw) > 20 {
				return nil, 0, xmlBad()
			}
			x, e := strconv.ParseInt(raw, 10, 64)
			if e != nil || strconv.FormatInt(x, 10) != raw {
				return nil, 0, xmlBad()
			}
			kind, value = "int64", x
		} else {
			if raw != "0" && raw != "1" {
				return nil, 0, xmlBad()
			}
			kind, value = "bool", raw == "1"
		}
	case "inlineStr":
		if !worksheetName(leaf, "is") || len(leaf.a) != 0 || len(leaf.kids) != 1 || !worksheetWhitespace(leaf) {
			return nil, 0, xmlBad()
		}
		text, err := worksheetPlainText(leaf.kids[0])
		if err != nil {
			return nil, 0, err
		}
		kind, value = "string", text
	default:
		return nil, 0, xmlBad()
	}
	return al.Inputs{"row": row, "column": col, "address": addr, "kind": kind, "value": value}, col, nil
}

func worksheetPlainText(t *xn) (string, error) {
	if !worksheetName(t, "t") || len(t.kids) != 0 || len(t.a) > 1 {
		return "", xmlBad()
	}
	if len(t.a) == 1 && (t.a[0].Name != (xml.Name{Space: xmlPrefixURI, Local: "space"}) || t.a[0].Value != "preserve") {
		return "", xmlBad()
	}
	if t.text.Len() > worksheetCellBytes {
		return "", xmlLimit()
	}
	return t.text.String(), nil
}

func decodeWorksheet(text string) (any, error) {
	if len(text) > worksheetBytes {
		return nil, xmlLimit()
	}
	root, e := parseBoundedXML(text, true)
	if e != nil {
		return nil, e
	}
	if !worksheetName(root, "worksheet") || len(root.a) != 0 || len(root.kids) != 1 || !worksheetWhitespace(root) {
		return nil, xmlBad()
	}
	return decodeWorksheetRows(root.kids[0], nil)
}

func decodeWorksheetRows(sheet *xn, profile *worksheetExportProfile) (any, error) {
	if !worksheetName(sheet, "sheetData") || len(sheet.a) != 0 || !worksheetWhitespace(sheet) {
		return nil, xmlBad()
	}
	if len(sheet.kids) > worksheetRowNodes {
		return nil, xmlLimit()
	}
	out := make([]any, 0)
	size := 2
	var previousRow int64
	for _, r := range sheet.kids {
		if !worksheetName(r, "row") || !worksheetWhitespace(r) {
			return nil, xmlBad()
		}
		var number string
		if profile == nil {
			if len(r.a) != 1 || r.a[0].Name != (xml.Name{Local: "r"}) {
				return nil, xmlBad()
			}
			number = r.a[0].Value
		} else {
			number = worksheetExportedRowNumber(r)
		}
		num, ok := worksheetRowNumber(number)
		if !ok || num <= previousRow {
			return nil, xmlBad()
		}
		previousRow = num
		if len(r.kids) > worksheetCells-len(out) {
			return nil, xmlLimit()
		}
		var previousCol int64
		for _, cell := range r.kids {
			record, col, e := worksheetCell(cell, num, previousCol, profile)
			if e != nil {
				return nil, e
			}
			previousCol = col
			b, e := json.Marshal(record)
			if e != nil {
				return nil, xmlBad()
			}
			size += len(b)
			if len(out) > 0 {
				size++
			}
			if size > worksheetResultBytes {
				return nil, xmlLimit()
			}
			out = append(out, record)
		}
	}
	return out, nil
}

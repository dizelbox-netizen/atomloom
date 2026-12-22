package webdata

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	odsOffice      = "urn:oasis:names:tc:opendocument:xmlns:office:1.0"
	odsTable       = "urn:oasis:names:tc:opendocument:xmlns:table:1.0"
	odsText        = "urn:oasis:names:tc:opendocument:xmlns:text:1.0"
	odsCalc        = "urn:org:documentfoundation:names:experimental:calc:xmlns:calcext:1.0"
	odsMaxBytes    = 256 << 10
	odsMaxRows     = 256
	odsMaxColumns  = 128
	odsMaxCells    = 4096
	odsSafeInteger = 9007199254740991
)

func registerWorksheetODS(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "worksheet.decode_ods_cells", Version: "1.0.0",
			Inputs: al.Ports{"text": al.String, "sheet": al.String, "row_limit": al.Int, "column_limit": al.Int},
			Output: al.Records, Effect: al.Pure},
		Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			return decodeODSCells(ctx, in["text"].(string), in["sheet"].(string), in["row_limit"].(int64), in["column_limit"].(int64))
		},
	})
}

func odsAttr(n *xn, ns, key string) (string, bool) {
	wanted := xml.Name{Space: ns, Local: key}
	for _, a := range n.a {
		if a.Name == wanted {
			return a.Value, true
		}
	}
	return "", false
}

func odsOnlyAttrs(n *xn, names ...xml.Name) bool {
	for _, a := range n.a {
		ok := false
		for _, name := range names {
			if a.Name == name {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

func odsRepeat(n *xn, dimension string, remaining int64) (int64, error) {
	raw, declared := odsAttr(n, odsTable, dimension)
	if !declared {
		if remaining <= 0 {
			return 0, xmlLimit()
		}
		return 1, nil
	}
	if raw == "" || raw[0] == '0' {
		return 0, xmlBad()
	}
	for i := range len(raw) {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, xmlBad()
		}
	}
	v, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || remaining <= 0 || v > uint64(remaining) {
		return 0, xmlLimit()
	}
	return int64(v), nil
}

func odsEmpty(n *xn) bool { return len(n.kids) == 0 && len(n.a) == 0 && worksheetWhitespace(n) }

func odsSelect(root *xn, sheet string) (*xn, error) {
	if !workbookName(root, odsOffice, "document-content") || !worksheetWhitespace(root) ||
		!odsOnlyAttrs(root, xml.Name{Space: odsOffice, Local: "version"}) {
		return nil, xmlBad()
	}
	version, _ := odsAttr(root, odsOffice, "version")
	if version != "1.3" && version != "1.4" {
		return nil, xmlBad()
	}
	var body *xn
	seen := map[xml.Name]bool{}
	for _, n := range root.kids {
		if seen[n.name] {
			return nil, xmlBad()
		}
		seen[n.name] = true
		switch n.name {
		case xml.Name{Space: odsOffice, Local: "scripts"}:
			if !odsEmpty(n) {
				return nil, xmlBad()
			}
		case xml.Name{Space: odsOffice, Local: "font-face-decls"}, xml.Name{Space: odsOffice, Local: "automatic-styles"}:
			if len(n.a) != 0 || !worksheetWhitespace(n) {
				return nil, xmlBad()
			}
		case xml.Name{Space: odsOffice, Local: "body"}:
			body = n
		default:
			return nil, xmlBad()
		}
	}
	if body == nil || len(body.a) != 0 || len(body.kids) != 1 || !worksheetWhitespace(body) {
		return nil, xmlBad()
	}
	spreadsheet := body.kids[0]
	if !workbookName(spreadsheet, odsOffice, "spreadsheet") || len(spreadsheet.a) != 0 || !worksheetWhitespace(spreadsheet) {
		return nil, xmlBad()
	}
	sheets := map[string]bool{}
	var target *xn
	expressions := false
	for _, n := range spreadsheet.kids {
		if workbookName(n, odsTable, "named-expressions") {
			if expressions || !odsEmpty(n) {
				return nil, xmlBad()
			}
			expressions = true
			continue
		}
		if !workbookName(n, odsTable, "table") {
			return nil, xmlBad()
		}
		name, _ := odsAttr(n, odsTable, "name")
		if !workbookLabel(name) || sheets[name] {
			return nil, xmlBad()
		}
		sheets[name] = true
		if len(sheets) > 128 {
			return nil, xmlLimit()
		}
		if name == sheet {
			target = n
		}
	}
	if target == nil || !worksheetWhitespace(target) || !odsOnlyAttrs(target,
		xml.Name{Space: odsTable, Local: "name"}, xml.Name{Space: odsTable, Local: "style-name"}) {
		return nil, xmlBad()
	}
	return target, nil
}

func odsPlainCell(n *xn) (string, any, error) {
	if !workbookName(n, odsTable, "table-cell") || !worksheetWhitespace(n) || !odsOnlyAttrs(n,
		xml.Name{Space: odsTable, Local: "style-name"}, xml.Name{Space: odsTable, Local: "number-columns-repeated"},
		xml.Name{Space: odsOffice, Local: "value-type"}, xml.Name{Space: odsOffice, Local: "value"},
		xml.Name{Space: odsOffice, Local: "boolean-value"}, xml.Name{Space: odsOffice, Local: "string-value"},
		xml.Name{Space: odsCalc, Local: "value-type"}) {
		return "", nil, xmlBad()
	}
	typ, typed := odsAttr(n, odsOffice, "value-type")
	alias, marked := odsAttr(n, odsCalc, "value-type")
	if marked && (!typed || alias != typ) {
		return "", nil, xmlBad()
	}
	numeric, hasNumber := odsAttr(n, odsOffice, "value")
	boolean, hasBoolean := odsAttr(n, odsOffice, "boolean-value")
	lexical, hasText := odsAttr(n, odsOffice, "string-value")
	if len(n.kids) > 1 {
		return "", nil, xmlBad()
	}
	var display string
	if len(n.kids) == 1 {
		p := n.kids[0]
		if !workbookName(p, odsText, "p") || len(p.a) != 0 || len(p.kids) != 0 {
			return "", nil, xmlBad()
		}
		display = p.text.String()
		if len(display) > worksheetCellBytes {
			return "", nil, xmlLimit()
		}
	}
	if !typed {
		if len(n.kids) != 0 || hasNumber || hasBoolean || hasText {
			return "", nil, xmlBad()
		}
		return "", nil, nil // Structural blank: no observation.
	}
	switch typ {
	case "string":
		if hasNumber || hasBoolean || (!hasText && len(n.kids) == 0) ||
			(hasText && len(n.kids) == 1 && lexical != display) {
			return "", nil, xmlBad()
		}
		if !hasText {
			lexical = display
		}
		if len(lexical) > worksheetCellBytes {
			return "", nil, xmlLimit()
		}
		return "string", lexical, nil
	case "float":
		if !hasNumber || hasBoolean || hasText {
			return "", nil, xmlBad()
		}
		n, err := strconv.ParseInt(numeric, 10, 64)
		if err != nil || strconv.FormatInt(n, 10) != numeric || n < -odsSafeInteger || n > odsSafeInteger {
			return "", nil, xmlBad()
		}
		return "int64", n, nil
	case "boolean":
		if !hasBoolean || hasNumber || hasText || (boolean != "true" && boolean != "false") {
			return "", nil, xmlBad()
		}
		return "bool", boolean == "true", nil
	default:
		return "", nil, xmlBad()
	}
}

func odsAddress(row, col int64) string {
	letter := func(v int64) byte { return byte('A' + v - 1) }
	if col <= 26 {
		return string(letter(col)) + strconv.FormatInt(row, 10)
	}
	return string([]byte{letter((col - 1) / 26), letter(1 + (col-1)%26)}) + strconv.FormatInt(row, 10)
}

func decodeODSCells(ctx context.Context, text, sheet string, rows, columns int64) (any, error) {
	if !workbookLabel(sheet) || rows < 1 || rows > odsMaxRows || columns < 1 || columns > odsMaxColumns {
		return nil, xmlBad()
	}
	if len(text) > odsMaxBytes {
		return nil, xmlLimit()
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	root, err := parseStrictOfficePart(text)
	if err != nil {
		return nil, err
	}
	target, err := odsSelect(root, sheet)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0)
	size := 2
	rowPos, colDeclarations := int64(1), int64(0)
	hadRow := false
	for _, row := range target.kids {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if workbookName(row, odsTable, "table-column") {
			if hadRow || len(row.kids) != 0 || !worksheetWhitespace(row) || !odsOnlyAttrs(row,
				xml.Name{Space: odsTable, Local: "style-name"}, xml.Name{Space: odsTable, Local: "default-cell-style-name"},
				xml.Name{Space: odsTable, Local: "number-columns-repeated"}) {
				return nil, xmlBad()
			}
			repeat, err := odsRepeat(row, "number-columns-repeated", worksheetLastColumn-colDeclarations)
			if err != nil {
				return nil, err
			}
			colDeclarations += repeat
			continue
		}
		if !workbookName(row, odsTable, "table-row") || !worksheetWhitespace(row) || !odsOnlyAttrs(row,
			xml.Name{Space: odsTable, Local: "style-name"}, xml.Name{Space: odsTable, Local: "default-cell-style-name"},
			xml.Name{Space: odsTable, Local: "number-rows-repeated"}) {
			return nil, xmlBad()
		}
		hadRow = true
		repeat, err := odsRepeat(row, "number-rows-repeated", worksheetLastRow-rowPos+1)
		if err != nil {
			return nil, err
		}
		if rowPos > rows {
			rowPos += repeat
			continue
		}
		type observed struct {
			col   int64
			kind  string
			value any
		}
		var cells []observed
		colPos := int64(1)
		for _, cell := range row.kids {
			if !workbookName(cell, odsTable, "table-cell") && !workbookName(cell, odsTable, "covered-table-cell") {
				return nil, xmlBad()
			}
			width, err := odsRepeat(cell, "number-columns-repeated", worksheetLastColumn-colPos+1)
			if err != nil {
				return nil, err
			}
			if colPos <= columns {
				kind, value, err := odsPlainCell(cell)
				if err != nil {
					return nil, err
				}
				if kind != "" {
					for col := colPos; col < colPos+width && col <= columns; col++ {
						cells = append(cells, observed{col, kind, value})
					}
				}
			}
			colPos += width
		}
		for r := rowPos; len(cells) != 0 && r < rowPos+repeat && r <= rows; r++ {
			for _, cell := range cells {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				rec := al.Inputs{"row": r, "column": cell.col, "address": odsAddress(r, cell.col), "kind": cell.kind, "value": cell.value}
				if len(out) >= odsMaxCells {
					return nil, xmlLimit()
				}
				b, err := json.Marshal(rec)
				if err != nil {
					return nil, xmlBad()
				}
				size += len(b)
				if len(out) > 0 {
					size++
				}
				if size > worksheetResultBytes {
					return nil, xmlLimit()
				}
				out = append(out, rec)
			}
		}
		rowPos += repeat
	}
	return out, nil
}

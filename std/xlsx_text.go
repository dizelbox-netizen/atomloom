package std

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	xlsxTextMaxCellBytes = 32767
	xlsxTextMaxCellFeeds = 253
	xlsxTextMaxRows      = 2048
	xlsxTextMaxColumns   = 64
	xlsxTextMaxCells     = 8192
	xlsxTextMaxInput     = 256 << 10
	xlsxTextMaxOutput    = 1 << 20
	xlsxTextMain         = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	xlsxTextOfficeRel    = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	xlsxTextPackageRel   = "http://schemas.openxmlformats.org/package/2006/relationships"
)

var xlsxTextEscape = regexp.MustCompile(`_[xX][0-9a-fA-F]{4}_`)

func registerXLSXText(r *al.Registry) error {
	if e := add(r, "worksheet.encode_xlsx_text", al.Ports{"sheet": al.String, "columns": al.Array, "rows": al.Records}, al.String, encodeXLSXText); e != nil {
		return e
	}
	return registerXLSXTyped(r)
}

func validXLSXText(s string) bool {
	if !utf8.ValidString(s) || xlsxTextEscape.MatchString(s) {
		return false
	}
	for _, r := range s {
		if (unicode.IsControl(r) && r != '\t' && r != '\n') || r >= 0xfdd0 && r <= 0xfdef || r&0xfffe == 0xfffe {
			return false
		}
	}
	return true
}

type xlsxTextBuffer struct{ bytes.Buffer }

func (b *xlsxTextBuffer) Write(data []byte) (int, error) {
	if len(data) > xlsxTextMaxOutput-b.Len() {
		return 0, al.Reject(al.Limit)
	}
	return b.Buffer.Write(data)
}

// This single-sheet writer emits only inline strings: it never promotes
// literal text to numbers, dates, formulas, URLs or relationship targets.
func encodeXLSXText(in al.Inputs) (any, error) {
	return encodeXLSXCells(context.Background(), in, false)
}

func encodeXLSXCells(ctx context.Context, in al.Inputs, typed bool) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	sheet := in["sheet"].(string)
	if len(sheet) > 124 || !validXLSXText(sheet) || strings.TrimSpace(sheet) == "" || strings.EqualFold(sheet, "History") ||
		strings.ContainsAny(sheet, "[]:*?/\\\t\n") || strings.HasPrefix(sheet, "'") || strings.HasSuffix(sheet, "'") ||
		len(utf16.Encode([]rune(sheet))) > 31 {
		return nil, al.Reject(al.Invalid)
	}
	columns, rows := in["columns"].([]any), in["rows"].([]any)
	if len(columns) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(columns) > xlsxTextMaxColumns || len(rows) > xlsxTextMaxRows || (len(rows)+1)*len(columns) > xlsxTextMaxCells {
		return nil, al.Reject(al.Limit)
	}
	keys := make([]string, 0, len(columns))
	kinds := make([]al.Kind, 0, len(columns))
	seen := map[string]bool{}
	used := len(sheet)
	check := func(value string) error {
		if len(value) > xlsxTextMaxCellBytes || strings.Count(value, "\n") > xlsxTextMaxCellFeeds || len(value) > xlsxTextMaxInput-used {
			return al.Reject(al.Limit)
		}
		if !validXLSXText(value) {
			return al.Reject(al.Invalid)
		}
		used += len(value)
		return nil
	}
	for _, raw := range columns {
		k, ok := raw.(string)
		kind := al.String
		if typed {
			spec, isRecord := raw.(al.Inputs)
			if !isRecord || len(spec) != 2 {
				return nil, al.Reject(al.Invalid)
			}
			k, ok = spec["name"].(string)
			kindName, isString := spec["kind"].(string)
			kind = al.Kind(kindName)
			if !isString || kind != al.String && kind != al.Int && kind != al.Bool {
				return nil, al.Reject(al.Invalid)
			}
		}
		if !ok || strings.TrimSpace(k) == "" || seen[k] {
			return nil, al.Reject(al.Invalid)
		}
		if e := check(k); e != nil {
			return nil, e
		}
		seen[k] = true
		keys = append(keys, k)
		kinds = append(kinds, kind)
	}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := raw.(al.Inputs)
		if len(row) != len(keys) {
			return nil, al.Reject(al.Invalid)
		}
		for i, k := range keys {
			value, exists := row[k]
			if !exists {
				return nil, al.Reject(al.Invalid)
			}
			if value == nil {
				continue
			}
			switch kinds[i] {
			case al.String:
				text, ok := value.(string)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				if e := check(text); e != nil {
					return nil, e
				}
			case al.Int:
				n, ok := value.(int64)
				if !ok || n < -xlsxTypedMaxInteger || n > xlsxTypedMaxInteger {
					return nil, al.Reject(al.Invalid)
				}
				used += len(strconv.FormatInt(n, 10))
			case al.Bool:
				if _, ok := value.(bool); !ok {
					return nil, al.Reject(al.Invalid)
				}
				used++
			}
			if used > xlsxTextMaxInput {
				return nil, al.Reject(al.Limit)
			}
		}
	}

	var output xlsxTextBuffer
	archive := zip.NewWriter(&output)
	writeMember := func(name string, build func(*bytes.Buffer)) error {
		var member bytes.Buffer
		member.WriteString(xml.Header)
		build(&member)
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if member.Len() > xlsxTextMaxOutput {
			return al.Reject(al.Limit)
		}
		f, e := archive.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if e != nil {
			return al.Reject(al.Failed)
		}
		if _, e = f.Write(member.Bytes()); e != nil {
			return e
		}
		return nil
	}
	literal := func(s string) func(*bytes.Buffer) { return func(b *bytes.Buffer) { b.WriteString(s) } }
	fixed := []struct {
		name    string
		builder func(*bytes.Buffer)
	}{
		{"[Content_Types].xml", literal(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`)},
		{"_rels/.rels", literal(`<Relationships xmlns="` + xlsxTextPackageRel + `"><Relationship Id="rId1" Type="` + xlsxTextOfficeRel + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`)},
		{"xl/workbook.xml", func(b *bytes.Buffer) {
			b.WriteString(`<workbook xmlns="` + xlsxTextMain + `" xmlns:r="` + xlsxTextOfficeRel + `"><sheets><sheet name="`)
			_ = xml.EscapeText(b, []byte(sheet))
			b.WriteString(`" sheetId="1" r:id="rId1"/></sheets></workbook>`)
		}},
		{"xl/_rels/workbook.xml.rels", literal(`<Relationships xmlns="` + xlsxTextPackageRel + `"><Relationship Id="rId1" Type="` + xlsxTextOfficeRel + `/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`)},
		{"xl/worksheets/sheet1.xml", func(b *bytes.Buffer) {
			b.WriteString(`<worksheet xmlns="` + xlsxTextMain + `"><sheetData>`)
			writeRow := func(at int, row al.Inputs) {
				ordinal := strconv.Itoa(at)
				b.WriteString(`<row r="` + ordinal + `">`)
				for i, k := range keys {
					var value any = k
					if row != nil {
						value = row[k]
						if value == nil {
							continue
						}
					}
					col := ""
					for x := i + 1; x > 0; x = (x - 1) / 26 {
						col = string(rune('A'+(x-1)%26)) + col
					}
					switch typedValue := value.(type) {
					case string:
						b.WriteString(`<c r="` + col + ordinal + `" t="inlineStr"><is><t xml:space="preserve">`)
						_ = xml.EscapeText(b, []byte(typedValue))
						b.WriteString(`</t></is></c>`)
					case int64:
						b.WriteString(`<c r="` + col + ordinal + `" t="n"><v>` + strconv.FormatInt(typedValue, 10) + `</v></c>`)
					case bool:
						b.WriteString(`<c r="` + col + ordinal + `" t="b"><v>`)
						if typedValue {
							b.WriteByte('1')
						} else {
							b.WriteByte('0')
						}
						b.WriteString(`</v></c>`)
					}
				}
				b.WriteString("</row>")
			}
			writeRow(1, nil)
			for i, raw := range rows {
				if ctx.Err() != nil {
					return
				}
				writeRow(i+2, raw.(al.Inputs))
			}
			b.WriteString("</sheetData></worksheet>")
		}},
	}
	for _, member := range fixed {
		if e := writeMember(member.name, member.builder); e != nil {
			return nil, e
		}
	}
	if e := archive.Close(); e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	encoded := base64.StdEncoding.EncodeToString(output.Bytes())
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return encoded, nil
}

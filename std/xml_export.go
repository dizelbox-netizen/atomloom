package std

import (
	"encoding/xml"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const xmlExportBytes = 512 << 10

func registerXMLExport(r *al.Registry) error {
	return add(r, "xml.export_records", al.Ports{"root": al.String, "row": al.String, "columns": al.Array, "schema": al.Object, "rows": al.Records}, al.String, exportXMLRecords)
}

func xmlExportName(s string) error {
	if len(s) > 64 {
		return al.Reject(al.Limit)
	}
	if s == "" || len(s) >= 3 && strings.EqualFold(s[:3], "xml") {
		return al.Reject(al.Invalid)
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || i > 0 && (c >= '0' && c <= '9' || c == '-' || c == '.') {
			continue
		}
		return al.Reject(al.Invalid)
	}
	return nil
}

type xmlExportBuffer struct{ b strings.Builder }

func (w *xmlExportBuffer) Write(p []byte) (int, error) {
	if len(p) > xmlExportBytes-w.b.Len() {
		return 0, al.Reject(al.Limit)
	}
	return w.b.Write(p)
}
func (w *xmlExportBuffer) tag(name string, close bool) error {
	n := len(name) + 2
	if close {
		n++
	}
	if n > xmlExportBytes-w.b.Len() {
		return al.Reject(al.Limit)
	}
	w.b.WriteByte('<')
	if close {
		w.b.WriteByte('/')
	}
	w.b.WriteString(name)
	w.b.WriteByte('>')
	return nil
}

func xmlExportScalar(v any, k al.Kind) (string, error) {
	if al.KindOf(v) != k {
		return "", al.Reject(al.Invalid)
	}
	switch x := v.(type) {
	case int64:
		return strconv.FormatInt(x, 10), nil
	case bool:
		return strconv.FormatBool(x), nil
	case string:
		if len(x) > 8192 {
			return "", al.Reject(al.Limit)
		}
		if !utf8.ValidString(x) {
			return "", al.Reject(al.Invalid)
		}
		for _, r := range x {
			if r == 9 || r == 10 || r == 13 || r >= 0x20 && r <= 0xd7ff || r >= 0xe000 && r <= 0xfffd || r >= 0x10000 && r <= 0x10ffff {
				continue
			}
			return "", al.Reject(al.Invalid)
		}
		return x, nil
	}
	return "", al.Reject(al.Invalid)
}

func exportXMLRecords(in al.Inputs) (any, error) {
	root, row := in["root"].(string), in["row"].(string)
	cols, schema, rows := in["columns"].([]any), in["schema"].(al.Inputs), in["rows"].([]any)
	if len(cols) > 32 || len(schema) > 32 || len(rows) > 1024 || len(rows)*len(cols) > 8192 {
		return nil, al.Reject(al.Limit)
	}
	if len(cols) == 0 || len(cols) != len(schema) {
		return bad()
	}
	if e := xmlExportName(root); e != nil {
		return nil, e
	}
	if e := xmlExportName(row); e != nil {
		return nil, e
	}
	names, kinds := make([]string, 0, len(cols)), make([]al.Kind, 0, len(cols))
	keys := make(map[string]bool, len(cols))
	for _, v := range cols {
		name, ok := v.(string)
		if !ok || keys[name] {
			return bad()
		}
		if e := xmlExportName(name); e != nil {
			return nil, e
		}
		k, _ := schema[name].(string)
		switch al.Kind(k) {
		case al.String, al.Bool, al.Int:
		default:
			return bad()
		}
		keys[name] = true
		names, kinds = append(names, name), append(kinds, al.Kind(k))
	}
	values := make([]string, 0, len(rows)*len(cols))
	size := 0
	for _, v := range rows {
		rec := v.(al.Inputs)
		if len(rec) != len(names) {
			return bad()
		}
		for j, name := range names {
			s, e := xmlExportScalar(rec[name], kinds[j])
			if e != nil {
				return nil, e
			}
			size += len(s)
			if size > xmlExportBytes {
				return nil, al.Reject(al.Limit)
			}
			values = append(values, s)
		}
	}
	var w xmlExportBuffer
	if e := w.tag(root, false); e != nil {
		return nil, e
	}
	for i := range rows {
		if e := w.tag(row, false); e != nil {
			return nil, e
		}
		for j, name := range names {
			if e := w.tag(name, false); e != nil {
				return nil, e
			}
			if e := xml.EscapeText(&w, []byte(values[i*len(names)+j])); e != nil {
				return nil, e
			}
			if e := w.tag(name, true); e != nil {
				return nil, e
			}
		}
		if e := w.tag(row, true); e != nil {
			return nil, e
		}
	}
	if e := w.tag(root, true); e != nil {
		return nil, e
	}
	return w.b.String(), nil
}

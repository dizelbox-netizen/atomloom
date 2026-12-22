package webdata

import (
	"context"
	"html"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	staticTableMaxRows       = 256
	staticTableMaxCols       = 32
	staticTableMaxCells      = 2048
	staticTableMaxCaption    = 512
	staticTableMaxColumnText = 128
	staticTableMaxCellText   = 1024
	staticTableMaxHTML       = 128 << 10
)

func registerStaticTable(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{
			Name: "html.render_static_table", Version: "1.0.0",
			Inputs: al.Ports{"caption": al.String, "columns": al.Records, "rows": al.Records},
			Output: al.String, Effect: al.Pure,
		},
		Apply: func(_ context.Context, in al.Inputs) (any, error) { return renderStaticTable(in) },
	})
}

type staticTableColumn struct {
	key, label string
	kind       al.Kind
}

func staticTableText(s string, maxBytes int, label bool) error {
	if len(s) > maxBytes {
		return al.Reject(al.Limit)
	}
	if !utf8.ValidString(s) || (label && strings.TrimSpace(s) == "") {
		return al.Reject(al.Invalid)
	}
	for _, r := range s {
		if unicode.IsControl(r) && (label || (r != '\r' && r != '\n' && r != '\t')) {
			return al.Reject(al.Invalid)
		}
	}
	return nil
}

func staticTableCell(column staticTableColumn, row al.Inputs) (string, error) {
	value, present := row[column.key]
	switch {
	case !present:
		return `<span aria-label="Missing value">—</span>`, nil
	case value == nil:
		return `<span aria-label="Null value">null</span>`, nil
	}
	if !al.Matches(column.kind, value) {
		return "", al.Reject(al.Invalid)
	}
	switch v := value.(type) {
	case string:
		if e := staticTableText(v, staticTableMaxCellText, false); e != nil {
			return "", e
		}
		return html.EscapeString(v), nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	case bool:
		return strconv.FormatBool(v), nil
	default:
		return "", al.Reject(al.Invalid)
	}
}

func renderStaticTable(in al.Inputs) (any, error) {
	caption := in["caption"].(string)
	defs, rows := in["columns"].([]any), in["rows"].([]any)
	if len(defs) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(defs) > staticTableMaxCols || len(rows) > staticTableMaxRows || len(rows)*len(defs) > staticTableMaxCells {
		return nil, al.Reject(al.Limit)
	}
	if e := staticTableText(caption, staticTableMaxCaption, true); e != nil {
		return nil, e
	}
	columns := make([]staticTableColumn, 0, len(defs))
	seen := make(map[string]bool, len(defs))
	for _, raw := range defs {
		m := raw.(al.Inputs)
		key, keyOK := m["key"].(string)
		label, labelOK := m["label"].(string)
		typeName, typeOK := m["kind"].(string)
		if len(m) != 3 || !keyOK || !labelOK || !typeOK || seen[key] {
			return nil, al.Reject(al.Invalid)
		}
		kind := al.Kind(typeName)
		if kind != al.String && kind != al.Bool && kind != al.Int {
			return nil, al.Reject(al.Invalid)
		}
		if e := staticTableText(key, staticTableMaxColumnText, true); e != nil {
			return nil, e
		}
		if e := staticTableText(label, staticTableMaxColumnText, true); e != nil {
			return nil, e
		}
		seen[key] = true
		columns = append(columns, staticTableColumn{key: key, label: label, kind: kind})
	}
	var out strings.Builder
	write := func(s string) error {
		if out.Len()+len(s) > staticTableMaxHTML {
			return al.Reject(al.Limit)
		}
		out.WriteString(s)
		return nil
	}
	if e := write("<table><caption>" + html.EscapeString(caption) + "</caption><thead><tr>"); e != nil {
		return nil, e
	}
	for _, column := range columns {
		if e := write(`<th scope="col">` + html.EscapeString(column.label) + "</th>"); e != nil {
			return nil, e
		}
	}
	if e := write("</tr></thead><tbody>"); e != nil {
		return nil, e
	}
	for _, raw := range rows {
		row := raw.(al.Inputs)
		if e := write("<tr>"); e != nil {
			return nil, e
		}
		for _, column := range columns {
			cell, e := staticTableCell(column, row)
			if e != nil {
				return nil, e
			}
			if e = write("<td>" + cell + "</td>"); e != nil {
				return nil, e
			}
		}
		if e := write("</tr>"); e != nil {
			return nil, e
		}
	}
	if e := write("</tbody></table>"); e != nil {
		return nil, e
	}
	return out.String(), nil
}

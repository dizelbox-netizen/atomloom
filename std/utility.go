package std

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"html/template"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const maxUtilityRows = 4096

func utilities(r *al.Registry) error {
	for _, x := range []struct {
		name string
		in   al.Ports
		out  al.Kind
		fn   handler
	}{
		{"text.lines", al.Ports{"text": al.String}, al.Array, func(in al.Inputs) (any, error) {
			text := strings.ReplaceAll(in["text"].(string), "\r\n", "\n")
			if strings.Count(text, "\n") >= maxUtilityRows {
				return nil, al.Reject(al.Limit)
			}
			items := strings.Split(text, "\n")
			out := make([]any, len(items))
			for i, s := range items {
				out[i] = s
			}
			return out, nil
		}},
		{"text.replace", al.Ports{"text": al.String, "old": al.String, "new": al.String}, al.String, func(in al.Inputs) (any, error) {
			text, old, next := in["text"].(string), in["old"].(string), in["new"].(string)
			if old == "" {
				return bad()
			}
			size := int64(len(text)) + int64(strings.Count(text, old))*int64(len(next)-len(old))
			if size > al.MaxBytes/2 {
				return nil, al.Reject(al.Limit)
			}
			return strings.ReplaceAll(text, old, next), nil
		}},
		{"text.regex_match", al.Ports{"text": al.String, "pattern": al.String}, al.Bool, func(in al.Inputs) (any, error) {
			s := in["pattern"].(string)
			if len(s) > 1024 {
				return nil, al.Reject(al.Limit)
			}
			p, e := regexp.Compile(s)
			if e != nil {
				return bad()
			}
			return p.MatchString(in["text"].(string)), nil
		}},
		{"encoding.base64_encode", al.Ports{"text": al.String}, al.String, func(in al.Inputs) (any, error) {
			s := in["text"].(string)
			if len(s) > al.MaxBytes/2 {
				return nil, al.Reject(al.Limit)
			}
			return base64.StdEncoding.EncodeToString([]byte(s)), nil
		}},
		{"encoding.base64_decode", al.Ports{"text": al.String}, al.String, func(in al.Inputs) (any, error) {
			b, e := base64.StdEncoding.Strict().DecodeString(in["text"].(string))
			if e != nil || !utf8.Valid(b) {
				return bad()
			}
			return string(b), nil
		}},
		{"digest.sha256", al.Ports{"text": al.String}, al.String, func(in al.Inputs) (any, error) {
			hash := sha256.Sum256([]byte(in["text"].(string)))
			return hex.EncodeToString(hash[:]), nil
		}},
		{"time.decode_elapsed_duration", al.Ports{"text": al.String}, al.Object, decodeElapsedDuration},
		{"time.decode_rfc3339_instant", al.Ports{"text": al.String}, al.Object, decodeRFC3339Instant},
		{"time.rfc3339_to_unix", al.Ports{"time": al.String}, al.Int, func(in al.Inputs) (any, error) {
			t, e := time.Parse(time.RFC3339, in["time"].(string))
			if e != nil {
				return bad()
			}
			return t.Unix(), nil
		}},
		{"time.unix_to_rfc3339", al.Ports{"seconds": al.Int}, al.String, func(in al.Inputs) (any, error) {
			t := time.Unix(in["seconds"].(int64), 0).UTC()
			if t.Year() < 0 || t.Year() > 9999 {
				return bad()
			}
			return t.Format(time.RFC3339), nil
		}},
		{"render.table_page", al.Ports{"title": al.String, "columns": al.Array, "rows": al.Records}, al.String, renderTable},
	} {
		if err := add(r, x.name, x.in, x.out, x.fn); err != nil {
			return err
		}
	}
	return nil
}

type htmlPage struct {
	Title   string
	Columns []string
	Rows    [][]string
}

var tablePage = template.Must(template.New("table").Parse("<!doctype html><html lang=\"en\"><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>{{.Title}}</title><style>body{font:16px system-ui;margin:2em}table{border-collapse:collapse}th,td{border:1px solid #999;padding:.45em;text-align:left}th{background:#eee}td{white-space:pre-wrap}</style><h1>{{.Title}}</h1><table><thead><tr>{{range .Columns}}<th scope=\"col\">{{.}}</th>{{end}}</tr></thead><tbody>{{range .Rows}}<tr>{{range .}}<td>{{.}}</td>{{end}}</tr>{{end}}</tbody></table></html>"))

func renderTable(in al.Inputs) (any, error) {
	p := htmlPage{Title: in["title"].(string)}
	cols, data := in["columns"].([]any), rows(in)
	if len(cols) == 0 || len(cols) > 64 || len(data) > 512 || len(p.Title) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	seen := map[string]bool{}
	for _, v := range cols {
		col, ok := v.(string)
		if !ok || col == "" || len(col) > 128 || seen[col] {
			return bad()
		}
		seen[col] = true
		p.Columns = append(p.Columns, col)
	}
	size := 0
	for _, raw := range data {
		row := raw.(al.Inputs)
		values := make([]string, 0, len(p.Columns))
		for _, col := range p.Columns {
			v, ok := row[col]
			if !ok {
				return bad()
			}
			cell, isString := v.(string)
			if !isString {
				b, err := json.Marshal(v)
				if err != nil {
					return bad()
				}
				cell = string(b)
			}
			size += len(cell) + 16
			if size > 128<<10 {
				return nil, al.Reject(al.Limit)
			}
			values = append(values, cell)
		}
		p.Rows = append(p.Rows, values)
	}
	var b bytes.Buffer
	if err := tablePage.Execute(&b, p); err != nil {
		return nil, al.Reject(al.Failed)
	}
	return b.String(), nil
}

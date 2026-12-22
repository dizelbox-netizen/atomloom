package std

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

// Strict export preserves accepted values exactly under csv.decode_typed.
// This intentionally differs from csv.export, which prefixes risky text.
func csvSchemaExport(in al.Inputs) (any, error) {
	return delimitedSchemaExport(in, ',')
}

func delimitedSchemaExport(in al.Inputs, delimiter rune) (any, error) {
	rows, rawColumns, schema := in["rows"].([]any), in["columns"].([]any), in["schema"].(al.Inputs)
	if len(rows) > csvSchemaRows || len(rawColumns) > csvSchemaColumns || len(schema) > csvSchemaColumns {
		return nil, al.Reject(al.Limit)
	}
	if len(rawColumns) == 0 || len(rawColumns) != len(schema) {
		return nil, al.Reject(al.Invalid)
	}
	cols := make([]string, len(rawColumns))
	kinds := make([]al.Kind, len(rawColumns))
	seen := make(map[string]bool, len(cols))
	var out strings.Builder
	cell := func(value string, last bool) error {
		// Quote every field, including an empty one-column row: encoding/csv
		// treats a physically blank line as no row at all.
		size := len(value) + strings.Count(value, `"`) + 3
		if size > csvSchemaInputBytes-out.Len() {
			return al.Reject(al.Limit)
		}
		out.WriteByte('"')
		out.WriteString(strings.ReplaceAll(value, `"`, `""`))
		out.WriteByte('"')
		if last {
			out.WriteByte('\n')
		} else {
			out.WriteRune(delimiter)
		}
		return nil
	}
	for i, raw := range rawColumns {
		key, ok := raw.(string)
		if !ok || key == "" || seen[key] {
			return nil, al.Reject(al.Invalid)
		}
		if len(key) > csvSchemaColumnBytes {
			return nil, al.Reject(al.Limit)
		}
		if e := strictCSVText(key); e != nil {
			return nil, e
		}
		kind, ok := schema[key].(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		switch al.Kind(kind) {
		case al.String, al.Int, al.Bool:
		default:
			return nil, al.Reject(al.Invalid)
		}
		cols[i], kinds[i], seen[key] = key, al.Kind(kind), true
		if e := cell(key, i == len(cols)-1); e != nil {
			return nil, e
		}
	}
	jsonSize := 2
	for i, raw := range rows {
		record := raw.(al.Inputs)
		if len(record) != len(cols) {
			return nil, al.Reject(al.Invalid)
		}
		for j, key := range cols {
			value := record[key]
			var text string
			switch v := value.(type) {
			case string:
				if kinds[j] != al.String {
					return nil, al.Reject(al.Invalid)
				}
				if len(v) > csvSchemaCellBytes {
					return nil, al.Reject(al.Limit)
				}
				if e := strictCSVText(v); e != nil {
					return nil, e
				}
				text = v
			case bool:
				if kinds[j] != al.Bool {
					return nil, al.Reject(al.Invalid)
				}
				text = strconv.FormatBool(v)
			case int64:
				if kinds[j] != al.Int {
					return nil, al.Reject(al.Invalid)
				}
				text = strconv.FormatInt(v, 10)
			default:
				return nil, al.Reject(al.Invalid)
			}
			if e := cell(text, j == len(cols)-1); e != nil {
				return nil, e
			}
		}
		data, e := json.Marshal(record)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		jsonSize += len(data)
		if i > 0 {
			jsonSize++
		}
		if jsonSize > csvSchemaOutputBytes {
			return nil, al.Reject(al.Limit)
		}
	}
	return out.String(), nil
}

func strictCSVText(value string) error {
	// Go's CSV reader normalizes CRLF. Refuse rather than silently change it.
	if !utf8.ValidString(value) || strings.ContainsAny(value, "\r\x00") {
		return al.Reject(al.Invalid)
	}
	prefix := strings.TrimLeftFunc(value, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.Is(unicode.Cf, r)
	})
	if safeCell(value) != value || prefix != "" && strings.ContainsRune("=+-@", rune(prefix[0])) {
		return al.Reject(al.Denied)
	}
	return nil
}

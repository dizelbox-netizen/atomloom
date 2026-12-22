package std

import (
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"unicode/utf8"
)

const lineRecordSourceLimit = 64 << 10
const lineRecordCountLimit = 4096
const lineRecordOutputLimit = 512 << 10

func registerTextLineRecords(r *al.Registry) error {
	return add(r, "text.line_records_exact", al.Ports{"text": al.String}, al.Records, textLineRecords)
}
func textLineRecords(in al.Inputs) (any, error) {
	text := in["text"].(string)
	if len(text) > lineRecordSourceLimit {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(text) {
		return bad()
	}
	out := []any{}
	size := 2
	for start := 0; start < len(text); {
		end := start
		for end < len(text) && text[end] != '\r' && text[end] != '\n' {
			end++
		}
		next := end
		if next < len(text) {
			next++
			if text[end] == '\r' && next < len(text) && text[next] == '\n' {
				next++
			}
		}
		row := al.Inputs{"text": text[start:end], "ending": text[end:next], "byte_offset": int64(start)}
		b, e := json.Marshal(row)
		if e != nil {
			return bad()
		}
		size += len(b)
		if len(out) > 0 {
			size++
		}
		if size > lineRecordOutputLimit || len(out) >= lineRecordCountLimit {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
		start = next
	}
	return out, nil
}

package std

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	fixedWidthInputBytes  = 256 << 10
	fixedWidthOutputBytes = 512 << 10
	fixedWidthMaxWidth    = 4096
	fixedWidthMaxRows     = 4096
	fixedWidthMaxFields   = 128
	fixedWidthMaxIssues   = 4096
)

type fixedWidthField struct {
	name       string
	start, end int
}

func registerFixedWidth(r *al.Registry) error {
	ports := al.Ports{"text": al.String, "width": al.Int, "fields": al.Records}
	if err := add(r, "fixedwidth.inspect", ports, al.Records, fixedWidthProcess(true)); err != nil {
		return err
	}
	return add(r, "fixedwidth.decode", ports, al.Records, fixedWidthProcess(false))
}

func fixedWidthFields(width int64, raw []any) ([]fixedWidthField, error) {
	if width > fixedWidthMaxWidth || len(raw) > fixedWidthMaxFields {
		return nil, al.Reject(al.Limit)
	}
	if width < 1 || len(raw) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	fields := make([]fixedWidthField, 0, len(raw))
	names := map[string]bool{}
	for _, entry := range raw {
		row := entry.(al.Inputs)
		name, nOK := row["name"].(string)
		a, aOK := row["start_byte"].(int64)
		b, bOK := row["end_byte"].(int64)
		if len(row) != 3 || !nOK || !aOK || !bOK || name == "" || !utf8.ValidString(name) || names[name] || a < 0 || a >= b || b > width {
			return nil, al.Reject(al.Invalid)
		}
		if len(name) > 128 {
			return nil, al.Reject(al.Limit)
		}
		names[name] = true
		fields = append(fields, fixedWidthField{name, int(a), int(b)})
	}
	ordered := slices.Clone(fields)
	slices.SortFunc(ordered, func(a, b fixedWidthField) int { return cmp.Compare(a.start, b.start) })
	for i := 1; i < len(ordered); i++ {
		if ordered[i].start < ordered[i-1].end {
			return nil, al.Reject(al.Invalid)
		}
	}
	return fields, nil
}

func fixedWidthLines(text string) ([]string, error) {
	if len(text) > fixedWidthInputBytes {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(text) {
		return nil, al.Reject(al.Invalid)
	}
	lines := make([]string, 0)
	style := 0
	for len(text) > 0 {
		line, tail, hasLF := strings.Cut(text, "\n")
		if hasLF {
			current := 1
			if strings.HasSuffix(line, "\r") {
				current = 2
				line = line[:len(line)-1]
			}
			if style != 0 && style != current {
				return nil, al.Reject(al.Invalid)
			}
			style = current
		}
		if strings.ContainsRune(line, '\r') {
			return nil, al.Reject(al.Invalid)
		}
		if len(lines) == fixedWidthMaxRows {
			return nil, al.Reject(al.Limit)
		}
		lines = append(lines, line)
		text = tail
	}
	return lines, nil
}

// Byte offsets are checked against each row's UTF-8 code point boundaries,
// not display columns. Inspect emits only coordinates and schema field names.
func fixedWidthProcess(inspect bool) handler {
	return func(in al.Inputs) (any, error) {
		width := in["width"].(int64)
		fields, err := fixedWidthFields(width, in["fields"].([]any))
		if err != nil {
			return nil, err
		}
		lines, err := fixedWidthLines(in["text"].(string))
		if err != nil {
			return nil, err
		}
		out := []any{}
		outBytes := 2
		addRow := func(row al.Inputs) error {
			data, err := json.Marshal(row)
			if err != nil {
				return al.Reject(al.Invalid)
			}
			outBytes += len(data)
			if len(out) > 0 {
				outBytes++
			}
			if outBytes > fixedWidthOutputBytes || inspect && len(out) == fixedWidthMaxIssues {
				return al.Reject(al.Limit)
			}
			out = append(out, row)
			return nil
		}
		for i, line := range lines {
			n := int64(i + 1)
			if int64(len(line)) != width {
				if !inspect {
					return bad()
				}
				if err := addRow(al.Inputs{"line": n, "reason": "width_mismatch"}); err != nil {
					return nil, err
				}
				continue
			}
			var row al.Inputs
			if !inspect {
				row = make(al.Inputs, len(fields))
			}
			for _, field := range fields {
				if !utf8.RuneStart(line[field.start]) || field.end < len(line) && !utf8.RuneStart(line[field.end]) {
					if !inspect {
						return bad()
					}
					if err := addRow(al.Inputs{"line": n, "field": field.name, "reason": "split_utf8"}); err != nil {
						return nil, err
					}
				} else if !inspect {
					row[field.name] = line[field.start:field.end]
				}
			}
			if !inspect {
				if err := addRow(row); err != nil {
					return nil, err
				}
			}
		}
		return out, nil
	}
}

package std

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	plainMarkdownInputBytes    = 256 << 10
	plainMarkdownOutputBytes   = 1 << 20
	plainMarkdownMaxLines      = 8192
	plainMarkdownMaxStructures = 1024
)

type plainMarkdownHeading struct {
	line, level int
	title       string
}
type plainMarkdownFence struct {
	start, end, width int
	ch                byte
	info              string
}
type plainMarkdownDocument struct {
	lines    []string
	trailing bool
	headings []plainMarkdownHeading
	fences   []plainMarkdownFence
}

func registerPlainMarkdown(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		run   handler
	}{
		{"markdown.headings", al.Ports{"text": al.String}, plainMarkdownHeadings},
		{"markdown.code_blocks", al.Ports{"text": al.String}, plainMarkdownCodeBlocks},
		{"markdown.sections", al.Ports{"text": al.String, "level": al.Int}, plainMarkdownSections},
	} {
		if e := add(r, op.name, op.ports, al.Records, op.run); e != nil {
			return e
		}
	}
	return nil
}

func markdownIndent(line string) string {
	n := 0
	for n < len(line) && n < 3 && line[n] == ' ' {
		n++
	}
	return line[n:]
}

func markdownMarker(line string, ch byte) int {
	n := 0
	for n < len(line) && line[n] == ch {
		n++
	}
	return n
}

func markdownHeading(line string) (int, string, bool) {
	n := markdownMarker(line, '#')
	if n < 1 || n > 6 || n < len(line) && line[n] != ' ' && line[n] != '\t' {
		return 0, "", false
	}
	title := strings.TrimRight(line[n:], " \t")
	suffix := strings.TrimRight(title, "#")
	if suffix != "" && (suffix[len(suffix)-1] == ' ' || suffix[len(suffix)-1] == '\t') {
		title = suffix
	}
	return n, strings.Trim(title, " \t"), true
}

func markdownDocument(text string) (plainMarkdownDocument, error) {
	var d plainMarkdownDocument
	if len(text) > plainMarkdownInputBytes {
		return d, al.Reject(al.Limit)
	}
	if !utf8.ValidString(text) {
		return d, al.Reject(al.Invalid)
	}
	if text == "" {
		return d, nil
	}
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	d.trailing = strings.HasSuffix(text, "\n")
	d.lines = strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(d.lines) > plainMarkdownMaxLines {
		return plainMarkdownDocument{}, al.Reject(al.Limit)
	}
	var open plainMarkdownFence
	for i, raw := range d.lines {
		line := markdownIndent(raw)
		if open.width != 0 {
			count := markdownMarker(line, open.ch)
			if count >= open.width && strings.Trim(line[count:], " \t") == "" {
				open.end = i
				d.fences = append(d.fences, open)
				open = plainMarkdownFence{}
			}
			continue
		}
		if len(line) >= 3 && (line[0] == '`' || line[0] == '~') {
			count := markdownMarker(line, line[0])
			info := strings.Trim(line[count:], " \t")
			if count >= 3 && !(line[0] == '`' && strings.ContainsRune(info, '`')) {
				if len(d.fences)+len(d.headings) == plainMarkdownMaxStructures {
					return plainMarkdownDocument{}, al.Reject(al.Limit)
				}
				open = plainMarkdownFence{start: i, width: count, ch: line[0], info: info}
				continue
			}
		}
		if level, title, ok := markdownHeading(line); ok {
			if len(d.fences)+len(d.headings) == plainMarkdownMaxStructures {
				return plainMarkdownDocument{}, al.Reject(al.Limit)
			}
			d.headings = append(d.headings, plainMarkdownHeading{line: i, level: level, title: title})
		}
	}
	if open.width != 0 {
		return plainMarkdownDocument{}, al.Reject(al.Invalid)
	}
	return d, nil
}

func (d plainMarkdownDocument) body(start, end int) string {
	if start >= end {
		return ""
	}
	text := strings.Join(d.lines[start:end], "\n")
	if end < len(d.lines) || d.trailing {
		text += "\n"
	}
	return text
}

type plainMarkdownResult struct {
	rows  []any
	bytes int
}

func newMarkdownResult(count int) plainMarkdownResult {
	return plainMarkdownResult{rows: make([]any, 0, count), bytes: 2}
}
func (r *plainMarkdownResult) add(row al.Inputs) error {
	raw, e := json.Marshal(row)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	r.bytes += len(raw)
	if len(r.rows) > 0 {
		r.bytes++
	}
	if r.bytes > plainMarkdownOutputBytes {
		return al.Reject(al.Limit)
	}
	r.rows = append(r.rows, row)
	return nil
}

func plainMarkdownHeadings(in al.Inputs) (any, error) {
	d, e := markdownDocument(in["text"].(string))
	if e != nil {
		return nil, e
	}
	result := newMarkdownResult(len(d.headings))
	for _, h := range d.headings {
		if e = result.add(al.Inputs{"line": int64(h.line + 1), "level": int64(h.level), "title": h.title}); e != nil {
			return nil, e
		}
	}
	return result.rows, nil
}

func plainMarkdownCodeBlocks(in al.Inputs) (any, error) {
	d, e := markdownDocument(in["text"].(string))
	if e != nil {
		return nil, e
	}
	result := newMarkdownResult(len(d.fences))
	for _, f := range d.fences {
		if e = result.add(al.Inputs{"start_line": int64(f.start + 1), "end_line": int64(f.end + 1), "info": f.info, "text": d.body(f.start+1, f.end)}); e != nil {
			return nil, e
		}
	}
	return result.rows, nil
}

func plainMarkdownSections(in al.Inputs) (any, error) {
	level := in["level"].(int64)
	if level < 1 || level > 6 {
		return nil, al.Reject(al.Invalid)
	}
	d, e := markdownDocument(in["text"].(string))
	if e != nil {
		return nil, e
	}
	result := newMarkdownResult(len(d.headings))
	var active *plainMarkdownHeading
	emit := func(end int) error {
		return result.add(al.Inputs{"line": int64(active.line + 1), "end_line": int64(end), "title": active.title, "text": d.body(active.line+1, end)})
	}
	for _, h := range d.headings {
		if active != nil && int64(h.level) <= level {
			if e = emit(h.line); e != nil {
				return nil, e
			}
			active = nil
		}
		if int64(h.level) == level {
			active = &h
		}
	}
	if active != nil {
		if e = emit(len(d.lines)); e != nil {
			return nil, e
		}
	}
	return result.rows, nil
}

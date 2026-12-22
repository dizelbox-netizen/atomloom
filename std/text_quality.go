package std

import (
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerTextQuality(r *al.Registry) error {
	for _, op := range []struct {
		name string
		in   al.Ports
		out  al.Kind
		run  handler
	}{
		{"text.rune_count", al.Ports{"text": al.String}, al.Int, func(in al.Inputs) (any, error) {
			return int64(utf8.RuneCountInString(in["text"].(string))), nil
		}},
		{"text.rune_slice", al.Ports{"text": al.String, "start": al.Int, "end": al.Int}, al.String, textRuneSlice},
		{"text.normalize_newlines", al.Ports{"text": al.String}, al.String, func(in al.Inputs) (any, error) {
			return textQualityNewlines.Replace(in["text"].(string)), nil
		}},
		{"text.collapse_space", al.Ports{"text": al.String}, al.String, collapseTextSpace},
		{"text.line_metrics", al.Ports{"text": al.String}, al.Object, textLineMetrics},
		{"text.strip_controls", al.Ports{"text": al.String}, al.String, func(in al.Inputs) (any, error) {
			return strings.Map(func(r rune) rune {
				if unicode.IsControl(r) && r != '\t' && r != '\n' && r != '\r' {
					return -1
				}
				return r
			}, in["text"].(string)), nil
		}},
		{"text.strip_bidi_controls", al.Ports{"text": al.String}, al.String, func(in al.Inputs) (any, error) {
			return strings.Map(func(r rune) rune {
				if unicode.Is(unicode.Bidi_Control, r) {
					return -1
				}
				return r
			}, in["text"].(string)), nil
		}},
		{"text.strip_common_indent", al.Ports{"text": al.String}, al.String, stripCommonIndent},
	} {
		if err := add(r, op.name, op.in, op.out, op.run); err != nil {
			return err
		}
	}
	return nil
}

// Treat a CRLF pair as one line break. NEL, LS and PS become LF as well.
var textQualityNewlines = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u0085", "\n", "\u2028", "\n", "\u2029", "\n")

// textRuneSlice uses strict, zero-based half-open Unicode code point offsets.
func textRuneSlice(in al.Inputs) (any, error) {
	s := in["text"].(string)
	start, end := in["start"].(int64), in["end"].(int64)
	if start < 0 || end < start || end > int64(len(s)) {
		return bad()
	}
	var n int64
	from := 0
	for i := range s {
		if n == start {
			from = i
		}
		if n == end {
			return s[from:i], nil
		}
		n++
	}
	if n != end {
		return bad()
	}
	if start == end {
		return "", nil
	}
	return s[from:], nil
}

func collapseTextSpace(in al.Inputs) (any, error) {
	var out strings.Builder
	pending := false
	for _, r := range in["text"].(string) {
		if unicode.IsSpace(r) {
			pending = out.Len() != 0
			continue
		}
		if pending {
			out.WriteByte(32)
			pending = false
		}
		out.WriteRune(r)
	}
	return out.String(), nil
}

// A terminal newline closes the final line; it does not add a phantom line.
func textLineMetrics(in al.Inputs) (any, error) {
	s := textQualityNewlines.Replace(in["text"].(string))
	var lines, nonblank, longest int64
	if s != "" {
		s = strings.TrimSuffix(s, "\n")
		for line := range strings.SplitSeq(s, "\n") {
			lines++
			if strings.TrimSpace(line) != "" {
				nonblank++
			}
			longest = max(longest, int64(utf8.RuneCountInString(line)))
		}
	}
	return al.Inputs{"lines": lines, "nonblank": nonblank, "longest_runes": longest}, nil
}

// Remove the longest identical leading space/tab sequence from nonblank lines.
// Tabs have no assumed tab stop; blank space/tab-only lines become empty.
func stripCommonIndent(in al.Inputs) (any, error) {
	s := textQualityNewlines.Replace(in["text"].(string))
	var prefix string
	havePrefix := false
	for line := range strings.SplitSeq(s, "\n") {
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if indent == len(line) {
			continue
		}
		if !havePrefix {
			prefix, havePrefix = line[:indent], true
			continue
		}
		common := 0
		for common < min(indent, len(prefix)) && line[common] == prefix[common] {
			common++
		}
		prefix = prefix[:common]
	}
	var out strings.Builder
	out.Grow(len(s))
	first := true
	for line := range strings.SplitSeq(s, "\n") {
		if !first {
			out.WriteByte('\n')
		}
		first = false
		if strings.TrimLeft(line, " \t") != "" {
			out.WriteString(strings.TrimPrefix(line, prefix))
		}
	}
	return out.String(), nil
}

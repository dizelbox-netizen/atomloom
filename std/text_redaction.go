package std

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	textRedactionMaxText  = 256 << 10
	textRedactionMaxTerm  = 4 << 10
	textRedactionMaxSpans = 4096
)

func registerTextRedaction(r *al.Registry) error {
	if err := add(r, "text.find_literal_spans", al.Ports{"text": al.String, "needle": al.String}, al.Records, textFindLiteralSpans); err != nil {
		return err
	}
	return add(r, "text.redact_spans", al.Ports{"text": al.String, "spans": al.Records, "marker": al.String}, al.String, textRedactSpans)
}

func textRedactionStrings(text, term string) error {
	if len(text) > textRedactionMaxText || len(term) > textRedactionMaxTerm {
		return al.Reject(al.Limit)
	}
	if !utf8.ValidString(text) || !utf8.ValidString(term) {
		return al.Reject(al.Invalid)
	}
	return nil
}

// Only exact coordinates are returned. They do not identify sensitive text or
// bind to a source revision; reuse only with the same original bytes.
func textFindLiteralSpans(in al.Inputs) (any, error) {
	text, needle := in["text"].(string), in["needle"].(string)
	if err := textRedactionStrings(text, needle); err != nil {
		return nil, err
	}
	if needle == "" {
		return bad()
	}
	out := []any{}
	for at := 0; at < len(text); {
		delta := strings.Index(text[at:], needle)
		if delta < 0 {
			break
		}
		if len(out) == textRedactionMaxSpans {
			return nil, al.Reject(al.Limit)
		}
		start := at + delta
		at = start + len(needle)
		out = append(out, al.Inputs{"start_byte": int64(start), "end_byte": int64(at)})
	}
	return out, nil
}

type textRedactionSpan struct{ start, end int }

func textRedactSpans(in al.Inputs) (any, error) {
	text, marker := in["text"].(string), in["marker"].(string)
	if err := textRedactionStrings(text, marker); err != nil {
		return nil, err
	}
	raw := in["spans"].([]any)
	if len(raw) > textRedactionMaxSpans {
		return nil, al.Reject(al.Limit)
	}
	spans := make([]textRedactionSpan, 0, len(raw))
	for _, entry := range raw {
		row := entry.(al.Inputs)
		a, aOK := row["start_byte"].(int64)
		b, bOK := row["end_byte"].(int64)
		if len(row) != 2 || !aOK || !bOK || a < 0 || a >= b || b > int64(len(text)) || !utf8.RuneStart(text[a]) || (b < int64(len(text)) && !utf8.RuneStart(text[b])) {
			return bad()
		}
		spans = append(spans, textRedactionSpan{int(a), int(b)})
	}
	slices.SortFunc(spans, func(a, b textRedactionSpan) int {
		if k := cmp.Compare(a.start, b.start); k != 0 {
			return k
		}
		return cmp.Compare(a.end, b.end)
	})
	size, prev := len(text), 0
	for _, span := range spans {
		if span.start < prev {
			return nil, al.Reject(al.Conflict)
		}
		size += len(marker) - (span.end - span.start)
		prev = span.end
	}
	if size > textRedactionMaxText {
		return nil, al.Reject(al.Limit)
	}
	var out strings.Builder
	out.Grow(size)
	prev = 0
	for _, span := range spans {
		out.WriteString(text[prev:span.start])
		out.WriteString(marker)
		prev = span.end
	}
	out.WriteString(text[prev:])
	return out.String(), nil
}

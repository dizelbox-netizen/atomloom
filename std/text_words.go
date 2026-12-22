package std

import (
	"encoding/json"
	"maps"
	"slices"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	wordTextInputBytes  = 256 << 10
	wordTextOutputBytes = 1 << 20
	wordTextMaxWords    = 4096
	wordTextMaxWidth    = 64
)

type wordTextSpan struct{ start, end int }

func registerWordText(r *al.Registry) error {
	for _, op := range []struct {
		name   string
		in     al.Ports
		handle handler
	}{
		{"text.word_spans", al.Ports{"text": al.String}, wordTextSpans},
		{"text.word_frequency", al.Ports{"text": al.String}, wordTextFrequency},
		{"text.word_windows", al.Ports{"text": al.String, "width": al.Int}, wordTextWindows},
	} {
		if e := add(r, op.name, op.in, al.Records, op.handle); e != nil {
			return e
		}
	}
	return nil
}

func scanWordText(text string) ([]wordTextSpan, error) {
	if len(text) > wordTextInputBytes {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(text) {
		return nil, al.Reject(al.Invalid)
	}
	spans := make([]wordTextSpan, 0)
	start := -1
	for offset, ch := range text {
		switch {
		case unicode.IsLetter(ch) || unicode.IsNumber(ch):
			if start < 0 {
				start = offset
			}
		case start >= 0 && unicode.IsMark(ch):
			// A combining mark only extends an existing word.
		case start >= 0:
			if len(spans) == wordTextMaxWords {
				return nil, al.Reject(al.Limit)
			}
			spans = append(spans, wordTextSpan{start, offset})
			start = -1
		}
	}
	if start >= 0 {
		if len(spans) == wordTextMaxWords {
			return nil, al.Reject(al.Limit)
		}
		spans = append(spans, wordTextSpan{start, len(text)})
	}
	return spans, nil
}

type wordTextRows struct {
	rows  []any
	bytes int
}

func newWordTextRows(n int) wordTextRows {
	return wordTextRows{rows: make([]any, 0, n), bytes: 2}
}

func (w *wordTextRows) append(row al.Inputs) error {
	data, e := json.Marshal(row)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	n := len(data)
	if len(w.rows) > 0 {
		n++
	}
	if n > wordTextOutputBytes-w.bytes {
		return al.Reject(al.Limit)
	}
	w.bytes += n
	w.rows = append(w.rows, row)
	return nil
}

func wordTextSpans(in al.Inputs) (any, error) {
	text := in["text"].(string)
	spans, e := scanWordText(text)
	if e != nil {
		return nil, e
	}
	out := newWordTextRows(len(spans))
	for _, span := range spans {
		row := al.Inputs{"word": text[span.start:span.end], "start_byte": int64(span.start), "end_byte": int64(span.end)}
		if e = out.append(row); e != nil {
			return nil, e
		}
	}
	return out.rows, nil
}

func wordTextFrequency(in al.Inputs) (any, error) {
	text := in["text"].(string)
	spans, e := scanWordText(text)
	if e != nil {
		return nil, e
	}
	count := make(map[string]int64, len(spans))
	for _, span := range spans {
		count[text[span.start:span.end]]++
	}
	out := newWordTextRows(len(count))
	for _, word := range slices.Sorted(maps.Keys(count)) {
		if e = out.append(al.Inputs{"word": word, "count": count[word]}); e != nil {
			return nil, e
		}
	}
	return out.rows, nil
}

func wordTextWindows(in al.Inputs) (any, error) {
	width := in["width"].(int64)
	if width < 1 || width > wordTextMaxWidth {
		return nil, al.Reject(al.Invalid)
	}
	text := in["text"].(string)
	spans, e := scanWordText(text)
	if e != nil {
		return nil, e
	}
	n := int(width)
	out := newWordTextRows(max(0, len(spans)-n+1))
	for i := 0; i+n <= len(spans); i++ {
		start, end := spans[i].start, spans[i+n-1].end
		row := al.Inputs{"text": text[start:end], "start_byte": int64(start), "end_byte": int64(end)}
		if e = out.append(row); e != nil {
			return nil, e
		}
	}
	return out.rows, nil
}

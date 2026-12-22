package std

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	lineDiffMaxTextBytes = 256 << 10
	lineDiffMaxLines     = 2048
	lineDiffMaxCells     = 1 << 20
	lineDiffMaxRanges    = 4096
	lineDiffMaxOutput    = 1 << 20
)

func registerLineDiff(r *al.Registry) error {
	return add(r, "text.line_diff", al.Ports{"before": al.String, "after": al.String}, al.Records, lineDiff)
}

type lineDiffDocument struct {
	text    string
	offsets []int
	ids     []uint16
}

func (d lineDiffDocument) slice(first, end int) string {
	return d.text[d.offsets[first]:d.offsets[end]]
}

// Keep line endings as original bytes. LF terminates the line, whether or
// not preceded by CR. A final LF does not create an additional empty line.
func lineDiffDocumentOf(s string, ids map[string]uint16) (lineDiffDocument, error) {
	count := strings.Count(s, "\n")
	if s != "" && !strings.HasSuffix(s, "\n") {
		count++
	}
	if count > lineDiffMaxLines {
		return lineDiffDocument{}, al.Reject(al.Limit)
	}
	doc := lineDiffDocument{text: s, offsets: make([]int, 1, count+1), ids: make([]uint16, 0, count)}
	for start := 0; start < len(s); {
		end := len(s)
		if lf := strings.IndexByte(s[start:], '\n'); lf >= 0 {
			end = start + lf + 1
		}
		line := s[start:end]
		id, exists := ids[line]
		if !exists {
			// The combined line bound is well within uint16. Interning exact
			// strings keeps every matrix cell an integer comparison.
			id = uint16(len(ids) + 1)
			ids[line] = id
		}
		doc.ids = append(doc.ids, id)
		doc.offsets = append(doc.offsets, end)
		start = end
	}
	return doc, nil
}

type lineDiffRange struct {
	kind                               string
	beforeStart, beforeEnd, afterStart int
	afterEnd                           int
}

func lineDiff(in al.Inputs) (any, error) {
	before, after := in["before"].(string), in["after"].(string)
	if len(before) > lineDiffMaxTextBytes || len(after) > lineDiffMaxTextBytes-len(before) {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(before) || !utf8.ValidString(after) {
		return nil, al.Reject(al.Invalid)
	}
	ids := map[string]uint16{}
	a, err := lineDiffDocumentOf(before, ids)
	if err != nil {
		return nil, err
	}
	b, err := lineDiffDocumentOf(after, ids)
	if err != nil {
		return nil, err
	}
	height, width := len(a.ids)+1, len(b.ids)+1
	if height > lineDiffMaxCells/width {
		return nil, al.Reject(al.Limit)
	}
	// Each cell counts the longest common suffix subsequence from its
	// coordinates. Counts fit uint16 under the independent line cap.
	lcs := make([]uint16, height*width)
	for i := len(a.ids) - 1; i >= 0; i-- {
		for j := len(b.ids) - 1; j >= 0; j-- {
			at := i*width + j
			if a.ids[i] == b.ids[j] {
				lcs[at] = lcs[at+width+1] + 1
			} else {
				lcs[at] = max(lcs[at+width], lcs[at+1])
			}
		}
	}

	ranges := make([]lineDiffRange, 0)
	for i, j := 0, 0; i < len(a.ids) || j < len(b.ids); {
		fromI, fromJ := i, j
		var kind string
		switch {
		case i == len(a.ids):
			kind, j = "add", j+1
		case j == len(b.ids):
			kind, i = "remove", i+1
		case a.ids[i] == b.ids[j]:
			kind, i, j = "equal", i+1, j+1
		default:
			remove, add := lcs[(i+1)*width+j], lcs[i*width+j+1]
			// At an equally short edit choice, consume the lexically lower
			// original line (Go string byte order, not locale collation).
			if remove > add || remove == add && a.slice(i, i+1) < b.slice(j, j+1) {
				kind, i = "remove", i+1
			} else {
				kind, j = "add", j+1
			}
		}
		if n := len(ranges); n > 0 && ranges[n-1].kind == kind {
			ranges[n-1].beforeEnd, ranges[n-1].afterEnd = i, j
		} else {
			if len(ranges) == lineDiffMaxRanges {
				return nil, al.Reject(al.Limit)
			}
			ranges = append(ranges, lineDiffRange{kind, fromI, i, fromJ, j})
		}
	}

	out := make([]any, 0, len(ranges))
	size := 2 // JSON array delimiters
	for _, span := range ranges {
		text := a.slice(span.beforeStart, span.beforeEnd)
		if span.kind == "add" {
			text = b.slice(span.afterStart, span.afterEnd)
		}
		row := al.Inputs{
			"kind": span.kind, "text": text,
			"before_start": int64(span.beforeStart), "before_end": int64(span.beforeEnd),
			"after_start": int64(span.afterStart), "after_end": int64(span.afterEnd),
		}
		raw, err := json.Marshal(row)
		if err != nil {
			return nil, al.Reject(al.Invalid)
		}
		size += len(raw)
		if len(out) != 0 {
			size++
		}
		if size > lineDiffMaxOutput {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	return out, nil
}

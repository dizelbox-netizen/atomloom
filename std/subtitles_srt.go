package std

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	srtMaxBytes        = 256 << 10
	srtMaxCues         = 1024
	srtMaxCueBytes     = 8 << 10
	srtMaxCueLines     = 64
	srtMaxMilliseconds = 359999999
)

func registerSRT(r *al.Registry) error {
	if e := add(r, "srt.decode", al.Ports{"text": al.String}, al.Records, decodeSRTText); e != nil {
		return e
	}
	if e := add(r, "srt.decode_timing_for_audit", al.Ports{"text": al.String}, al.Records, decodeSRTTimingForAudit); e != nil {
		return e
	}
	return add(r, "srt.encode", al.Ports{"rows": al.Records}, al.String, encodeSRTText)
}

func srtMilliseconds(s string) (int64, bool) {
	if len(s) != 12 || s[2] != ':' || s[5] != ':' || s[8] != ',' {
		return 0, false
	}
	digits := func(field string) (int64, bool) {
		var n int64
		for i := 0; i < len(field); i++ {
			if field[i] < '0' || field[i] > '9' {
				return 0, false
			}
			n = n*10 + int64(field[i]-'0')
		}
		return n, true
	}
	h, a := digits(s[:2])
	m, b := digits(s[3:5])
	sec, c := digits(s[6:8])
	ms, d := digits(s[9:])
	if !a || !b || !c || !d || m > 59 || sec > 59 {
		return 0, false
	}
	return ((h*60+m)*60+sec)*1000 + ms, true
}

func srtStamp(ms int64) string {
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

func srtCueText(text string) error {
	if len(text) > srtMaxCueBytes || strings.Count(text, "\n") >= srtMaxCueLines {
		return al.Reject(al.Limit)
	}
	if !utf8.ValidString(text) {
		return al.Reject(al.Invalid)
	}
	for line := range strings.SplitSeq(text, "\n") {
		if strings.TrimSpace(line) == "" {
			return al.Reject(al.Invalid)
		}
		for _, r := range line {
			if r != '\t' && unicode.IsControl(r) {
				return al.Reject(al.Invalid)
			}
		}
	}
	return nil
}

func srtCueTime(start, end, previousEnd int64) bool {
	return start >= 0 && end > start && end <= srtMaxMilliseconds && start >= previousEnd
}

func decodeSRTText(in al.Inputs) (any, error) {
	return parseSRTCues(in["text"].(string), false)
}

func decodeSRTTimingForAudit(in al.Inputs) (any, error) {
	return parseSRTCues(in["text"].(string), true)
}

// Both profiles share grammar and bodies; audit changes only temporal order
// admission and output shape. It never returns caption text.
func parseSRTCues(src string, audit bool) (any, error) {
	if len(src) > srtMaxBytes {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(src) {
		return nil, al.Reject(al.Invalid)
	}
	src = strings.TrimPrefix(src, "\ufeff")
	out := []any{}
	if src == "" {
		return out, nil
	}
	src = strings.ReplaceAll(src, "\r\n", "\n")
	if strings.ContainsRune(src, '\r') {
		return nil, al.Reject(al.Invalid)
	}
	// Allow a final line terminator and at most one final separator.
	src = strings.TrimSuffix(strings.TrimSuffix(src, "\n"), "\n")
	var previousEnd int64
	for block := range strings.SplitSeq(src, "\n\n") {
		if len(out) >= srtMaxCues {
			return nil, al.Reject(al.Limit)
		}
		number, rest, ok := strings.Cut(block, "\n")
		if !ok || number != strconv.Itoa(len(out)+1) {
			return nil, al.Reject(al.Invalid)
		}
		times, body, ok := strings.Cut(rest, "\n")
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		a, b, ok := strings.Cut(times, " --> ")
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		start, startOK := srtMilliseconds(a)
		end, endOK := srtMilliseconds(b)
		if !startOK || !endOK || !srtCueTime(start, end, 0) || (!audit && start < previousEnd) {
			return nil, al.Reject(al.Invalid)
		}
		if e := srtCueText(body); e != nil {
			return nil, e
		}
		if audit {
			out = append(out, al.Inputs{"id": number, "start": start, "end": end})
		} else {
			out = append(out, al.Inputs{"start_ms": start, "end_ms": end, "text": body})
		}
		previousEnd = end
	}
	return out, nil
}

func encodeSRTText(in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	if len(rows) > srtMaxCues {
		return nil, al.Reject(al.Limit)
	}
	var b strings.Builder
	var previousEnd int64
	for i, raw := range rows {
		row := raw.(al.Inputs)
		start, a := row["start_ms"].(int64)
		end, z := row["end_ms"].(int64)
		text, t := row["text"].(string)
		if len(row) != 3 || !a || !z || !t || !srtCueTime(start, end, previousEnd) {
			return nil, al.Reject(al.Invalid)
		}
		if e := srtCueText(text); e != nil {
			return nil, e
		}
		header := strconv.Itoa(i+1) + "\n" + srtStamp(start) + " --> " + srtStamp(end) + "\n"
		size := b.Len() + len(header) + len(text) + 1
		if i > 0 {
			size++
		}
		if size > srtMaxBytes {
			return nil, al.Reject(al.Limit)
		}
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(header)
		b.WriteString(text)
		b.WriteByte('\n')
		previousEnd = end
	}
	return b.String(), nil
}

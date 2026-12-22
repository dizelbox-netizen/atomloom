package std

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerVTT(r *al.Registry) error {
	if e := add(r, "vtt.decode", al.Ports{"text": al.String}, al.Records, decodeVTTText); e != nil {
		return e
	}
	return add(r, "vtt.encode", al.Ports{"rows": al.Records}, al.String, encodeVTTText)
}

func vttMilliseconds(s string) (int64, bool) {
	if len(s) == 9 {
		s = "00:" + s
	}
	if len(s) != 12 || s[8] != '.' {
		return 0, false
	}
	return srtMilliseconds(s[:8] + "," + s[9:])
}

func decodeVTTText(in al.Inputs) (any, error) {
	src := in["text"].(string)
	if len(src) > srtMaxBytes {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(src) {
		return bad()
	}
	src = strings.ReplaceAll(strings.TrimPrefix(src, "\ufeff"), "\r\n", "\n")
	if strings.ContainsRune(src, '\r') {
		return bad()
	}
	src, ok := strings.CutPrefix(src, "WEBVTT\n\n")
	if !ok {
		return bad()
	}
	out := make([]any, 0)
	if src == "" {
		return out, nil
	}
	src = strings.TrimSuffix(strings.TrimSuffix(src, "\n"), "\n")
	var previous int64
	size := 2
	for block := range strings.SplitSeq(src, "\n\n") {
		if len(out) >= srtMaxCues {
			return nil, al.Reject(al.Limit)
		}
		times, body, ok := strings.Cut(block, "\n")
		if !ok {
			return bad()
		}
		a, b, ok := strings.Cut(times, " --> ")
		if !ok {
			return bad()
		}
		start, startOK := vttMilliseconds(a)
		end, endOK := vttMilliseconds(b)
		if !startOK || !endOK || !srtCueTime(start, end, previous) {
			return bad()
		}
		if e := vttCueText(body); e != nil {
			return nil, e
		}
		row := al.Inputs{"start_ms": start, "end_ms": end, "text": body}
		raw, e := json.Marshal(row)
		if e != nil {
			return bad()
		}
		size += len(raw)
		if len(out) > 0 {
			size++
		}
		if size > 1<<20 {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
		previous = end
	}
	return out, nil
}

func vttCueText(body string) error {
	if strings.Contains(body, "-->") {
		return al.Reject(al.Invalid)
	}
	return srtCueText(body)
}

func encodeVTTText(in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	if len(rows) > srtMaxCues {
		return nil, al.Reject(al.Limit)
	}
	var out strings.Builder
	out.WriteString("WEBVTT\n\n")
	var previous int64
	for i, raw := range rows {
		row := raw.(al.Inputs)
		start, a := row["start_ms"].(int64)
		end, b := row["end_ms"].(int64)
		body, c := row["text"].(string)
		if len(row) != 3 || !a || !b || !c || !srtCueTime(start, end, previous) {
			return bad()
		}
		if e := vttCueText(body); e != nil {
			return nil, e
		}
		required := len("00:00:00.000 --> 00:00:00.000\n\n") + len(body)
		if i > 0 {
			required++
		}
		if required > srtMaxBytes-out.Len() {
			return nil, al.Reject(al.Limit)
		}
		if i > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(strings.Replace(srtStamp(start), ",", ".", 1))
		out.WriteString(" --> ")
		out.WriteString(strings.Replace(srtStamp(end), ",", ".", 1))
		out.WriteByte('\n')
		out.WriteString(body)
		out.WriteByte('\n')
		previous = end
	}
	return out.String(), nil
}

package std

import (
	"encoding/json"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const icsCalendarHeader = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//AtomLoom//Local Calendar//EN\r\n"
const icsCalendarFooter = "END:VCALENDAR\r\n"

func icsWriteTime(value string, allDay bool) (string, bool) {
	layout, wire := time.RFC3339, "20060102T150405Z"
	if allDay {
		layout, wire = "2006-01-02", "20060102"
		if len(value) != 10 {
			return "", false
		}
	} else if len(value) != 20 || value[19] != 'Z' {
		return "", false
	}
	if value[:4] == "0000" {
		return "", false
	}
	t, e := time.Parse(layout, value)
	if e != nil || t.Format(layout) != value {
		return "", false
	}
	return t.Format(wire), true
}

func icsEscapeLiteral(value string) (string, error) {
	if len(value) > icsMaxLine {
		return "", al.Reject(al.Limit)
	}
	if !utf8.ValidString(value) {
		return "", al.Reject(al.Invalid)
	}
	var escaped strings.Builder
	for _, r := range value {
		switch r {
		case '\\', ',', ';':
			escaped.WriteByte('\\')
			escaped.WriteRune(r)
		case '\n':
			escaped.WriteString(`\n`)
		case '\t':
			escaped.WriteByte('\t')
		default:
			if unicode.IsControl(r) {
				return "", al.Reject(al.Invalid)
			}
			escaped.WriteRune(r)
		}
		if escaped.Len() > icsMaxLine {
			return "", al.Reject(al.Limit)
		}
	}
	return escaped.String(), nil
}

// Write a logical UTF-8 property line as bounded physical lines. A continuation
// marker costs one octet and is not part of the unfolded data.
func icsWriteFolded(out *strings.Builder, line string) error {
	if len(line) > icsMaxLine {
		return al.Reject(al.Limit)
	}
	for continued := false; len(line) > 0; continued = true {
		width := 75
		if continued {
			width--
		}
		width = min(width, len(line))
		for width < len(line) && !utf8.RuneStart(line[width]) {
			width--
		}
		need := width + 2
		if continued {
			need++
		}
		if need > icsMaxSource-len(icsCalendarFooter)-out.Len() {
			return al.Reject(al.Limit)
		}
		if continued {
			out.WriteByte(' ')
		}
		out.WriteString(line[:width])
		out.WriteString("\r\n")
		line = line[width:]
	}
	return nil
}

func encodeCalendarICS(in al.Inputs) (any, error) {
	events := in["events"].([]any)
	if len(events) > icsMaxEvents {
		return nil, al.Reject(al.Limit)
	}
	stamp, ok := icsWriteTime(in["dtstamp"].(string), false)
	if !ok {
		return bad()
	}
	seen := make(map[string]bool, len(events))
	var out strings.Builder
	out.WriteString(icsCalendarHeader)
	decodedBytes := 2
	for i, raw := range events {
		r := raw.(al.Inputs)
		uid, a := r["uid"].(string)
		kind, b := r["kind"].(string)
		start, c := r["start"].(string)
		end, d := r["end"].(string)
		summary, e := r["summary"].(string)
		if len(r) != 5 || !a || !b || !c || !d || !e || strings.TrimSpace(uid) == "" || strings.IndexFunc(uid, unicode.IsControl) >= 0 || kind != "utc" && kind != "all_day" {
			return bad()
		}
		if len(uid) > 256 {
			return nil, al.Reject(al.Limit)
		}
		if seen[uid] {
			return nil, al.Reject(al.Conflict)
		}
		seen[uid] = true
		allDay := kind == "all_day"
		dt1, v1 := icsWriteTime(start, allDay)
		dt2, v2 := icsWriteTime(end, allDay)
		if !v1 || !v2 || start >= end {
			return bad()
		}
		u, err := icsEscapeLiteral(uid)
		if err != nil {
			return nil, err
		}
		s, err := icsEscapeLiteral(summary)
		if err != nil {
			return nil, err
		}
		wire, err := json.Marshal(r)
		if err != nil {
			return bad()
		}
		decodedBytes += len(wire)
		if i > 0 {
			decodedBytes++
		}
		if decodedBytes > icsMaxOutput {
			return nil, al.Reject(al.Limit)
		}
		parameter := ""
		if allDay {
			parameter = ";VALUE=DATE"
		}
		for _, line := range []string{"BEGIN:VEVENT", "UID:" + u, "DTSTAMP:" + stamp, "DTSTART" + parameter + ":" + dt1, "DTEND" + parameter + ":" + dt2, "SUMMARY:" + s, "END:VEVENT"} {
			if err := icsWriteFolded(&out, line); err != nil {
				return nil, err
			}
		}
	}
	out.WriteString(icsCalendarFooter)
	return out.String(), nil
}

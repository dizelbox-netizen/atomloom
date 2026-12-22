package std

import (
	"encoding/json"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	icsMaxSource = 256 << 10
	icsMaxLine   = 8 << 10
	icsMaxEvents = 512
	icsMaxOutput = 1 << 20
)

func registerCalendarICS(r *al.Registry) error {
	if e := add(r, "calendar.decode_ics", al.Ports{"text": al.String}, al.Records, decodeCalendarICS); e != nil {
		return e
	}
	if e := add(r, "calendar.encode_ics", al.Ports{"events": al.Records, "dtstamp": al.String}, al.String, encodeCalendarICS); e != nil {
		return e
	}
	return add(r, "calendar.decode_ics_freebusy", al.Ports{"text": al.String}, al.Records, decodeCalendarICSFreeBusy)
}

type icsDecoder struct {
	calendar, ended         bool
	version, product, scale bool
	hadEvent                bool
	current                 map[string]string
	seenUID                 map[string]bool
	events                  []any
	size                    int
}

func decodeCalendarICS(in al.Inputs) (any, error) {
	d := icsDecoder{seenUID: make(map[string]bool), events: make([]any, 0), size: 2}
	if err := scanICSContent(in["text"].(string), icsMaxSource, d.consume); err != nil {
		return nil, err
	}
	if !d.ended {
		return bad()
	}
	return d.events, nil
}

func scanICSContent(source string, maxSource int, consume func(string) error) error {
	if len(source) > maxSource {
		return al.Reject(al.Limit)
	}
	if !utf8.ValidString(source) {
		return al.Reject(al.Invalid)
	}
	if strings.HasSuffix(source, "\r") {
		return al.Reject(al.Invalid)
	}
	source = strings.TrimSuffix(source, "\n")
	if len(source) == 0 {
		return al.Reject(al.Invalid)
	}
	var line strings.Builder
	begin := true
	for physical := range strings.SplitSeq(source, "\n") {
		// A CR is legal only paired with an actual LF in the original input.
		if strings.HasSuffix(physical, "\r") {
			physical = strings.TrimSuffix(physical, "\r")
		}
		if physical == "" || strings.ContainsRune(physical, '\r') {
			return al.Reject(al.Invalid)
		}
		if physical[0] == ' ' || physical[0] == '\t' {
			if begin || line.Len() == 0 || len(physical) == 1 {
				return al.Reject(al.Invalid)
			}
			physical = physical[1:]
		} else if !begin {
			if e := consume(line.String()); e != nil {
				return e
			}
			line.Reset()
		}
		begin = false
		if len(physical) > icsMaxLine-line.Len() {
			return al.Reject(al.Limit)
		}
		line.WriteString(physical)
	}
	if e := consume(line.String()); e != nil {
		return e
	}
	return nil
}

func icsUTC(s string) (string, bool) {
	if len(s) != 16 || s[8] != 'T' || s[15] != 'Z' || s[:4] == "0000" {
		return "", false
	}
	t, e := time.Parse("20060102T150405Z", s)
	if e != nil || t.Format("20060102T150405Z") != s {
		return "", false
	}
	return t.Format(time.RFC3339), true
}

func icsDate(s string) (string, bool) {
	if len(s) != 8 || s[:4] == "0000" {
		return "", false
	}
	t, e := time.Parse("20060102", s)
	if e != nil || t.Format("20060102") != s {
		return "", false
	}
	return t.Format("2006-01-02"), true
}

func icsLiteral(s string) (string, error) {
	var out strings.Builder
	for len(s) > 0 {
		if s[0] == '\\' {
			if len(s) < 2 {
				return "", al.Reject(al.Invalid)
			}
			switch s[1] {
			case '\\', ',', ';':
				out.WriteByte(s[1])
			case 'n', 'N':
				out.WriteByte('\n')
			default:
				return "", al.Reject(al.Invalid)
			}
			s = s[2:]
			continue
		}
		r, n := utf8.DecodeRuneInString(s)
		if r != '\t' && unicode.IsControl(r) {
			return "", al.Reject(al.Invalid)
		}
		// TEXT commas and semicolons must be escaped in this profile.
		if r == ',' || r == ';' {
			return "", al.Reject(al.Invalid)
		}
		out.WriteString(s[:n])
		s = s[n:]
	}
	return out.String(), nil
}

func (d *icsDecoder) consume(line string) error {
	if !d.calendar {
		if line != "BEGIN:VCALENDAR" {
			return al.Reject(al.Invalid)
		}
		d.calendar = true
		return nil
	}
	if d.ended {
		return al.Reject(al.Invalid)
	}
	if line == "BEGIN:VEVENT" {
		if d.current != nil || !d.version || !d.product {
			return al.Reject(al.Invalid)
		}
		if len(d.events) >= icsMaxEvents {
			return al.Reject(al.Limit)
		}
		d.hadEvent = true
		d.current = make(map[string]string, 6)
		return nil
	}
	if line == "END:VEVENT" {
		if d.current == nil {
			return al.Reject(al.Invalid)
		}
		return d.event()
	}
	if line == "END:VCALENDAR" {
		if d.current != nil || !d.version || !d.product {
			return al.Reject(al.Invalid)
		}
		d.ended = true
		return nil
	}
	name, value, ok := strings.Cut(line, ":")
	if !ok {
		return al.Reject(al.Invalid)
	}
	if d.current == nil {
		if d.hadEvent {
			return al.Reject(al.Invalid)
		}
		switch name {
		case "VERSION":
			if value != "2.0" || d.version {
				return al.Reject(al.Invalid)
			}
			d.version = true
		case "PRODID":
			if value == "" || d.product {
				return al.Reject(al.Invalid)
			}
			if _, e := icsLiteral(value); e != nil {
				return e
			}
			d.product = true
		case "CALSCALE":
			if value != "GREGORIAN" || d.scale {
				return al.Reject(al.Invalid)
			}
			d.scale = true
		default:
			return al.Reject(al.Invalid)
		}
		return nil
	}
	switch name {
	case "UID", "SUMMARY", "DTSTAMP", "DTSTART", "DTEND", "DTSTART;VALUE=DATE", "DTEND;VALUE=DATE":
	default:
		return al.Reject(al.Invalid)
	}
	if _, exists := d.current[name]; exists {
		return al.Reject(al.Invalid)
	}
	d.current[name] = value
	return nil
}

func (d *icsDecoder) event() error {
	fields := d.current
	uid, e := icsLiteral(fields["UID"])
	if e != nil || strings.TrimSpace(uid) == "" || strings.IndexFunc(uid, unicode.IsControl) >= 0 {
		return al.Reject(al.Invalid)
	}
	if len(uid) > 256 {
		return al.Reject(al.Limit)
	}
	if d.seenUID[uid] {
		return al.Reject(al.Conflict)
	}
	if _, ok := icsUTC(fields["DTSTAMP"]); !ok {
		return al.Reject(al.Invalid)
	}
	summary, e := icsLiteral(fields["SUMMARY"])
	if e != nil {
		return e
	}
	a, hasA := fields["DTSTART"]
	b, hasB := fields["DTEND"]
	aDate, hasADate := fields["DTSTART;VALUE=DATE"]
	bDate, hasBDate := fields["DTEND;VALUE=DATE"]
	format, kind := icsUTC, "utc"
	if !hasA && !hasB && hasADate && hasBDate {
		a, b, format, kind = aDate, bDate, icsDate, "all_day"
	} else if !hasA || !hasB || hasADate || hasBDate {
		return al.Reject(al.Invalid)
	}
	start, okStart := format(a)
	end, okEnd := format(b)
	if !okStart || !okEnd || start >= end {
		return al.Reject(al.Invalid)
	}
	row := al.Inputs{"uid": uid, "kind": kind, "start": start, "end": end, "summary": summary}
	w, e := json.Marshal(row)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	d.size += len(w)
	if len(d.events) > 0 {
		d.size++
	}
	if d.size > icsMaxOutput {
		return al.Reject(al.Limit)
	}
	d.events = append(d.events, row)
	d.seenUID[uid] = true
	d.current = nil
	return nil
}

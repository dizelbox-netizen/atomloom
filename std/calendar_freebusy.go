package std

import (
	"strings"
	"time"
	"unicode"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	icsBusyMaxSource = 64 << 10
	icsBusyMaxRows   = 128
)

type icsBusyDecoder struct {
	state                  string
	seen                   map[string]bool
	windowStart, windowEnd int64
	rows                   []any
}

func decodeCalendarICSFreeBusy(in al.Inputs) (any, error) {
	d := icsBusyDecoder{seen: make(map[string]bool), rows: make([]any, 0)}
	if err := scanICSContent(in["text"].(string), icsBusyMaxSource, d.consume); err != nil {
		return nil, err
	}
	if d.state != "done" || d.seen["DTSTART"] != d.seen["DTEND"] {
		return bad()
	}
	if d.seen["DTSTART"] {
		if d.windowEnd <= d.windowStart {
			return bad()
		}
		for _, row := range d.rows {
			fields := row.(al.Inputs)
			if fields["start"].(int64) < d.windowStart || fields["end"].(int64) > d.windowEnd {
				return bad()
			}
		}
	}
	return d.rows, nil
}

func icsBusyUnix(s string) (int64, bool) {
	normalized, ok := icsUTC(s)
	if !ok {
		return 0, false
	}
	t, err := time.Parse(time.RFC3339, normalized)
	return t.Unix(), err == nil
}

func (d *icsBusyDecoder) consume(line string) error {
	invalid := al.Reject(al.Invalid)
	switch d.state {
	case "":
		if line != "BEGIN:VCALENDAR" {
			return invalid
		}
		d.state = "calendar"
		return nil
	case "calendar":
		if line == "BEGIN:VFREEBUSY" {
			if !d.seen["VERSION"] || !d.seen["PRODID"] {
				return invalid
			}
			d.state = "component"
			return nil
		}
	case "component":
		if line == "END:VFREEBUSY" {
			if !d.seen["UID"] || !d.seen["DTSTAMP"] {
				return invalid
			}
			d.state = "closed"
			return nil
		}
	case "closed":
		if line != "END:VCALENDAR" {
			return invalid
		}
		d.state = "done"
		return nil
	default:
		return invalid
	}
	name, value, hasColon := strings.Cut(line, ":")
	if !hasColon || d.seen[name] {
		return invalid
	}
	if d.state == "calendar" {
		switch name {
		case "VERSION":
			if value != "2.0" {
				return invalid
			}
		case "PRODID":
			text, err := icsLiteral(value)
			if err != nil || strings.TrimSpace(text) == "" || strings.IndexFunc(text, unicode.IsControl) >= 0 {
				return invalid
			}
		case "CALSCALE":
			if value != "GREGORIAN" {
				return invalid
			}
		default:
			return invalid
		}
		d.seen[name] = true
		return nil
	}
	switch name {
	case "UID":
		text, err := icsLiteral(value)
		if err != nil || strings.TrimSpace(text) == "" || strings.IndexFunc(text, unicode.IsControl) >= 0 {
			return invalid
		}
		if len(text) > 256 {
			return al.Reject(al.Limit)
		}
	case "DTSTAMP", "DTSTART", "DTEND":
		stamp, ok := icsBusyUnix(value)
		if !ok {
			return invalid
		}
		switch name {
		case "DTSTART":
			d.windowStart = stamp
		case "DTEND":
			d.windowEnd = stamp
		}
	case "FREEBUSY", "FREEBUSY;FBTYPE=BUSY":
		return d.periods(value, "busy")
	case "FREEBUSY;FBTYPE=BUSY-TENTATIVE":
		return d.periods(value, "busy_tentative")
	case "FREEBUSY;FBTYPE=BUSY-UNAVAILABLE":
		return d.periods(value, "busy_unavailable")
	default:
		return invalid
	}
	d.seen[name] = true
	return nil
}

func (d *icsBusyDecoder) periods(value, kind string) error {
	for period := range strings.SplitSeq(value, ",") {
		first, last, hasSlash := strings.Cut(period, "/")
		start, startOK := icsBusyUnix(first)
		end, endOK := icsBusyUnix(last)
		if !hasSlash || !startOK || !endOK || start >= end {
			return al.Reject(al.Invalid)
		}
		if len(d.rows) >= icsBusyMaxRows {
			return al.Reject(al.Limit)
		}
		d.rows = append(d.rows, al.Inputs{"start": start, "end": end, "kind": kind})
	}
	return nil
}

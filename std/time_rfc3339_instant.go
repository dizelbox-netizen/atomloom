package std

import (
	"regexp"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const rfc3339InstantMaxBytes = 35

var exactRFC3339Instant = regexp.MustCompile(`^([0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\.[0-9]{1,9})?)(Z|[+-][0-9]{2}:[0-9]{2})$`)

func decodeRFC3339Instant(in al.Inputs) (any, error) {
	raw := in["text"].(string)
	if len(raw) > rfc3339InstantMaxBytes {
		return nil, al.Reject(al.Limit)
	}
	fields := exactRFC3339Instant.FindStringSubmatch(raw)
	if len(fields) != 3 || fields[1][:4] == "0000" || fields[2] == "-00:00" {
		return bad()
	}
	// Parse the Gregorian wall fields with a literal UTC suffix. Numeric
	// source offsets are checked and applied explicitly; do not consult
	// the machine zone or let the time parser broaden the wire syntax.
	wall, err := time.Parse(time.RFC3339Nano, fields[1]+"Z")
	if err != nil {
		return bad()
	}
	zone := fields[2]
	if zone != "Z" {
		h := int(zone[1]-'0')*10 + int(zone[2]-'0')
		m := int(zone[4]-'0')*10 + int(zone[5]-'0')
		if h > 23 || m > 59 {
			return bad()
		}
		offset := time.Duration(h*60+m) * time.Minute
		if zone[0] == '-' {
			offset = -offset
		}
		wall = wall.Add(-offset)
	}
	if wall.Year() < 1 || wall.Year() > 9999 {
		return bad()
	}
	return al.Inputs{"seconds": wall.Unix(), "nanoseconds": int64(wall.Nanosecond()),
		"utc": wall.Format(time.RFC3339Nano)}, nil
}

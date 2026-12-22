package std

import (
	"math"
	"regexp"
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
)

const elapsedDurationMaxBytes = 96

// This is an elapsed-only profile; D is exactly 86400 seconds. Calendar
// units, signs, week forms, and a fraction outside seconds are excluded.
var exactElapsedDuration = regexp.MustCompile(`^P(?:([0-9]+)D)?(?:(T)(?:([0-9]+)H)?(?:([0-9]+)M)?(?:([0-9]+)(?:\.([0-9]{1,9}))?S)?)?$`)

func decodeElapsedDuration(in al.Inputs) (any, error) {
	raw := in["text"].(string)
	if len(raw) > elapsedDurationMaxBytes {
		return nil, al.Reject(al.Limit)
	}
	fields := exactElapsedDuration.FindStringSubmatch(raw)
	if fields == nil {
		return bad()
	}
	hasTime := fields[3] != "" || fields[4] != "" || fields[5] != ""
	if (fields[2] != "" && !hasTime) || (fields[1] == "" && !hasTime) {
		return bad()
	}
	seconds := int64(0)
	for _, part := range [...]struct {
		digits string
		scale  int64
	}{{fields[1], 86400}, {fields[3], 3600}, {fields[4], 60}, {fields[5], 1}} {
		if part.digits == "" {
			continue
		}
		n, err := strconv.ParseInt(part.digits, 10, 64)
		if err != nil || n > (math.MaxInt64-seconds)/part.scale {
			return bad()
		}
		seconds += n * part.scale
	}
	nanoseconds := int64(0)
	for i := 0; i < 9; i++ {
		nanoseconds *= 10
		if i < len(fields[6]) {
			nanoseconds += int64(fields[6][i] - '0')
		}
	}
	return al.Inputs{"seconds": seconds, "nanoseconds": nanoseconds}, nil
}

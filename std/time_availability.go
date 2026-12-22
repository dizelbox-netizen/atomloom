package std

import (
	"maps"
	"math"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const availabilityIntervalLimit = 4096

type availabilitySegment struct {
	start, end, active int64
}

func registerTimeAvailability(r *al.Registry) error {
	ports := al.Ports{"period": al.Object, "intervals": al.Records}
	if e := add(r, "time.overlap_profile", ports, al.Records, availabilityProfile); e != nil {
		return e
	}
	if e := add(r, "time.interval_coverage", ports, al.Object, availabilityCoverage); e != nil {
		return e
	}
	return add(r, "time.earliest_free_slot", al.Ports{
		"period": al.Object, "intervals": al.Records, "duration": al.Int,
	}, al.Object, earliestFreeSlot)
}

func availabilityRange(row al.Inputs) (intervalTimeRange, error) {
	a, aOK := row["start"].(int64)
	b, bOK := row["end"].(int64)
	if len(row) != 2 || !aOK || !bOK || a >= b {
		return intervalTimeRange{}, al.Reject(al.Invalid)
	}
	return intervalTimeRange{start: a, end: b}, nil
}

func availabilitySweep(in al.Inputs) (intervalTimeRange, []availabilitySegment, error) {
	period, e := availabilityRange(in["period"].(al.Inputs))
	if e != nil {
		return period, nil, e
	}
	raw := in["intervals"].([]any)
	if len(raw) > availabilityIntervalLimit {
		return period, nil, al.Reject(al.Limit)
	}
	events := make(map[int64]int64, len(raw)*2)
	for _, value := range raw {
		interval, e := availabilityRange(value.(al.Inputs))
		if e != nil {
			return period, nil, e
		}
		a, b := max(interval.start, period.start), min(interval.end, period.end)
		if a < b {
			events[a]++
			events[b]--
		}
	}
	segments := make([]availabilitySegment, 0, len(events)+1)
	left := period.start
	var active int64
	for _, t := range slices.Sorted(maps.Keys(events)) {
		change := events[t]
		if change == 0 {
			continue
		}
		if t > left {
			segments = append(segments, availabilitySegment{left, t, active})
		}
		active += change
		left = t
	}
	if left < period.end {
		segments = append(segments, availabilitySegment{left, period.end, active})
	}
	return period, segments, nil
}

func availabilityProfile(in al.Inputs) (any, error) {
	_, segments, e := availabilitySweep(in)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(segments))
	for _, s := range segments {
		out = append(out, al.Inputs{"start": s.start, "end": s.end, "active": s.active})
	}
	return out, nil
}

func availabilityCoverage(in al.Inputs) (any, error) {
	period, segments, e := availabilitySweep(in)
	if e != nil {
		return nil, e
	}
	// Ordered signed endpoints differ by at most 2^64-1; modulo unsigned
	// subtraction preserves that difference even across zero.
	delta := uint64(period.end) - uint64(period.start)
	if delta > math.MaxInt64 {
		return nil, al.Reject(al.Invalid)
	}
	span := int64(delta)
	var covered, peak int64
	for _, s := range segments {
		if s.active > 0 {
			// Every segment belongs to the period, so signed duration and
			// accumulated disjoint covered duration are bounded by span.
			covered += s.end - s.start
			peak = max(peak, s.active)
		}
	}
	return al.Inputs{"span": span, "covered": covered, "uncovered": span - covered, "peak_active": peak}, nil
}

// earliestFreeSlot returns the earliest fixed-length gap, not the whole gap.
func earliestFreeSlot(in al.Inputs) (any, error) {
	duration := in["duration"].(int64)
	if duration <= 0 {
		return bad()
	}
	_, segments, err := availabilitySweep(in)
	if err != nil {
		return nil, err
	}
	for _, seg := range segments {
		if seg.active != 0 {
			continue
		}
		// Unsigned subtraction gives the exact span even across signed zero.
		// The checked span bounds the signed addition by seg.end.
		if uint64(seg.end)-uint64(seg.start) >= uint64(duration) {
			return al.Inputs{"found": true, "slot": al.Inputs{
				"start": seg.start, "end": seg.start + duration,
			}}, nil
		}
	}
	return al.Inputs{"found": false, "slot": nil}, nil
}

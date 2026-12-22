package std

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	wallMinuteMaxDates    = 366
	wallMinuteMaxSegments = 128
	wallMinutePerDay      = int64(1440)
	wallMinuteMaxOffset   = wallMinutePerDay
	wallMinuteMinUTC      = minCivilDay*wallMinutePerDay - wallMinuteMaxOffset
	wallMinuteMaxUTCEnd   = (maxCivilDay+1)*wallMinutePerDay + wallMinuteMaxOffset
)

type wallMinuteSegment struct{ start, end, offset int64 }

func registerCivilWallMinutes(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{
		Name: "civil.resolve_wall_minutes", Version: "1.0.0",
		Inputs: al.Ports{"dates": al.Array, "minute_of_day": al.Int, "utc_offsets": al.Records},
		Output: al.Records, Effect: al.Pure,
	}, Apply: civilResolveWallMinutes})
}

func civilResolveWallMinutes(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	minute := in["minute_of_day"].(int64)
	if minute < 0 || minute >= wallMinutePerDay {
		return nil, al.Reject(al.Invalid)
	}
	dates, offsets := in["dates"].([]any), in["utc_offsets"].([]any)
	if len(dates) > wallMinuteMaxDates || len(offsets) > wallMinuteMaxSegments {
		return nil, al.Reject(al.Limit)
	}
	if len(offsets) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	segments := make([]wallMinuteSegment, 0, len(offsets))
	for i, item := range offsets {
		row := item.(al.Inputs)
		start, okStart := row["start_utc_minute"].(int64)
		end, okEnd := row["end_utc_minute"].(int64)
		offset, okOffset := row["offset_minutes"].(int64)
		if len(row) != 3 || !okStart || !okEnd || !okOffset ||
			start < wallMinuteMinUTC || end > wallMinuteMaxUTCEnd || end <= start ||
			offset < -wallMinuteMaxOffset || offset > wallMinuteMaxOffset ||
			i > 0 && start != segments[i-1].end {
			return nil, al.Reject(al.Invalid)
		}
		segments = append(segments, wallMinuteSegment{start, end, offset})
	}
	seen := make(map[int64]bool, len(dates))
	local := make([]int64, 0, len(dates))
	for _, v := range dates {
		date, ok := v.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		d, err := civilDay(date)
		if err != nil || seen[d] {
			return nil, al.Reject(al.Invalid)
		}
		seen[d] = true
		t := d*wallMinutePerDay + minute
		// Offsets are declared to be anywhere in [-1440,+1440].
		// Cover both possible integer endpoint candidates, not just the
		// candidate window suggested by offsets actually present in the table.
		if t-wallMinuteMaxOffset < segments[0].start || t+wallMinuteMaxOffset >= segments[len(segments)-1].end {
			return nil, al.Reject(al.Invalid)
		}
		local = append(local, t)
	}
	out := make([]any, 0, len(dates))
	for i, t := range local {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		matches := make([]any, 0, 2)
		for _, segment := range segments {
			utc := t - segment.offset
			if utc >= segment.start && utc < segment.end {
				if len(matches) == 2 {
					return nil, al.Reject(al.Limit)
				}
				// Ordered disjoint UTC segments imply sorted distinct matches.
				matches = append(matches, utc)
			}
		}
		status := "nonexistent"
		switch len(matches) {
		case 1:
			status = "unique"
		case 2:
			status = "ambiguous"
		}
		out = append(out, al.Inputs{"date": dates[i], "minute_of_day": minute, "status": status, "utc_minutes": matches})
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}

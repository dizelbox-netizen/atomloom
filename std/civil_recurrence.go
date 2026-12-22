package std

import (
	"slices"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const recurrenceMaxCount = 4096
const recurrenceWindowDays = 3660

func registerCivilRecurrence(r *al.Registry) error {
	return add(r, "civil.recurrence_dates", al.Ports{
		"dtstart": al.String, "window_start": al.String, "window_end": al.String,
		"schedule": al.Object, "exclude": al.Array,
	}, al.Records, civilRecurrenceDates)
}

func civilOccurrenceWeekday(day int64) int64 {
	w := civilAt(day).Weekday()
	if w == time.Sunday {
		return 7
	}
	return int64(w)
}

func civilRecurrenceDates(in al.Inputs) (any, error) {
	anchor, e := civilDay(in["dtstart"].(string))
	if e != nil {
		return nil, e
	}
	lo, e := civilDay(in["window_start"].(string))
	if e != nil {
		return nil, e
	}
	hi, e := civilDay(in["window_end"].(string))
	if e != nil {
		return nil, e
	}
	if hi < lo {
		return nil, al.Reject(al.Invalid)
	}
	if hi-lo > recurrenceWindowDays {
		return nil, al.Reject(al.Limit)
	}
	schedule := in["schedule"].(al.Inputs)
	frequency, _ := schedule["frequency"].(string)
	interval, intervalOK := schedule["interval"].(int64)
	count, countOK := schedule["count"].(int64)
	if !intervalOK || !countOK || interval < 1 || count < 1 {
		return nil, al.Reject(al.Invalid)
	}
	if interval > 366 || count > recurrenceMaxCount {
		return nil, al.Reject(al.Limit)
	}

	var weekdays []int64
	anchorWeekday := civilOccurrenceWeekday(anchor)
	switch frequency {
	case "DAILY":
		if len(schedule) != 3 {
			return nil, al.Reject(al.Invalid)
		}
	case "WEEKLY":
		items, ok := schedule["weekdays"].([]any)
		if len(schedule) != 4 || !ok || len(items) < 1 || len(items) > 7 {
			return nil, al.Reject(al.Invalid)
		}
		for _, raw := range items {
			w, ok := raw.(int64)
			if !ok || w < 1 || w > 7 || slices.Contains(weekdays, w) {
				return nil, al.Reject(al.Invalid)
			}
			weekdays = append(weekdays, w)
		}
		if !slices.Contains(weekdays, anchorWeekday) {
			return nil, al.Reject(al.Invalid)
		}
		slices.Sort(weekdays)
	default:
		return nil, al.Reject(al.Invalid)
	}

	exclude := in["exclude"].([]any)
	if len(exclude) > recurrenceMaxCount {
		return nil, al.Reject(al.Limit)
	}
	excluded := make(map[int64]bool, len(exclude))
	for _, item := range exclude {
		date, ok := item.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		day, e := civilDay(date)
		if e != nil || excluded[day] {
			return nil, al.Reject(al.Invalid)
		}
		excluded[day] = true
	}

	out := []any{}
	var ordinal int64
	emit := func(day int64) bool {
		if ordinal >= count || day >= hi {
			return false
		}
		ordinal++
		if day >= lo && !excluded[day] {
			out = append(out, al.Inputs{"date": civilAt(day).Format(dateLayout), "ordinal": ordinal})
		}
		return true
	}
	if frequency == "DAILY" {
		for day := anchor; emit(day); day += interval {
		}
	} else {
		monday := anchor - anchorWeekday + 1
		for ; monday < hi && ordinal < count; monday += 7 * interval {
			for _, w := range weekdays {
				day := monday + w - 1
				if day >= anchor && !emit(day) {
					break
				}
			}
		}
	}
	return out, nil
}

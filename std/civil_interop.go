package std

import (
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const civilInteropRangeLimit = 4096

func registerCivilInterop(r *al.Registry) error {
	for _, op := range []struct {
		name   string
		ports  al.Ports
		result al.Kind
		run    handler
	}{
		{"civil.from_iso_week", al.Ports{"year": al.Int, "week": al.Int, "weekday": al.Int}, al.String, civilInteropISO},
		{"civil.ordinal_day", al.Ports{"date": al.String}, al.Object, civilInteropOrdinal},
		{"civil.from_ordinal_day", al.Ports{"year": al.Int, "day": al.Int}, al.String, civilInteropFromOrdinal},
		{"civil.month_weekdates", al.Ports{"year": al.Int, "month": al.Int, "weekday": al.Int}, al.Array, civilInteropMonthWeekdates},
		{"civil.date_range", al.Ports{"start": al.String, "end": al.String, "step": al.Int}, al.Array, civilInteropRange},
	} {
		if e := add(r, op.name, op.ports, op.result, op.run); e != nil {
			return e
		}
	}
	return nil
}

func civilInteropISO(in al.Inputs) (any, error) {
	year, week, weekday := in["year"].(int64), in["week"].(int64), in["weekday"].(int64)
	if year < 1 || year > 9999 || week < 1 || week > 53 || weekday < 1 || weekday > 7 {
		return nil, al.Reject(al.Invalid)
	}
	// The week containing January 4 is ISO week one.
	jan4 := time.Date(int(year), time.January, 4, 0, 0, 0, 0, time.UTC)
	mondayOffset := (int(jan4.Weekday()) + 6) % 7
	t := jan4.AddDate(0, 0, int((week-1)*7+weekday-1)-mondayOffset)
	isoYear, isoWeek := t.ISOWeek()
	if int64(isoYear) != year || int64(isoWeek) != week {
		return nil, al.Reject(al.Invalid)
	}
	if t.Year() < 1 || t.Year() > 9999 {
		return nil, al.Reject(al.Limit)
	}
	return t.Format(dateLayout), nil
}

func civilInteropOrdinal(in al.Inputs) (any, error) {
	day, e := civilDay(in["date"].(string))
	if e != nil {
		return nil, e
	}
	t := civilAt(day)
	return al.Inputs{"year": int64(t.Year()), "day": int64(t.YearDay())}, nil
}

func civilInteropFromOrdinal(in al.Inputs) (any, error) {
	year, day := in["year"].(int64), in["day"].(int64)
	if year < 1 || year > 9999 || day < 1 || day > 366 {
		return nil, al.Reject(al.Invalid)
	}
	t := time.Date(int(year), time.January, int(day), 0, 0, 0, 0, time.UTC)
	if int64(t.Year()) != year {
		return nil, al.Reject(al.Invalid)
	}
	return t.Format(dateLayout), nil
}

func civilInteropRange(in al.Inputs) (any, error) {
	start, end, e := civilEndpoints(in)
	if e != nil {
		return nil, e
	}
	step := in["step"].(int64)
	gap := end - start
	if step == 0 || gap > 0 && step < 0 || gap < 0 && step > 0 {
		return nil, al.Reject(al.Invalid)
	}
	if gap == 0 {
		return []any{}, nil
	}
	distance := gap
	if distance < 0 {
		distance = -distance
	}
	// Huge strides would emit the start only: avoid negating MinInt64
	// or ever adding an out-of-bounds stride to an otherwise valid day.
	if step >= distance || step <= -distance {
		return []any{civilAt(start).Format(dateLayout)}, nil
	}
	magnitude := step
	if magnitude < 0 {
		magnitude = -magnitude
	}
	count := 1 + (distance-1)/magnitude
	if count > civilInteropRangeLimit {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, count)
	for i := int64(0); i < count; i++ {
		out = append(out, civilAt(start+i*step).Format(dateLayout))
	}
	return out, nil
}

// civilInteropMonthWeekdates lists all occurrences of one ISO weekday in
// a single civil month. Use a bounded date scan so December 9999 does not
// emit a value outside the supported calendar.
func civilInteropMonthWeekdates(in al.Inputs) (any, error) {
	year, month, weekday := in["year"].(int64), in["month"].(int64), in["weekday"].(int64)
	if year < 1 || year > 9999 || month < 1 || month > 12 || weekday < 1 || weekday > 7 {
		return nil, al.Reject(al.Invalid)
	}
	first := time.Date(int(year), time.Month(month), 1, 0, 0, 0, 0, time.UTC)
	offset := (int(weekday) - ((int(first.Weekday())+6)%7 + 1) + 7) % 7
	out := make([]any, 0, 5)
	for d := first.AddDate(0, 0, offset); d.Month() == first.Month(); d = d.AddDate(0, 0, 7) {
		out = append(out, d.Format(dateLayout))
	}
	return out, nil
}

package std

import (
	"math/bits"

	al "github.com/dizelbox-netizen/atomloom"
)

const maxCalendarProfileDays = 4096

type civilWorkCalendar struct {
	week      uint8
	overrides map[int64]bool
}

func registerWorkCalendar(r *al.Registry) error {
	ports := al.Ports{"start": al.String, "end": al.String, "workweek": al.Array, "overrides": al.Records}
	if e := add(r, "civil.work_calendar_profile", ports, al.Records, civilWorkCalendarProfile); e != nil {
		return e
	}
	if e := add(r, "civil.work_calendar_count", ports, al.Int, civilWorkCalendarCount); e != nil {
		return e
	}
	return add(r, "civil.work_calendar_add", al.Ports{"date": al.String, "days": al.Int, "workweek": al.Array, "overrides": al.Records}, al.String, civilWorkCalendarAdd)
}

func parseCivilWorkCalendar(in al.Inputs) (civilWorkCalendar, error) {
	days, raw := in["workweek"].([]any), in["overrides"].([]any)
	cal := civilWorkCalendar{overrides: make(map[int64]bool)}
	if len(days) > 7 || len(raw) > maxHolidays {
		return cal, al.Reject(al.Limit)
	}
	for _, v := range days {
		d, ok := v.(int64)
		if !ok || d < 1 || d > 7 {
			return cal, al.Reject(al.Invalid)
		}
		mask := uint8(1) << (d - 1)
		if cal.week&mask != 0 {
			return cal, al.Reject(al.Invalid)
		}
		cal.week |= mask
	}
	for _, v := range raw {
		row := v.(al.Inputs)
		s, dateOK := row["date"].(string)
		works, workingOK := row["working"].(bool)
		if len(row) != 2 || !dateOK || !workingOK {
			return cal, al.Reject(al.Invalid)
		}
		d, e := civilDay(s)
		if e != nil {
			return cal, e
		}
		if _, exists := cal.overrides[d]; exists {
			return cal, al.Reject(al.Conflict)
		}
		cal.overrides[d] = works
	}
	return cal, nil
}

func workCalendarWeekday(day int64) int64 {
	return (day%7+10)%7 + 1 // 1970-01-01 is a Thursday.
}

func (cal civilWorkCalendar) regular(day int64) bool {
	return cal.week&(uint8(1)<<(workCalendarWeekday(day)-1)) != 0
}

func civilWorkCalendarProfile(in al.Inputs) (any, error) {
	start, end, e := civilEndpoints(in)
	if e != nil {
		return nil, e
	}
	if end < start {
		return nil, al.Reject(al.Invalid)
	}
	if end-start > maxCalendarProfileDays {
		return nil, al.Reject(al.Limit)
	}
	cal, e := parseCivilWorkCalendar(in)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, int(end-start))
	for day := start; day < end; day++ {
		working, overridden := cal.overrides[day]
		source := "override"
		if !overridden {
			working = cal.regular(day)
			source = "workweek"
		}
		out = append(out, al.Inputs{"date": civilAt(day).Format(dateLayout), "weekday": workCalendarWeekday(day), "working": working, "source": source})
	}
	return out, nil
}

func civilWorkCalendarCount(in al.Inputs) (any, error) {
	start, end, e := civilEndpoints(in)
	if e != nil {
		return nil, e
	}
	cal, e := parseCivilWorkCalendar(in)
	if e != nil {
		return nil, e
	}
	sign := int64(1)
	if end < start {
		start, end, sign = end, start, -1
	}
	return sign * cal.countForward(start, end), nil
}

func (cal civilWorkCalendar) countForward(start, end int64) int64 {
	length := end - start
	count := (length / 7) * int64(bits.OnesCount8(cal.week))
	for day := end - length%7; day < end; day++ {
		if cal.regular(day) {
			count++
		}
	}
	for day, working := range cal.overrides {
		if day < start || day >= end || working == cal.regular(day) {
			continue
		}
		if working {
			count++
		} else {
			count--
		}
	}
	return count
}

func civilWorkCalendarAdd(in al.Inputs) (any, error) {
	origin, e := civilDay(in["date"].(string))
	if e != nil {
		return nil, e
	}
	cal, e := parseCivilWorkCalendar(in)
	if e != nil {
		return nil, e
	}
	days := in["days"].(int64)
	if days == 0 {
		return civilAt(origin).Format(dateLayout), nil
	}
	const maxShift = maxCivilDay - minCivilDay
	if days < -maxShift || days > maxShift {
		return nil, al.Reject(al.Limit)
	}
	var rank int64
	if days > 0 {
		rank = cal.countForward(minCivilDay, origin+1) + days
	} else {
		rank = cal.countForward(minCivilDay, origin) + days + 1
	}
	if rank < 1 || rank > cal.countForward(minCivilDay, maxCivilDay+1) {
		return nil, al.Reject(al.Limit)
	}
	lo, hi := minCivilDay, maxCivilDay
	for lo < hi {
		mid := lo + (hi-lo)/2
		if cal.countForward(minCivilDay, mid+1) < rank {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return civilAt(lo).Format(dateLayout), nil
}

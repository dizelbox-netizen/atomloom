package std

import (
	"slices"
	"sort"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const dateLayout = "2006-01-02"
const daySeconds int64 = 86400
const minCivilDay int64 = -719162
const maxCivilDay int64 = 2932896
const maxHolidays = 4096

func civilAt(day int64) time.Time { return time.Unix(day*daySeconds, 0).UTC() }

func civilDay(s string) (int64, error) {
	if len(s) != 10 {
		return 0, al.Reject(al.Invalid)
	}
	t, e := time.Parse(dateLayout, s)
	if e != nil || t.Year() < 1 || t.Format(dateLayout) != s {
		return 0, al.Reject(al.Invalid)
	}
	return t.Unix() / daySeconds, nil
}
func isWeekday(day int64) bool {
	w := (day + 3) % 7
	if w < 0 {
		w += 7
	}
	return w < 5
}
func civilHolidays(in al.Inputs) ([]int64, error) {
	raw := in["holidays"].([]any)
	if len(raw) > maxHolidays {
		return nil, al.Reject(al.Limit)
	}
	out := make([]int64, 0, len(raw))
	for _, v := range raw {
		s, ok := v.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		n, e := civilDay(s)
		if e != nil {
			return nil, e
		}
		if isWeekday(n) {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}
func workdays(lo, hi int64, holidays []int64) int64 {
	n := (hi - lo) / 7 * 5
	for i := hi - (hi-lo)%7; i < hi; i++ {
		if isWeekday(i) {
			n++
		}
	}
	a, _ := slices.BinarySearch(holidays, lo)
	b, _ := slices.BinarySearch(holidays, hi)
	return n - int64(b-a)
}
func registerCivil(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    handler
	}{
		{"civil.add_days", al.Ports{"date": al.String, "days": al.Int}, al.String, civilAdd},
		{"civil.days_between", al.Ports{"start": al.String, "end": al.String}, al.Int, civilBetween},
		{"civil.iso_week", al.Ports{"date": al.String}, al.Object, civilISO},
		{"civil.month_bounds", al.Ports{"date": al.String}, al.Object, civilMonthBounds},
		{"civil.add_months_clamped", al.Ports{"date": al.String, "months": al.Int}, al.String, civilMonths},
		{"civil.is_business_day", al.Ports{"date": al.String, "holidays": al.Array}, al.Bool, civilIsBusiness},
		{"civil.add_business_days", al.Ports{"date": al.String, "days": al.Int, "holidays": al.Array}, al.String, civilAddBusiness},
		{"civil.business_days_between", al.Ports{"start": al.String, "end": al.String, "holidays": al.Array}, al.Int, civilBusinessBetween},
	} {
		if e := add(r, op.name, op.ports, op.out, op.fn); e != nil {
			return e
		}
	}
	return nil
}
func civilAdd(in al.Inputs) (any, error) {
	d, e := civilDay(in["date"].(string))
	if e != nil {
		return nil, e
	}
	n := in["days"].(int64)
	if n < minCivilDay-d || n > maxCivilDay-d {
		return nil, al.Reject(al.Limit)
	}
	return civilAt(d + n).Format(dateLayout), nil
}
func civilEndpoints(in al.Inputs) (int64, int64, error) {
	start, e := civilDay(in["start"].(string))
	if e != nil {
		return 0, 0, e
	}
	end, e := civilDay(in["end"].(string))
	return start, end, e
}
func civilBetween(in al.Inputs) (any, error) {
	a, b, e := civilEndpoints(in)
	if e != nil {
		return nil, e
	}
	return b - a, nil
}
func civilISO(in al.Inputs) (any, error) {
	d, e := civilDay(in["date"].(string))
	if e != nil {
		return nil, e
	}
	t := civilAt(d)
	y, w := t.ISOWeek()
	weekday := (int(t.Weekday())+6)%7 + 1
	return al.Inputs{"year": int64(y), "week": int64(w), "weekday": int64(weekday)}, nil
}
func civilMonthBounds(in al.Inputs) (any, error) {
	d, e := civilDay(in["date"].(string))
	if e != nil {
		return nil, e
	}
	y, m, _ := civilAt(d).Date()
	return al.Inputs{"first": time.Date(y, m, 1, 0, 0, 0, 0, time.UTC).Format(dateLayout), "last": time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Format(dateLayout)}, nil
}
func civilMonths(in al.Inputs) (any, error) {
	d, e := civilDay(in["date"].(string))
	if e != nil {
		return nil, e
	}
	y, m, k := civilAt(d).Date()
	i := int64((y-1)*12 + int(m) - 1)
	shift := in["months"].(int64)
	if shift < -i || shift > 9999*12-1-i {
		return nil, al.Reject(al.Limit)
	}
	i += shift
	y = int(i/12) + 1
	m = time.Month(i%12 + 1)
	k = min(k, time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day())
	return time.Date(y, m, k, 0, 0, 0, 0, time.UTC).Format(dateLayout), nil
}
func civilIsBusiness(in al.Inputs) (any, error) {
	d, e := civilDay(in["date"].(string))
	if e != nil {
		return nil, e
	}
	h, e := civilHolidays(in)
	if e != nil {
		return nil, e
	}
	return workdays(d, d+1, h) == 1, nil
}
func civilAddBusiness(in al.Inputs) (any, error) {
	d, e := civilDay(in["date"].(string))
	if e != nil {
		return nil, e
	}
	h, e := civilHolidays(in)
	if e != nil {
		return nil, e
	}
	n := in["days"].(int64)
	if n == 0 {
		return civilAt(d).Format(dateLayout), nil
	}
	var span int
	var meets func(int) bool
	if n > 0 {
		span = int(maxCivilDay - d)
		if n > workdays(d+1, maxCivilDay+1, h) {
			return nil, al.Reject(al.Limit)
		}
		meets = func(i int) bool { return workdays(d+1, d+int64(i)+1, h) >= n }
	} else {
		span = int(d - minCivilDay)
		if n < -workdays(minCivilDay, d, h) {
			return nil, al.Reject(al.Limit)
		}
		meets = func(i int) bool { return -workdays(d-int64(i), d, h) <= n }
	}
	step := int64(sort.Search(span+1, meets))
	if n < 0 {
		step = -step
	}
	return civilAt(d + step).Format(dateLayout), nil
}
func civilBusinessBetween(in al.Inputs) (any, error) {
	a, b, e := civilEndpoints(in)
	if e != nil {
		return nil, e
	}
	h, e := civilHolidays(in)
	if e != nil {
		return nil, e
	}
	if a > b {
		return -workdays(b, a, h), nil
	}
	return workdays(a, b, h), nil
}

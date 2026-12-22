package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestCivilRecurrenceDates(t *testing.T) {
	r := new(al.Registry)
	if e := registerCivilRecurrence(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(anchor, lo, hi string, rule al.Inputs, exclude []any) (any, error) {
		return c.Invoke(context.Background(), "civil.recurrence_dates@1.0.0", al.Inputs{"dtstart": anchor, "window_start": lo, "window_end": hi, "schedule": rule, "exclude": exclude}, al.Limits{})
	}
	row := func(date string, i int64) al.Inputs { return al.Inputs{"date": date, "ordinal": i} }
	daily := al.Inputs{"frequency": "DAILY", "interval": int64(1), "count": int64(4)}
	weekly := al.Inputs{"frequency": "WEEKLY", "interval": int64(2), "count": int64(6), "weekdays": []any{int64(5), int64(1), int64(3)}}
	for _, tc := range []struct {
		a, l, h string
		rule    al.Inputs
		ex      []any
		want    []any
	}{
		{"2024-02-28", "2024-02-29", "2024-03-02", daily, []any{"2024-02-29"}, []any{row("2024-03-01", 3)}},
		{"2024-02-28", "2024-02-27", "2024-03-25", weekly, []any{"2024-03-13"}, []any{row("2024-02-28", 1), row("2024-03-01", 2), row("2024-03-11", 3), row("2024-03-15", 5)}},
		{"2024-12-31", "2024-12-31", "2025-01-02", daily, []any{}, []any{row("2024-12-31", 1), row("2025-01-01", 2)}},
		{"9999-12-30", "9999-12-29", "9999-12-31", daily, []any{}, []any{row("9999-12-30", 1)}},
		{"0001-01-01", "0001-01-01", "0001-01-01", daily, []any{}, []any{}},
	} {
		got, e := call(tc.a, tc.l, tc.h, tc.rule, tc.ex)
		if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("got %v/%v; want %v", got, e, tc.want)
		}
	}
	check := func(want al.Code, a, l, h string, rule al.Inputs, ex []any) {
		t.Helper()
		v, e := call(a, l, h, rule, ex)
		if v != nil || !al.Is(e, want) {
			t.Fatalf("wanted %s, got %v/%v", want, v, e)
		}
	}
	check(al.Invalid, "2024-02-28", "2024-03-01", "2024-03-02", daily, []any{"2024-02-29", "2024-02-29"})
	check(al.Invalid, "2024-02-29", "2024-03-01", "2024-03-02", weekly, []any{})
	check(al.Invalid, "2023-02-29", "2024-03-01", "2024-03-02", daily, []any{})
	check(al.Invalid, "2024-02-28", "2024-03-02", "2024-03-01", daily, []any{})
	check(al.Limit, "2024-02-28", "2024-03-01", "2035-03-01", daily, []any{})
	check(al.Limit, "2024-02-28", "2024-03-01", "2024-03-02", daily, make([]any, 4097))
	daily["count"] = int64(4097)
	check(al.Limit, "2024-02-28", "2024-03-01", "2024-03-02", daily, []any{})
	daily["count"] = int64(4)
	daily["interval"] = int64(367)
	check(al.Limit, "2024-02-28", "2024-03-01", "2024-03-02", daily, []any{})
	weekly["weekdays"] = []any{int64(3), int64(3)}
	check(al.Invalid, "2024-02-28", "2024-03-01", "2024-03-02", weekly, []any{})
}

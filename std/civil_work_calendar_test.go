package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCivilWorkCalendar(t *testing.T) {
	var r al.Registry
	if e := registerWorkCalendar(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	ctx := context.Background()
	invoke := func(name string, in al.Inputs) (any, error) {
		return c.Invoke(ctx, "civil.work_calendar_"+name+"@1.0.0", in, al.Limits{})
	}
	start, end := "2024-04-05", "2024-04-10"
	in := al.Inputs{"start": start, "end": end, "workweek": []any{int64(1), int64(2), int64(3), int64(4), int64(5)},
		"overrides": []any{al.Inputs{"date": "2024-04-06", "working": true}, al.Inputs{"date": "2024-04-08", "working": false},
			al.Inputs{"date": "2024-04-10", "working": false}}}
	row := func(date string, weekday int64, working bool, source string) any {
		return al.Inputs{"date": date, "weekday": weekday, "working": working, "source": source}
	}
	want := []any{row(start, 5, true, "workweek"), row("2024-04-06", 6, true, "override"), row("2024-04-07", 7, false, "workweek"),
		row("2024-04-08", 1, false, "override"), row("2024-04-09", 2, true, "workweek")}
	if got, e := invoke("profile", in); e != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("profile %v %v", got, e)
	}
	if got, e := invoke("count", in); e != nil || got != int64(3) {
		t.Fatalf("count %v %v", got, e)
	}
	in["start"], in["end"] = end, start
	if got, e := invoke("count", in); e != nil || got != int64(-3) {
		t.Fatalf("reverse %v %v", got, e)
	}
	if got, e := invoke("profile", in); got != nil || !al.Is(e, al.Invalid) {
		t.Fatalf("reverse profile %v %v", got, e)
	}
	in["start"], in["end"] = "1900-01-01", "1900-01-08"
	in["workweek"] = []any{int64(7)}
	in["overrides"] = []any{}
	if got, e := invoke("count", in); e != nil || got != int64(1) {
		t.Fatalf("old calendar %v %v", got, e)
	}
	in["start"], in["end"] = "0001-01-01", "9999-12-31"
	if got, e := invoke("profile", in); got != nil || !al.Is(e, al.Limit) {
		t.Fatalf("large profile %v %v", got, e)
	}
	in["overrides"] = []any{al.Inputs{"date": start, "working": false}, al.Inputs{"date": start, "working": true}}
	if got, e := invoke("count", in); got != nil || !al.Is(e, al.Conflict) {
		t.Fatalf("duplicate override %v %v", got, e)
	}
}

func TestCivilWorkCalendarAdd(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	workweek := []any{int64(1), int64(2), int64(3), int64(4), int64(5)}
	overrides := []any{al.Inputs{"date": "2024-04-06", "working": true}, al.Inputs{"date": "2024-04-08", "working": false}}
	for _, tc := range []struct {
		date  string
		shift int64
		want  string
		code  al.Code
	}{
		{"2024-04-05", 1, "2024-04-06", ""},
		{"2024-04-05", 2, "2024-04-09", ""},
		{"2024-04-07", -1, "2024-04-06", ""},
		{"2024-04-09", -2, "2024-04-05", ""},
		{"2024-04-08", 0, "2024-04-08", ""},
		{"0001-01-01", -1, "", al.Limit},
		{"9999-12-31", 1, "", al.Limit},
		{"2024-04-08", math.MinInt64, "", al.Limit},
	} {
		got, e := c.Invoke(context.Background(), "civil.work_calendar_add@1.0.0", al.Inputs{"date": tc.date, "days": tc.shift, "workweek": workweek, "overrides": overrides}, al.Limits{})
		if tc.code != "" {
			if got != nil || !al.Is(e, tc.code) {
				t.Fatalf("%+v: %v %v", tc, got, e)
			}
		} else if e != nil || got != tc.want {
			t.Fatalf("%+v: %v %v", tc, got, e)
		}
	}
	only := al.Inputs{"date": "2020-01-01", "days": int64(1), "workweek": []any{}, "overrides": []any{al.Inputs{"date": "9999-12-31", "working": true}}}
	if got, e := c.Invoke(context.Background(), "civil.work_calendar_add@1.0.0", only, al.Limits{}); e != nil || got != "9999-12-31" {
		t.Fatalf("single override: %v %v", got, e)
	}
}

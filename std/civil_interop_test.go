package std

import (
	"context"
	"math"
	"reflect"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCivilInteropAtoms(t *testing.T) {
	var r al.Registry
	if e := registerCivilInterop(&r); e != nil {
		t.Fatal(e)
	}
	if e := registerCivil(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op string, in al.Inputs) (any, error) {
		return c.Invoke(context.Background(), "civil."+op+"@1.0.0", in, al.Limits{})
	}
	iso := func(y, w, d int64) al.Inputs { return al.Inputs{"year": y, "week": w, "weekday": d} }
	ord := func(y, d int64) al.Inputs { return al.Inputs{"year": y, "day": d} }
	rangeIn := func(a, b string, step int64) al.Inputs { return al.Inputs{"start": a, "end": b, "step": step} }
	for _, p := range []struct {
		op   string
		in   al.Inputs
		want any
		code al.Code
	}{
		{"from_iso_week", iso(2020, 53, 7), "2021-01-03", ""},
		{"from_iso_week", iso(2025, 1, 1), "2024-12-30", ""},
		{"from_iso_week", iso(2021, 53, 1), nil, al.Invalid},
		{"from_iso_week", iso(1, 1, 1), "0001-01-01", ""},
		{"from_iso_week", iso(9999, 52, 5), "9999-12-31", ""},
		{"from_iso_week", iso(9999, 52, 7), nil, al.Limit},
		{"from_iso_week", iso(10000, 1, 1), nil, al.Invalid},
		{"from_iso_week", iso(2000, 1, 0), nil, al.Invalid},
		{"ordinal_day", al.Inputs{"date": "2000-02-29"}, ord(2000, 60), ""},
		{"ordinal_day", al.Inputs{"date": "1900-02-29"}, nil, al.Invalid},
		{"ordinal_day", al.Inputs{"date": "0000-01-01"}, nil, al.Invalid},
		{"from_ordinal_day", ord(2000, 366), "2000-12-31", ""},
		{"from_ordinal_day", ord(1900, 366), nil, al.Invalid},
		{"from_ordinal_day", ord(9999, 366), nil, al.Invalid},
		{"from_ordinal_day", ord(9999, 365), "9999-12-31", ""},
		{"from_ordinal_day", ord(1, 1), "0001-01-01", ""},
		{"from_ordinal_day", ord(1, 0), nil, al.Invalid},
		{"date_range", rangeIn("2024-02-27", "2024-03-02", 2), []any{"2024-02-27", "2024-02-29"}, ""},
		{"date_range", rangeIn("2024-03-02", "2024-02-27", -2), []any{"2024-03-02", "2024-02-29"}, ""},
		{"date_range", rangeIn("2024-03-01", "2024-02-27", -2), []any{"2024-03-01", "2024-02-28"}, ""},
		{"date_range", rangeIn("2024-03-01", "2024-03-01", 1), []any{}, ""},
		{"date_range", rangeIn("2024-03-01", "2024-03-01", 0), nil, al.Invalid},
		{"date_range", rangeIn("0001-01-01", "9999-12-31", math.MaxInt64), []any{"0001-01-01"}, ""},
		{"date_range", rangeIn("9999-12-31", "0001-01-01", math.MinInt64), []any{"9999-12-31"}, ""},
		{"date_range", rangeIn("2024-02-27", "2024-03-02", -1), nil, al.Invalid},
		{"date_range", rangeIn("0001-01-01", "9999-12-31", 1), nil, al.Limit},
	} {
		got, e := call(p.op, p.in)
		if p.code != "" {
			if !al.Is(e, p.code) || got != nil {
				t.Fatalf("%s want %s; got %v (%v)", p.op, p.code, got, e)
			}
		} else if e != nil || !reflect.DeepEqual(got, p.want) {
			t.Fatalf("%s want %v; got %v (%v)", p.op, p.want, got, e)
		}
	}
	start := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	atLimit := start.AddDate(0, 0, civilInteropRangeLimit).Format(dateLayout)
	got, e := call("date_range", rangeIn(start.Format(dateLayout), atLimit, 1))
	if e != nil || len(got.([]any)) != civilInteropRangeLimit {
		t.Fatal(e)
	}
	over := start.AddDate(0, 0, civilInteropRangeLimit+1).Format(dateLayout)
	if _, e = call("date_range", rangeIn(start.Format(dateLayout), over, 1)); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
	for _, date := range []string{"0001-01-01", "1900-03-01", "2000-02-29", "2021-01-03", "2024-12-31", "9999-12-31"} {
		for _, pair := range [][2]string{{"iso_week", "from_iso_week"}, {"ordinal_day", "from_ordinal_day"}} {
			x, e := call(pair[0], al.Inputs{"date": date})
			if e != nil {
				t.Fatal(date, e)
			}
			y, e := call(pair[1], x.(al.Inputs))
			if e != nil || y != date {
				t.Fatal(date, y, e)
			}
		}
	}
}

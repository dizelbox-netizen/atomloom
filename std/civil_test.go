package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCivilCalendar(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	h := []any{"2024-04-01", "2024-04-01", "2024-03-30"}
	for _, tc := range []struct {
		o    string
		in   al.Inputs
		want any
		code al.Code
	}{
		{"add_days", al.Inputs{"date": "0001-01-01", "days": int64(0)}, "0001-01-01", ""},
		{"add_days", al.Inputs{"date": "9999-12-31", "days": int64(1)}, nil, al.Limit},
		{"add_days", al.Inputs{"date": "2024-02-29", "days": int64(math.MinInt64)}, nil, al.Limit},
		{"add_days", al.Inputs{"date": "2024-02-30", "days": int64(0)}, nil, al.Invalid},
		{"add_days", al.Inputs{"date": "0000-01-01", "days": int64(0)}, nil, al.Invalid},
		{"days_between", al.Inputs{"start": "0001-01-01", "end": "9999-12-31"}, int64(3652058), ""},
		{"iso_week", al.Inputs{"date": "2021-01-01"}, al.Inputs{"year": int64(2020), "week": int64(53), "weekday": int64(5)}, ""},
		{"month_bounds", al.Inputs{"date": "2024-02-29"}, al.Inputs{"first": "2024-02-01", "last": "2024-02-29"}, ""},
		{"month_bounds", al.Inputs{"date": "9999-12-01"}, al.Inputs{"first": "9999-12-01", "last": "9999-12-31"}, ""},
		{"add_months_clamped", al.Inputs{"date": "2024-01-31", "months": int64(1)}, "2024-02-29", ""},
		{"add_months_clamped", al.Inputs{"date": "2024-03-31", "months": int64(-1)}, "2024-02-29", ""},
		{"add_months_clamped", al.Inputs{"date": "2024-03-31", "months": int64(math.MaxInt64)}, nil, al.Limit},
		{"is_business_day", al.Inputs{"date": "2024-04-01", "holidays": h}, false, ""},
		{"is_business_day", al.Inputs{"date": "1969-12-31", "holidays": []any{}}, true, ""},
		{"is_business_day", al.Inputs{"date": "2024-04-01", "holidays": []any{"2024-4-01"}}, nil, al.Invalid},
		{"is_business_day", al.Inputs{"date": "2024-04-01", "holidays": make([]any, 4097)}, nil, al.Limit},
		{"add_business_days", al.Inputs{"date": "2024-03-29", "days": int64(2), "holidays": h}, "2024-04-03", ""},
		{"add_business_days", al.Inputs{"date": "2024-04-03", "days": int64(-2), "holidays": h}, "2024-03-29", ""},
		{"add_business_days", al.Inputs{"date": "2024-03-30", "days": int64(0), "holidays": h}, "2024-03-30", ""},
		{"add_business_days", al.Inputs{"date": "0001-01-01", "days": int64(math.MinInt64), "holidays": []any{}}, nil, al.Limit},
		{"business_days_between", al.Inputs{"start": "2024-03-29", "end": "2024-04-02", "holidays": h}, int64(1), ""},
		{"business_days_between", al.Inputs{"start": "2024-04-02", "end": "2024-03-29", "holidays": h}, int64(-1), ""},
	} {
		t.Run(tc.o, func(t *testing.T) {
			got, err := c.Invoke(context.Background(), "civil."+tc.o+"@1.0.0", tc.in, al.Limits{})
			if tc.code != "" {
				if !al.Is(err, tc.code) {
					t.Fatalf("got %v want %s", err, tc.code)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v (%v), want %#v", got, err, tc.want)
			}
		})
	}
}

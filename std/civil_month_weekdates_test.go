package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestMonthWeekdates(t *testing.T) {
	compiler := al.Compiler{Atoms: Registry().Snapshot()}
	for _, c := range []struct {
		y, m, w int64
		dates   []any
	}{
		{2024, 2, 4, []any{"2024-02-01", "2024-02-08", "2024-02-15", "2024-02-22", "2024-02-29"}},
		{2023, 2, 4, []any{"2023-02-02", "2023-02-09", "2023-02-16", "2023-02-23"}},
		{1, 1, 1, []any{"0001-01-01", "0001-01-08", "0001-01-15", "0001-01-22", "0001-01-29"}},
		{9999, 12, 5, []any{"9999-12-03", "9999-12-10", "9999-12-17", "9999-12-24", "9999-12-31"}},
		{2028, 10, 7, []any{"2028-10-01", "2028-10-08", "2028-10-15", "2028-10-22", "2028-10-29"}},
		{2028, 0, 7, nil},
		{2028, 13, 7, nil},
		{2028, 1, 0, nil},
		{2028, 1, 8, nil},
		{math.MaxInt64, 1, 7, nil},
		{math.MinInt64, 1, 7, nil},
	} {
		got, err := compiler.Invoke(context.Background(), "civil.month_weekdates@1.0.0",
			al.Inputs{"year": c.y, "month": c.m, "weekday": c.w}, al.Limits{})
		if c.dates == nil {
			if err == nil || got != nil {
				t.Fatalf("invalid input accepted: %+v / %v", c, got)
			}
		} else if err != nil || !reflect.DeepEqual(got, c.dates) {
			t.Fatalf("%+v: got %v / %v", c, got, err)
		}
	}
}

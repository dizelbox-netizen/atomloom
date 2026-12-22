package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func scheduledLimit(start, end, capacity int64) al.Inputs {
	return al.Inputs{"start": start, "end": end, "capacity": capacity}
}

func TestScheduledCapacityMaintenanceShifts(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	in := al.Inputs{
		"window": wcWindow(0, 10), "default_capacity": int64(3),
		"demands":   []any{wcDemand(0, 7, 4), wcDemand(4, 10, 3)},
		"overrides": []any{scheduledLimit(5, 8, 5), scheduledLimit(2, 5, 1), scheduledLimit(8, 15, 3)},
	}
	want := []any{}
	for _, row := range [][5]int64{{0, 2, 4, 3, 1}, {2, 4, 4, 1, 3}, {4, 5, 7, 1, 6}, {5, 7, 7, 5, 2}, {7, 8, 3, 5, 0}, {8, 10, 3, 3, 0}} {
		want = append(want, al.Inputs{"start": row[0], "end": row[1], "demand": row[2], "capacity": row[3], "excess": row[4]})
	}
	profile, err := c.Invoke(context.Background(), "time.scheduled_capacity_profile@1.0.0", in, al.Limits{})
	if err != nil || !reflect.DeepEqual(profile, want) {
		t.Fatalf("maintenance profile: %#v %v", profile, err)
	}
	totals, err := c.Invoke(context.Background(), "time.scheduled_capacity_totals@1.0.0", in, al.Limits{})
	if err != nil || !reflect.DeepEqual(totals, al.Inputs{"served_unit_ticks": "28", "idle_unit_ticks": "2", "shortage_unit_ticks": "18", "overloaded_ticks": "7"}) {
		t.Fatalf("maintenance totals: %#v %v", totals, err)
	}
}

func TestScheduledCapacityExactBoundsAndRejectedOverrides(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	const low, high = int64(math.MinInt64), int64(math.MaxInt64)
	in := al.Inputs{"window": wcWindow(low, high), "demands": []any{}, "default_capacity": high,
		"overrides": []any{scheduledLimit(0, high, high), scheduledLimit(low, 0, high)}}
	got, err := c.Invoke(context.Background(), "time.scheduled_capacity_totals@1.0.0", in, al.Limits{})
	if err != nil || got.(al.Inputs)["idle_unit_ticks"] != "170141183460469231704017187605319778305" {
		t.Fatalf("full signed range: %#v %v", got, err)
	}
	in["window"] = wcWindow(0, 10)
	for _, tc := range []struct {
		rows []any
		code al.Code
	}{
		{[]any{scheduledLimit(-4, -1, 6), scheduledLimit(-3, -1, 6)}, al.Conflict},
		{[]any{scheduledLimit(2, 4, 3), scheduledLimit(2, 5, 3)}, al.Conflict},
		{[]any{scheduledLimit(0, 0, 0)}, al.Invalid},
		{[]any{scheduledLimit(0, 2, -1)}, al.Invalid},
		{[]any{al.Inputs{"start": int64(0), "end": int64(1), "capacity": "1"}}, al.Invalid},
	} {
		in["overrides"] = tc.rows
		for _, name := range []string{"time.scheduled_capacity_profile@1.0.0", "time.scheduled_capacity_totals@1.0.0"} {
			if got, err := c.Invoke(context.Background(), name, in, al.Limits{}); got != nil || !al.Is(err, tc.code) {
				t.Fatalf("%s accepted %#v: %#v %v", name, tc.rows, got, err)
			}
		}
	}
}

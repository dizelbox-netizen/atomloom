package process

import (
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestPlanIntervalSlots(t *testing.T) {
	for _, tc := range []struct {
		start, asOf, delta int64
		policy             string
		max                int
		want               IntervalSlotPlan
		code               al.Code
	}{
		{5, 16, 3, "catch_up", 2, IntervalSlotPlan{[]int64{5, 8}, 0, 11, 2}, ""},
		{5, 16, 3, "skip", 2, IntervalSlotPlan{[]int64{14}, 3, 17, 0}, ""},
		{5, 4, 3, "skip", 1, IntervalSlotPlan{[]int64{}, 0, 5, 0}, ""},
		{5, 5, 3, "skip", 1, IntervalSlotPlan{[]int64{5}, 0, 8, 0}, ""},
		{-8, -1, 3, "catch_up", 4, IntervalSlotPlan{[]int64{-8, -5, -2}, 0, 1, 0}, ""},
		{math.MinInt64, math.MaxInt64 - 2, math.MaxInt64, "skip", 2, IntervalSlotPlan{[]int64{-1}, 1, math.MaxInt64 - 1, 0}, ""},
		{math.MaxInt64, math.MaxInt64, 1, "skip", 1, IntervalSlotPlan{}, al.Limit},
		{math.MinInt64, math.MaxInt64, 1, "catch_up", 1, IntervalSlotPlan{}, al.Limit},
		{0, 0, 0, "catch_up", 1, IntervalSlotPlan{}, al.Invalid},
		{0, 0, 1, "unknown", 1, IntervalSlotPlan{}, al.Invalid},
		{0, 0, 1, "catch_up", 0, IntervalSlotPlan{}, al.Invalid},
		{0, 0, 1, "catch_up", MaxIntervalPreviewSlots + 1, IntervalSlotPlan{}, al.Limit},
	} {
		got, e := PlanIntervalSlots(tc.start, tc.asOf, tc.delta, tc.policy, tc.max)
		if tc.code != "" {
			if !reflect.DeepEqual(got, IntervalSlotPlan{}) || !al.Is(e, tc.code) {
				t.Fatal(got, e)
			}
			continue
		}
		if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("want %+v, got %+v (%v)", tc.want, got, e)
		}
	}
}

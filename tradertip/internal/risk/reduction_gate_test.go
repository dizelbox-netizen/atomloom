package risk

import (
	"reflect"
	"testing"
	"time"
)

func TestReductionGateOnlyConsistentEmptyKnownViewPasses(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, MSK)
	for _, tc := range []struct {
		view   ReductionSnapshot
		now    time.Time
		allow  bool
		reason string
	}{
		{ReductionSnapshot{}, at, false, "unreconciled_reduction_state"},
		{ReductionSnapshot{Consistent: true}, time.Time{}, false, "reduction_clock_unknown"},
		{ReductionSnapshot{Consistent: true}, at, true, ""},
	} {
		r := CheckPendingReductions(tc.view, tc.now)
		if r.Allow != tc.allow || r.Reason != tc.reason {
			t.Fatal(tc, r)
		}
	}
}

func TestReductionGatePendingAndMalformedViewsFailClosedWithoutMutation(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, MSK)
	base := PendingReduction{Ticker: "A", Lifecycle: "0", Shares: 10, Target: 0, KnownAt: at}
	good := ReductionSnapshot{Consistent: true, Pending: []PendingReduction{base}}
	if r := CheckPendingReductions(good, at); r.Allow || r.Reason != "pending_risk_reduction" {
		t.Fatal(r)
	}
	for _, name := range []string{"ticker", "lifecycle", "shares", "target", "satisfied", "unknown_clock", "future", "duplicate"} {
		t.Run(name, func(t *testing.T) {
			v := ReductionSnapshot{Consistent: true, Pending: []PendingReduction{base}}
			switch name {
			case "ticker":
				v.Pending[0].Ticker = " A "
			case "lifecycle":
				v.Pending[0].Lifecycle = ""
			case "shares":
				v.Pending[0].Shares = 0
			case "target":
				v.Pending[0].Target = -1
			case "satisfied":
				v.Pending[0].Target = 10
			case "unknown_clock":
				v.Pending[0].KnownAt = time.Time{}
			case "future":
				v.Pending[0].KnownAt = at.Add(time.Minute)
			case "duplicate":
				v.Pending = append(v.Pending, base)
			}
			before := append([]PendingReduction(nil), v.Pending...)
			r := CheckPendingReductions(v, at)
			if r.Allow || r.Reason != "unreconciled_reduction_state" || !reflect.DeepEqual(v.Pending, before) {
				t.Fatal(v, r)
			}
		})
	}
}

package exitclock

import (
	"testing"
	"time"
)

func fixture() (Limit, time.Time) {
	at := time.Date(2026, 2, 11, 17, 30, 0, 0, time.FixedZone("MSK", 10800))
	return Limit{Position{"OZON", 212, at.Add(-time.Hour), 11}, at}, at
}
func TestReplayProtectionExitClock(t *testing.T) {
	order, at := fixture()
	var i Intent
	if !i.Observe(order, at, true) {
		t.Fatal("match rejected")
	}
	if i.Observe(order, at, true) {
		t.Fatal("duplicate accepted")
	}
	known := at.Add(time.Minute)
	due, ok := i.Resolve(order, known, true, 2*time.Minute, at.Add(time.Hour))
	if !ok || !due.Equal(at.Add(3*time.Minute)) {
		t.Fatal("delay is not measured from cancellation", due)
	}
	if _, ok := i.Resolve(order, known, true, 2*time.Minute, at.Add(time.Hour)); ok {
		t.Fatal("double sale")
	}
}
func TestReplayProtectionFailClosed(t *testing.T) {
	for _, name := range []string{"fill", "partial", "owner", "later", "earlier", "expiry", "reopened", "ticker", "late", "zero", "unmatched", "noObservation", "gap"} {
		t.Run(name, func(t *testing.T) {
			order, at := fixture()
			known, end, delay, expired := at.Add(time.Minute), at.Add(30*time.Minute), 2*time.Minute, true
			var i Intent
			if name == "gap" {
				at = at.Add(-3 * time.Minute)
			}
			if name != "noObservation" && !i.Observe(order, at, name != "unmatched") {
				t.Fatal("test setup")
			}
			switch name {
			case "fill":
				expired = false
			case "partial":
				order.Shares--
			case "owner":
				order.Strategy++
			case "later":
				known = known.Add(time.Minute)
			case "earlier":
				known = known.Add(-time.Minute)
			case "expiry":
				order.Eligible = order.Eligible.Add(time.Minute)
			case "reopened":
				order.Opened = order.Opened.Add(time.Minute)
			case "ticker":
				order.Symbol = "SBER"
			case "late":
				end = known.Add(delay)
			case "zero":
				delay = 0
			}
			if _, ok := i.Resolve(order, known, expired, delay, end); ok || !i.Observed.IsZero() {
				t.Fatal("unsafe fallback")
			}
		})
	}
}
func TestReplayProtectionSchedule(t *testing.T) {
	for _, v := range []struct {
		at, step, lag int
		yes           bool
	}{{1048, 30, 2, true}, {1047, 30, 2, false}, {1050, 30, 2, false}, {15, 5, 5, true}, {600, 1440, 2, false}, {600, 0, 2, false}, {-1, 5, 5, false}} {
		if CrossesClose(v.at, v.step, v.lag) != v.yes {
			t.Error(v)
		}
	}
	order, at := fixture()
	var i Intent
	if i.Observe(order, at.Add(time.Minute), true) || i.Observe(order, at.Add(-6*time.Minute), true) {
		t.Fatal("time travel")
	}
}

package firstentry

import (
	"math"
	"testing"
	"time"
)

func TestObservationWindow(t *testing.T) {
	start := time.Date(2026, 11, 30, 10, 0, 0, 0, moscow)
	for _, m := range []string{"wait", "advance", "dip", "recover"} {
		t.Run(m, func(t *testing.T) {
			var b Book
			tick := func(n int, px float64) string {
				return b.Reason(m, "A", 45, start.Add(time.Duration(n)*time.Minute), px, time.Time{}, nil)
			}
			if tick(0, 100) != "observe" || tick(14, 99.2) != "tooSoon" {
				t.Fatal("initial window")
			}
			if b.Reason(m, "B", 45, start.Add(15*time.Minute), 101, time.Time{}, nil) != "observe" {
				t.Fatal("cross ticker")
			}
			price := map[string]float64{"wait": 100, "advance": 100.8, "dip": 99.2, "recover": 99.4976}[m]
			if b.Reason(m, "A", 77, start.Add(15*time.Minute), price, time.Time{}, nil) != "" {
				t.Fatal("equality or new strategy")
			}
			if tick(15, price) != "invalid" || tick(12, price) != "invalid" {
				t.Fatal("time regression")
			}
			if tick(90, price) != "" || tick(91, price) != "observe" {
				t.Fatal("expiry")
			}
			if b.Reason(m, "A", 77, start.Add(92*time.Minute), price, start.Add(91*time.Minute), nil) != "" {
				t.Fatal("real sale should bypass probe")
			}
		})
	}
}

func TestRecoveryNeedsEarlierDip(t *testing.T) {
	start := time.Date(2026, 11, 30, 22, 30, 0, 0, moscow)
	var b Book
	for _, step := range []struct {
		n   int
		px  float64
		why string
	}{
		{0, 100, "observe"}, {15, 99.2, "noDip"}, {30, 99.49, "noRecovery"}, {45, 100.1, "noRecovery"}, {60, 99.5, ""}, {90, 99.9, "observe"},
	} {
		if got := b.Reason("recover", "T", 1, start.Add(time.Duration(step.n)*time.Minute), step.px, time.Time{}, nil); got != step.why {
			t.Fatalf("%v got %q", step, got)
		}
	}
}

func TestShadowClock(t *testing.T) {
	now := time.Date(2026, 11, 30, 15, 0, 0, 0, moscow)
	last := Sale{now.Add(-2 * time.Hour).Unix(), 17, true}
	later := Sale{now.Unix(), 8, false}
	h := History{"A": {last, later, {now.Unix() + 60, 17, true}}}
	var b Book
	why := func(m string, at time.Time, id uint64) string { return b.Reason(m, "A", id, at, 100, time.Time{}, h) }
	if why("same", now, 17) != "" || why("same", now, 8) != "otherStrategy" || why("winner", now, 8) != "" {
		t.Fatal("boundary")
	}
	if why("shadow", now.Add(time.Minute), 17) != "" || why("winner", now.Add(time.Minute), 17) != "notPositive" {
		t.Fatal("future sale used")
	}
	if why("winner", now.Add(-2*time.Hour), 17) != "noSale" {
		t.Fatal("same instant")
	}
	h["A"] = []Sale{last}
	if why("winner", now, 8) != "" || why("winner", now.Add(time.Second), 17) != "noSale" {
		t.Fatal("expired")
	}
	h["A"] = []Sale{{time.Date(2026, 11, 30, 23, 59, 0, 0, moscow).Unix(), 17, true}}
	if why("winner", time.Date(2026, 12, 1, 0, 0, 0, 0, moscow), 17) != "noSale" {
		t.Fatal("MSK date")
	}
}

func TestRejectInvalid(t *testing.T) {
	var b Book
	for _, p := range []float64{0, -1, math.NaN(), math.Inf(1)} {
		if b.Reason("advance", "X", 7, time.Unix(1, 0), p, time.Time{}, nil) != "invalid" {
			t.Fatal("invalid price")
		}
	}
	if b.Reason("wait", "X", 7, time.Unix(1, 0), 1, time.Unix(2, 0), nil) != "invalid" {
		t.Fatal("future close")
	}
}

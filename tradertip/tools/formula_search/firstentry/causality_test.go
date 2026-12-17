package firstentry

import (
	"testing"
	"time"
)

func TestFutureSaleDoesNotAffectDecision(t *testing.T) {
	start := time.Date(2026, 11, 30, 10, 0, 0, 0, moscow)
	tape := []Sale{
		{start.Unix(), 7, true},
		{start.Add(25 * time.Minute).Unix(), 4, false},
		{start.Add(72 * time.Minute).Unix(), 4, true},
	}
	for minute := -1; minute <= 200; minute++ {
		at := start.Add(time.Duration(minute) * time.Minute)
		var known []Sale
		for _, ev := range tape {
			if ev.KnownAt < at.Unix() {
				known = append(known, ev)
			}
		}
		alt := append([]Sale{}, known...)
		alt = append(alt, Sale{at.Unix(), 7, false}, Sale{at.Unix() + 1, 4, true})
		for _, mode := range []string{"shadow", "winner", "same"} {
			for _, id := range []uint64{4, 7} {
				check := func(events []Sale) string {
					var b Book
					return b.Reason(mode, "X", id, at, 100, time.Time{}, History{"X": events})
				}
				if check(known) != check(alt) || check(known) != check(tape) {
					t.Fatalf("future affected %s at minute %d for %d", mode, minute, id)
				}
			}
		}
	}
}

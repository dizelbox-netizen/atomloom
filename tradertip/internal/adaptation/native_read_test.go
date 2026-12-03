package adaptation

import (
	"testing"
	"time"
)

func TestNativeBlockingRulesHandCalculatedBoundaries(t *testing.T) {
	cfg := Config{Streak: 2, Scale: .5, BlockWR: .5, MinTrades: 2}
	for _, tc := range []struct {
		name                          string
		value                         Statistic
		present, needs, invalid, want bool
	}{
		{"two losses, 1/3 wins", Statistic{N: 3, Wins: 1, PnL: -10}, true, false, false, true},
		{"equal win rate", Statistic{N: 4, Wins: 2, PnL: -10}, true, false, false, false},
		{"only one loss", Statistic{N: 2, Wins: 1, PnL: -10}, true, false, false, false},
		{"flat pnl", Statistic{N: 3, Wins: 1}, true, false, false, false},
		{"positive pnl", Statistic{N: 3, Wins: 1, PnL: 1}, true, false, false, false},
		{"unknown ticker", Statistic{}, false, false, false, false},
		{"quarantined", Statistic{}, false, true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := BlocksTicker(cfg, tc.needs, tc.invalid, tc.value, tc.present); got != tc.want {
				t.Fatal(got, tc.want)
			}
		})
	}
	if NativeScale(cfg, false, false, 1) != 1 || NativeScale(cfg, false, false, 2) != .5 || NativeScale(cfg, true, false, 0) != 0 {
		t.Fatal("native scale boundary changed")
	}
}

func TestNativeReadDisabledQuarantineDiffersFromCandidatePolicy(t *testing.T) {
	s := fixture(t)
	a := s.state
	a.Config.Streak, a.Config.BlockWR = 0, 0
	a.State.NeedsRebuild = true
	view, err := Capture(a.Config, a.State)
	if err != nil {
		t.Fatal(err)
	}
	at := a.State.LatestOutcomeAt.Add(time.Second)
	blocked, scale, err := view.ReadNative("A", at)
	if err != nil || blocked || scale != 1 || !view.Evaluate("A", at).Blocked {
		t.Fatal("native disabled semantics or candidate fail-closed policy changed", blocked, scale, err)
	}
	if _, _, err := view.ReadNative("A", a.State.LatestOutcomeAt.Add(-time.Nanosecond)); err == nil {
		t.Fatal("future outcomes accepted")
	}
	if _, _, err := (*Snapshot)(nil).ReadNative("A", at); err == nil {
		t.Fatal("absent native view accepted")
	}
}

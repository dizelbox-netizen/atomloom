package adaptation

import (
	"fmt"
	"time"
)

// BlocksTicker preserves the native controller's blocking contract, including
// a disabled controller with quarantined history. Evaluate remains a separate
// conservative candidate API; it must not silently replace this native read.
func BlocksTicker(c Config, needsRebuild, configInvalid bool, value Statistic, present bool) bool {
	if needsRebuild {
		return configInvalid || c.Streak > 0 || c.BlockWR > 0
	}
	if c.BlockWR <= 0 || !present || value.N-value.Wins < c.MinTrades || value.PnL >= 0 {
		return false
	}
	return float64(value.Wins)/float64(value.N) < c.BlockWR
}

func NativeScale(c Config, needsRebuild, configInvalid bool, streak int) float64 {
	enabled := configInvalid || c.Streak > 0 || c.BlockWR > 0
	if configInvalid || needsRebuild && enabled {
		return 0
	}
	if c.Streak > 0 && streak >= c.Streak {
		return c.Scale
	}
	return 1
}

// ReadNative replays the original read, not a release or a new inference policy.
// Clocks cover all outcomes, the session reset and explicit ticker resets.
func (s *Snapshot) ReadNative(ticker string, at time.Time) (blocked bool, scale float64, err error) {
	if !s.AvailableAt(at) {
		return false, 0, fmt.Errorf("adaptive native state not available at read time")
	}
	a := s.state
	v, present := a.State.Tickers[ticker]
	return BlocksTicker(a.Config, a.State.NeedsRebuild, a.State.ConfigInvalid, v, present),
		NativeScale(a.Config, a.State.NeedsRebuild, a.State.ConfigInvalid, a.State.LossStreak), nil
}

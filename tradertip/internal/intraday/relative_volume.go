package intraday

import (
	"time"

	"tradertip/internal/moex"
)

const (
	RVOLWarmupBars       = 12
	RVOLHistoryMissing   = "rvol_history_missing"
	RVOLWindowIncomplete = "rvol_window_incomplete"
	RVOLReferenceZero    = "rvol_reference_zero"
)

// RelativeVolume compares the last five observed volumes with the previous
// five after the engine's 12-bar warmup. Declared intraday bars must be
// consecutive. Daily and undeclared intervals retain the observation count.
func RelativeVolume(candles []moex.Candle, intervalMinutes int) (value float64, issue string) {
	const window = 5
	if len(candles) < RVOLWarmupBars {
		return 0, RVOLHistoryMissing
	}
	tail := candles[len(candles)-2*window:]
	if intervalMinutes > 0 && intervalMinutes < 24*60 {
		step := time.Duration(intervalMinutes) * time.Minute
		for i, bar := range tail {
			if bar.Begin.IsZero() || (i > 0 && bar.Begin.Sub(tail[i-1].Begin) != step) {
				return 0, RVOLWindowIncomplete
			}
		}
	}
	var earlier, recent float64
	for i := 0; i < window; i++ {
		earlier += float64(tail[i].Volume)
		recent += float64(tail[i+window].Volume)
	}
	if earlier <= 0 {
		return 0, RVOLReferenceZero
	}
	return recent / earlier, ""
}

// Package liquidity sizes an experimental long entry from completed minutes.
// The simulator remains responsible for cash, minimum notional and fills.
package liquidity

import (
	"time"
	"tradertip/internal/moex"
)

// PriorLimit returns whole shares. Passing the decision timestamp separately
// makes an accidentally supplied future candle invalidate the order.
func PriorLimit(closed []moex.Candle, at time.Time, width, lot int) int {
	if (width != 5 && width != 15) || lot <= 0 || len(closed) < width || at.IsZero() {
		return 0
	}
	var sum int
	for i := 1; i <= width; i++ {
		b := closed[len(closed)-i]
		if !b.Begin.Add(time.Duration(i)*time.Minute).Equal(at) || b.Volume <= 0 || b.Volume > int(^uint(0)>>1)-sum {
			return 0
		}
		sum += b.Volume
	}
	return sum / width / 400 / lot * lot
}

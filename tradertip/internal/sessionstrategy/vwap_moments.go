package sessionstrategy

import (
	"math"

	"tradertip/internal/moex"
)

// For observed turnover, weighted Welford measures dispersion of bar-average
// prices. Candle totals cannot recover the variance of individual trades.
type vwapMoments struct {
	mean, weight, m2, cash float64
}

func (m *vwapMoments) observe(c moex.Candle, observed bool, minSigma float64) (level, sigma, z float64, ok bool) {
	volume := float64(c.Volume)
	price := c.High/3 + c.Low/3 + c.Close/3
	if observed {
		if volume > (1<<53)-m.weight {
			return 0, 0, 0, false
		}
		price = c.TradedValue / volume
		m.cash += c.TradedValue
	}
	m.weight += volume
	delta := price - m.mean
	m.mean += delta * (volume / m.weight)
	m.m2 += volume * delta * (price - m.mean)
	level = m.mean
	if observed {
		level = m.cash / m.weight
	}
	sigma = math.Max(math.Sqrt(math.Max(0, m.m2/m.weight)), level*minSigma)
	z = (c.Close - level) / sigma
	ok = finite(level) && finite(m.weight) && finite(m.m2) && finite(sigma) && finite(z) && level > 0 && sigma > 0
	return
}

func vwapPriorLiquidity(bars []moex.Candle, observed bool) (meanVolume, meanTurnover float64) {
	for _, c := range bars {
		volume := float64(c.Volume)
		meanVolume += volume
		if observed {
			meanTurnover += c.TradedValue
		} else {
			meanTurnover += c.Close * volume
		}
	}
	count := float64(len(bars))
	return meanVolume / count, meanTurnover / count
}

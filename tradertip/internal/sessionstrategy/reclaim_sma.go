package sessionstrategy

import (
	"math/big"
	"strconv"
)

// reclaimPriceToMean compares the last price with the window mean in exact
// decimal arithmetic. OHLC floats are interpreted by their shortest lossless
// decimal representation, as in the stored JSON. No epsilon changes a strict
// inequality or makes equality an upward cross. Displayed SMA remains float64.
func reclaimPriceToMean(prices []float64, window int) (int, bool) {
	if window <= 0 || len(prices) < window {
		return 0, false
	}
	var sum, value, scaled, count big.Rat
	for _, price := range prices[len(prices)-window:] {
		if !finite(price) || price <= 0 {
			return 0, false
		}
		if _, ok := value.SetString(strconv.FormatFloat(price, 'f', -1, 64)); !ok {
			return 0, false
		}
		sum.Add(&sum, &value)
	}
	count.SetInt64(int64(window))
	scaled.Mul(&value, &count)
	return scaled.Cmp(&sum), true
}

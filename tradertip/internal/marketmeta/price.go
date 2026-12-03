package marketmeta

import (
	"math"
	"math/big"
	"strconv"
)

func decimalPriceValue(value float64) *big.Rat {
	r, _ := new(big.Rat).SetString(strconv.FormatFloat(value, 'f', -1, 64))
	return r
}

// SyntheticAdversePrice models a price penalty, not a submitted limit or an
// executable quote. A buy rounds UP and a sell DOWN after applying bias and
// half-spread/slippage once, using their exact declared decimal values.
// Commission remains separate. Coverage/source authority is checked by callers.
func (s *Snapshot) SyntheticAdversePrice(price, bias, spread, slippage float64, buy bool) (float64, string) {
	if s == nil {
		return 0, "execution_tick_unavailable"
	}
	return syntheticAdversePrice(s.tick, price, bias, spread, slippage, buy)
}

// SyntheticAdversePriceOnTick uses an observed price increment in the same
// calculation used for dated instrument snapshots in the simulator.
func SyntheticAdversePriceOnTick(tick, price, bias, spread, slippage float64, buy bool) (float64, string) {
	if tick <= 0 || math.IsNaN(tick) || math.IsInf(tick, 0) {
		return 0, "execution_tick_unavailable"
	}
	return syntheticAdversePrice(decimalPriceValue(tick), price, bias, spread, slippage, buy)
}

func syntheticAdversePrice(tick *big.Rat, price, bias, spread, slippage float64, buy bool) (float64, string) {
	if tick == nil || tick.Sign() <= 0 {
		return 0, "execution_tick_unavailable"
	}
	if price <= 0 || math.IsNaN(price) || math.IsInf(price, 0) {
		return 0, "invalid_execution_price"
	}
	for _, cost := range []float64{bias, spread, slippage} {
		if cost < 0 || cost >= 1 || math.IsNaN(cost) || math.IsInf(cost, 0) {
			return 0, "invalid_execution_cost"
		}
	}
	one := big.NewRat(1, 1)
	friction := new(big.Rat).Add(decimalPriceValue(spread), decimalPriceValue(slippage))
	if friction.Cmp(one) >= 0 {
		return 0, "invalid_execution_cost"
	}
	biasFactor, costFactor := new(big.Rat), new(big.Rat)
	if buy {
		biasFactor.Add(one, decimalPriceValue(bias))
		costFactor.Add(one, friction)
	} else {
		biasFactor.Sub(one, decimalPriceValue(bias))
		costFactor.Sub(one, friction)
	}
	adjusted := new(big.Rat).Mul(decimalPriceValue(price), biasFactor)
	adjusted.Mul(adjusted, costFactor)
	return roundPriceToTick(adjusted, tick, buy)
}

// SyntheticPriceLimit rounds a maximum buy price down or a minimum sell
// price up. This preserves the declared tolerance before cash reservation.
func (s *Snapshot) SyntheticPriceLimit(reference, tolerance float64, buy bool) (float64, string) {
	if s == nil || s.tick == nil || s.tick.Sign() <= 0 {
		return 0, "execution_tick_unavailable"
	}
	if reference <= 0 || math.IsNaN(reference) || math.IsInf(reference, 0) {
		return 0, "invalid_execution_price"
	}
	if tolerance < 0 || tolerance >= 1 || math.IsNaN(tolerance) || math.IsInf(tolerance, 0) {
		return 0, "invalid_liquidity_entry_bound"
	}
	factor := big.NewRat(1, 1)
	if buy {
		factor.Add(factor, decimalPriceValue(tolerance))
	} else {
		factor.Sub(factor, decimalPriceValue(tolerance))
	}
	return roundPriceToTick(new(big.Rat).Mul(decimalPriceValue(reference), factor), s.tick, !buy)
}

func roundPriceToTick(price, tick *big.Rat, roundUp bool) (float64, string) {
	steps := new(big.Rat).Quo(price, tick)
	count, remainder := new(big.Int).QuoRem(steps.Num(), steps.Denom(), new(big.Int))
	if roundUp && remainder.Sign() > 0 {
		count.Add(count, big.NewInt(1))
	}
	if count.Sign() <= 0 {
		return 0, "nonpositive_tick_price"
	}
	rounded := new(big.Rat).Mul(new(big.Rat).SetInt(count), tick)
	result, _ := rounded.Float64()
	// The legacy simulator stores float64. Require its shortest decimal to
	// preserve this grid price exactly; do not silently round to another tick.
	if result <= 0 || math.IsInf(result, 0) || math.IsNaN(result) || decimalPriceValue(result).Cmp(rounded) != 0 {
		return 0, "unrepresentable_tick_price"
	}
	return result, ""
}

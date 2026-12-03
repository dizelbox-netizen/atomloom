package moex

import "math"

const (
	// VolumeShares retains the pre-existing canonical in-memory share contract.
	// It does not certify the provenance of legacy raw or CSV files.
	VolumeShares  = ""
	VolumeLots    = "lots"
	VolumeUnknown = "unknown"
)

// ValidShareVolume defines the nonnegative integer range kept exact by float64
// consumers. It validates a count, not its unit or source provenance.
func ValidShareVolume(volume int) bool { return volume >= 0 && uint64(volume) <= 1<<53 }

// ShareVolumeIssue guards consumers that require actual share counts. Unknown
// units never become zeros that a disabled/optional liquidity gate can admit.
func ShareVolumeIssue(cs []Candle) string {
	for _, c := range cs {
		if c.VolumeUnit != VolumeShares {
			return "candle_volume_unit_not_shares"
		}
		if !ValidShareVolume(c.Volume) {
			return "candle_volume_not_exact_nonnegative"
		}
	}
	return ""
}

// TurnoverValuesEqual compares two nonnegative cash totals (or unit prices)
// within the relative tolerance used for ISS floating-point representation.
func TurnoverValuesEqual(a, b float64) bool {
	return a >= 0 && a <= math.MaxFloat64 && b >= 0 && b <= math.MaxFloat64 &&
		math.Abs(a-b) <= 1e-9*math.Max(a, b)
}

// TradedValueIssue checks the relationship between three observed fields.
// It does not establish the currency or historical authenticity of the source.
func TradedValueIssue(c Candle) string {
	if c.VolumeUnit != VolumeShares || !ValidShareVolume(c.Volume) {
		return "observed_turnover_share_volume_invalid"
	}
	if !(c.TradedValue >= 0 && c.TradedValue <= math.MaxFloat64) {
		return "observed_turnover_invalid"
	}
	if c.Volume == 0 {
		if c.TradedValue > 0 {
			return "observed_turnover_without_volume"
		}
		return ""
	}
	if c.TradedValue == 0 {
		return "observed_turnover_missing"
	}
	avg := c.TradedValue / float64(c.Volume)
	aboveLow := avg >= c.Low || TurnoverValuesEqual(avg, c.Low)
	belowHigh := avg <= c.High || TurnoverValuesEqual(avg, c.High)
	if !aboveLow || !belowHigh {
		return "observed_turnover_outside_ohlc"
	}
	return ""
}

func (c Candle) hasConsistentTradedValue() bool {
	if c.Volume == 0 {
		return c.TradedValue == 0
	}
	return c.TradedValue > 0 && c.TradedValue <= math.MaxFloat64
}

// AddVolume combines counts and cash turnover within one source. A partial
// turnover total is discarded. Mixed units and count overflow invalidate both.
func (c *Candle) AddVolume(other Candle) {
	if c.VolumeUnit != other.VolumeUnit || c.Volume < 0 || other.Volume < 0 || other.Volume > int(^uint(0)>>1)-c.Volume {
		c.Volume, c.VolumeUnit, c.TradedValue = 0, VolumeUnknown, 0
		return
	}
	sum := c.TradedValue + other.TradedValue
	if c.hasConsistentTradedValue() && other.hasConsistentTradedValue() && sum <= math.MaxFloat64 {
		c.TradedValue = sum
	} else {
		c.TradedValue = 0
	}
	c.Volume += other.Volume
}

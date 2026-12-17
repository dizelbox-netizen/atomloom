package profitlock

// Arm after a one percent price move. A lower close must follow a trade high,
// or a lower executable bid must follow a bid. Do not compare a trade with a
// lower bid just because the spread is nonzero. Costs use actual entry fees.
const ArmMove = 0.01

func Pullback(entry, high, current, tick, netReturn float64) State {
	if !finite(entry) || !finite(high) || !finite(current) || !finite(netReturn) || !finite(tick) ||
		entry <= 0 || tick <= 0 || current <= 0 || high < current {
		return Unavailable
	}
	if high < entry*(1+ArmMove)-tick*1e-8 {
		return Waiting
	}
	if high-current < tick*(1-1e-8) {
		return Armed
	}
	if netReturn < MinExit {
		return BelowFloor
	}
	return Triggered
}

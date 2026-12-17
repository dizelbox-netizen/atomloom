// Package profitlock decides whether a confirmed long position has given
// back enough of its net gain to request a bounded exit. It cannot trade.
package profitlock

import "math"

type State string

const (
	Unavailable State = "unavailable"
	Waiting     State = "waiting"
	Armed       State = "armed"
	Triggered   State = "triggered"
	BelowFloor  State = "below_floor"
)

// Returns use fractions of the filled entry value, after both sides' costs.
const (
	Activation = 0.005
	Giveback   = 0.0025
	MinExit    = 0.001
)

func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

// Check compares the best confirmed close since the fill with the current
// mark. An existing strategy exit or risk reduction always takes precedence.
func Check(peak, current float64) State {
	if !finite(peak) || !finite(current) || peak < current {
		return Unavailable
	}
	if peak < Activation {
		return Waiting
	}
	if current < MinExit {
		return BelowFloor
	}
	if current <= peak-Giveback {
		return Triggered
	}
	return Armed
}

package main

import (
	"math"
	"time"
)

// Saturation preserves a configured pause when multiplication exceeds the
// duration representation. Round up rather than shorten fractional nanoseconds.
func policyCooldownDuration(base time.Duration, multiplier float64) time.Duration {
	if base <= 0 || multiplier == 0 {
		return base
	}
	if math.IsNaN(multiplier) || math.IsInf(multiplier, 0) || multiplier < 1 {
		return time.Duration(math.MaxInt64)
	}
	n := float64(base) * multiplier
	if n >= float64(math.MaxInt64) {
		return time.Duration(math.MaxInt64)
	}
	return time.Duration(math.Ceil(n))
}

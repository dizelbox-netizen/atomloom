package profitlock

import (
	"math"
	"testing"
)

func TestNetThresholds(t *testing.T) {
	for _, c := range []struct {
		peak, now float64
		want      State
	}{
		{math.NaN(), 0, Unavailable}, {.1, math.Inf(-1), Unavailable}, {.003, .004, Unavailable},
		{.00499, .001, Waiting}, {-.001, -.01, Waiting}, {.005, .005, Armed}, {.008, .008, Armed},
		{.005, .00251, Armed}, {.005, .0025, Triggered}, {.008, .001, Triggered}, {.009, .000999, BelowFloor},
		{.012, -.001, BelowFloor}, {.012, .011, Armed},
	} {
		if got := Check(c.peak, c.now); got != c.want {
			t.Errorf("%v: %s", c, got)
		}
	}
}

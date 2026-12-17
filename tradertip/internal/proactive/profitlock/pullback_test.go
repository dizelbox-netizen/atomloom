package profitlock

import (
	"math"
	"testing"
)

func TestPullback(t *testing.T) {
	for _, c := range []struct {
		peak, last, net float64
		want            State
	}{
		{100.99, 100.25, .0015, Waiting}, {101, 101, .008, Armed}, {101, 100.99, .008, Triggered},
		{101.5, 101.49, .013, Triggered}, {101.5, 101.499, .013, Armed},
		{101.5, 100.05, -.0005, BelowFloor}, {102, 100.25, .001, Triggered},
		{101, 102, .01, Unavailable}, {math.NaN(), 101, .008, Unavailable},
	} {
		if got := Pullback(100, c.peak, c.last, .01, c.net); got != c.want {
			t.Errorf("%v: %s", c, got)
		}
	}
}

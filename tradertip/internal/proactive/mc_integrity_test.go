package proactive

import (
	"math"
	"testing"
)

func TestMCNumericsInvalidSampleAndResourcesAreUnavailable(t *testing.T) {
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), 0, -1} {
		in := make([]float64, 50)
		for i := range in {
			in[i] = 1
		}
		in[10] = bad
		r := RunMC(in, 100, 78, .01, .02, true, 7)
		if r.Available || r.Issue == "" || r.NSim != 0 {
			t.Fatal("invalid sample claimed a simulation", r)
		}
	}
	in := make([]float64, 50)
	for i := range in {
		in[i] = 1
	}
	for _, n := range []int{0, -1, 2000000000} {
		if r := RunMC(in, n, 78, .01, .02, true, 7); r.Available || r.Issue == "" {
			t.Fatal("invalid simulation budget", r)
		}
	}
	for _, stop := range []float64{0, -1, 1, math.NaN(), math.Inf(1)} {
		if r := RunMC(in, 100, 78, stop, .02, true, 7); r.Available {
			t.Fatal("invalid barrier accepted")
		}
	}
}

func TestMCNumericsFlatNoHitAndConstantBarrierPathsAreExact(t *testing.T) {
	for _, x := range []struct {
		ratio  float64
		long   bool
		stop   float64
		median float64
	}{{1, true, 0, 0}, {.99, true, 1, -.01}, {1.01, true, 0, .02}, {1.01, false, 1, -.01}, {.99, false, 0, .02}} {
		in := make([]float64, 50)
		for i := range in {
			in[i] = x.ratio
		}
		r := RunMC(in, 100, 78, .01, .02, x.long, 7)
		if !r.Available || r.PStop != x.stop || r.Med != x.median {
			t.Fatal("constant path differs from hand calculation", x, r)
		}
	}
}

func TestMCBarrierFractionsUseCapturedATRAndDeclaredFallback(t *testing.T) {
	// Captured ATR=2 and price=200: 1 ATR stop=1%, 3 ATR take=3%.
	br := entryExitFixture(t).Branch()
	stop, take := MCBarrierFractions(200, br, .05)
	if stop != .01 || take != .03 {
		t.Fatal("captured branch distances replaced", stop, take)
	}
	stop, take = MCBarrierFractions(200, nil, .05)
	if stop != .05 || take != .10 {
		t.Fatal("declared fallback differs", stop, take)
	}
}

package marketmeta

import (
	"math"
	"reflect"
	"sync"
	"testing"
)

func TestSyntheticPriceHandCalculatedAdverseTicks(t *testing.T) {
	s := declaredFixture(t, func(d *Declaration) { d.Tick = "0.5" })
	for _, tc := range []struct {
		price, bias, spread, slip float64
		buy                       bool
		want                      float64
	}{
		{100, 0, .0001, 0, true, 100.5}, {100, 0, .0001, 0, false, 99.5},
		{125, .01, .002, .003, true, 127}, {125, .01, .002, .003, false, 123},
		{100.5, 0, 0, 0, true, 100.5}, {100.5, 0, 0, 0, false, 100.5},
	} {
		got, failure := s.SyntheticAdversePrice(tc.price, tc.bias, tc.spread, tc.slip, tc.buy)
		if failure != "" || got != tc.want || !s.OnPriceGrid(got) {
			t.Fatalf("hand calculation %+v got=%g reason=%s", tc, got, failure)
		}
	}
}

func TestSyntheticPriceExactDecimalBoundaryDoesNotAddPhantomTick(t *testing.T) {
	s := declaredFixture(t, func(d *Declaration) { d.Tick = "0.01" })
	for _, tc := range []struct {
		buy  bool
		want float64
	}{{true, 100.01}, {false, 99.99}} {
		got, why := s.SyntheticAdversePrice(100, 0, .0001, 0, tc.buy)
		if why != "" || got != tc.want {
			t.Fatal("decimal boundary widened by a phantom tick", got, why)
		}
	}
	s = declaredFixture(t, func(d *Declaration) { d.Tick = "0.1" })
	if got, why := s.SyntheticAdversePrice(.3, 0, 0, 0, true); why != "" || got != .3 {
		t.Fatal("zero-cost decimal grid changed", got, why)
	}
}

func TestSyntheticLimitRoundsTowardTighterTolerance(t *testing.T) {
	s := declaredFixture(t, func(d *Declaration) { d.Tick = "0.05" })
	for _, tc := range []struct {
		dist float64
		buy  bool
		want float64
	}{
		{.0103, true, 101}, {.0103, false, 99},
		{.0105, true, 101.05}, {.0105, false, 98.95},
		{0, true, 100}, {0, false, 100},
	} {
		got, reason := s.SyntheticPriceLimit(100, tc.dist, tc.buy)
		if reason != "" || got != tc.want || !s.OnPriceGrid(got) {
			t.Fatalf("wrong tick and limit direction for %+v: %g %s", tc, got, reason)
		}
	}
	for _, tolerance := range []float64{-1, 1, math.NaN(), math.Inf(1)} {
		if got, reason := s.SyntheticPriceLimit(100, tolerance, true); got != 0 || reason != "invalid_liquidity_entry_bound" {
			t.Fatal("invalid tolerance accepted", tolerance, got, reason)
		}
	}
}

func TestSyntheticPriceRejectsInvalidCostsAndPrices(t *testing.T) {
	s := declaredFixture(t, nil)
	for _, price := range []float64{0, -1, math.NaN(), math.Inf(1), math.Inf(-1)} {
		if got, why := s.SyntheticAdversePrice(price, 0, 0, 0, true); why != "invalid_execution_price" || got != 0 {
			t.Fatal(got, why)
		}
	}
	for _, invalid := range []float64{-1, 1, math.NaN(), math.Inf(1)} {
		for _, which := range []int{0, 1, 2} {
			cost := []float64{0, 0, 0}
			cost[which] = invalid
			if got, why := s.SyntheticAdversePrice(100, cost[0], cost[1], cost[2], true); why != "invalid_execution_cost" || got != 0 {
				t.Fatal("invalid costs accepted", got, why)
			}
		}
	}
	if _, why := s.SyntheticAdversePrice(100, 0, .2, .8, true); why != "invalid_execution_cost" {
		t.Fatal(why)
	}
	var missing *Snapshot
	if _, why := missing.SyntheticAdversePrice(100, 0, 0, 0, true); why != "execution_tick_unavailable" {
		t.Fatal(why)
	}
}

func TestSyntheticPriceCannotLoseGridInFloatStorage(t *testing.T) {
	s := declaredFixture(t, func(d *Declaration) { d.Tick = "0.000000000000000001" })
	if got, why := s.SyntheticAdversePrice(100, 0, 0, 1e-18, true); why != "unrepresentable_tick_price" || got != 0 {
		t.Fatal("float storage silently erased a tick", got, why)
	}
	if got, why := s.SyntheticAdversePrice(math.MaxFloat64, 0, 0, .5, true); why != "unrepresentable_tick_price" || got != 0 {
		t.Fatal(got, why)
	}
	s = declaredFixture(t, func(d *Declaration) { d.Tick = "0.5" })
	if got, why := s.SyntheticAdversePrice(.1, 0, 0, 0, false); why != "nonpositive_tick_price" || got != 0 {
		t.Fatal(got, why)
	}
}

func TestSyntheticPriceDoesNotMutateSharedSnapshotOrAuthority(t *testing.T) {
	s := declaredFixture(t, func(d *Declaration) { d.Tick = "0.5" })
	before, artifact := s.Info(), s.Artifact()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				if got, why := s.SyntheticAdversePrice(100, 0, .0001, 0, true); why != "" || got != 100.5 {
					t.Error(got, why)
				}
			}
		}()
	}
	wg.Wait()
	if !reflect.DeepEqual(before, s.Info()) || string(artifact) != string(s.Artifact()) || s.Info().HistoricalValidityVerified || s.Info().ExecutionAuthorized {
		t.Fatal("price math mutated evidence/authority")
	}
}

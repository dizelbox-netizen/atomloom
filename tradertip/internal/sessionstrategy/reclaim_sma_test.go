package sessionstrategy

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

func TestReclaimExactMeanEqualityAndStrictDirection(t *testing.T) {
	for _, tc := range []struct {
		prices []float64
		window int
		want   int
	}{
		{[]float64{.1, .2, .15}, 3, 0},
		{[]float64{100.1, 100.1, 100.1}, 3, 0},
		{[]float64{999, .1, .2, .3}, 3, 1},
		{[]float64{.3, .2, .1}, 3, -1},
		{[]float64{1e100, 1e100}, 2, 0},
		{[]float64{1e-100, 1e-100}, 2, 0},
	} {
		if got, ok := reclaimPriceToMean(tc.prices, tc.window); !ok || got != tc.want {
			t.Fatal("decimal comparison differs", tc, got, ok)
		}
	}
}

func TestReclaimExactMeanInvalidInputsFailClosed(t *testing.T) {
	for _, prices := range [][]float64{nil, {1}, {0, 1}, {-1, 1}, {math.NaN(), 1}, {1, math.Inf(1)}} {
		if _, ok := reclaimPriceToMean(prices, 2); ok {
			t.Fatal("invalid mean comparison accepted", prices)
		}
	}
	if _, ok := reclaimPriceToMean([]float64{1, 2}, 0); ok {
		t.Fatal("zero window accepted")
	}
}

func TestReclaimExactMeanRecordedEqualityReachesEconomicVeto(t *testing.T) {
	raw, err := os.ReadFile("testdata/reclaim-sma-equality.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct{ Candles []moex.Candle }
	if err = json.Unmarshal(raw, &fixture); err != nil || len(fixture.Candles) != 32 {
		t.Fatal("recorded closed prefix unavailable", err)
	}
	s, _ := NewVWAPReclaim(DefaultVWAPReclaimConfig())
	d := s.EvaluateClosed(fixture.Candles, 5)
	if d.Signal != strategy.Hold || d.Reason != "reclaim_cost_room_insufficient" || d.Reclaim == nil || !d.Reclaim.Active {
		t.Fatal("equal prior price was rejected as above mean", d, d.Reclaim)
	}
	var previous []float64
	for _, b := range fixture.Candles[:31] {
		previous = append(previous, b.Close)
	}
	if side, ok := reclaimPriceToMean(previous, 20); !ok || side != 0 {
		t.Fatal("historical sum3126.8/20 must equal156.34", side, ok)
	}
	// Preserve the approximate display observation, while the gate uses exact
	// decimal relations. Equality still cannot bypass liquidity/cost/risk checks.
	if d.Reclaim.PreviousSMA >= fixture.Candles[30].Close {
		t.Fatal("fixture no longer reproduces the original float boundary")
	}
}

func TestReclaimExactMeanHasDistinctResearchDefinition(t *testing.T) {
	s, _ := NewVWAPReclaim(DefaultVWAPReclaimConfig())
	raw, err := s.ResearchDefinition()
	if err != nil || !strings.Contains(string(raw), "vwap-sma-reclaim-long-v3") || !strings.Contains(string(raw), "exact-decimal-SMA-comparisons") {
		t.Fatal("numeric execution semantics lack a separate version", string(raw), err)
	}
}

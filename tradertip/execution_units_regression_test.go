package main

import (
	"testing"
	"time"

	"tradertip/internal/strategy"
)

func TestExecutionUnitsRegressionUnknownLotCannotPlanEntry(t *testing.T) {
	q := mkQuote("A", 100, 0, 0, strategy.Buy)
	acts := decide(EngineConfig{MaxShare: .2}, []Quote{q}, map[string]int{}, 10000, 10000, func(string) int { return 0 }, nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 0 {
		t.Fatalf("unknown lot became an entry: %+v", acts)
	}
}

func TestExecutionUnitsRegressionRebalanceUsesOneLotObservation(t *testing.T) {
	q := mkQuote("A", 100, 0, 0, strategy.Hold)
	calls := 0
	provider := func(string) int {
		calls++
		if calls == 1 {
			return 10
		}
		return 100
	}
	acts := decide(EngineConfig{Rebalance: true, TrimThresh: 1}, []Quote{q}, map[string]int{"A": 100}, 10000, 20000, provider, nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if calls != 1 || len(acts) != 1 || acts[0].Shares != 90 || acts[0].IsBuy {
		t.Fatalf("mixed lot observations changed the trim: calls=%d actions=%+v", calls, acts)
	}
}

func TestExecutionUnitsRegressionUnknownLotCannotKeepQuantity(t *testing.T) {
	if n := roundToLot(0, 7); n != 0 {
		t.Fatalf("unknown lot accepted %d shares", n)
	}
}

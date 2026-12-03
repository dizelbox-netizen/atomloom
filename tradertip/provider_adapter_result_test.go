package main

import (
	"testing"
	"time"

	"tradertip/internal/strategy"
)

func TestProviderAdapterAI2SellKeepsNegativeFeature(t *testing.T) {
	now := time.Now()
	record := releaseAuthorityRecord(now)
	record.Direction, record.ExpectedReturn = -1, -.01
	source := signedAI2RecordsFixture(t, map[string]AI2Rec{"A": record}, now)
	result := ai2StrategySignal(source)("A")
	if result.Signal != strategy.Sell || !result.Fired || result.Score != -.9 {
		t.Fatal("AI2 SELL adapter returned a bullish feature", result)
	}
	set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{strategy.AI2StrategyName: true}})
	set.SetAI2Signal(ai2StrategySignal(source))
	rows := set.EvaluateAllForTicker(nil, "A")
	features := set.ScoresFrom(rows)
	if len(features) != strategy.NStrategies || features[strategy.NStrategies-2] != -.9 {
		t.Fatal("AI2 SELL lost its sign at the model boundary", features)
	}
}

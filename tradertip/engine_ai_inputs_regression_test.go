package main

import (
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

// These scenarios also run on frozen FC1 code: no new production API is used.
func TestAITradeInputsKnownZeroAccuracyCannotBypassGate(t *testing.T) {
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Regime, q.Strategy, q.AIStrongBuy = "боковик", strategy.AIStrategyName, true
	q.StratsMap = map[string]float64{strategy.AIStrategyName: 1, "паттерны": -.75, "композит": -.04}
	q.AIAcc, q.AIAccN = 0, 20
	cfg := EngineConfig{MaxShare: .2, AvoidSideways: true, ContradictThr: .35, AIEarlyEntry: .5, AIEarlyMinAcc: .55, AIAccMinSamples: 10}
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatal("known zero accuracy bypassed the configured AI quality gate")
	}
	q.AIAccN = 0
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatal("unknown accuracy was confused with a known zero-hit sample")
	}
}

func TestAITradeInputsRiskSizingConsumesDecisionQuote(t *testing.T) {
	rk := risk.New(risk.Config{PerTradeRisk: .01, MaxPosShare: .05, UseVolStop: true, StopPct: .05, TakePct: .15, MaxDailyLoss: .03})
	e := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), rk, execution.CostModel{}, true)
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	ai := aistrat.NewAIStrategy(cfg, nil)
	e.SetAI(ai)
	ai.ApplyTickerAccuracy(&aistrat.EvalResult{N: 20, PerTicker: map[string]aistrat.TickerAccStat{"SBER": {Hits: 20, Total: 20}}})
	q := Quote{Ticker: "SBER", Price: 100, StopLoss: 95, BuyLimit: 99.5, AIAcc: .5, AIAccN: 20}
	a := Action{Ticker: "SBER", IsBuy: true, AIEarly: true, Price: 99.5}
	got := applyRiskToBuy(e, a, []Quote{q}, 100000, 500000)
	if got.Shares != 125 {
		t.Fatalf("sizing reread mutable accuracy instead of the decision quote: got %d, want 125", got.Shares)
	}
	q.AIAcc = 0
	if zero := applyRiskToBuy(e, a, []Quote{q}, 100000, 500000); zero.Shares != 0 {
		t.Fatal("known zero-hit sample retained a bypass allocation")
	}
}

func TestAITradeInputsDashboardShowsKnownZeroAccuracyGate(t *testing.T) {
	cfg := EngineConfig{MaxShare: .2, AIEarlyEntry: .5, AIEarlyMinAcc: .55, AIAccMinSamples: 10}
	e := NewEngine(cfg, &fakeBroker{}, broker.NewJournal(""), risk.New(risk.Config{MaxPosShare: .2}), execution.CostModel{}, false)
	q := Quote{Ticker: "SBER", Price: 100, Score: 1, Signal: strategy.Buy, Strategy: strategy.AIStrategyName, AIStrongBuy: true, AIAcc: 0, AIAccN: 20}
	_, gates := prepEntryReason(&q, 10000, e, time.Now(), trendBreadth{}, nil, true, nil)
	found := false
	for _, g := range gates {
		if g.Name == "ai-точность" {
			found = true
		}
	}
	if !found {
		t.Fatal("dashboard hides the known zero-accuracy refusal")
	}
	q.AIAccN = 0
	_, gates = prepEntryReason(&q, 10000, e, time.Now(), trendBreadth{}, nil, true, nil)
	for _, g := range gates {
		if g.Name == "ai-точность" {
			t.Fatal("dashboard confused missing data with zero-hit accuracy")
		}
	}
}

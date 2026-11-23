package main

import (
	"testing"
	"time"
)

// stopVetoFixture — позиция лонг 100 шт по 100₽, стоп 99₽, цена 98.9₽ (выход за
// стоп на 0.1₽ = 10% ширины стопа). Композит и флаг StopVetoComp задаются тестом.
func stopVetoFixture(score float64) (EngineConfig, []Quote, map[string]int, map[string]float64) {
	cfg := EngineConfig{
		MinEntryScore: 0.9, // входы не мешают
		StopVetoComp:  0.4,
		StopVetoDepth: 0.3,
	}
	quotes := []Quote{{
		Ticker: "TST", Price: 98.9, Score: score,
		Signal: "НЕ ТОРГОВАТЬ", StopLoss: 99, BuyLimit: 99, TakeProfit: 102,
	}}
	pos := map[string]int{"TST": 100}
	avgp := map[string]float64{"TST": 100}
	return cfg, quotes, pos, avgp
}

func stopVetoCtx() map[string]*gateCounts {
	return map[string]*gateCounts{}
}

func hasStop(acts []Action) bool {
	for _, a := range acts {
		if !a.IsBuy && a.Ticker == "TST" && !a.Cover {
			return true
		}
	}
	return false
}

// Legacy veto knobs cannot delay the first stop or require a mutable ratchet.
func TestDecideStopVetoCannotDelayFirstTrigger(t *testing.T) {
	cfg, quotes, pos, avgp := stopVetoFixture(0.5)
	now := time.Date(2026, 10, 5, 12, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	for i := 0; i < 2; i++ {
		acts := decide(cfg, quotes, pos, 100_000, 200_000, func(string) int { return 1 },
			map[string]time.Time{}, now, avgp, map[string]bool{}, 1.001, map[string]float64{}, stopVetoCtx())
		if !hasStop(acts) {
			t.Fatal("legacy veto delayed a protective stop")
		}
	}
}

// Просадка глубже допуска — стоп мгновенный, совет не применяется.
func TestDecideStopVetoDeepFallsThrough(t *testing.T) {
	cfg, quotes, pos, avgp := stopVetoFixture(0.5)
	quotes[0].Price = 97 // под стопом на 2₽ = 200% ширины — глубже допуска 0.3
	gctx := stopVetoCtx()
	now := time.Date(2026, 10, 5, 12, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	acts := decide(cfg, quotes, pos, 100_000, 200_000, func(string) int { return 1 },
		map[string]time.Time{}, now, avgp, map[string]bool{}, 1.001, map[string]float64{}, gctx)
	if !hasStop(acts) {
		t.Fatal("глубокая просадка за стопом должна исполняться немедленно")
	}
}

// Слабый композит — совет молчит, стоп обычный.
func TestDecideStopVetoWeakComposite(t *testing.T) {
	cfg, quotes, pos, avgp := stopVetoFixture(-0.1) // композит ниже порога
	gctx := stopVetoCtx()
	now := time.Date(2026, 10, 5, 12, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	acts := decide(cfg, quotes, pos, 100_000, 200_000, func(string) int { return 1 },
		map[string]time.Time{}, now, avgp, map[string]bool{}, 1.001, map[string]float64{}, gctx)
	if !hasStop(acts) {
		t.Fatal("при медвежьем композите стоп должен исполниться без отсрочки")
	}
}

// Zero legacy knob keeps the same immediate protective behavior.
func TestDecideStopVetoOffByDefault(t *testing.T) {
	cfg, quotes, pos, avgp := stopVetoFixture(0.9)
	cfg.StopVetoComp = 0
	gctx := stopVetoCtx()
	now := time.Date(2026, 10, 5, 12, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	acts := decide(cfg, quotes, pos, 100_000, 200_000, func(string) int { return 1 },
		map[string]time.Time{}, now, avgp, map[string]bool{}, 1.001, map[string]float64{}, gctx)
	if !hasStop(acts) {
		t.Fatal("при выключенном флаге стоп обязан срабатывать мгновенно")
	}
}

// An inherited short is covered immediately regardless of model score.
func TestDecideStopVetoShortCannotDelayCover(t *testing.T) {
	for _, score := range []float64{-.9, -.5, 0, .5, .9} {
		cfg := EngineConfig{StopVetoComp: .4, StopVetoDepth: .3}
		quotes := []Quote{{Ticker: "TST", Price: 100.2, Score: score, Signal: "НЕ ТОРГОВАТЬ", ShortStop: 100}}
		acts := decide(cfg, quotes, map[string]int{"TST": -100}, 100_000, 200_000, constLot(""), nil, time.Now(),
			map[string]float64{"TST": 99}, nil, 1.001, nil, stopVetoCtx())
		if len(acts) != 1 || !acts[0].IsBuy || !acts[0].Cover || acts[0].Price != 0 {
			t.Fatalf("score=%g cover=%+v", score, acts)
		}
	}
}

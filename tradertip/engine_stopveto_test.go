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

// Совет срабатывает: композит бычий, просадка мелкая → стоп отложен на этот цикл.
func TestDecideStopVetoSkipsOnce(t *testing.T) {
	cfg, quotes, pos, avgp := stopVetoFixture(0.5)
	gctx := stopVetoCtx()
	now := time.Date(2026, 10, 5, 12, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	acts := decide(cfg, quotes, pos, 100_000, 200_000, func(string) int { return 1 },
		map[string]time.Time{}, now, avgp, map[string]bool{}, 1.001, map[string]float64{}, gctx)
	if hasStop(acts) {
		t.Fatalf("стоп должен быть отложен при бычьем композите 0.5 ≥ 0.51? (StopVetoComp=%.2f)", cfg.StopVetoComp)
	}
	if gctx["TST"] == nil || !gctx["TST"].stopVeto {
		t.Fatal("ратчет должен быть установлен после отсрочки")
	}
	// Второй триггер — безусловный выход.
	acts = decide(cfg, quotes, pos, 100_000, 200_000, func(string) int { return 1 },
		map[string]time.Time{}, now, avgp, map[string]bool{}, 1.001, map[string]float64{}, gctx)
	if !hasStop(acts) {
		t.Fatal("после ратчета следующий триггер стопа должен исполниться")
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

// Флаг выключен (0) — поведение прежнее: стоп мгновенный.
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

// Зеркало шорта: медвежий композит отсрочивает стоп шорта, бычий — нет.
func TestDecideStopVetoShortMirror(t *testing.T) {
	now := time.Date(2026, 10, 5, 12, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	mk := func(score float64) (EngineConfig, []Quote, map[string]int, map[string]float64) {
		cfg := EngineConfig{StopVetoComp: 0.4, StopVetoDepth: 0.3}
		quotes := []Quote{{
			Ticker: "TST", Price: 100.2, Score: score, // над стопом на 0.2₽ = 20% ширины
			Signal: "НЕ ТОРГОВАТЬ", ShortStop: 100, BuyLimit: 100.4, TakeProfit: 98,
		}}
		pos := map[string]int{"TST": -100}
		avgp := map[string]float64{"TST": 99} // стоп 100 выше средней 99: ширина 1₽
		return cfg, quotes, pos, avgp
	}
	// Медвежий композит −0.5 ≤ −0.4 → отсрочка.
	cfg, quotes, pos, avgp := mk(-0.5)
	gctx := stopVetoCtx()
	acts := decide(cfg, quotes, pos, 100_000, 200_000, func(string) int { return 1 },
		map[string]time.Time{}, now, avgp, map[string]bool{}, 1.001, map[string]float64{}, gctx)
	for _, a := range acts {
		if a.IsBuy && a.Cover {
			t.Fatal("стоп шорта должен быть отложен при медвежьем композите")
		}
	}
	// Ратчет: следующий триггер — выход.
	acts = decide(cfg, quotes, pos, 100_000, 200_000, func(string) int { return 1 },
		map[string]time.Time{}, now, avgp, map[string]bool{}, 1.001, map[string]float64{}, gctx)
	found := false
	for _, a := range acts {
		if a.IsBuy && a.Cover {
			found = true
		}
	}
	if !found {
		t.Fatal("после ратчета стоп шорта должен исполниться")
	}
	// Бычий композит +0.5 > −0.4 → немедленно.
	cfg, quotes, pos, avgp = mk(0.5)
	gctx = stopVetoCtx()
	acts = decide(cfg, quotes, pos, 100_000, 200_000, func(string) int { return 1 },
		map[string]time.Time{}, now, avgp, map[string]bool{}, 1.001, map[string]float64{}, gctx)
	found = false
	for _, a := range acts {
		if a.IsBuy && a.Cover {
			found = true
		}
	}
	if !found {
		t.Fatal("при бычьем композите стоп шорта должен исполниться немедленно")
	}
}

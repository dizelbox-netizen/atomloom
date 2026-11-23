package main

// engine_behavior_test.go — тесты поведенческого слоя в движке: вето и
// ужесточение min-score в decide(), построение дневного контекста из свечей.

import (
	"math"
	"testing"
	"time"

	"tradertip/internal/behavior"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

// behNow — фиксированное время в середине сессии.
func behNow() time.Time { return time.Date(2026, 10, 15, 11, 0, 0, 0, mskZone) }

// TestDecideBehaviorVetoLong — вето лонга блокирует вход даже с сильным сигналом.
func TestDecideBehaviorVetoLong(t *testing.T) {
	buy := mkQuote("X", 100, 0, 0, strategy.Buy)
	buy.Score = 0.9
	cfg := EngineConfig{
		MaxShare:      0.2,
		MinEntryScore: 0.5,

		BehaviorPriors: map[string]behavior.Prior{
			"X": {VetoLong: true, Why: "поведение: просадка без отскока"},
		},
	}
	acts := decide(cfg, []Quote{buy}, map[string]int{}, 100000, 100000, constLot(""), nil, behNow(), nil, nil, 0, nil, nil, nil)
	for _, a := range acts {
		if a.IsBuy && a.Shares > 0 {
			t.Fatalf("вето поведения должно блокировать лонг: %+v", a)
		}
	}
	// Без prior — тот же сетап проходит.
	cfg.BehaviorPriors = nil
	acts = decide(cfg, []Quote{buy}, map[string]int{}, 100000, 100000, constLot(""), nil, behNow(), nil, nil, 0, nil, nil, nil)
	var bought bool
	for _, a := range acts {
		if a.IsBuy && a.Shares > 0 {
			bought = true
		}
	}
	if !bought {
		t.Fatal("без prior сильный сигнал должен проходить")
	}
}

// TestDecideBehaviorMinScoreAdd — ужесточение порога измеренным поведением.
func TestDecideBehaviorMinScoreAdd(t *testing.T) {
	mk := func(score float64) []Quote {
		q := mkQuote("X", 100, 0, 0, strategy.Buy)
		q.Score = score
		return []Quote{q}
	}
	cfg := func(priors map[string]behavior.Prior) EngineConfig {
		return EngineConfig{
			MaxShare:      0.2,
			MinEntryScore: 0.5,

			BehaviorPriors: priors,
		}
	}
	hasBuy := func(cfg EngineConfig, quotes []Quote) bool {
		acts := decide(cfg, quotes, map[string]int{}, 100000, 100000, constLot(""), nil, behNow(), nil, nil, 0, nil, nil, nil)
		for _, a := range acts {
			if a.IsBuy && a.Shares > 0 {
				return true
			}
		}
		return false
	}
	if !hasBuy(cfg(nil), mk(0.62)) {
		t.Fatal("сетап 0.62 против порога 0.5 должен проходить")
	}
	if hasBuy(cfg(map[string]behavior.Prior{"X": {MinScoreAdd: 0.15, Why: "гэп: сбив"}}), mk(0.62)) {
		t.Fatal("поведенческая добавка должна ужесточить порог (0.62 < 0.5+0.15)")
	}
	if !hasBuy(cfg(map[string]behavior.Prior{"X": {MinScoreAdd: 0.15}}), mk(0.80)) {
		t.Fatal("сетап 0.80 против 0.65 должен проходить")
	}
}

// TestBehaviorDayCtx — дневной контекст (гэп/серия/просадка) из свечей.
func TestBehaviorDayCtx(t *testing.T) {
	// 24 полных дня: 10 дней роста по 1%, затем 14 дней падения по 0.5%,
	// и сегодняшний бар с гэпом −2%.
	var cs []moex.Candle
	p := 100.0
	day := time.Date(2026, 9, 10, 10, 0, 0, 0, mskZone)
	for d := 0; d < 24; d++ {
		r := 0.01
		if d >= 10 {
			r = -0.005
		}
		np := p * (1 + r)
		cs = append(cs, moex.Candle{Begin: day, Open: p, High: math.Max(p, np), Low: math.Min(p, np), Close: np, Volume: 1000})
		p = np
		day = day.AddDate(0, 0, 1)
	}
	cs = append(cs, moex.Candle{Begin: day, Open: p * 0.98, High: p * 0.985, Low: p * 0.97, Close: p * 0.982, Volume: 1000})
	now := day.Add(2 * time.Hour)
	ctx, ok := behaviorDayCtx(cs, now)
	if !ok {
		t.Fatal("контекст должен строиться")
	}
	if ctx.GapPct > -1.9 || ctx.GapPct < -2.1 {
		t.Fatalf("гэп: %.2f", ctx.GapPct)
	}
	if ctx.Streak > -4 {
		t.Fatalf("серия падающих дней: %d", ctx.Streak)
	}
	if ctx.DDPct < 5 {
		t.Fatalf("просадка от 20-дневного максимума: %.2f", ctx.DDPct)
	}
}

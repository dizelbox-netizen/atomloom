// Тесты пилотов сильного ИИ ([ИИ-конфирм] и [шорт-пилот]; 27.10.2026, T287):
// двойное подтверждение (ИИ-модуль + ИИ-прогноз) проходит боковик-вето и запрет
// ячейки самонастройки; шорт-пилот при включённых шортах проходит боковик/
// запрет ячейки/конфликт на сильном SELL ИИ при не-медвежьем технофоне.
package main

import (
	"testing"
	"time"

	"tradertip/internal/strategy"
)

// ИИ-конфирм: «ИИ-прогноз»-победитель в боковике при сильном «ИИ-модуле» —
// без флага отказ, с флагом вход с признаком AIConfirm.
func TestDecideAIConfirmLong(t *testing.T) {
	t.Parallel()
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Regime = "боковик"
	q.Strategy = strategy.AIProgName
	q.StratsMap = map[string]float64{
		strategy.AIStrategyName: 0.95,
		strategy.AIProgName:     0.90,
		"композит":              0.1,
	}
	cfg := EngineConfig{MaxShare: 0.2, AvoidSideways: true}
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("без ИИ-конфирм лонг в боковике не должен открываться, получили %+v", acts)
	}
	cfg.AIPilotConfirmSize = 0.25
	acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 {
		t.Fatalf("с ИИ-конфирм ожидали 1 вход, получили %d", len(acts))
	}
	if !acts[0].AIConfirm {
		t.Fatalf("ожидали признак AIConfirm у входа, получили %+v", acts[0])
	}
}

// ИИ-конфирм требует ДВОЙНОГО подтверждения: слабый «ИИ-модуль» — отказа нет.
func TestDecideAIConfirmNeedsModule(t *testing.T) {
	t.Parallel()
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Regime = "боковик"
	q.Strategy = strategy.AIProgName
	q.StratsMap = map[string]float64{
		strategy.AIStrategyName: 0.5, // модуль слабый
		strategy.AIProgName:     0.90,
		"композит":              0.1,
	}
	cfg := EngineConfig{MaxShare: 0.2, AvoidSideways: true, AIPilotConfirmSize: 0.25}
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("без сильного ИИ-модуля боковик должен оставаться закрыт, получили %+v", acts)
	}
}

// Шорт-пилот: сильный SELL ИИ2-модуля в боковике при композите ≥ порога —
// вход с признаком ShortPilot (шорты включены).
func TestDecideShortPilotOpens(t *testing.T) {
	t.Parallel()
	q := mkQuote("SBER", 100, 0, 0, strategy.Sell)
	q.Score = -1.0
	q.Regime = "боковик"
	q.Strategy = strategy.AI2StrategyName
	q.RVOL = 1.5
	q.StratsMap = map[string]float64{
		strategy.AIStrategyName:  0.0,
		strategy.AI2StrategyName: -1.0,
		"композит":               0.4,
	}
	cfg := EngineConfig{MaxShare: 0.2, AvoidSideways: true, Short: true, ShortPilotSize: 0.5, ShortPilotMinComp: 0.15}
	acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 {
		t.Fatalf("шорт-пилот ожидал 1 вход, получили %d", len(acts))
	}
	if !acts[0].ShortPilot || !acts[0].Short {
		t.Fatalf("ожидали признак ShortPilot у шорта, получили %+v", acts[0])
	}
}

// Шорт-пилот против явно бычьего технофона не входит (композит ниже порога).
func TestDecideShortPilotNeedsComp(t *testing.T) {
	t.Parallel()
	q := mkQuote("SBER", 100, 0, 0, strategy.Sell)
	q.Score = -1.0
	q.Regime = "боковик"
	q.Strategy = strategy.AI2StrategyName
	q.RVOL = 1.5
	q.StratsMap = map[string]float64{
		strategy.AI2StrategyName: -1.0,
		"композит":               -0.5, // явно бычий фон не пропустит: здесь медвежий, но ниже порога не при чём — берём бычий +0.4 в другом тесте
	}
	cfg := EngineConfig{MaxShare: 0.2, AvoidSideways: true, Short: true, ShortPilotSize: 0.5, ShortPilotMinComp: 0.15}
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("композит −0.5 ниже порога 0.15 — шорт-пилот не должен входить, получили %+v", acts)
	}
}

// Без сильного SELL ИИ шорт-пилот не включается — боковик гасит как раньше.
func TestDecideShortPilotNeedsStrongAI(t *testing.T) {
	t.Parallel()
	q := mkQuote("SBER", 100, 0, 0, strategy.Sell)
	q.Score = -0.6
	q.Regime = "боковик"
	q.Strategy = "канал"
	q.RVOL = 1.5
	q.StratsMap = map[string]float64{
		strategy.AIStrategyName:  0.0,
		strategy.AI2StrategyName: -0.3, // слабый
		"композит":               0.4,
	}
	cfg := EngineConfig{MaxShare: 0.2, AvoidSideways: true, Short: true, ShortPilotSize: 0.5, ShortPilotMinComp: 0.15}
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("без сильного SELL ИИ боковик должен гасить шорт, получили %+v", acts)
	}
}

// Тесты пилот-боковика ([пилот-боковик]; 23.10.2026): mean-reversion входы
// контртрендовых стратегий в режимах «боковик»/«волатильность» — урезанный
// размер и дневной лимит; трендовые стратегии гасятся как раньше.
package main

import (
	"testing"
	"time"

	"tradertip/internal/strategy"
)

// Контртрендовая стратегия в боковике: без пилота — отказ, с пилотом — вход
// с признаком SidePilot.
func TestDecideSidePilotLong(t *testing.T) {
	t.Parallel()
	// mkQuote даёт стратегию по умолчанию (не из trendingStrategies — проверяем явно).
	sideways := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	sideways.Regime = "боковик"
	sideways.Strategy = "канал" // контртрендовая
	if trendingStrategies["канал"] {
		t.Fatal("«канал» должен быть контртрендовой стратегией для этого теста")
	}
	cfg := EngineConfig{MaxShare: 0.2, AvoidSideways: true}
	if acts := decide(cfg, []Quote{sideways}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("без пилота лонг в боковике не должен открываться, получили %+v", acts)
	}
	cfg.SidePilotSize = 0.25
	acts := decide(cfg, []Quote{sideways}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 {
		t.Fatalf("с пилот-боковиком ожидали 1 вход, получили %d", len(acts))
	}
	if !acts[0].SidePilot {
		t.Fatalf("ожидали признак SidePilot у входа, получили %+v", acts[0])
	}
}

// Трендовая стратегия в боковике пилот-боковиком не спасается: гасит
// SidewaysTrendVeto/режим.
func TestDecideSidePilotSkipsTrendingStrategy(t *testing.T) {
	t.Parallel()
	sideways := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	sideways.Regime = "боковик"
	sideways.Strategy = "моментум" // трендовая
	if !trendingStrategies["моментум"] {
		t.Fatal("«моментум» должен быть трендовой стратегией для этого теста")
	}
	cfg := EngineConfig{MaxShare: 0.2, AvoidSideways: true, SidewaysTrendVeto: true, SidePilotSize: 0.25}
	if acts := decide(cfg, []Quote{sideways}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("трендовая стратегия в боковике не должна проходить пилотом, получили %+v", acts)
	}
}

// Режим «волатильность» тоже открывается пилотом.
func TestDecideSidePilotVolatilityRegime(t *testing.T) {
	t.Parallel()
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Regime = "волатильность"
	q.Strategy = "отскок-уровень"
	cfg := EngineConfig{MaxShare: 0.2, AvoidSideways: true, SidePilotSize: 0.25}
	acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || !acts[0].SidePilot {
		t.Fatalf("в «волатильности» ожидали пилот-вход, получили %+v", acts)
	}
}

// Выключенный флаг (0) пилот не включает — прежнее поведение.
func TestDecideSidePilotOffByDefault(t *testing.T) {
	t.Parallel()
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Regime = "боковик"
	q.Strategy = "канал"
	cfg := EngineConfig{MaxShare: 0.2, AvoidSideways: true, SidePilotSize: 0}
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("SidePilotSize=0 должен сохранять запрет боковика, получили %+v", acts)
	}
}

package main

// Тест мягкого прохода план-уровневых отказов контура «план сессии»
// (поручение владельца 26.10.2026): сигнал вне ветки/плана — не отказ,
// а урезанный размер ProactivePlanSoftMul; 0 — старое жёсткое поведение.

import (
	"testing"
	"time"

	"tradertip/internal/proactive"
	"tradertip/internal/strategy"
)

func TestDecidePlanDaySoftPass(t *testing.T) {
	t.Parallel()
	// Контролёр без скармленных баров: план «вне плана» → отказ
	// «бумага вне плана дня» для любого кандидата.
	ctrl := proactive.New(proactive.DefaultCfg())
	cfg := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.25,
		Proactive: ctrl, ProactivePlanSoftMul: 0.5}
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Score = 0.5
	dec := func(c EngineConfig) []Action {
		return decide(c, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""),
			nil, time.Date(2026, 10, 8, 11, 0, 0, 0, time.FixedZone("MSK", 3*60*60)), nil, nil, 0, nil, nil, nil)
	}
	acts := dec(cfg)
	if len(acts) != 1 {
		t.Fatalf("мягкий проход план-отказа должен дать вход, получили %d действий", len(acts))
	}
	if acts[0].ProactMul != 0.5 {
		t.Fatalf("ожидается ProactMul=0.5 (урезанный размер), получили %+v", acts[0])
	}

	// ProactivePlanSoftMul=0 — старое жёсткое отклонение.
	cfg0 := cfg
	cfg0.ProactivePlanSoftMul = 0
	if acts := dec(cfg0); len(acts) != 0 {
		t.Fatalf("ProactivePlanSoftMul=0: план-отказ должен отсекать вход, получили %+v", acts)
	}
}

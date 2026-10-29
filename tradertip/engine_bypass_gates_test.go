package main

// Файл engine_bypass_gates_test.go — гейты обходных входов (T320, 29.10.2026,
// разбор SBERP −307₽: вход ai-early ×50% + пилот-боковик ×25% + «вне плана»
// ×75% при композите −0.03, R:R 0.48 и цене прямо под сопротивлением 298.65):
//   - запрет «стека» обходов (BypassStackMax);
//   - композит-гейт раннего ИИ-входа в боковике (AIEarlyMinComp);
//   - R:R-гейт обходного входа (BypassMinRR);
//   - дистанция до сопротивления в ATR (BypassResistATR).
// Все гейты действуют только на НОВЫЕ лонги (held == 0) с обходом гейтов.

import (
	"testing"
	"time"

	"tradertip/internal/proactive"
	"tradertip/internal/strategy"
)

// sberpSetup — реплика сценария SBERP 29.10: сильный BUY ИИ-модуля в боковике
// при слабо-медвежьем композите; стоп движка −1.0%, цель ИИ +0.43% (R:R 0.48).
func sberpSetup() Quote {
	const ai = strategy.AIStrategyName
	q := mkQuote("SBERP", 298.31, 295.61, 299.60, strategy.Buy)
	q.Regime = "боковик"
	q.Strategy = ai
	q.AIStrongBuy = true
	q.AITarget = 299.60
	q.StratsMap = map[string]float64{ai: 1.0, "композит": -0.03}
	return q
}

// TestDecideBypassStackMax — запрет стека обходов: ai-early + пилот-боковик
// (2 обхода) запрещены при BypassStackMax=2, при 0 (выкл) — прежнее поведение.
func TestDecideBypassStackMax(t *testing.T) {
	// AiEarly + SidePilot включены → вход «оплачивают» 2 байпаса.
	cfg := EngineConfig{MaxShare: 0.2, AvoidSideways: true, AIEarlyEntry: 0.5, SidePilotSize: 0.25, BypassStackMax: 2}
	if acts := decide(cfg, []Quote{sberpSetup()}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("стек из 2 обходов (ai-early + пилот-боковик) должен запрещаться, получили %+v", acts)
	}
	// Стек-гейт выключен — вход проходит (прежнее поведение, T020/T285-эпоха).
	off := cfg
	off.BypassStackMax = 0
	acts := decide(off, []Quote{sberpSetup()}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || !acts[0].AIEarly {
		t.Fatalf("при BypassStackMax=0 стек-гейт не должен мешать, получили %+v", acts)
	}
	// Обычный вход (без байпасов) стек-гейт не трогает: тренд, пороги пройдены.
	trendQ := mkQuote("GAZP", 200, 196, 208, strategy.Buy)
	trendQ.Regime = "тренд"
	trendCfg := EngineConfig{MaxShare: 0.2, BypassStackMax: 2}
	if acts := decide(trendCfg, []Quote{trendQ}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("обычный вход без обходов не должен блокироваться стек-гейтом, получили %+v", acts)
	}
}

// TestDecideAIEarlyMinCompGate — ранний ИИ-вход в боковике при композите ниже
// порога запрещён; при согласном фоне и при выключенном гейте проходит.
func TestDecideAIEarlyMinCompGate(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2, AvoidSideways: true, AIEarlyEntry: 0.5, AIEarlyMinComp: 0.01, BypassStackMax: 0}
	// Композит −0.03 (весь технабор против лонга, как SBERP 29.10) — отказ.
	if acts := decide(cfg, []Quote{sberpSetup()}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("ai-early в боковике при композите −0.03 должен блокироваться, получили %+v", acts)
	}
	// Композит +0.05 — фон согласен, вход проходит.
	ok := sberpSetup()
	ok.StratsMap = map[string]float64{strategy.AIStrategyName: 1.0, "композит": 0.05}
	if acts := decide(cfg, []Quote{ok}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 || !acts[0].AIEarly {
		t.Fatalf("ai-early в боковике при композите +0.05 должен пройти, получили %+v", acts)
	}
	// Гейт выключен — вход проходит и при отрицательном фоне.
	off := cfg
	off.AIEarlyMinComp = 0
	if acts := decide(off, []Quote{sberpSetup()}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при AIEarlyMinComp=0 композит-гейт обходного входа не должен работать, получили %+v", acts)
	}
}

// TestDecideBypassRRGate — обходной вход с R:R ниже порога запрещён; с
// достаточной целью проходит; на обычный (не обходной) вход гейт не влияет.
func TestDecideBypassRRGate(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2, AvoidSideways: true, AIEarlyEntry: 0.5, BypassMinRR: 1.5, BypassStackMax: 0, AIEarlyMinComp: 0}
	// Реплика SBERP: цель 299.60 (+0.43%), стоп 295.61 (−0.90%) → R:R 0.48 < 1.5.
	if acts := decide(cfg, []Quote{sberpSetup()}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("обходной вход с R:R 0.48 должен блокироваться, получили %+v", acts)
	}
	// Цель в 2R от стопа — вход проходит.
	far := sberpSetup()
	far.AITarget = 304.0 // +1.90% против стопа −0.90% → R:R 2.11
	if acts := decide(cfg, []Quote{far}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 || !acts[0].AIEarly {
		t.Fatalf("обходной вход с R:R 2.11 должен пройти, получили %+v", acts)
	}
	// Гейт выключен — прежнее поведение.
	off := cfg
	off.BypassMinRR = 0
	if acts := decide(off, []Quote{sberpSetup()}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при BypassMinRR=0 R:R-гейт не должен работать, получили %+v", acts)
	}
	// Обычный (не обходной) вход R:R-гейт не трогает.
	trendQ := mkQuote("GAZP", 200, 196, 202, strategy.Buy) // R:R 0.5, но без байпаса
	trendQ.Regime = "тренд"
	if acts := decide(cfg, []Quote{trendQ}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("обычный вход с низким R:R не должен блокироваться (гейт только для обходов), получили %+v", acts)
	}
}

// TestDecideBypassResistGate — обходной вход в боковике ближе 0.5×ATR к
// уровню сопротивления плана сессии запрещён; при достаточной дистанции
// проходит (SBERP 29.10: вход 298.31 под сопротивлением 298.65).
func TestDecideBypassResistGate(t *testing.T) {
	pc := proactive.New(proactive.Cfg{Enabled: true, SoftMode: false})
	pc.SetBudget(0.03, 1_000_000)
	day := "2026-10-29"
	lt := time.Date(2026, 10, 29, 12, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	pc.Feed("SBERP", day, lt, 298.31, 100000, map[string]proactive.DayAgg{
		"2026-10-28": {High: 298.65, Low: 290, VWAP: 294, ATR: 3.0, MedianVol: 100000, Close: 294},
	})
	cfg := EngineConfig{MaxShare: 0.2, AvoidSideways: true, AIEarlyEntry: 0.5,
		BypassResistATR: 0.5, BypassStackMax: 3, AIEarlyMinComp: 0, Proactive: pc, ProactivePlanSoftMul: 0.75}
	// Сопротивление 298.65 в 0.11% от входа при 0.5×ATR=1.5 — блок.
	if acts := decide(cfg, []Quote{sberpSetup()}, map[string]int{}, 10000, 10000, constLot(""), nil, lt, nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("обходной вход под сопротивлением 298.65 (0.5×ATR=1.5) должен блокироваться, получили %+v", acts)
	}
	// Уровень далеко (вчерашний хай 306) → вход проходит.
	farPC := proactive.New(proactive.Cfg{Enabled: true, SoftMode: false})
	farPC.SetBudget(0.03, 1_000_000)
	farPC.Feed("SBERP", day, lt, 298.31, 100000, map[string]proactive.DayAgg{
		"2026-10-28": {High: 306, Low: 290, VWAP: 294, ATR: 3.0, MedianVol: 100000, Close: 294},
	})
	cfgFar := cfg
	cfgFar.Proactive = farPC
	if acts := decide(cfgFar, []Quote{sberpSetup()}, map[string]int{}, 10000, 10000, constLot(""), nil, lt, nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("обходной вход вдали от сопротивления должен пройти, получили %+v", acts)
	}
}

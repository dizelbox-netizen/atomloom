package main

import (
	"testing"
	"time"

	"tradertip/internal/strategy"
)

// TestDecideTrendPilot — пилот-тренд ([пилот-тренд]; решение владельца 22.10.2026):
// в режиме «тренд» кандидат со слабым фоном проходит порог min-score ПИЛОТНЫМ
// размером (Action.TrendPilot), в «боковике» порог стоит как раньше.
func TestDecideTrendPilot(t *testing.T) {
	t.Parallel()
	cfg := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.25, TrendPilotSize: 0.25, TrendPilotMaxDay: 2}

	// Тренд + слабый балл: вход разрешён, помечен пилотным.
	qTrend := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	qTrend.Score = 0.2
	qTrend.Regime = "тренд"
	acts := decide(cfg, []Quote{qTrend}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 {
		t.Fatalf("в тренде слабый вход должен пройти пилотом, получили %d действий", len(acts))
	}
	if !acts[0].TrendPilot {
		t.Fatalf("ожидается флаг TrendPilot у входа, получили %+v", acts[0])
	}

	// Боковик + слабый балл: пилот НЕ действует, порог отсекает как раньше.
	qSide := mkQuote("GAZP", 200, 0, 0, strategy.Buy)
	qSide.Score = 0.2
	qSide.Regime = "боковик"
	if acts := decide(cfg, []Quote{qSide}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("в боковике пилот не должен работать, получили %+v", acts)
	}

	// Тренд, но TrendPilotSize=0 — фича выключена, порог отсекает.
	offCfg := cfg
	offCfg.TrendPilotSize = 0
	if acts := decide(offCfg, []Quote{qTrend}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("при TrendPilotSize=0 пилот выключен, получили %+v", acts)
	}

	// Сильный балл в тренде проходит как ОБЫЧНЫЙ вход (без флага пилота):
	// байпас не применялся — размер и лимиты остаются полными.
	qOk := mkQuote("LKOH", 300, 0, 0, strategy.Buy)
	qOk.Score = 0.5
	qOk.Regime = "тренд"
	acts = decide(cfg, []Quote{qOk}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || acts[0].TrendPilot {
		t.Fatalf("проходной вход не должен быть пилотным, получили %+v", acts)
	}
}

func TestPilotQuotaExhausted(t *testing.T) {
	t.Parallel()
	e := &Engine{cfg: EngineConfig{TrendPilotMaxDay: 2}}
	a := Action{Ticker: "A", IsBuy: true, TrendPilot: true}
	day := time.Date(2026, 10, 22, 11, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	if reason := e.pilotQuotaRestriction(a, day); reason != "" {
		t.Fatal(reason)
	}
	e.recordPilotAdmissionLocked(a, day)
	a.TrendPilot, a.TrendPilotNano = false, true
	e.recordPilotAdmissionLocked(a, day)
	if reason := e.pilotQuotaRestriction(a, day); reason != "trend_pilot_quota" {
		t.Fatalf("expected shared trend and nano quota, got %q", reason)
	}
	if reason := e.pilotQuotaRestriction(a, day.AddDate(0, 0, -1)); reason != "pilot_quota_clock" {
		t.Fatalf("rollback allowed an entry: %q", reason)
	}
	nextDay := day.AddDate(0, 0, 1)
	if reason := e.pilotQuotaRestriction(a, nextDay); reason != "" {
		t.Fatal(reason)
	}
	if e.pilotQuota.Counts["trend_pilot_quota"] != 2 {
		t.Fatal("looking ahead modified the recorded count")
	}
	e.recordPilotAdmissionLocked(a, nextDay)
	if e.pilotQuota.Counts["trend_pilot_quota"] != 1 {
		t.Fatal("genuine new-day admission did not roll the quota")
	}
	e.cfg.TrendPilotMaxDay = 0
	if reason := e.pilotQuotaRestriction(a, nextDay); reason != "" {
		t.Fatal(reason)
	}
}

// TestDecideTrendPilotCascade — каскад размеров пилот-тренда (24.10.2026): балл
// решает размер. score ∈ [softFloor, minScore) → обычный пилот ×TrendPilotSize;
// score ∈ [nanoFloor, softFloor) → нано-пилот ×TrendPilotNanoSize; score <
// nanoFloor — шум, не входит. Нано-выкл (0) — прежнее поведение для всего
// диапазона ниже порога.
func TestDecideTrendPilotCascade(t *testing.T) {
	t.Parallel()
	cfg := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.80,
		TrendPilotSize: 0.25, TrendPilotMaxDay: 2,
		TrendPilotNanoSize: 0.10, TrendPilotSoftFloor: 0.60, TrendPilotNanoFloor: 0.40}
	mk := func(ticker string, score float64) Quote {
		q := mkQuote(ticker, 100, 0, 0, strategy.Buy)
		q.Score = score
		q.Regime = "тренд"
		return q
	}
	dec := func(q Quote) []Action {
		return decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	}

	// «Серая зона» (0.60–0.79): обычный пилот.
	acts := dec(mk("SBER", 0.70))
	if len(acts) != 1 || !acts[0].TrendPilot || acts[0].TrendPilotNano {
		t.Fatalf("score 0.70 ожидается обычным пилотом, получили %+v", acts)
	}
	// Нано-зона (0.40–0.59): микро-пилот.
	acts = dec(mk("GAZP", 0.50))
	if len(acts) != 1 || acts[0].TrendPilot || !acts[0].TrendPilotNano {
		t.Fatalf("score 0.50 ожидается нано-пилотом, получили %+v", acts)
	}
	// Ниже нано-порога: шум, вход отклонён.
	if acts := dec(mk("LKOH", 0.30)); len(acts) != 0 {
		t.Fatalf("score 0.30 < nano-floor — вход не должен проходить, получили %+v", acts)
	}
	// Каскад выключен (NanoSize=0): вся зона ниже порога — обычный пилот.
	offCfg := cfg
	offCfg.TrendPilotNanoSize = 0
	if acts := decide(offCfg, []Quote{mk("VTBR", 0.50)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 || !acts[0].TrendPilot || acts[0].TrendPilotNano {
		t.Fatalf("без каскада score 0.50 ожидается обычным пилотом, получили %+v", acts)
	}
	// NanoFloor=0 — нано покрывает весь диапазон ниже soft-floor.
	allNano := cfg
	allNano.TrendPilotNanoFloor = 0
	if acts := decide(allNano, []Quote{mk("ROSN", 0.20)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 || !acts[0].TrendPilotNano {
		t.Fatalf("nano-floor 0: score 0.20 ожидается нано-пилотом, получили %+v", acts)
	}
}

// TestProactStructuralRejection — разбор причин отказов контура «план сессии»:
// окна/лимиты/бюджет — структурные (пилот тоже подчиняется), план-левел — нет.
func TestProactStructuralRejection(t *testing.T) {
	t.Parallel()
	for _, why := range []string{
		"окно запрещено: предзакрытие",
		"лимит сделок дня",
		"бюджет дня исчерпан",
	} {
		if !proactStructuralRejection(why) {
			t.Fatalf("«%s» — структурный отказ, пилот обязан подчиняться", why)
		}
	}
	for _, why := range []string{
		"бумага вне плана дня",
		"ветка: ничего не делать (сигнал вне уровней плана)",
	} {
		if proactStructuralRejection(why) {
			t.Fatalf("«%s» — план-левел отказ, пилот проходит мимо с урезанным размером", why)
		}
	}
}

package main

// Тесты живой интеграции проактивного контура «план сессии» (14.10.2026):
// фильтр входа в decide() (ветки/запрещённые окна/мягкий режим/вне плана),
// exit-правила ветки (флет-выход), MC-гейт, множители риск-сайзинга и
// персистентность ветки позиции.

import (
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/proactive"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

// proactTestController — контролёр с планом по синтетике: предыдущий день
// High 105 / Low 95 / VWAP 100 / ATR 1.0, узлов нет; удержание — 2 бара.
func proactTestController(t *testing.T, day time.Time, closes []float64) *proactive.Controller {
	t.Helper()
	cfg := proactive.DefaultCfg()
	cfg.RegistryPath = "" // изолированный режим: тесты не пишут в data/proactive
	ctrl := proactive.New(cfg)
	// Агрегаты предыдущего дня подставляются напрямую (Feed принимает aggs
	// картой по датам): High 105 / Low 95 / VWAP 100 / ATR 1.0.
	prev := map[string]proactive.DayAgg{
		day.AddDate(0, 0, -1).Format("2006-01-02"): {
			High: 105, Low: 95, VWAP: 100, ATR: 1.0, MedianVol: 1000, Close: 100,
		},
	}
	// Дефолтный хвост баров: ход от VWAP вверх (≥ PullMinATR×ATR = 0.5) и
	// удержание над уровнем 2 бара — разворотная ветка prevVWAP срабатывает
	// у цены 100.3.
	base := time.Date(day.Year(), day.Month(), day.Day(), 10, 30, 0, 0, risk.MSK)
	if closes == nil {
		closes = []float64{100.0, 101.2, 101.4, 100.8, 100.4, 100.3}
	}
	for i, c := range closes {
		ctrl.Feed("SBER", day.Format("2006-01-02"), base.Add(time.Duration(i)*5*time.Minute), c, 1200, prev)
	}
	return ctrl
}

func proactTestQuote(price float64, now time.Time) []Quote {
	q := mkQuote("SBER", price, 0, 0, strategy.Buy)
	q.Regime = "тренд"
	q.RVOL = 1.5
	q.Score = 0.8
	q.StratsMap = map[string]float64{"композит": 0.2}
	return []Quote{q}
}

var proactDay = time.Date(2026, 10, 14, 11, 0, 0, 0, risk.MSK)

// TestProactiveContourPullbackBranch — лонг у отработавшей разворотной ветки
// (откат к VWAP) проходит полным размером, ID ветки прикладывается к Action.
func TestProactiveContourPullbackBranch(t *testing.T) {
	// Хвост баров: ход от VWAP вверх (≥ PullMinATR×ATR = 0.5) и удержание 2 бара —
	// разворотная ветка prevVWAP срабатывает у цены 100.3.
	ctrl := proactTestController(t, proactDay, []float64{100.0, 101.2, 101.4, 100.8, 100.4, 100.3})
	cfg := EngineConfig{MaxShare: 0.2, Proactive: ctrl, ProactBranches: map[string]string{}}
	var checks []cyclePlanCheck
	deps := productionDecisionDependencies(cfg)
	deps.PlanCheck = func(check cyclePlanCheck) { checks = append(checks, check) }
	acts := decideWithDependencies(cfg, proactTestQuote(100.3, proactDay), map[string]int{}, 10000, 10000,
		constLot(""), nil, proactDay, nil, nil, 0, nil, nil, deps)
	if len(acts) != 1 || !acts[0].IsBuy || acts[0].ProactMul <= 0 || acts[0].ProactMul > 1 {
		t.Fatalf("вход через ветку должен пройти с множителем (0,1], получили %+v", acts)
	}
	if acts[0].ProactBranch == "" || !strings.Contains(acts[0].ProactBranch, "pullbackLevel") {
		t.Fatalf("ожидалась разворотная ветка, получили %q", acts[0].ProactBranch)
	}
	if len(checks) != 1 || !checks[0].Allowed || checks[0].Branch != acts[0].ProactBranch ||
		checks[0].BranchKind != "pullbackLevel" || checks[0].Multiplier != acts[0].ProactMul {
		t.Fatalf("report differs from the branch on the action: %+v", checks)
	}
}

// TestProactiveContourForbiddenWindow — вход в запрещённое окно (10:00–10:15,
// «первый установочный всплеск») отклоняется контуром.
func TestProactiveContourForbiddenWindow(t *testing.T) {
	ctrl := proactTestController(t, proactDay, []float64{100.0, 101.2, 101.4, 100.8, 100.4, 100.3})
	cfg := EngineConfig{MaxShare: 0.2, Proactive: ctrl, ProactBranches: map[string]string{}}
	at := time.Date(2026, 10, 14, 10, 5, 0, 0, risk.MSK)
	acts := decide(cfg, proactTestQuote(100.3, at), map[string]int{}, 10000, 10000,
		constLot(""), nil, at, nil, nil, 0, nil, nil, nil)
	if len(acts) != 0 {
		t.Fatalf("вход в запрещённое окно должен блокироваться, получили %+v", acts)
	}
}

// TestProactiveContourSoftMode — сигнал вне веток плана в мягком режиме
// торгуется урезанным размером (SoftSizeMul).
func TestProactiveContourSoftMode(t *testing.T) {
	// Хвост баров у 97.5: далеко от VWAP (2.5 ATR > MaxDistATR) и от пробоев —
	// ни одна ветка не срабатывает.
	ctrl := proactTestController(t, proactDay, []float64{97.0, 98.0, 97.8, 97.6, 97.5})
	cfg := EngineConfig{MaxShare: 0.2, Proactive: ctrl, ProactBranches: map[string]string{}}
	// Цена 97.5: далеко от VWAP (2.5 ATR > MaxDistATR) и не у пробоя — веток нет.
	acts := decide(cfg, proactTestQuote(97.5, proactDay), map[string]int{}, 10000, 10000,
		constLot(""), nil, proactDay, nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 {
		t.Fatalf("мягкий режим должен пропустить вход, получили %+v", acts)
	}
	if mul := acts[0].ProactMul; mul <= 0 || mul > proactive.DefaultCfg().SoftSizeMul+1e-9 {
		t.Fatalf("множитель мягкого режима должен быть ≤ SoftSizeMul, получили %.2f", mul)
	}
	if acts[0].ProactBranch != "" {
		t.Fatalf("вход вне веток не должен нести ID ветки, получили %q", acts[0].ProactBranch)
	}
}

// TestProactiveContourNoPlanReject — бумага без плана дня (нет предыдущего дня)
// отклоняется с причиной «вне плана».
func TestProactiveContourNoPlanReject(t *testing.T) {
	cfg := proactive.DefaultCfg()
	cfg.RegistryPath = ""
	ctrl := proactive.New(cfg)
	cfg2 := EngineConfig{MaxShare: 0.2, Proactive: ctrl, ProactBranches: map[string]string{}}
	if acts := decide(cfg2, proactTestQuote(100, proactDay), map[string]int{}, 10000, 10000,
		constLot(""), nil, proactDay, nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("бумага вне плана дня не должна входить, получили %+v", acts)
	}
	if rs := ctrl.Rejects(); len(rs) == 0 || rs[0].Reason != "бумага вне плана дня" {
		t.Fatalf("ожидалась причина «бумага вне плана дня», получили %+v", rs)
	}
}

// TestProactiveBranchExitFlat — позиция, открытая через ветку, выходит по
// флет-правилу ветки (FlatMins без прогресса), если цена ниже средней.
func TestProactiveBranchExitFlat(t *testing.T) {
	ctrl := proactTestController(t, proactDay, nil)
	// Ветка, которой «открыта» позиция: разворотная к VWAP.
	brID := ""
	for _, pl := range ctrl.DebugPlans() {
		_ = pl
	}
	// ID ветки детерминирован форматом BuildDay: ticker|kind|lv.Kind|price.
	brID = "SBER|pullbackLevel|prevVWAP|100"
	cfg := EngineConfig{
		MaxShare: 0.2, Proactive: ctrl, ProactBranches: map[string]string{"SBER": brID},
		StepMins: 5,
	}
	pin, err := proactive.SealEntryExit(ctrl.BranchByID("SBER", brID), proactDay)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ProactExits = map[string]*proactive.EntryExit{"SBER": pin}
	q := mkQuote("SBER", 99.8, 0, 0, strategy.Hold)
	q.Regime = "тренд"
	q.RVOL = 1.5
	q.Score = 0.0
	q.StratsMap = map[string]float64{"композит": 0.0}
	// Позиция 60 минут (12 баров по 5м) без прогресса (99.9 < 100×(1+прогресс)).
	q.PosSince = proactDay.Add(-60 * time.Minute)
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 100}, 10000, 10000,
		constLot(""), nil, proactDay, map[string]float64{"SBER": 100.0}, nil, 0, nil, nil, nil)
	found := false
	for _, a := range acts {
		if !a.IsBuy && strings.Contains(a.Reason, "флет-выход ветки") {
			found = true
		}
	}
	if !found {
		t.Fatalf("ожидался флет-выход ветки, получили %+v", acts)
	}
}

// TestProactiveMCGateLive — MC-гейт (B5): направленное падение свечей даёт
// высокий P(стоп раньше тейка) для лонга — заявка отклоняется; плоская история —
// проходит с масштабом ≤ 1.
func TestProactiveMCGateLive(t *testing.T) {
	cfg := proactive.DefaultCfg()
	cfg.MCSim = 200
	declining := make([]moex.Candle, 0, 300)
	base := time.Date(2026, 10, 13, 10, 0, 0, 0, risk.MSK)
	p := 100.0
	for i := 0; i < 300; i++ {
		declining = append(declining, moex.Candle{Begin: base.Add(time.Duration(i) * 5 * time.Minute), Open: p, High: p, Low: p, Close: p, Volume: 1000})
		p *= 0.999
	}
	rej, sc, _ := proactiveMC(&cfg, declining, 100, nil, 0.01, true, 7, proactive.MCObservation{Ticker: "SBER", AsOf: base.Add(300 * 5 * time.Minute), ObservedAt: base.Add(300 * 5 * time.Minute), IntervalMinutes: 5})
	if !rej {
		t.Fatalf("лонг против направленного падения должен отклоняться MC-гейтом (P=%.2f)", sc)
	}
	flat := make([]moex.Candle, 0, 300)
	for i := 0; i < 300; i++ {
		c := 100.0
		if i%2 == 0 {
			c = 100.1
		}
		flat = append(flat, moex.Candle{Begin: base.Add(time.Duration(i) * 5 * time.Minute), Open: c, High: c, Low: c, Close: c, Volume: 1000})
	}
	rej, sc, _ = proactiveMC(&cfg, flat, 100, nil, 0.01, true, 7, proactive.MCObservation{Ticker: "SBER", AsOf: base.Add(300 * 5 * time.Minute), ObservedAt: base.Add(300 * 5 * time.Minute), IntervalMinutes: 5})
	if rej || sc > 1 {
		t.Fatalf("на плоском рынке MC-гейт не должен отклонять (rej=%v, scale=%.2f)", rej, sc)
	}
}

// TestProactiveEntryMulApplied — множитель контура платится размером заявки.
func TestProactiveEntryMulApplied(t *testing.T) {
	rk := risk.New(risk.Config{PerTradeRisk: 0.01, MaxPosShare: 0.05, UseVolStop: true, StopPct: 0.05, TakePct: 0.15, MaxDailyLoss: 0.03})
	e := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), rk, execution.CostModel{}, true)
	q := Quote{Ticker: "SBER", Price: 100, StopLoss: 95, BuyLimit: 99.5, DayTurnover: 1_000_000}
	full := applyRiskToBuy(e, Action{Ticker: "SBER", IsBuy: true, Shares: 999, Reason: "x"}, []Quote{q}, 100_000, 500_000)
	half := applyRiskToBuy(e, Action{Ticker: "SBER", IsBuy: true, Shares: 999, Reason: "x", ProactMul: 0.5}, []Quote{q}, 100_000, 500_000)
	if half.Shares == 0 || 2*half.Shares > full.Shares+1 {
		t.Fatalf("множитель 0.5 должен примерно уполовинить размер: full=%d half=%d", full.Shares, half.Shares)
	}
}

// Order attribution is applied on the first fill and cleared on close.
func TestProactiveBranchOrderStamp(t *testing.T) {
	cfg := EngineConfig{ProactBranches: map[string]string{}}
	e := NewEngine(cfg, &fakeBroker{}, broker.NewJournal(""), risk.New(risk.Config{}), execution.CostModel{}, true)
	order := &orderFillEvidence{OrderID: "test", Ticker: "SBER", Buy: true, RequestedShares: 10, CumulativeShares: 10, CumulativeNotional: 1000, CumulativeCommission: 1, ProactBranch: "SBER|pullbackLevel|prevVWAP|100", ProactMul: .75}
	e.applyFillRecordedSerial("SBER", true, 10, 100, 1, "сигнал покупки", "", nil, time.Now(), false, "broker", order)
	if e.ledger["SBER"].proactBranch != "SBER|pullbackLevel|prevVWAP|100" || e.ledger["SBER"].proactMul != 0.75 {
		t.Fatalf("ветка должна пришиться к позиции: %+v", e.ledger["SBER"])
	}
	if e.cfg.ProactBranches["SBER"] != "SBER|pullbackLevel|prevVWAP|100" {
		t.Fatalf("карта веток должна получить ID: %+v", e.cfg.ProactBranches)
	}
	// Закрытие позиции снимает ветку (единый путь applyFill).
	e.applyFill("SBER", false, 10, 101, 1, "тейк-профит", "", nil, time.Now(), false)
	if e.ledger["SBER"].proactBranch != "" || e.cfg.ProactBranches["SBER"] != "" {
		t.Fatalf("ветка должна сниматься при закрытии: lp=%+v map=%+v", e.ledger["SBER"], e.cfg.ProactBranches)
	}
}

// TestDecideNearPeakGate — гейт «не покупать верх имнульса» (GEMC 14.10):
// цена у верха 30-мин диапазона + разгон вверх + композит против → лонг
// блокируется; с бычьим фоном, без разгона, в откате и при выключенном
// гейте — проходит. Зеркало шорта — «не шортить дно имнульса».
func TestDecideNearPeakGate(t *testing.T) {
	setup := func(comp float64) Quote {
		q := mkQuote("GEMC", 631.5, 0, 0, strategy.Buy)
		q.Regime = "волатильность"
		q.RVOL = 1.7
		q.Score = 0.9
		q.DropPct = 0.41   // разгон вверх за 10 свечей (GEMC: +0.41%)
		q.HighPeak = 632.2 // верх 30-минутного диапазона
		q.StratsMap = map[string]float64{"композит": comp}
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, NearPeakPct: 0.2, NearPeakRun: 0.3, NearPeakComp: 0}

	// GEMC-сетап: −0.11% от 30-мин хая, разгон +0.41%, композит −0.12 → блок.
	if acts := decide(cfg, []Quote{setup(-0.12)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("покупка верха имнульса против фона должна блокироваться, получили %+v", acts)
	}
	// Бычий фон (пробойное продолжение) — гейт молчит.
	if acts := decide(cfg, []Quote{setup(0.3)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("вход у верха с бычьим фоном не должен блокироваться, получили %+v", acts)
	}
	// Без разгона (спокойная цена у верха) — гейт молчит.
	q := setup(-0.12)
	q.DropPct = 0.1
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("вход без разгона не должен блокироваться, получили %+v", acts)
	}
	// В откате (0.65% от верха) — гейт молчит.
	q = setup(-0.12)
	q.Price = 628.0
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("вход в откате не должен блокироваться, получили %+v", acts)
	}
	// NearPeakPct=0 — гейт выключен.
	off := cfg
	off.NearPeakPct = 0
	if acts := decide(off, []Quote{setup(-0.12)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при NearPeakPct=0 гейт снят и вход должен пройти, получили %+v", acts)
	}
	// Зеркало шорта: цена у дна 30-мин диапазона, разгон вниз, композит бычий → блок.
	sq := mkSellQuote("GEMC", 624.0)
	sq.Regime = "волатильность"
	sq.RVOL = 1.7
	sq.DropPct = -0.41
	sq.LowPeak = 623.0
	sq.StratsMap = map[string]float64{"композит": 0.12}
	if acts := decide(cfg, []Quote{sq}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("шорт у дна имнульса против фона должен блокироваться, получили %+v", acts)
	}
}

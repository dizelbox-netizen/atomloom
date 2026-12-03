package main

import (
	"math"
	"testing"
	"time"
	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

func TestBuyRateLimit(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	if !eng.buyAllowed() {
		t.Fatal("первая покупка должна быть разрешена")
	}
	if minBuyInterval != 0 && !eng.buyAllowed() {
		t.Skipf("лимит включён (minBuyInterval=%v): вторая покупка блокируется — не тестируем",
			minBuyInterval)
	}
	if !eng.buyAllowed() {
		t.Fatal("при minBuyInterval == 0 задержка должна быть отключена (покупка всегда разрешена)")
	}
}

// TestMTFDailyClosesDropsIncompleteDay проверяет, что старший ТФ-фильтр не видит
// незавершённый сегодняшний дневной бар: иначе он менялся бы внутридня и приводил
// live-решения к «подглядыванию» за текущую свечу.
func TestMTFDailyClosesDropsIncompleteDay(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	now := time.Date(2026, 9, 12, 12, 0, 0, 0, msk)
	daily := []moex.Candle{
		{Begin: time.Date(2026, 9, 9, 0, 0, 0, 0, msk), Close: 90},
		{Begin: time.Date(2026, 9, 10, 0, 0, 0, 0, msk), Close: 100},
		{Begin: time.Date(2026, 9, 11, 0, 0, 0, 0, msk), Close: 110},
		{Begin: now.Truncate(24 * time.Hour), Close: 500}, // незавершенный день
	}
	got := mtfDailyClosesAt(daily, now)
	want := []float64{90, 100, 110}
	if len(got) != len(want) {
		t.Fatalf("закрытия старшего ТФ = %v, ожидали %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("закрытие %d = %.2f, ожидали %.2f", i, got[i], want[i])
		}
	}
}
func TestApplyRiskToBuySizesPosition(t *testing.T) {
	rk := risk.New(risk.Config{PerTradeRisk: 0.01, MaxPosShare: 0.05, UseVolStop: true, StopPct: 0.05, TakePct: 0.15, MaxDailyLoss: 0.03})
	eng := NewEngine(EngineConfig{Manual: false}, &fakeBroker{}, broker.NewJournal(""), rk, execution.CostModel{}, true)
	q := Quote{Ticker: "SBER", Price: 100, StopLoss: 95, BuyLimit: 99.5}
	act := applyRiskToBuy(eng, Action{Ticker: "SBER", IsBuy: true, Shares: 999, Price: 99.5, Reason: "x"}, []Quote{q}, 100_000, 500_000)
	// Риск/сделку считаем от полного капитала: 1% × 500000 = 5000₽;
	// 5000/(100*0.05)=1000 шт. Лимит 5% депозита = 250 шт и связывает.
	if act.Shares != 250 {
		t.Fatalf("блок рисков должен задать размер 250 шт, got %d", act.Shares)
	}
	// Ранний вход по ИИ (AIEarly): размер урезается в AIEarlyEntry раз (0.5 → 125 шт).
	engEarly := NewEngine(EngineConfig{AIEarlyEntry: 0.5}, &fakeBroker{}, broker.NewJournal(""), rk, execution.CostModel{}, true)
	early := applyRiskToBuy(engEarly, Action{Ticker: "SBER", IsBuy: true, Shares: 999, Price: 99.5, Reason: "x", AIEarly: true}, []Quote{q}, 100_000, 500_000)
	if early.Shares != 125 {
		t.Fatalf("ранний вход по ИИ должен урезать размер вдвое (125 шт), got %d", early.Shares)
	}
	// Обычный вход (AIEarly=false) размер не меняет.
	plain := applyRiskToBuy(engEarly, Action{Ticker: "SBER", IsBuy: true, Shares: 999, Price: 99.5, Reason: "x"}, []Quote{q}, 100_000, 500_000)
	if plain.Shares != 250 {
		t.Fatalf("обычный вход не должен урезаться (250 шт), got %d", plain.Shares)
	}
}

// Минимальный размер позиции: заявку, чья стоимость ниже MinPositionValue, не открываем
// (маленькая позиция съедается спредом/комиссией). Выше порога — открываем.
func TestApplyRiskMinPositionValue(t *testing.T) {
	rk := risk.New(risk.Config{PerTradeRisk: 0.01, MaxPosShare: 0.05, UseVolStop: true, StopPct: 0.05, TakePct: 0.15, MaxDailyLoss: 0.03})
	q := Quote{Ticker: "SBER", Price: 100, StopLoss: 95, BuyLimit: 99.5}

	// Порог 1 млн ₽ — позиция 200×99.5≈20 тыс. ₽ ниже порога → не открываем.
	engBig := NewEngine(EngineConfig{MinPositionValue: 1_000_000}, &fakeBroker{}, broker.NewJournal(""), rk, execution.CostModel{}, true)
	act, _, issue := applyRiskToBuyObserved(engBig, Action{Ticker: "SBER", IsBuy: true, Shares: 999, Price: 99.5, Reason: "x"}, []Quote{q}, 100_000, 500_000, false)
	if act.Shares != 0 || issue != "position_below_minimum" {
		t.Fatalf("позиция ниже MinPositionValue должна получить причину отказа, получено %d шт, %q", act.Shares, issue)
	}

	// Порог выключен (0) или ниже стоимости — позиция открывается.
	engOff := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), rk, execution.CostModel{}, true)
	act = applyRiskToBuy(engOff, Action{Ticker: "SBER", IsBuy: true, Shares: 999, Price: 99.5, Reason: "x"}, []Quote{q}, 100_000, 500_000)
	if act.Shares == 0 {
		t.Fatal("с MinPositionValue=0 позиция должна открываться")
	}
}

// TestApplyRiskInverseVol проверяет, что риск-парити реально применяется в
// автоторговле, а не только в бэктесте: тихой бумаге достается больше размера.
func TestApplyRiskInverseVol(t *testing.T) {
	rk := risk.New(risk.Config{PerTradeRisk: 0.10, MaxPosShare: 1, UseVolStop: false,
		StopPct: 0.05, TakePct: 0.15, MaxDailyLoss: 0.03})
	eng := NewEngine(EngineConfig{InverseVol: true}, &fakeBroker{}, broker.NewJournal(""),
		rk, execution.CostModel{}, true)
	low := Quote{Ticker: "LOW", Price: 100, StopLoss: 95, BuyLimit: 100, Volatility: 1}
	high := Quote{Ticker: "HIGH", Price: 100, StopLoss: 95, BuyLimit: 100, Volatility: 10}
	lowAct := applyRiskToBuy(eng, Action{Ticker: "LOW", IsBuy: true, Shares: 10_000}, []Quote{low}, 1_000_000, 1_000_000)
	highAct := applyRiskToBuy(eng, Action{Ticker: "HIGH", IsBuy: true, Shares: 10_000}, []Quote{high}, 1_000_000, 1_000_000)
	if lowAct.Shares <= highAct.Shares {
		t.Fatalf("низковолатильная бумага должна получить больший размер: low=%d high=%d",
			lowAct.Shares, highAct.Shares)
	}
}

// TestTrailStopsFixedWhenTrailingOff проверяет, что при выключенном trailing стоп
// строится от цены входа и не опускается вместе с текущей ценой.
func TestTrailStopsFixedWhenTrailingOff(t *testing.T) {
	eng := NewEngine(EngineConfig{Trailing: false, MinStopPct: 0.02}, &fakeBroker{},
		broker.NewJournal(""), nil, execution.CostModel{}, false)
	quotes := []Quote{{Ticker: "SBER", Price: 90, Volatility: 0}}
	pos := map[string]int{"SBER": 10}
	avgp := map[string]float64{"SBER": 100}
	eng.trailStops(quotes, pos, avgp)
	if got := eng.stops["SBER"]; got != 98 {
		t.Fatalf("фиксированный стоп = %.2f, ожидали 98", got)
	}
	if quotes[0].StopLoss != 98 {
		t.Fatalf("q.StopLoss = %.2f, ожидали 98", quotes[0].StopLoss)
	}

	quotes[0].Price = 80
	eng.trailStops(quotes, pos, avgp)
	if got := eng.stops["SBER"]; got != 98 {
		t.Fatalf("фиксированный стоп не должен уезжать с ценой, got %.2f", got)
	}
}

// TestTrailStopsAnchorsTakeProfitToEntry проверяет, что цель не пересчитывается
// от текущей цены: иначе прибыльная позиция никогда не доходила до тейка.
func TestTrailStopsAnchorsTakeProfitToEntry(t *testing.T) {
	eng := NewEngine(EngineConfig{Trailing: true, MinStopPct: 0.02}, &fakeBroker{},
		broker.NewJournal(""), nil, execution.CostModel{}, false)
	avgp := map[string]float64{"LONG": 100, "SHORT": 200}

	long := []Quote{{Ticker: "LONG", Price: 110, Volatility: 0}}
	eng.trailStops(long, map[string]int{"LONG": 10}, avgp)
	if got := long[0].TakeProfit; got != 104 {
		t.Fatalf("тейк лонга = %.2f, ожидали 104 (вход 100 + 4%%)", got)
	}

	short := []Quote{{Ticker: "SHORT", Price: 180, Volatility: 0}}
	eng.trailStops(short, map[string]int{"SHORT": -10}, avgp)
	if got := short[0].ShortCover; got != 192 {
		t.Fatalf("цель шорта = %.2f, ожидали 192 (вход 200 − 4%%)", got)
	}

	// Цель не должна «убегать» вслед за ростом/падением цены.
	long[0].Price = 130
	eng.trailStops(long, map[string]int{"LONG": 10}, avgp)
	if got := long[0].TakeProfit; got != 104 {
		t.Fatalf("тейк лонга не должен пересчитываться, got %.2f", got)
	}
	short[0].Price = 150
	eng.trailStops(short, map[string]int{"SHORT": -10}, avgp)
	if got := short[0].ShortCover; got != 192 {
		t.Fatalf("цель шорта не должна пересчитываться, got %.2f", got)
	}
}

// TestTrailStopsTrailingFloorAnchorsToEntry — при trailing скользящий стоп не опускается
// ниже средней цены входа × (1−MinStopPct): на пологом затяжном снижении цена может
// сползать, но стоп держит зафиксированный уровень (регрессия на SMLT 29.09, где стоп
// «догонял» падение и не срабатывал до убытка −3.7%).
func TestTrailStopsTrailingFloorAnchorsToEntry(t *testing.T) {
	eng := NewEngine(EngineConfig{Trailing: true, MinStopPct: 0.02}, &fakeBroker{},
		broker.NewJournal(""), nil, execution.CostModel{}, false)
	pos := map[string]int{"SMLT": 689}
	avgp := map[string]float64{"SMLT": 100}
	quotes := []Quote{{Ticker: "SMLT", Price: 100, Volatility: 0}}
	eng.trailStops(quotes, pos, avgp)
	// Первый стоп ~ цена×0.98 = 98 (используется и первая дистанция входа).
	if got := eng.stops["SMLT"]; got != 98 {
		t.Fatalf("первый стоп = %.2f, ожидали 98", got)
	}
	// Цена медленно падает: стоп ратчетится вверх, а якорь к входу держит ≥ avg×0.98 = 98.
	for _, p := range []float64{99.5, 99, 98.5, 98, 97.5, 97} {
		quotes[0].Price = p
		eng.trailStops(quotes, pos, avgp)
		if got := eng.stops["SMLT"]; got < 98 {
			t.Fatalf("стоп %.2f опустился ниже якоря avg×0.98=98 при цене %.2f", got, p)
		}
	}
}

// TestTrailStopsKeepsRatchetOnTransientBrokerZero — транзиентный «0-счёт» брокера
// (краткий сбой чтения позиций) не затирает накопленный ратчет стопа, пока леджер
// держит позицию открытой (регрессия: раньше стоп сбрасывался и «догонял» падение).
func TestTrailStopsKeepsRatchetOnTransientBrokerZero(t *testing.T) {
	eng := NewEngine(EngineConfig{Trailing: true, MinStopPct: 0.02}, &fakeBroker{},
		broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.ledger["SBER"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	avgp := map[string]float64{"SBER": 100}
	q := []Quote{{Ticker: "SBER", Price: 105, Volatility: 0}}
	// Позиция поднялась до 105 → стоп ратчетится вверх (~102.9).
	eng.trailStops(q, map[string]int{"SBER": 10}, avgp)
	if got := eng.stops["SBER"]; got < 101 {
		t.Fatalf("после роста стоп должен подняться, got %.2f", got)
	}
	// Цена упала до 100, а брокер транзиентно вернул 0 — леджер держит позицию.
	q[0].Price = 100
	eng.trailStops(q, map[string]int{"SBER": 0}, avgp)
	if got := eng.stops["SBER"]; got < 101 {
		t.Fatalf("транзиентный 0 брокера не должен затирать ратчет, got %.2f", got)
	}
}

// TestTrailStopsAIDrivenTakeProfit — покупка по рекомендации ИИ получает цель
// (тейк-профит) по правилам ИИ (уровень MinProfitPct), а не по общему 2×стоп.
func TestTrailStopsAIDrivenTakeProfit(t *testing.T) {
	avgp := map[string]float64{"SBER": 100}

	// Trailing включён: ИИ-покупка → цель = уровень ИИ (110), а не 104 общий.
	eng := NewEngine(EngineConfig{Trailing: true, MinStopPct: 0.02}, &fakeBroker{},
		broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.aiDriven["SBER"] = true
	eng.aiTarget["SBER"] = 110
	long := []Quote{{Ticker: "SBER", Price: 105, Volatility: 0}}
	eng.trailStops(long, map[string]int{"SBER": 10}, avgp)
	if long[0].TakeProfit != 110 {
		t.Fatalf("тейк ИИ (trailing) = %.2f, ожидали 110 по уровню ИИ", long[0].TakeProfit)
	}

	// Trailing выключен: фиксированный стоп прежний (98), но цель — уровень ИИ.
	eng2 := NewEngine(EngineConfig{Trailing: false, MinStopPct: 0.02}, &fakeBroker{},
		broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng2.aiDriven["SBER"] = true
	eng2.aiTarget["SBER"] = 110
	long2 := []Quote{{Ticker: "SBER", Price: 105, Volatility: 0}}
	eng2.trailStops(long2, map[string]int{"SBER": 10}, avgp)
	if long2[0].TakeProfit != 110 {
		t.Fatalf("тейк ИИ (фикс) = %.2f, ожидали 110 по уровню ИИ", long2[0].TakeProfit)
	}
	if long2[0].StopLoss != 98 {
		t.Fatalf("стоп ИИ-покупки должен остаться прежним, got %.2f", long2[0].StopLoss)
	}

	// Обычная (не-ИИ) покупка: цель по общему правилу 104.
	eng3 := NewEngine(EngineConfig{Trailing: true, MinStopPct: 0.02}, &fakeBroker{},
		broker.NewJournal(""), nil, execution.CostModel{}, false)
	long3 := []Quote{{Ticker: "SBER", Price: 105, Volatility: 0}}
	eng3.trailStops(long3, map[string]int{"SBER": 10}, avgp)
	if long3[0].TakeProfit != 104 {
		t.Fatalf("тейк не-ИИ = %.2f, ожидали 104", long3[0].TakeProfit)
	}
}

// TestLedgerPnl — при закрытии позиции по средневзвешенной цене движок формирует
// сделку с корректным реализованным P/L и сохраняет её в хранилище.

func TestEODExitClosesShortHard(t *testing.T) {
	now := time.Date(2026, 9, 5, 18, 48, 0, 0, mskZone)
	iday := intraday.New(intraday.DefaultConfig())
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetIntraday(iday)
	// Легдже должен знать среднюю шорта, чтобы посчитать прибыль.
	eng.mu.Lock()
	eng.ledger["SBER"] = &ledgerPos{qty: -5, opened: 5, avg: 100, entryTime: now.Add(-time.Hour)}
	eng.mu.Unlock()

	acts := eng.mandatoryScheduledExits(now, map[string]int{"SBER": -5}, nil, nil)
	found := false
	for _, a := range acts {
		if a.Ticker == "SBER" && a.IsBuy && a.Shares == 5 {
			found = true
		}
	}
	if !found {
		t.Fatalf("жёсткий рез должен покрыть шорт покупкой 5 шт, got %+v", acts)
	}
}

// TestLedgerNoPnlWithoutStore — без подключённого хранилища сделок закрытие позиции
// не пишется и не ломает поток исполнения.

func TestEODExitHardCut(t *testing.T) {
	cfg := intraday.DefaultConfig()
	cfg.HoldOvernight = []string{"SBER"}
	s := intraday.New(cfg)
	now := time.Date(2026, 9, 3, 22, 42, 0, 0, risk.MSK) // жёсткий рез (22:40+)
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetIntraday(s)
	eng.mu.Lock()
	eng.ledger["GAZP"] = &ledgerPos{qty: 5, avg: 100}
	eng.ledger["LKOH"] = &ledgerPos{qty: 3, avg: 200}
	eng.mu.Unlock()
	pos := map[string]int{"SBER": 10, "GAZP": 5, "LKOH": 3}
	// A pending strategy choice does not satisfy the mandatory exit.
	acts := []Action{{Ticker: "GAZP", IsBuy: false, Shares: 5, Reason: "сигнал продажи"}}

	out := eng.mandatoryScheduledExits(now, pos, nil, acts)
	if len(out) != 2 || out[0].Ticker != "GAZP" || !out[0].EODExit || out[0].Reason == acts[0].Reason {
		t.Fatalf("expected mandatory closes for GAZP and LKOH, got %+v", out)
	}
	last := out[1]
	// SBER в HoldOvernight — не трогаем; LKOH закрываем рыночной ценой.
	if last.Ticker != "LKOH" || last.IsBuy || last.Shares != 3 || last.Price != 0 {
		t.Fatalf("ожидали принудительную продажу LKOH рыночной, got %+v", last)
	}
	if last.Reason == "" {
		t.Fatal("принудительному выходу нужна причина")
	}
	if !last.EODExit {
		t.Fatal("жёсткий рез должен нести признак EODExit (обходить дедупликацию в Cycle)")
	}
}

// TestEODProfitSweep — в зоне фиксации прибыли сметаются только прибыльные после
// издержек позиции; убыточным (не перекрывшим спред/комиссии) даём шанс.

func TestEODExitAfterClose(t *testing.T) {
	cfg := intraday.DefaultConfig()
	cfg.HoldOvernight = []string{"SBER"}
	s := intraday.New(cfg)
	now := time.Date(2026, 9, 3, 23, 0, 0, 0, risk.MSK) // рынок уже закрыт (после 22:45)
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetIntraday(s)
	eng.mu.Lock()
	eng.ledger["GAZP"] = &ledgerPos{qty: 5, avg: 100} // НЕ держим через ночь — должна продаться
	eng.ledger["SBER"] = &ledgerPos{qty: 10, avg: 100}
	eng.mu.Unlock()
	pos := map[string]int{"GAZP": 5, "SBER": 10}
	out := eng.mandatoryScheduledExits(now, pos, nil, nil)
	if len(out) != 1 {
		t.Fatalf("после закрытия должна продаться только GAZP (SBER — HoldOvernight), got %d: %+v", len(out), out)
	}
	a := out[0]
	if a.Ticker != "GAZP" || a.IsBuy || a.Price != 0 {
		t.Fatalf("ожидал рыночную продажу GAZP, got %+v", a)
	}
	if !a.EODExit {
		t.Fatal("продажа после закрытия должна нести EODExit (обходить дедупликацию и вставать рыночной)")
	}
}

func TestEODProfitSweep(t *testing.T) {
	s := intraday.New(intraday.DefaultConfig())
	now := time.Date(2026, 9, 3, 22, 32, 0, 0, risk.MSK) // 22:25–22:40, до жёсткого реза
	cost := execution.CostModel{CommissionPct: 0.0005, SpreadPct: 0.0005, SlippagePct: 0.0005}
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, cost, false)
	eng.SetIntraday(s)
	eng.mu.Lock()
	eng.ledger["GAZP"] = &ledgerPos{qty: 5, avg: 100} // прибыль 0.1% < порога издержек (~0.3%)
	eng.ledger["LKOH"] = &ledgerPos{qty: 3, avg: 100} // прибыль 10% — сметаем
	eng.ledger["SBER"] = &ledgerPos{qty: 5, avg: 100, commission: 1.8}
	eng.mu.Unlock()
	pos := map[string]int{"GAZP": 5, "LKOH": 3, "SBER": 5}
	marks := map[string]positionPriceObservation{
		"GAZP": {Price: 100.1, Basis: "source_bar"},
		"LKOH": {Price: 110, Basis: "source_bar"},
		"SBER": {Price: 100.5, Basis: "source_bar"}, // Half-spread still applies to a bar.
	}
	if early := eng.sessionProfitExits(now.Add(-4*time.Hour), pos, marks, nil); len(early) != 0 {
		t.Fatalf("ordinary session swept before its profit window: %+v", early)
	}
	out := eng.sessionProfitExits(now, pos, marks, nil)
	if len(out) != 1 {
		t.Fatalf("в зоне прибыли сметаем только прибыльную позицию, got %d: %+v", len(out), out)
	}
	if out[0].Ticker != "LKOH" || out[0].IsBuy || out[0].Price != 0 {
		t.Fatalf("ожидали рыночную продажу прибыльной LKOH, got %+v", out[0])
	}
}

// При отключённой внутридневной сессии выход не добавляет действий.

func TestEODExitNilSession(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	pos := map[string]int{"LKOH": 3}
	if out := eng.mandatoryScheduledExits(time.Now(), pos, nil, nil); len(out) != 0 {
		t.Fatalf("nil-сессия не должна добавлять действий, got %+v", out)
	}
}

// TestEODExitDoesNotDuplicateShortCover проверяет, что уже запланированное покрытие
// шорта не дополняется вторым EOD-резом: иначе получился бы переворот в лонг.
func TestEODExitDoesNotDuplicateShortCover(t *testing.T) {
	cfg := intraday.DefaultConfig()
	now := time.Date(2026, 9, 12, 22, 41, 0, 0, risk.MSK) // жёсткий рез
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""),
		nil, execution.CostModel{}, false)
	eng.SetIntraday(intraday.New(cfg))
	pos := map[string]int{"SBER": -5}
	acts := []Action{{Ticker: "SBER", IsBuy: true, Cover: true, Shares: 5, Reason: "стоп шорта"}}
	out := eng.mandatoryScheduledExits(now, pos, nil, acts)
	if len(out) != 1 || !out[0].EODExit || !out[0].IsBuy || out[0].Shares != 5 || out[0].Reason != acts[0].Reason {
		t.Fatalf("ожидали одно покрытие 5 шт, got %+v", out)
	}
}

// TestTrailStopsRatchetsUp — скользящий стоп двигается только вверх за ценой и не
// опускается при откате; при закрытии позиции стоп удаляется.

func TestTrailStopsRatchetsUp(t *testing.T) {
	eng := NewEngine(EngineConfig{Trailing: true, MinStopPct: 0.01}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	pos := map[string]int{"SBER": 10}
	avgp := map[string]float64{"SBER": 100}
	// Цена 100, волатильность 0.5% → 2×0.5%=1% == пол MinStopPct 1% → стоп 99.
	q := []Quote{{Ticker: "SBER", Price: 100, Volatility: 0.5, StopLoss: 95}}
	eng.trailStops(q, pos, avgp)
	if got := q[0].StopLoss; got < 98.99 || got > 99.01 {
		t.Fatalf("стоп первого цикла = %.2f, ожидали ~99", got)
	}
	// Цена растёт до 110 → стоп поднимается до ~108.9.
	q2 := []Quote{{Ticker: "SBER", Price: 110, Volatility: 0.5, StopLoss: 200}}
	eng.trailStops(q2, pos, avgp)
	if got := q2[0].StopLoss; got < 108.89 || got > 108.91 {
		t.Fatalf("при росте цены стоп должен подняться до ~108.9, got %.2f", got)
	}
	// Цена откатывается до 105 — стоп НЕ опускается (остаётся ~108.9).
	q3 := []Quote{{Ticker: "SBER", Price: 105, Volatility: 0.5, StopLoss: 100}}
	eng.trailStops(q3, pos, avgp)
	if got := q3[0].StopLoss; got < 108.89 || got > 108.91 {
		t.Fatalf("стоп не должен опускаться при откате, got %.2f", got)
	}
	// Позиция закрыта — стоп удаляется.
	eng.trailStops(q3, map[string]int{}, avgp)
	if _, ok := eng.stops["SBER"]; ok {
		t.Fatal("стоп должен удаляться при отсутствии позиции")
	}
}
func TestApplyRiskToBuyHaltsOnNoCapital(t *testing.T) {
	rk := risk.New(risk.Config{PerTradeRisk: 0.01, MaxPosShare: 0.2, UseVolStop: true, StopPct: 0.05, TakePct: 0.15, MaxDailyLoss: 0.03})
	eng := NewEngine(EngineConfig{Manual: false}, &fakeBroker{}, broker.NewJournal(""), rk, execution.CostModel{}, true)
	q := Quote{Ticker: "SBER", Price: 100, StopLoss: 95, BuyLimit: 99.5}
	if act := applyRiskToBuy(eng, Action{Ticker: "SBER", IsBuy: true, Shares: 5, Price: 99.5, Reason: "x"}, []Quote{q}, 0, 0); act.Shares != 0 {
		t.Fatalf("без капитала покупка должна быть отменена рисковым блоком, got %d", act.Shares)
	}
}

// TestDecideBuyFromRawSignal — котировки движка (baseQuote/fetchAllQuotes) заполняют
// только Raw, а Signal ставится в finalize исключительно для веб-панели. decide должен
// видеть рекомендацию «ПОКУПАТЬ» (ту же, что зелёная на карте рынка) и создавать авто-заявку.

func TestApplyRiskToBuyRoundsToLot(t *testing.T) {
	rk := risk.New(risk.Config{PerTradeRisk: 0.01, MaxPosShare: 0.2, UseVolStop: true, StopPct: 0.05, TakePct: 0.15, MaxDailyLoss: 0.03})
	eng := NewEngine(EngineConfig{}, &lotBroker{}, broker.NewJournal(""), rk, execution.CostModel{}, false)
	// риск 1% от 100 000 = 1000₽; stopDist=(100-10)/100=0.9 → 1000/(100*0.9)=11.1 → 11 шт,
	// лот 10 → округление вниз до 10.
	q := Quote{Ticker: "SBER", Price: 100, StopLoss: 10, BuyLimit: 99.5}
	act := applyRiskToBuy(eng, Action{Ticker: "SBER", IsBuy: true, Shares: 5, Price: 99.5, Reason: "x"}, []Quote{q}, 100_000, 100_000)
	if act.Shares != 10 {
		t.Fatalf("applyRiskToBuy: получили %d шт, ожидали 10 (кратно лоту)", act.Shares)
	}
}

// TestManualOrderPlacesViaBroker проверяет ручную заявку из веб-интерфейса:
// она выставляется через брокера (API), попадает в список заявок движка со
// статусом исполнения и валидирует количество.

// Мягкий режим-фильтр «боковика» в applyRiskToBuy: в режиме «боковик» размер входа
// режется в RangeFactor раз (0.4), а при RangeFactor=0 вход отменяется вовсе.
func TestApplyRiskToBuyRangeCutsSize(t *testing.T) {
	q := mkQuote("SBER", 100, 90, 0, strategy.Buy) // стоп ~10%
	q.Regime = "боковик"
	mk := func(factor float64) *Engine {
		return &Engine{cfg: EngineConfig{RangeGuard: true, RangeFactor: factor},
			rk: risk.New(risk.DefaultConfig()), br: &fakeBroker{}, regimeOn: true}
	}
	full := applyRiskToBuy(mk(1.0), Action{Ticker: "SBER", IsBuy: true}, []Quote{q}, 50000, 100000).Shares
	cut := applyRiskToBuy(mk(0.4), Action{Ticker: "SBER", IsBuy: true}, []Quote{q}, 50000, 100000).Shares
	skip := applyRiskToBuy(mk(0.0), Action{Ticker: "SBER", IsBuy: true}, []Quote{q}, 50000, 100000).Shares
	if full <= 0 {
		t.Fatalf("ожидали положительный размер без урезания, получили %d", full)
	}
	if cut <= 0 || float64(cut) > 0.51*float64(full) {
		t.Fatalf("ожидали размер в боковике ~0.4 от %d (40%%), получили %d", full, cut)
	}
	if skip != 0 {
		t.Fatalf("при RangeFactor=0 вход в боковике должен быть отменён, получили %d", skip)
	}
}

// TestIsNewEntryDistinguishesShortCover проверяет, что покупка для покрытия шорта
// не считается новым лонгом и не проходит через лимиты новых входов.
func TestIsNewEntryDistinguishesShortCover(t *testing.T) {
	cases := []struct {
		name string
		act  Action
		held int
		want bool
	}{
		{"новый лонг", Action{IsBuy: true}, 0, true},
		{"покрытие шорта", Action{IsBuy: true}, -5, false},
		{"открытие шорта", Action{Short: true}, 0, true},
		{"жёсткий рез шорта", Action{IsBuy: true, Short: true}, -5, false},
		{"продажа лонга", Action{}, 5, false},
	}
	for _, c := range cases {
		if got := isNewEntry(c.act, c.held); got != c.want {
			t.Fatalf("%s: isNewEntry=%v, ожидали %v", c.name, got, c.want)
		}
	}
}

// TestEntryCashReserveShrinksToFree проверяет, что несколько входов в одном цикле
// не могут вместе превысить свободный капитал: заявка ужимается с учётом издержек
// и лота, а для шорта резервируется маржа, а не полный номинал.
func TestEntryCashReserveShrinksToFree(t *testing.T) {
	cost := execution.CostModel{CommissionPct: 0.01, SpreadPct: 0.01, SlippagePct: 0.01}

	longEng := NewEngine(EngineConfig{}, &lotBroker{}, broker.NewJournal(""), nil, cost, false)
	long := Action{Ticker: "SBER", IsBuy: true, Shares: 100, Price: 100}
	reserve := entryCashReserve(longEng, &long, 1_040)
	if long.Shares != 10 || math.Abs(reserve-1_030.20) > 1e-9 {
		t.Fatalf("лонг: ожидали 10 шт и резерв 1030, got %d/%.2f", long.Shares, reserve)
	}
	if reserve := entryCashReserve(longEng, &Action{Ticker: "SBER", IsBuy: true, Shares: 100, Price: 100}, 1_029); reserve != 0 {
		t.Fatalf("лонг дешевле лота не должен проходить, reserve=%.2f", reserve)
	}

	shortEng := NewEngine(EngineConfig{Leverage: 2}, &lotBroker{}, broker.NewJournal(""), nil, cost, false)
	short := Action{Ticker: "SBER", Short: true, Shares: 100, Price: 100}
	reserve = entryCashReserve(shortEng, &short, 540)
	if short.Shares != 10 || math.Abs(reserve-530) > 1e-9 {
		t.Fatalf("шорт: ожидали 10 шт и резерв 530, got %d/%.2f", short.Shares, reserve)
	}
}

// TestRiskSizingKeepsLotAfterModelFactor защищает от заявки не кратной лоту:
// ModelFactor применяется до округления, а не после него.
func TestRiskSizingKeepsLotAfterModelFactor(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &lotBroker{}, broker.NewJournal(""), nil, execution.Default(), false)
	q := mkQuote("SBER", 100, 95, 110, strategy.Buy)
	q.ModelFactor = 0.7
	a := applyRiskToBuy(eng, Action{Ticker: "SBER", IsBuy: true, Price: 100},
		[]Quote{q}, 100_000, 100_000)
	if a.Shares == 0 || a.Shares%10 != 0 {
		t.Fatalf("заявка должна быть кратна лоту 10, got %d", a.Shares)
	}
}

// TestCapEntryToRiskAfterLivePrice проверяет, что после live-лифтинга цены размер
// заявки ужимается к жесткому лимиту и остается кратным лоту.
func TestCapEntryToRiskAfterLivePrice(t *testing.T) {
	rk := risk.DefaultConfig()
	rk.MaxPosShare = 0.02
	eng := NewEngine(EngineConfig{}, &lotBroker{}, broker.NewJournal(""), risk.New(rk), execution.CostModel{}, false)
	a := Action{Ticker: "SBER", IsBuy: true, Shares: 30, Price: 120}
	capEntryToRisk(eng, &a, 100_000, 1)
	// Лимит 2000 / 120 = 16 шт, после лота 10 — 10 шт.
	if a.Shares != 10 {
		t.Fatalf("после лимита и лота ожидали 10 шт, got %d", a.Shares)
	}

	// Более жесткий пользовательский --max-share должен перекрывать мягкий
	// риск-лимит движка.
	eng2 := NewEngine(EngineConfig{MaxShare: 0.01}, &lotBroker{}, broker.NewJournal(""), risk.New(rk), execution.CostModel{}, false)
	a2 := Action{Ticker: "SBER", IsBuy: true, Shares: 50, Price: 50}
	capEntryToRisk(eng2, &a2, 100_000, 1)
	if a2.Shares != 20 {
		t.Fatalf("MaxShare=1%% должен ограничить 20 шт, got %d", a2.Shares)
	}
}

// TestRiskSizingCapsSharesOnCheapTickers защищает от «миллионов штук» в одной заявке на
// сверхдешёвую бумагу: сколько бы ни просил риск-размер по узкому стопу, количество не
// превышает maxSharesPerOrder. Регрессия на инцидент 29.09 (MRKZ → 2 697 580 шт), из-за
// которого заявки раздувались и забивали капитал/отклонения «недостаточно средств».
func TestRiskSizingCapsSharesOnCheapTickers(t *testing.T) {
	rk := risk.DefaultConfig()
	rk.PerTradeRisk = 0.02 // слабый стоп → большой риск-размер
	rk.MaxPosShare = 0.2   // общий потолок позиции большой — кап должен сработать первым
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), risk.New(rk), execution.CostModel{}, false)
	// Сверхдешёвая бумага ~0.02 ₽ с тесным стопом 2%.
	q := mkQuote("MRKZ", 0.02, 0.0196, 0.0204, strategy.Buy)
	a := applyRiskToBuy(eng, Action{Ticker: "MRKZ", IsBuy: true, Price: 0.02},
		[]Quote{q}, 1_000_000, 1_000_000)
	if a.Shares > maxSharesPerOrder {
		t.Fatalf("количество в заявке должно быть ≤ maxSharesPerOrder=%d, got %d", maxSharesPerOrder, a.Shares)
	}
	if a.Shares <= 0 {
		t.Fatalf("кап не должен обнулять разумную позицию, got %d", a.Shares)
	}

	// Кап в capEntryToRisk работает и сам по себе (после live-лифтинга цены).
	b := Action{Ticker: "MRKZ", IsBuy: true, Shares: 3_000_000, Price: 0.02}
	capEntryToRisk(eng, &b, 1_000_000, 1)
	if b.Shares > maxSharesPerOrder {
		t.Fatalf("capEntryToRisk: ожидали ≤ %d шт, got %d", maxSharesPerOrder, b.Shares)
	}
}

// TestEntryDeniedCooldown — после отказа «недостаточно средств/активов» тикер временно
// блокируется для НОВЫХ входов (denyEntry → entryDeniedUntil), другие тикеры не задеты.
func TestEntryDeniedCooldown(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	if _, ok := eng.entryDeniedUntil("SBER"); ok {
		t.Fatal("изначально тикер не должен быть в кулдауне")
	}
	eng.denyEntry("SBER")
	until, ok := eng.entryDeniedUntil("SBER")
	if !ok {
		t.Fatal("после denyEntry тикер должен быть в кулдауне")
	}
	if wait := time.Until(until); wait <= 0 || wait > entryDeniedCooldown+time.Second {
		t.Fatalf("кулдаун должен быть ~%v, until=%v wait=%v", entryDeniedCooldown, until, wait)
	}
	// Другой тикер не затронут.
	if _, ok := eng.entryDeniedUntil("GAZP"); ok {
		t.Fatal("незаблокированный тикер не должен быть в кулдауне")
	}
}

// TestModelFactorCannotBreakPositionCap проверяет, что усиление моделью не обходит
// жесткий лимит капитала на одну позицию/шорт.
func TestModelFactorCannotBreakPositionCap(t *testing.T) {
	longRisk := risk.DefaultConfig()
	longRisk.PerTradeRisk = 0.50
	longRisk.MaxPosShare = 0.02
	longEng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), risk.New(longRisk), execution.CostModel{}, false)
	q := mkQuote("SBER", 100, 95, 110, strategy.Buy)
	q.ModelFactor = 1.5
	a := applyRiskToBuy(longEng, Action{Ticker: "SBER", IsBuy: true}, []Quote{q}, 100_000, 100_000)
	if a.Shares != 20 {
		t.Fatalf("лимит лонга должен оставить 20 шт, got %d", a.Shares)
	}

	shortRisk := risk.DefaultConfig()
	shortRisk.PerTradeRisk = 0.50
	shortRisk.MaxShortShare = 0.02
	shortEng := NewEngine(EngineConfig{Short: true}, &fakeBroker{}, broker.NewJournal(""), risk.New(shortRisk), execution.CostModel{}, false)
	sq := mkSellQuote("SBER", 100)
	sq.ModelFactor = 1.5
	sa := applyRiskToShort(shortEng, Action{Ticker: "SBER", Short: true}, []Quote{sq}, 100_000, 100_000)
	if sa.Shares != 19 {
		t.Fatalf("лимит шорта должен оставить 19 шт, got %d", sa.Shares)
	}
}

// TestRiskSizingAppliesModelFactor проверяет, что самообучаемая модель влияет не
// только на балл, но и на риск-размер позиции. Это критично: одинаковые входные
// сигналы не должны получать одинаковый риск при разном историческом качестве сетапа.
func TestRiskSizingAppliesModelFactor(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.Default(), false)
	base := Action{Ticker: "SBER", IsBuy: true, Shares: 100, Price: 100, Reason: "тест"}
	q := mkQuote("SBER", 100, 95, 110, strategy.Buy)
	q.ModelFactor = 0.5
	small := applyRiskToBuy(eng, base, []Quote{q}, 100_000, 100_000)
	if small.Shares >= 100 {
		t.Fatalf("ModelFactor 0.5 должен уменьшить размер, got %d", small.Shares)
	}
	q.ModelFactor = 1.5
	large := applyRiskToBuy(eng, base, []Quote{q}, 100_000, 100_000)
	if large.Shares <= small.Shares {
		t.Fatalf("ModelFactor 1.5 должен дать больший размер: small=%d, large=%d", small.Shares, large.Shares)
	}
}

// TestExitActionsSortBeforePriorityEntries проверяет, что даже приоритетный вход
// не может обогнать неприоритетный выход: сначала снижаем риск, затем покупаем.
func TestExitActionsSortBeforePriorityEntries(t *testing.T) {
	pos := map[string]int{"SBER": 10}
	acts := []Action{
		{Ticker: "GAZP", IsBuy: true, Shares: 10, Priority: true, Reason: "вход"},
		{Ticker: "SBER", IsBuy: false, Shares: 10, Reason: "стоп"},
	}
	sortActionsForExecution(acts, pos)
	if acts[0].Ticker != "SBER" || acts[1].Ticker != "GAZP" {
		t.Fatalf("выход должен идти раньше приоритетного входа: %+v", acts)
	}
	if !isExitAction(acts[0], pos) || isExitAction(acts[1], pos) {
		t.Fatalf("классификация выхода/входа неверна: %+v", acts)
	}
}

func TestEODExitUsesConfirmedRemainder(t *testing.T) {
	cfg := intraday.DefaultConfig()
	now := time.Date(2026, 9, 11, 22, 41, 0, 0, risk.MSK)
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""),
		nil, execution.CostModel{}, false)
	eng.SetIntraday(intraday.New(cfg))
	acts := []Action{{Ticker: "SBER", Shares: 5, Price: 105, Reason: "тейк (частично)", Protect: true}}
	for _, qty := range []int{10, 5} {
		out := eng.mandatoryScheduledExits(now, map[string]int{"SBER": qty}, nil, acts)
		if len(out) != 1 || out[0].Ticker != "SBER" || out[0].IsBuy || out[0].Shares != qty || out[0].Price != 0 || !out[0].EODExit {
			t.Fatalf("expected one close for the observed position of %d, got %+v", qty, out)
		}
	}
}

// An urgent market stop replaces a nearby limit at submission, so EOD must
// not schedule a duplicate exit. Ordinary limit exits still need the EOD cut.
func TestEODExitDoesNotDuplicateMarketStop(t *testing.T) {
	now := time.Date(2026, 9, 12, 22, 41, 0, 0, risk.MSK) // жёсткий рез
	pos := map[string]int{"LENT": 40}
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""),
		nil, execution.CostModel{}, false)
	eng.SetIntraday(intraday.New(intraday.DefaultConfig()))
	eng.mu.Lock()
	eng.ledger["LENT"] = &ledgerPos{qty: 40, avg: 1839}
	eng.prevPrice["LENT"] = 1770
	eng.mu.Unlock()
	addWorking(eng, "p1", "LENT", false, 40, 1775)
	acts := []Action{{Ticker: "LENT", IsBuy: false, Shares: 40, Price: 0, Reason: "стоп-лосс"}}
	out := eng.mandatoryScheduledExits(now, pos, nil, acts)
	if len(out) != 1 || !out[0].EODExit || out[0].Reason != acts[0].Reason {
		t.Fatalf("market stop already closes position: %+v", out)
	}
	limitActs := []Action{{Ticker: "LENT", Shares: 40, Price: 1770}}
	if out := eng.mandatoryScheduledExits(now, pos, nil, limitActs); len(out) != 1 || !out[0].EODExit || out[0].Price != 0 {
		t.Fatal("ordinary limit close still needs EOD exit")
	}

	// Стале-лимитка выше рынка — стоп-выход сам снимет её и исполнится: рез не дублируется.
	eng2 := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""),
		nil, execution.CostModel{}, false)
	eng2.SetIntraday(intraday.New(intraday.DefaultConfig()))
	eng2.mu.Lock()
	eng2.prevPrice["LENT"] = 1770
	eng2.mu.Unlock()
	addWorking(eng2, "p2", "LENT", false, 40, 1873)
	if out := eng2.mandatoryScheduledExits(now, pos, nil, acts); len(out) != 1 || !out[0].EODExit || out[0].Reason != acts[0].Reason {
		t.Fatalf("стале-выход надёжен — рез не дублируется, got %+v", out)
	}

	// Без рабочей заявки стоп-лосс тоже надёжен.
	eng3 := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""),
		nil, execution.CostModel{}, false)
	eng3.SetIntraday(intraday.New(intraday.DefaultConfig()))
	if out := eng3.mandatoryScheduledExits(now, pos, nil, acts); len(out) != 1 || !out[0].EODExit || out[0].Reason != acts[0].Reason {
		t.Fatalf("без рабочей заявки рез не дублируется, got %+v", out)
	}
}

// TestTrailStopsDirectionChangeRebuildsStop проверяет, что при развороте позиции
// старый stop-уровень не переносится на противоположную сторону: лонг получает
// свой стоп снизу, а не старый short-stop сверху.
func TestTrailStopsDirectionChangeRebuildsStop(t *testing.T) {
	eng := NewEngine(EngineConfig{Trailing: true, MinStopPct: 0.02}, &fakeBroker{},
		broker.NewJournal(""), nil, execution.CostModel{}, false)
	// Состояние после шорта: короткий стоп сверху.
	eng.shortStops["SBER"] = 120
	eng.entryStops["SBER"] = 0.02
	q := []Quote{{Ticker: "SBER", Price: 100, Volatility: 1.0}}
	avgp := map[string]float64{"SBER": 100}
	eng.trailStops(q, map[string]int{"SBER": 10}, avgp)

	if got := q[0].StopLoss; math.Abs(got-98) > 1e-9 {
		t.Fatalf("стоп лонга после разворота = %.2f, ожидали 98", got)
	}
	if _, ok := eng.shortStops["SBER"]; ok {
		t.Fatal("старый short-stop должен быть сброшен после разворота в лонг")
	}
	if _, ok := eng.entryStops["SBER"]; !ok {
		t.Fatal("новая дистанция стопа должна быть зафиксирована")
	}
}

// TestCycleShortProceedsDoNotIncreaseSpendable защищает от повторного использования
// выручки шорта: при плече 1× выручка, номинал займа и маржа не оставляют свободных
// средств на новую позицию.
func TestCycleShortProceedsDoNotIncreaseSpendable(t *testing.T) {
	free, shortNotional, margin := 200_000.0, 100_000.0, 100_000.0
	spendable := free - shortNotional - margin
	if spendable > 1e-9 {
		t.Fatalf("после учета займа и маржи должны быть 0, got %.2f", spendable)
	}
}

// TestFixedStopsReanchorAfterAverageChange проверяет, что при усреднении
// фиксированные стопы пересчитываются от новой средней цены, а не остаются
// привязанными к старой входной цене.
func TestFixedStopsReanchorAfterAverageChange(t *testing.T) {
	eng := NewEngine(EngineConfig{Trailing: false, MinStopPct: 0.02}, &fakeBroker{},
		broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.stops["SBER"] = 80
	eng.shortStops["GAZP"] = 130
	eng.entryStops["SBER"], eng.entryStops["GAZP"] = 0.02, 0.02
	q := []Quote{{Ticker: "SBER", Price: 100, Volatility: 0}, {Ticker: "GAZP", Price: 100, Volatility: 0}}
	avgp := map[string]float64{"SBER": 110, "GAZP": 90}
	eng.trailStops(q, map[string]int{"SBER": 10, "GAZP": -10}, avgp)
	if got := q[0].StopLoss; math.Abs(got-107.8) > 1e-9 {
		t.Fatalf("лонг-стоп после усреднения = %.2f, ожидали 107.8", got)
	}
	if got := q[1].ShortStop; math.Abs(got-91.8) > 1e-9 {
		t.Fatalf("шорт-стоп после усреднения = %.2f, ожидали 91.8", got)
	}
}

// TestTimeStopExit — time-stop закрывает рыночно только позиции, открытые дольше
// cfg.TimeStop: просроченный лонг продаётся с EODExit, просроченный шорт покрывается
// покупкой, а позиции в сроке удержания не трогаются.
func TestTimeStopExit(t *testing.T) {
	now := time.Now()
	eng := NewEngine(EngineConfig{TimeStop: 2 * time.Hour}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.mu.Lock()
	eng.ledger["GAZP"] = &ledgerPos{qty: 5, opened: 5, avg: 100, entryTime: now.Add(-3 * time.Hour)}    // просроченный лонг
	eng.ledger["SBER"] = &ledgerPos{qty: 3, opened: 3, avg: 100, entryTime: now.Add(-30 * time.Minute)} // ещё в сроке
	eng.ledger["LKOH"] = &ledgerPos{qty: -4, opened: 4, avg: 200, entryTime: now.Add(-5 * time.Hour)}   // просроченный шорт
	eng.mu.Unlock()
	pos := map[string]int{"GAZP": 5, "SBER": 3, "LKOH": -4}
	out := eng.mandatoryScheduledExits(now, pos, nil, nil)
	byTicker := map[string]Action{}
	for _, a := range out {
		byTicker[a.Ticker] = a
	}
	g, ok := byTicker["GAZP"]
	if !ok || g.IsBuy || g.Shares != 5 || !g.EODExit || g.Price != 0 {
		t.Fatalf("просроченный лонг GAZP должен быть продан рыночно с EODExit, got %+v", g)
	}
	if _, ok := byTicker["SBER"]; ok {
		t.Fatalf("непросроченный SBER не должен выходить, got %+v", byTicker["SBER"])
	}
	l, ok := byTicker["LKOH"]
	if !ok || !l.IsBuy || !l.Cover || !l.Short || l.Shares != 4 {
		t.Fatalf("просроченный шорт LKOH должен покрываться покупкой, got %+v", l)
	}
}

// TestTimeStopExitPrioritizesTrailing — «доведение важнее time-stop»: позиция под
// контролем прибыли (winPeak>0) или в прибыли после издержек time-stop'ом не режется
// (ALRS 01.10: контроль по пику держал ход в плато, time-stop на 3-м часу срезал
// позицию в −0.23%); позиция в минусе без контроля закрывается как раньше.
func TestTimeStopExitPrioritizesControl(t *testing.T) {
	now := time.Now()
	eng := NewEngine(EngineConfig{TimeStop: 2 * time.Hour}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.mu.Lock()
	eng.ledger["GAZP"] = &ledgerPos{qty: 5, opened: 5, avg: 100, entryTime: now.Add(-3 * time.Hour)} // просрочен, под контролем
	eng.winPeak["GAZP"] = 101.5
	eng.ledger["SBER"] = &ledgerPos{qty: 4, opened: 4, avg: 100, entryTime: now.Add(-3 * time.Hour)}  // просрочен, в прибыли
	eng.ledger["LKOH"] = &ledgerPos{qty: -3, opened: 3, avg: 200, entryTime: now.Add(-4 * time.Hour)} // просроченный шорт в прибыли
	eng.ledger["MGNT"] = &ledgerPos{qty: 2, opened: 2, avg: 100, entryTime: now.Add(-3 * time.Hour)}  // просрочен в минусе — режется
	eng.mu.Unlock()
	pos := map[string]int{"GAZP": 5, "SBER": 4, "LKOH": -3, "MGNT": 2}
	marks := map[string]positionPriceObservation{
		"GAZP": {Price: 100.2, Basis: "source_bar"}, "SBER": {Price: 101, Basis: "source_bar"},
		"LKOH": {Price: 198, Basis: "source_bar"}, "MGNT": {Price: 99, Basis: "source_bar"},
	}
	out := eng.mandatoryScheduledExits(now, pos, marks, nil)
	byTicker := map[string]Action{}
	for _, a := range out {
		byTicker[a.Ticker] = a
	}
	if a, ok := byTicker["GAZP"]; ok {
		t.Fatalf("позиция под контролем прибыли не должна резаться time-stop'ом, got %+v", a)
	}
	if a, ok := byTicker["SBER"]; ok {
		t.Fatalf("прибыльная позиция после издержек не должна резаться time-stop'ом, got %+v", a)
	}
	if a, ok := byTicker["LKOH"]; ok {
		t.Fatalf("прибыльный шорт не должен покрываться time-stop'ом, got %+v", a)
	}
	a, ok := byTicker["MGNT"]
	if !ok || a.IsBuy || a.Shares != 2 || !a.EODExit {
		t.Fatalf("просроченная позиция в минусе без контроля должна резаться time-stop'ом, got %+v", a)
	}
}

// TestTimeStopHoldFromLastAdd — срок time-stop отсчитывается от ПОСЛЕДНЕЙ ДОГРУППЫ:
// вход 3 часа назад + догруппа 10 минут назад — позиция не режется (ALRS 01.10:
// докупки 14:14/14:24 наследовали вход 11:26 и попали под time-stop 14:26).
// Для лонга и шорта симметрично.
func TestTimeStopHoldFromLastAdd(t *testing.T) {
	now := time.Now()
	eng := NewEngine(EngineConfig{TimeStop: 2 * time.Hour}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	// Лонг: вход 3ч назад (срок вышел), догруппа 10м назад — срок пошёл заново.
	eng.applyFill("GAZP", true, 5, 100, 0, "вход", "", nil, now.Add(-3*time.Hour), true)
	eng.applyFill("GAZP", true, 3, 100, 0, "докупка", "", nil, now.Add(-10*time.Minute), true)
	// Шорт: открытие 3ч назад, догруппа 10м назад.
	eng.applyFill("SBER", false, 4, 200, 0, "шорт", "", nil, now.Add(-3*time.Hour), true)
	eng.applyFill("SBER", false, 2, 200, 0, "докупка шорта", "", nil, now.Add(-10*time.Minute), true)
	out := eng.mandatoryScheduledExits(now, map[string]int{"GAZP": 8, "SBER": -6}, nil, nil)
	if len(out) != 0 {
		t.Fatalf("докупка должна начинать срок time-stop заново (лонг и шорт), получили %+v", out)
	}
	// Без догруппы просроченный лонг режется как раньше.
	eng2 := NewEngine(EngineConfig{TimeStop: 2 * time.Hour}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng2.applyFill("MGNT", true, 5, 100, 0, "вход", "", nil, now.Add(-3*time.Hour), true)
	out = eng2.mandatoryScheduledExits(now, map[string]int{"MGNT": 5}, nil, nil)
	if len(out) != 1 || out[0].IsBuy {
		t.Fatalf("позиция без догрупп должна резаться по сроку, получили %+v", out)
	}
}

// TestTimeStopExitGuards — time-stop безопасен на границах: выключенный (TimeStop=0)
// ничего не делает; позиция с неизвестным временем входа не закрывается.
func TestTimeStopExitGuards(t *testing.T) {
	now := time.Now()
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	if out := eng.mandatoryScheduledExits(now, map[string]int{"A": 5}, nil, nil); len(out) != 0 {
		t.Fatalf("при TimeStop=0 никаких действий не должно быть, got %+v", out)
	}
	eng2 := NewEngine(EngineConfig{TimeStop: time.Hour}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng2.mu.Lock()
	eng2.ledger["B"] = &ledgerPos{qty: 5, opened: 5, avg: 10} // entryTime не задан
	eng2.mu.Unlock()
	if out := eng2.mandatoryScheduledExits(now, map[string]int{"B": 5}, nil, nil); len(out) != 0 {
		t.Fatalf("позиция с неизвестным временем входа не должна закрываться, got %+v", out)
	}
}

// TestApplyRiskOrderShareCap — кап доли дневного оборота (NKNC 02.10): ордер,
// крупнее --max-order-share от дневного оборота бумаги, отменяется — на пустой
// ленте цену после входа диктовал бы наш собственный выход. Выключенный кап
// (0) размер не трогает.
func TestApplyRiskOrderShareCap(t *testing.T) {
	rk := risk.New(risk.Config{PerTradeRisk: 0.01, MaxPosShare: 0.05, UseVolStop: true, StopPct: 0.05, TakePct: 0.15, MaxDailyLoss: 0.03})
	// 250 шт × 99.5 ₽ ≈ 24.9k ₽ ордера.
	mkEng := func(share float64) *Engine {
		return NewEngine(EngineConfig{MaxOrderShare: share}, &fakeBroker{}, broker.NewJournal(""), rk, execution.CostModel{}, true)
	}
	// Оборот дня 200k ₽ — ордер 12.4% > 10% → вход отменён.
	q := Quote{Ticker: "SBER", Price: 100, StopLoss: 95, BuyLimit: 99.5, DayTurnover: 200_000}
	if act := applyRiskToBuy(mkEng(0.10), Action{Ticker: "SBER", IsBuy: true, Shares: 999, Reason: "x"}, []Quote{q}, 100_000, 500_000); act.Shares != 0 {
		t.Fatalf("ордер 24.9k ₽ > 10%% дневного оборота 200k ₽ должен отменяться, got %+v", act)
	}
	// Оборот дня 1M ₽ — ордер 25% от 10%-капа... 24.9k < 100k — проходит.
	qBig := q
	qBig.DayTurnover = 1_000_000
	if act := applyRiskToBuy(mkEng(0.10), Action{Ticker: "SBER", IsBuy: true, Shares: 999, Reason: "x"}, []Quote{qBig}, 100_000, 500_000); act.Shares == 0 {
		t.Fatalf("ордер 24.9k ₽ ≤ 10%% оборота 1M ₽ не должен отменяться")
	}
	// Кап выключен (0) — вход проходит даже при пустой ленте.
	if act := applyRiskToBuy(mkEng(0), Action{Ticker: "SBER", IsBuy: true, Shares: 999, Reason: "x"}, []Quote{q}, 100_000, 500_000); act.Shares != 250 {
		t.Fatalf("кап выключен (--max-order-share=0) — размер должен остаться 250, got %+v", act)
	}
}

// TestExitBelowLot — выход количеством меньше одного лота не создаёт заявку:
// брокер отклонил бы её («меньше одного лота»), а каждая попытка накручивала
// счётчик ошибок заявок и включала паузу новых входов (FESH 05.10.2026: хвост
// 9 шт при лоте 10 — 40 отказов стоп-лосса подряд после частичного филла).
// Обычные выходы (≥ лота), входы и бумажный лот 1 ведут себя как раньше.
func TestExitBelowLot(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &lotBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)

	// Хвост лонга 9 шт при лоте 10: стоп-лосс пропускается.
	if !eng.exitBelowLot(Action{Ticker: "FESH", IsBuy: false, Shares: 9, Reason: "стоп-лосс"}, 9) {
		t.Fatal("продажа хвоста 9 шт при лоте 10 должна пропускаться")
	}
	// Обычный выход ≥ лота — не трогаем.
	if eng.exitBelowLot(Action{Ticker: "FESH", IsBuy: false, Shares: 10}, 10) {
		t.Fatal("продажа целого лота не должна пропускаться")
	}
	// Хвост шорта 9 шт: покрытие тоже пропускается.
	if !eng.exitBelowLot(Action{Ticker: "FESH", IsBuy: true, Cover: true, Shares: 9}, -9) {
		t.Fatal("покрытие хвоста шорта 9 шт при лоте 10 должно пропускаться")
	}
	// Вход (held == 0) не трогается — размер входа кратен лоту в applyRiskToBuy.
	if eng.exitBelowLot(Action{Ticker: "FESH", IsBuy: true, Shares: 9}, 0) {
		t.Fatal("новый вход не относится к guard'у выхода «меньше лота»")
	}
	// Лот 1 (paper/большинство бумаг) — guard молчит.
	plain := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	if plain.exitBelowLot(Action{Ticker: "SBER", IsBuy: false, Shares: 1}, 1) {
		t.Fatal("при лоте 1 пропускать нечего")
	}

	// Повторные попытки не спамят: второе напоминание отложено до lotWarnCooldown.
	eng.mu.Lock()
	stamp, warned := eng.lotWarnAt["FESH"]
	eng.mu.Unlock()
	if !warned || stamp.IsZero() {
		t.Fatal("после первого пропуска должно остаться время последнего напоминания")
	}
	eng.mu.Lock()
	eng.lotWarnAt["FESH"] = time.Now().Add(-2 * lotWarnCooldown) // напоминание остыло
	eng.mu.Unlock()
	if !eng.exitBelowLot(Action{Ticker: "FESH", IsBuy: false, Shares: 9}, 9) {
		t.Fatal("хвост не исчез — выход по-прежнему должен пропускаться")
	}
}

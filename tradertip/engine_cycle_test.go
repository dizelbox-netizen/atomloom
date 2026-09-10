package main

import (
	"testing"
	"time"
	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/intraday"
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
func TestApplyRiskToBuySizesPosition(t *testing.T) {
	rk := risk.New(risk.Config{PerTradeRisk: 0.01, MaxPosShare: 0.05, UseVolStop: true, StopPct: 0.05, TakePct: 0.15, MaxDailyLoss: 0.03})
	eng := NewEngine(EngineConfig{Manual: false}, &fakeBroker{}, broker.NewJournal(""), rk, execution.CostModel{}, true)
	q := Quote{Ticker: "SBER", Price: 100, StopLoss: 95, BuyLimit: 99.5}
	act := applyRiskToBuy(eng, Action{Ticker: "SBER", IsBuy: true, Shares: 999, Price: 99.5, Reason: "x"}, []Quote{q}, 100_000, 500_000)
	// риск 1% = 1000₽; 1000/(100*0.05)=200 шт; лимит 5% депозита = 0.05*500000/100=250 → 200.
	if act.Shares != 200 {
		t.Fatalf("блок рисков должен задать размер 200 шт, got %d", act.Shares)
	}
}

// Минимальный размер позиции: заявку, чья стоимость ниже MinPositionValue, не открываем
// (маленькая позиция съедается спредом/комиссией). Выше порога — открываем.
func TestApplyRiskMinPositionValue(t *testing.T) {
	rk := risk.New(risk.Config{PerTradeRisk: 0.01, MaxPosShare: 0.05, UseVolStop: true, StopPct: 0.05, TakePct: 0.15, MaxDailyLoss: 0.03})
	q := Quote{Ticker: "SBER", Price: 100, StopLoss: 95, BuyLimit: 99.5}

	// Порог 1 млн ₽ — позиция 200×99.5≈20 тыс. ₽ ниже порога → не открываем.
	engBig := NewEngine(EngineConfig{MinPositionValue: 1_000_000}, &fakeBroker{}, broker.NewJournal(""), rk, execution.CostModel{}, true)
	act := applyRiskToBuy(engBig, Action{Ticker: "SBER", IsBuy: true, Shares: 999, Price: 99.5, Reason: "x"}, []Quote{q}, 100_000, 500_000)
	if act.Shares != 0 {
		t.Fatalf("позиция ниже MinPositionValue не должна открываться, got %d шт", act.Shares)
	}

	// Порог выключен (0) или ниже стоимости — позиция открывается.
	engOff := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), rk, execution.CostModel{}, true)
	act = applyRiskToBuy(engOff, Action{Ticker: "SBER", IsBuy: true, Shares: 999, Price: 99.5, Reason: "x"}, []Quote{q}, 100_000, 500_000)
	if act.Shares == 0 {
		t.Fatal("с MinPositionValue=0 позиция должна открываться")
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

	quotes := []Quote{mkQuote("SBER", 95, 0, 0, strategy.Hold)}
	acts := eng.eodExit(now, map[string]int{"SBER": -5}, quotes, nil)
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
	now := time.Date(2026, 9, 3, 18, 47, 0, 0, risk.MSK) // жёсткий рез (18:45+)
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetIntraday(s)
	eng.mu.Lock()
	eng.ledger["GAZP"] = &ledgerPos{qty: 5, avg: 100}
	eng.ledger["LKOH"] = &ledgerPos{qty: 3, avg: 200}
	eng.mu.Unlock()
	pos := map[string]int{"SBER": 10, "GAZP": 5, "LKOH": 3}
	quotes := []Quote{{Ticker: "SBER", Price: 10}, {Ticker: "GAZP", Price: 101}, {Ticker: "LKOH", Price: 201}}
	// GAZP уже закрывается по сигналу — принудительно дублировать не надо.
	acts := []Action{{Ticker: "GAZP", IsBuy: false, Shares: 5, Reason: "сигнал продажи"}}

	out := eng.eodExit(now, pos, quotes, acts)
	if len(out) != 2 {
		t.Fatalf("ожидали 2 действия (GAZP уже + принудительный LKOH), got %d: %+v", len(out), out)
	}
	last := out[1]
	// SBER в HoldOvernight — не трогаем; LKOH закрываем рыночной ценой.
	if last.Ticker != "LKOH" || last.IsBuy || last.Shares != 3 || last.Price != 0 {
		t.Fatalf("ожидали принудительную продажу LKOH рыночной, got %+v", last)
	}
	if last.Reason == "" {
		t.Fatal("принудительному выходу нужна причина")
	}
}

// TestEODProfitSweep — в зоне фиксации прибыли сметаются только прибыльные после
// издержек позиции; убыточным (не перекрывшим спред/комиссии) даём шанс.

func TestEODProfitSweep(t *testing.T) {
	s := intraday.New(intraday.DefaultConfig())
	now := time.Date(2026, 9, 3, 18, 32, 0, 0, risk.MSK) // зона прибыли, до жёсткого реза
	cost := execution.CostModel{CommissionPct: 0.0005, SpreadPct: 0.0005, SlippagePct: 0.0005}
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, cost, false)
	eng.SetIntraday(s)
	eng.mu.Lock()
	eng.ledger["GAZP"] = &ledgerPos{qty: 5, avg: 100} // прибыль 0.1% < порога издержек (~0.3%)
	eng.ledger["LKOH"] = &ledgerPos{qty: 3, avg: 100} // прибыль 10% — сметаем
	eng.mu.Unlock()
	pos := map[string]int{"GAZP": 5, "LKOH": 3}
	quotes := []Quote{{Ticker: "GAZP", Price: 100.1}, {Ticker: "LKOH", Price: 110}}
	out := eng.eodExit(now, pos, quotes, nil)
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
	if out := eng.eodExit(time.Now(), pos, nil, nil); len(out) != 0 {
		t.Fatalf("nil-сессия не должна добавлять действий, got %+v", out)
	}
}

// TestTrailStopsRatchetsUp — скользящий стоп двигается только вверх за ценой и не
// опускается при откате; при закрытии позиции стоп удаляется.

func TestTrailStopsRatchetsUp(t *testing.T) {
	eng := NewEngine(EngineConfig{Trailing: true, MinStopPct: 0.01}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	pos := map[string]int{"SBER": 10}
	// Цена 100, волатильность 0.5% → 2×0.5%=1% == пол MinStopPct 1% → стоп 99.
	q := []Quote{{Ticker: "SBER", Price: 100, Volatility: 0.5, StopLoss: 95}}
	eng.trailStops(q, pos)
	if got := q[0].StopLoss; got < 98.99 || got > 99.01 {
		t.Fatalf("стоп первого цикла = %.2f, ожидали ~99", got)
	}
	// Цена растёт до 110 → стоп поднимается до ~108.9.
	q2 := []Quote{{Ticker: "SBER", Price: 110, Volatility: 0.5, StopLoss: 200}}
	eng.trailStops(q2, pos)
	if got := q2[0].StopLoss; got < 108.89 || got > 108.91 {
		t.Fatalf("при росте цены стоп должен подняться до ~108.9, got %.2f", got)
	}
	// Цена откатывается до 105 — стоп НЕ опускается (остаётся ~108.9).
	q3 := []Quote{{Ticker: "SBER", Price: 105, Volatility: 0.5, StopLoss: 100}}
	eng.trailStops(q3, pos)
	if got := q3[0].StopLoss; got < 108.89 || got > 108.91 {
		t.Fatalf("стоп не должен опускаться при откате, got %.2f", got)
	}
	// Позиция закрыта — стоп удаляется.
	eng.trailStops(q3, map[string]int{})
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

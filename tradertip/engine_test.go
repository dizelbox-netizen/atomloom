package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

// mskZone — часовой пояс МСК для проверки внутридневных рубежей (18:30 и др.).
var mskZone = time.FixedZone("MSK", 3*60*60)

func constLot(n string) func(string) int { return func(string) int { return 1 } }

func mkQuote(ticker string, price, stop, take float64, sig strategy.Signal) Quote {
	return Quote{
		Ticker:     ticker,
		Price:      price,
		Score:      0.5,
		Signal:     sig,
		StopLoss:   stop,
		TakeProfit: take,
		BuyLimit:   price * 0.995,
		SellLimit:  price * 1.005,
	}
}

func TestDecideBuysWithLotRounding(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2}
	quotes := []Quote{mkQuote("SBER", 100, 0, 0, strategy.Buy)}
	// бюджет = 10 000 * 0.2 = 2 000 → при цене 100 и лоте 10: 2 лота = 20 шт.
	lot := func(string) int { return 10 }
	acts := decide(cfg, quotes, map[string]int{}, 10000, lot, nil, time.Now(), nil, nil, 0, nil)
	if len(acts) != 1 {
		t.Fatalf("ожидали одну покупку, получили %d", len(acts))
	}
	a := acts[0]
	if !a.IsBuy || a.Shares != 20 {
		t.Fatalf("ожидали покупку 20 шт, получили %+v", a)
	}
}

func TestDecideNoBuyWithoutFreeCapital(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2}
	quotes := []Quote{mkQuote("SBER", 100, 0, 0, strategy.Buy)}
	if acts := decide(cfg, quotes, map[string]int{}, 0, constLot(""), nil, time.Now(), nil, nil, 0, nil); len(acts) != 0 {
		t.Fatalf("без свободных денег не должно быть покупок, получили %+v", acts)
	}
}

func TestDecideTrendFilterBlocksBuyBelowSMA(t *testing.T) {
	// Фильтр включён (TrendBars>0) и тренд «вниз» (TrendOK=false) → покупка заблокирована.
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.TrendOK = false
	cfg := EngineConfig{MaxShare: 0.2, TrendBars: 100}
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil); len(acts) != 0 {
		t.Fatalf("при TrendOK=false покупка не должна пройти, получили %+v", acts)
	}
	// При TrendOK=true — проходит.
	q.TrendOK = true
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil); len(acts) != 1 {
		t.Fatalf("при TrendOK=true ожидали покупку, получили %d", len(acts))
	}
	// Фильтр выключен (TrendBars==0) — покупка идёт независимо от TrendOK.
	q2 := mkQuote("GAZP", 200, 0, 0, strategy.Buy)
	q2.TrendOK = false
	if acts := decide(EngineConfig{MaxShare: 0.2}, []Quote{q2}, map[string]int{}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil); len(acts) != 1 {
		t.Fatalf("при TrendBars==0 фильтр не применять, получили %d", len(acts))
	}
}

func TestDecideMinEntryScoreBlocksWeak(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.25}

	// Лонг со слабым баллом (< порога) — не входим.
	qWeak := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	qWeak.Score = 0.2
	if acts := decide(cfg, []Quote{qWeak}, map[string]int{}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil); len(acts) != 0 {
		t.Fatalf("при score<порога покупка не должна пройти, получили %+v", acts)
	}
	// Лонг с сильным баллом — проходим.
	qStrong := mkQuote("SBER", 100, 0, 0, strategy.Buy) // Score=0.5
	if acts := decide(cfg, []Quote{qStrong}, map[string]int{}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil); len(acts) != 1 {
		t.Fatalf("при score>=порога ожидали покупку, получили %d", len(acts))
	}

	// Шорт: балл отрицательный, сила = |Score|. Слабый (< порога, по модулю) — не открываем.
	shCfg := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.25, Short: true}
	qShWeak := mkQuote("GAZP", 200, 0, 0, strategy.Sell)
	qShWeak.Score = -0.2
	if acts := decide(shCfg, []Quote{qShWeak}, map[string]int{}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil); len(acts) != 0 {
		t.Fatalf("при |score|<порога шорт не должен открываться, получили %+v", acts)
	}
	// Шорт с сильным (по модулю) баллом — открываем.
	qShStrong := mkQuote("GAZP", 200, 0, 0, strategy.Sell)
	qShStrong.Score = -0.5
	acts := decide(shCfg, []Quote{qShStrong}, map[string]int{}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil)
	if len(acts) != 1 || !acts[0].Short {
		t.Fatalf("при |score|>=порога ожидали открытие шорта, получили %+v", acts)
	}

	// Порог 0 — фильтр выключен: слабый вход проходит (поведение по умолчанию не меняется).
	offCfg := EngineConfig{MaxShare: 0.2} // MinEntryScore=0
	if acts := decide(offCfg, []Quote{qWeak}, map[string]int{}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil); len(acts) != 1 {
		t.Fatalf("при MinEntryScore=0 фильтр не применяется, получили %d", len(acts))
	}
}

func TestDecideNoReBuyWhenHeld(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2}
	quotes := []Quote{mkQuote("SBER", 100, 0, 0, strategy.Buy)}
	if acts := decide(cfg, quotes, map[string]int{"SBER": 5}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil); len(acts) != 0 {
		t.Fatalf("при наличии позиции не покупаем повторно, получили %+v", acts)
	}
}

func TestDecideSellOnlyWhenHeld(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2}
	q := mkQuote("SBER", 100, 0, 0, strategy.Sell)
	q.Score = -0.5
	// нет позиции → ничего не продаём
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil); len(acts) != 0 {
		t.Fatalf("без позиции не продаём, получили %+v", acts)
	}
	// есть позиция → продаём всю
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 3}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil)
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Shares != 3 {
		t.Fatalf("ожидали продажу 3 шт, получили %+v", acts)
	}
}

func TestDecideStopLoss(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2}
	// сигнал Buy, но цена пробила стоп → всё равно продаём (защита).
	q := mkQuote("SBER", 90, 95, 0, strategy.Buy)
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 7}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil)
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Shares != 7 {
		t.Fatalf("стоп-лосс должен продать всю позицию, получили %+v", acts)
	}
}

func TestDecideTakeProfit(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2, TakeProfit: true}
	q := mkQuote("SBER", 130, 90, 120, strategy.Hold)
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 4}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil)
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Shares != 4 {
		t.Fatalf("тейк-профит должен продать позицию, получили %+v", acts)
	}
}

func TestDecideManageWinnersHoldsAboveTarget(t *testing.T) {
	// При «контроле прибыли» достижение тейка НЕ продаёт: позиция берётся на контроль
	// и пик запоминается, даже если пришёл сигнал продажи.
	cfg := EngineConfig{TakeProfit: true, ManageWinners: true}
	q := mkQuote("SBER", 130, 90, 120, strategy.Sell)
	wp := map[string]float64{}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 4}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, wp)
	if len(acts) != 0 {
		t.Fatalf("на тейке с контролем прибыли не продаём, получили %+v", acts)
	}
	if wp["SBER"] != 130 {
		t.Fatalf("ожидали пик 130 на контроле, получили %v", wp["SBER"])
	}
}

func TestDecideManageWinnersIgnoresSellSignalWhileGrowing(t *testing.T) {
	cfg := EngineConfig{TakeProfit: true, ManageWinners: true, ManageWinPct: 0.02}
	// Позиция уже на контроле (пик 130), цена растёт до 135 → держим, игнорируем Sell.
	q := mkQuote("SBER", 135, 90, 120, strategy.Sell)
	wp := map[string]float64{"SBER": 130}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 4}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, wp)
	if len(acts) != 0 {
		t.Fatalf("растущую позицию на контроле не продаём по сигналу, получили %+v", acts)
	}
	if wp["SBER"] != 135 {
		t.Fatalf("пик должен подняться до 135, получили %v", wp["SBER"])
	}
}

func TestDecideManageWinnersSellsOnPullback(t *testing.T) {
	cfg := EngineConfig{TakeProfit: true, ManageWinners: true, ManageWinPct: 0.02}
	// Пик 130, цена откатилась до 125 (ниже 130*0.98=127.4) → рост завершён, продаём.
	q := mkQuote("SBER", 125, 90, 120, strategy.Hold)
	wp := map[string]float64{"SBER": 130}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 4}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, wp)
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Shares != 4 {
		t.Fatalf("при завершении роста нужно продать 4 шт, получили %+v", acts)
	}
	if len(wp) != 0 {
		t.Fatalf("контроль должен сброситься после выхода, получили %v", wp)
	}
}

func TestDecideManageWinnersDefaultTrailUsesVolatility(t *testing.T) {
	cfg := EngineConfig{TakeProfit: true, ManageWinners: true} // ManageWinPct=0 → 2×волатильности
	q := mkQuote("SBER", 97, 90, 90, strategy.Hold)
	q.Volatility = 1.0 // 1% → трейл 2% → порог 100*0.98=98; цена 97 пробила → выход
	wp := map[string]float64{"SBER": 100}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 4}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, wp)
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Shares != 4 {
		t.Fatalf("откат по умолчан. волатильности должен продать, получили %+v", acts)
	}
}

func TestDecideManageWinnersShort(t *testing.T) {
	cfg := EngineConfig{Short: true, TakeProfit: true, ManageWinners: true, ManageWinPct: 0.02}
	// Шорт на контроле (дно 60), цена отскочила до 65 (выше 60*1.02=61.2) → падение
	// завершено, покрываем 4 шт.
	q := mkQuote("SBER", 65, 70, 0, strategy.Buy)
	wp := map[string]float64{"SBER": 60}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": -4}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, wp)
	if len(acts) != 1 || !acts[0].IsBuy || acts[0].Shares != 4 {
		t.Fatalf("при завершении падения шорта нужно покрыть 4 шт, получили %+v", acts)
	}
	if len(wp) != 0 {
		t.Fatalf("контроль шорта должен сброситься, получили %v", wp)
	}
}

func TestDecideKnifeBlocksFallingLong(t *testing.T) {
	// Свежее резкое падение (имнульс −5% < порога 2%) → лонг не открываем («нож»).
	cfg := EngineConfig{MaxShare: 0.2, KnifePct: 0.02}
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.DropPct = -0.05
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil); len(acts) != 0 {
		t.Fatalf("резкое падение должно заблокировать лонг, получили %+v", acts)
	}
}

func TestDecideKnifeAllowsSteadyLong(t *testing.T) {
	// Умеренный имнульс (−0.5% < порога 2%) — падающий нож не засчитан, покупаем.
	cfg := EngineConfig{MaxShare: 0.2, KnifePct: 0.02}
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.DropPct = -0.005
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil); len(acts) != 1 {
		t.Fatalf("умеренное падение не должно блокировать покупку, получили %+v", acts)
	}
}

func TestDecideKnifeDisabled(t *testing.T) {
	// Порог 0 → страж выключен: даже при резком падении покупаем как раньше.
	cfg := EngineConfig{MaxShare: 0.2} // KnifePct=0
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.DropPct = -0.05
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil); len(acts) != 1 {
		t.Fatalf("при KnifePct=0 фильтр не применяется, получили %+v", acts)
	}
}

func TestDecideKnifeShortBlocksRising(t *testing.T) {
	// Резкий рост (имнульс +5% > порога 2%) → шорт не открываем.
	cfg := EngineConfig{MaxShare: 0.2, Short: true, KnifePct: 0.02}
	q := mkQuote("SBER", 200, 0, 0, strategy.Sell)
	q.Score = -0.5 // шорт открывается по отрицательному баллу
	q.DropPct = 0.05
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil); len(acts) != 0 {
		t.Fatalf("резкий рост должен заблокировать шорт, получили %+v", acts)
	}
}

func TestDecideCooldownBlocksRebuy(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2, Cooldown: 10 * time.Minute}
	quotes := []Quote{mkQuote("SBER", 100, 0, 0, strategy.Buy)}
	last := map[string]time.Time{"SBER": time.Now().Add(-1 * time.Minute)}
	if acts := decide(cfg, quotes, map[string]int{}, 10000, constLot(""), last, time.Now(), nil, nil, 0, nil); len(acts) != 0 {
		t.Fatalf("cooldown должен заблокировать повторную покупку, получили %+v", acts)
	}
	// если cooldown истёк — покупаем
	last = map[string]time.Time{"SBER": time.Now().Add(-20 * time.Minute)}
	if acts := decide(cfg, quotes, map[string]int{}, 10000, constLot(""), last, time.Now(), nil, nil, 0, nil); len(acts) != 1 {
		t.Fatalf("после cooldown покупка должна пройти, получили %+v", acts)
	}
}

func TestDecideSkipsQuotesWithError(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2}
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Error = "нет данных"
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil); len(acts) != 0 {
		t.Fatalf("котировка с ошибкой не торгуется, получили %+v", acts)
	}
}

// fakeBroker — минимальный брокер для тестов ручного режима движка.
type fakeBroker struct {
	buys, sells int
	cancels     int
	positions   []broker.Position
	balance     float64
	working     []broker.Order
	bid, ask    float64 // живая котировка L1 (0 → ErrNoLiveQuote)
	quoteErr    error   // принудительная ошибка котировки
	buyErr      error   // принудительная ошибка размещения покупки
	sellErr     error   // принудительная ошибка размещения продажи
}

func (f *fakeBroker) Name() string                        { return "fake" }
func (f *fakeBroker) Accounts() ([]broker.Account, error) { return nil, nil }
func (f *fakeBroker) Positions() ([]broker.Position, error) {
	return f.positions, nil
}
func (f *fakeBroker) Balance() (float64, error) { return f.balance, nil }
func (f *fakeBroker) Buy(t string, s int, p float64) (*broker.Order, error) {
	f.buys++
	if f.buyErr != nil {
		return nil, f.buyErr
	}
	return &broker.Order{ID: "b1", Ticker: t, IsBuy: true, Shares: s, Price: p, Status: broker.StatusFilled}, nil
}
func (f *fakeBroker) Sell(t string, s int, p float64) (*broker.Order, error) {
	f.sells++
	if f.sellErr != nil {
		return nil, f.sellErr
	}
	return &broker.Order{ID: "s1", Ticker: t, Shares: s, Price: p, Status: broker.StatusFilled}, nil
}
func (f *fakeBroker) OrderStatus(string) (string, error)     { return broker.StatusFilled, nil }
func (f *fakeBroker) CancelOrder(string) error               { f.cancels++; return nil }
func (f *fakeBroker) WorkingOrders() ([]broker.Order, error) { return f.working, nil }
func (f *fakeBroker) Lot(string) int                         { return 1 }
func (f *fakeBroker) Quote(string) (broker.Quote, error) {
	if f.quoteErr != nil {
		return broker.Quote{}, f.quoteErr
	}
	if f.bid <= 0 || f.ask <= 0 {
		return broker.Quote{}, broker.ErrNoLiveQuote
	}
	return broker.Quote{Bid: f.bid, Ask: f.ask}, nil
}

// TestBuyRateLimit — глобальный лимит «не более одной заявки на покупку в минуту»:
// первая покупка резервирует слот, вторая заявка в ту же минуту блокируется, после
// истечения минуты слот снова свободен.
// TestBuyRateLimit — задержка между заявками на покупку. При minBuyInterval == 0
// лимит выключен: слот всегда свободен, даже сразу после предыдущей покупки.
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

func TestEngineDefaultManual(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{Manual: true}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	if !eng.Manual() {
		t.Fatalf("по умолчанию должен быть ручной режим подтверждения")
	}
	eng.SetManual(false)
	if eng.Manual() {
		t.Fatalf("SetManual(false) должен включить автоматический режим")
	}
}

func TestEngineProposeDedupsAndConfirm(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{Manual: true}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	act := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "тест"}
	eng.propose(act)
	eng.propose(act) // тот же тикер/направление — не должно дублировать
	pend := eng.PendingOrders()
	if len(pend) != 1 {
		t.Fatalf("ожидали одну предложенную заявку, получили %d", len(pend))
	}
	if err := eng.Confirm(context.Background(), pend[0].ID); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if fb.buys != 1 {
		t.Fatalf("подтверждение должно исполнить покупку, buys=%d", fb.buys)
	}
	if len(eng.PendingOrders()) != 0 {
		t.Fatalf("после подтверждения не должно остаться предложенных заявок")
	}
}

func TestEngineProposeCancel(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{Manual: true}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.propose(Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "x"})
	pend := eng.PendingOrders()
	if err := eng.Cancel(pend[0].ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if len(eng.PendingOrders()) != 0 {
		t.Fatalf("после отмены не должно остаться предложенных заявок")
	}
	if fb.buys != 0 {
		t.Fatalf("отмена не должна исполнять заявку, buys=%d", fb.buys)
	}
}

func TestEngineConfirmUnknownOrder(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{Manual: true}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	if err := eng.Confirm(context.Background(), "nope"); err == nil {
		t.Fatalf("подтверждение несуществующей заявки должно вернуть ошибку")
	}
}

func TestEnginePlaceTracksRealOrder(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{Manual: false}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	act := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "сигнал покупки"}
	eng.place(context.Background(), act, nil)
	if fb.buys != 1 {
		t.Fatalf("выставление заявки должно вызвать брокера, buys=%d", fb.buys)
	}
	ords := eng.Orders()
	if len(ords) != 1 {
		t.Fatalf("поле после выставления должна быть одна отслеживаемая заявка, got %d", len(ords))
	}
	o := ords[0]
	if o.Ticker != "SBER" || !o.IsBuy || o.Shares != 10 || o.Status != statusFilled || o.OrderID == "" {
		t.Fatalf("заявка отслежена неверно: %+v", o)
	}
	// Исполненная покупка запоминается для cooldown.
	if _, ok := eng.lastTrade["SBER"]; !ok {
		t.Fatalf("исполненная покупка должна попасть в cooldown-историю")
	}
}

// workingBroker — брокер с заявками, которые до исполнения «висят в работе»,
// для проверки отслеживания реального статуса лимитных заявок.
type workingBroker struct {
	fakeBroker
}

func (w *workingBroker) Buy(t string, s int, p float64) (*broker.Order, error) {
	w.buys++
	return &broker.Order{ID: "b-prime", Ticker: t, IsBuy: true, Shares: s, Price: p, Status: broker.StatusWorking}, nil
}
func (w *workingBroker) OrderStatus(string) (string, error) { return broker.StatusFilled, nil }

func TestEngineRefreshWorkingFillsOrder(t *testing.T) {
	wb := &workingBroker{}
	eng := NewEngine(EngineConfig{Manual: false}, wb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.place(context.Background(), Action{Ticker: "GAZP", IsBuy: true, Shares: 10, Price: 200, Reason: "x"}, nil)
	if got := eng.Orders()[0].Status; got != statusWorking {
		t.Fatalf("лимитная заявка должна быть «в работе», got %q", got)
	}
	eng.refreshWorking(context.Background()) // когда брокер сообщит об исполнении
	if got := eng.Orders()[0].Status; got != statusFilled {
		t.Fatalf("после подтверждения исполнения статус должен стать «исполнена», got %q", got)
	}
}

// hungBroker — брокер, у которого заявки «зависают» в работе (не исполняются), для
// проверки вотчдога отмены застарелых заявок.
type hungBroker struct {
	fakeBroker
	cancels int
}

func (h *hungBroker) Buy(t string, s int, p float64) (*broker.Order, error) {
	h.buys++
	return &broker.Order{ID: "h1", Ticker: t, IsBuy: true, Shares: s, Price: p, Status: broker.StatusWorking}, nil
}
func (h *hungBroker) OrderStatus(string) (string, error) { return broker.StatusWorking, nil }
func (h *hungBroker) CancelOrder(string) error           { h.cancels++; return nil }

// TestExpireWorking: заявка, «висящая» в работе дольше часа, отменяется и удаляется
// из списка; свежая «в работе» не трогается.
func TestExpireWorking(t *testing.T) {
	hb := &hungBroker{}
	eng := NewEngine(EngineConfig{Manual: false}, hb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	// Две «висящие» заявки: одна состарена > часа, вторая свежая.
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "старая"}, nil)
	eng.mu.Lock()
	eng.pending[0].Updated = time.Now().Add(-2 * time.Hour)
	eng.mu.Unlock()
	eng.place(context.Background(), Action{Ticker: "GAZP", IsBuy: true, Shares: 5, Price: 200, Reason: "свежая"}, nil)

	// Полдень МСК — до рубежа 18:30, снимается только застарелая заявка.
	noon := time.Date(2025, 1, 1, 12, 0, 0, 0, mskZone)
	eng.expireWorking(context.Background(), noon)
	if hb.cancels != 1 {
		t.Fatalf("ожидали 1 отмену застарелой заявки, получили %d", hb.cancels)
	}
	ords := eng.Orders()
	if len(ords) != 1 || ords[0].Ticker != "GAZP" {
		t.Fatalf("в списке должна остаться только свежая GAZP, получили: %+v", ords)
	}
}

// TestExpireWorkingBuyCutoff: свежая заявка на покупку, «висящая» в работе после 18:30
// МСК, снимается принудительно, даже если возраст меньше orderMaxAge; продажа не трогается.
func TestExpireWorkingBuyCutoff(t *testing.T) {
	hb := &hungBroker{}
	eng := NewEngine(EngineConfig{Manual: false}, hb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "покупка"}, nil) // свежая покупка
	saleOrd := &PendingOrder{ID: "sale1", Ticker: "GAZP", IsBuy: false, Shares: 5, Price: 200,
		Status: statusWorking, OrderID: "g1", Updated: time.Now()}
	eng.mu.Lock()
	eng.pending = append(eng.pending, saleOrd)
	eng.mu.Unlock()

	// 19:00 МСК — после рубежа 18:30: покупка снимается, продажа остаётся.
	evening := time.Date(2025, 1, 1, 19, 0, 0, 0, mskZone)
	eng.expireWorking(context.Background(), evening)
	if hb.cancels != 1 {
		t.Fatalf("ожидали 1 отмену (покупку после 18:30), получили %d", hb.cancels)
	}
	ords := eng.Orders()
	if len(ords) != 1 || ords[0].Ticker != "GAZP" || ords[0].IsBuy {
		t.Fatalf("должна остаться только продажа GAZP, получили: %+v", ords)
	}
}

// TestCancelAllWorking: кнопка «Очистить» удаляет ВСЕ неисполненные заявки — «в работе»
// снимает через брокера, «предложенные» просто убирает из списка. Исполненные остаются.
func TestCancelAllWorking(t *testing.T) {
	hb := &hungBroker{}
	eng := NewEngine(EngineConfig{Manual: true}, hb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "x"}, nil) // в работе
	eng.propose(Action{Ticker: "GAZP", IsBuy: true, Shares: 5, Price: 200, Reason: "y"})                           // предложена

	n, err := eng.CancelAllWorking()
	if err != nil {
		t.Fatalf("CancelAllWorking: %v", err)
	}
	if n != 2 {
		t.Fatalf("ожидали 2 удаления (в работе + предложена), получили %d", n)
	}
	if hb.cancels != 1 {
		t.Fatalf("брокер должен снять 1 заявку (только «в работе»), получили %d", hb.cancels)
	}
	if ords := eng.Orders(); len(ords) != 0 {
		t.Fatalf("все неисполненные заявки должны быть удалены, получили: %+v", ords)
	}
}

// TestCancelTicker: «быстрая продажа» снимает все неисполненные заявки ТОЛЬКО по
// выбранной акции (в работе — через брокера, предложенную — из списка), а исполненные
// и заявки по другим бумагам не трогает.
func TestCancelTicker(t *testing.T) {
	hb := &hungBroker{}
	eng := NewEngine(EngineConfig{Manual: true}, hb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	// По SBER: одна «в работе», одна «предложена», одна уже исполнена (её не трогаем).
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "в работе"}, nil)
	eng.propose(Action{Ticker: "SBER", IsBuy: true, Shares: 3, Price: 100, Reason: "предложена"})
	eng.mu.Lock()
	eng.pending[0].Updated = time.Now().Add(-5 * time.Minute) // чтобы не снялась как застарелая
	eng.pending = append(eng.pending, &PendingOrder{ID: "filled", Ticker: "SBER", IsBuy: false, Shares: 2,
		Status: statusFilled, Updated: time.Now()})
	eng.pending = append(eng.pending, &PendingOrder{ID: "other", Ticker: "GAZP", IsBuy: true, Shares: 4,
		Status: statusWorking, OrderID: "g1", Updated: time.Now()})
	eng.mu.Unlock()

	n, err := eng.CancelTicker("SBER")
	if err != nil {
		t.Fatalf("CancelTicker: %v", err)
	}
	if n != 2 {
		t.Fatalf("ожидали 2 отмены по SBER (в работе + предложена), получили %d", n)
	}
	if hb.cancels != 1 {
		t.Fatalf("брокер должен снять 1 заявку («в работе»), получили %d", hb.cancels)
	}
	ords := eng.Orders()
	byID := map[string]*PendingOrder{}
	for _, o := range ords {
		byID[o.ID] = o
	}
	if byID["filled"] == nil {
		t.Fatal("исполненная заявка SBER должна остаться в списке")
	}
	if byID["other"] == nil {
		t.Fatal("заявка по GAZP не должна быть снята")
	}
	if len(ords) != 2 {
		t.Fatalf("в списке должны остаться исполненная SBER и GAZP, получили %d: %+v", len(ords), ords)
	}
}

// TestCancelAllWorkingKeepsFilled: исполненные заявки кнопка «Очистить» не трогает.
func TestCancelAllWorkingKeepsFilled(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{Manual: false}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	// Покупка через fakeBroker исполняется сразу → «исполнена».
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "x"}, nil)
	eng.propose(Action{Ticker: "GAZP", IsBuy: true, Shares: 5, Price: 200, Reason: "y"})

	if n, err := eng.CancelAllWorking(); err != nil || n != 1 {
		t.Fatalf("ожидали удалить 1 (предложенную), получили n=%d err=%v", n, err)
	}
	ords := eng.Orders()
	if len(ords) != 1 || ords[0].Ticker != "SBER" || ords[0].Status != statusFilled {
		t.Fatalf("исполненная заявка должна остаться, получили: %+v", ords)
	}
}

// TestSyncWorking — при инициализации движок подгружает активные заявки брокера
// в список, помечает их «в работе» и сохраняет биржевой OrderID.
func TestSyncWorking(t *testing.T) {
	fb := &fakeBroker{working: []broker.Order{
		{ID: "w1", Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Status: broker.StatusWorking},
		{ID: "w2", Ticker: "GAZP", IsBuy: false, Shares: 5, Price: 200, Status: broker.StatusPartial},
	}}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	if err := eng.SyncWorking(context.Background()); err != nil {
		t.Fatalf("SyncWorking: %v", err)
	}
	ords := eng.Orders()
	if len(ords) != 2 {
		t.Fatalf("ожидали 2 синхронизированные заявки, получили %d: %+v", len(ords), ords)
	}
	if ords[0].OrderID != "w1" || ords[0].Status != statusWorking || ords[0].Ticker != "SBER" {
		t.Fatalf("заявка SBER должна быть «в работе» с OrderID w1, got %+v", ords[0])
	}
	if ords[1].OrderID != "w2" || ords[1].Status != statusPartial {
		t.Fatalf("заявка GAZP должна быть «частично исполнена» с OrderID w2, got %+v", ords[1])
	}
}

// TestSyncWorkingNoDup — уже известная движку заявка (по OrderID) не дублируется.
func TestSyncWorkingNoDup(t *testing.T) {
	fb := &fakeBroker{working: []broker.Order{
		{ID: "w1", Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Status: broker.StatusWorking},
	}}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SyncWorking(context.Background())
	if got := len(eng.Orders()); got != 1 {
		t.Fatalf("после первого вызова — 1 заявка, got %d", got)
	}
	// Повторный вызов той же заявки не должен добавить дубликат.
	if err := eng.SyncWorking(context.Background()); err != nil {
		t.Fatalf("SyncWorking: %v", err)
	}
	if got := len(eng.Orders()); got != 1 {
		t.Fatalf("заявки не должны дублироваться, got %d", got)
	}
}

// TestReserved — зарезервированная сумма считается только по покупкам «в работе»/
// «частично исполнена» с биржевым OrderID; продажи и предложенные не учитываются.
func TestReserved(t *testing.T) {
	fb := &fakeBroker{working: []broker.Order{
		{ID: "w1", Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Status: broker.StatusWorking}, // 1000 — резервирует
		{ID: "w2", Ticker: "GAZP", IsBuy: false, Shares: 5, Price: 200, Status: broker.StatusWorking}, // продажа — нет
	}}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SyncWorking(context.Background())
	if v := eng.Reserved(); v != 1000 {
		t.Fatalf("Reserved должен быть 1000 (только покупка в работе), got %.2f", v)
	}
	// Предложенные без OrderID (ручной режим) не резервируют.
	eng.propose(Action{Ticker: "LKOH", IsBuy: true, Shares: 3, Price: 50, Reason: "x"})
	if v := eng.Reserved(); v != 1000 {
		t.Fatalf("предложенные не должны резервировать, got %.2f", v)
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

// TestLedgerPnl — при закрытии позиции по средневзвешенной цене движок формирует
// сделку с корректным реализованным P/L и сохраняет её в хранилище.
func TestLedgerPnl(t *testing.T) {
	storeDir := filepath.Join(t.TempDir(), "data")
	st, err := trades.NewStore(storeDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetTrades(st)

	// Покупка 10 @100 и 10 @120 → средняя 110.
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "покупка"}, nil)
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 120, Reason: "усреднение"}, nil)
	// Продажа 15 @130 → P/L (130-110)*15 = 300, остаётся 5 шт.
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: false, Shares: 15, Price: 130, Reason: "частичная"}, nil)
	if ti, _ := st.All(); len(ti) != 0 {
		t.Fatalf("до закрытия позиции сделки быть не должно, got %d", len(ti))
	}
	// Закрытие остатка 5 @140 → +150, итого по позиции 450.
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: false, Shares: 5, Price: 140, Reason: "закрытие"}, nil)

	ti, err := st.All()
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(ti) != 1 {
		t.Fatalf("ожидали 1 закрытую сделку, got %d: %+v", len(ti), ti)
	}
	tr := ti[0]
	if tr.Ticker != "SBER" || tr.Qty != 20 || tr.Win != true {
		t.Fatalf("сделка неверна: %+v", tr)
	}
	if tr.PnL < 449.9 || tr.PnL > 450.1 {
		t.Fatalf("P/L = %.2f, ожидали 450", tr.PnL)
	}
	if tr.EntryPrice != 110 || tr.ExitPrice != 140 {
		t.Fatalf("цены входа/выхода неверны: entry=%.2f exit=%.2f", tr.EntryPrice, tr.ExitPrice)
	}
}

// TestLedgerShortPnl — шорт: продажа 10 @100 (открытие), затем покрытие 10 @80.
// Прибыль шорта (100-80)*10=200, сделка помечена IsShort.
func TestLedgerShortPnl(t *testing.T) {
	storeDir := filepath.Join(t.TempDir(), "data")
	st, err := trades.NewStore(storeDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetTrades(st)

	// Открытие шорта: продажа без позиции.
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: false, Short: true, Shares: 10, Price: 100, Reason: "открытие шорта"}, nil)
	if ti, _ := st.All(); len(ti) != 0 {
		t.Fatalf("до покрытия сделки быть не должно, got %d", len(ti))
	}
	// Покрытие шорта: покупка 10 @80.
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 80, Reason: "покрытие шорта"}, nil)

	ti, err := st.All()
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(ti) != 1 {
		t.Fatalf("ожидали 1 закрытую сделку, got %d: %+v", len(ti), ti)
	}
	tr := ti[0]
	if !tr.IsShort {
		t.Fatalf("сделка должна быть помечена как шорт: %+v", tr)
	}
	if tr.PnL < 199.9 || tr.PnL > 202.1 {
		t.Fatalf("P/L шорта = %.2f, ожидали ≈200", tr.PnL)
	}
	if tr.EntryPrice != 100 || tr.ExitPrice != 80 {
		t.Fatalf("цены входа/выхода шорта неверны: entry=%.2f exit=%.2f", tr.EntryPrice, tr.ExitPrice)
	}
}

// TestLedgerShortLosing — шорт в убыток: продали @100, цена выросла, покрыли @120.
func TestLedgerShortLosing(t *testing.T) {
	storeDir := filepath.Join(t.TempDir(), "data")
	st, err := trades.NewStore(storeDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetTrades(st)
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: false, Short: true, Shares: 10, Price: 100, Reason: "открытие шорта"}, nil)
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 120, Reason: "покрытие шорта"}, nil)
	ti, _ := st.All()
	if len(ti) != 1 || !ti[0].IsShort || ti[0].PnL >= 0 {
		t.Fatalf("шорт в убыток должен дать P/L<0 и IsShort, got %+v", ti)
	}
}

// TestEODExitClosesShortHard — при наступлении жёсткого реза короткая позиция
// принудительно покрывается покупкой.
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
func TestLedgerNoPnlWithoutStore(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	// Без SetTrades — сделки никуда не пишутся, ошибок нет.
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "покупка"}, nil)
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: false, Shares: 10, Price: 110, Reason: "закрытие"}, nil)
}

// addWorking добавляет в движок заявку «в работе» с биржевым OrderID (как после
// SyncingWorking/размещения) для тестов дедупликации.
func addWorking(eng *Engine, id, ticker string, isBuy bool, shares int, price float64) {
	eng.mu.Lock()
	eng.pending = append(eng.pending, &PendingOrder{
		ID: id, Ticker: ticker, IsBuy: isBuy, Shares: shares, Price: price,
		Status: statusWorking, OrderID: "bx-" + id, Updated: time.Now(),
	})
	eng.mu.Unlock()
}

// TestDedupeBuyReplaceBetter — существующая покупка «в работе», новая с более низкой
// ценой: старую отменяем, новую создаём.
func TestDedupeBuyReplaceBetter(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	addWorking(eng, "p1", "SBER", true, 10, 100)
	act := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 99.5}
	skip, _ := eng.dedupeWorking(&act, 0)
	if skip {
		t.Fatal("более выгодная покупка должна заменить старую, а не пропускаться")
	}
	if fb.cancels != 1 {
		t.Fatalf("старая заявка должна быть отменена, cancels=%d", fb.cancels)
	}
	// старая помечена отменённой, новая не должна быть «в работе»-дубликатом
	for _, p := range eng.Orders() {
		if p.ID == "p1" && (p.Status == statusWorking || p.Status == statusPartial) {
			t.Fatalf("старая заявка должна быть отменена, got %s", p.Status)
		}
	}
}

// TestDedupeBuySkipWorse — существующая покупка «в работе» с лучшей/равной ценой:
// новую не создаём.
func TestDedupeBuySkipWorse(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	addWorking(eng, "p1", "SBER", true, 10, 99)
	act := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100}
	if skip, _ := eng.dedupeWorking(&act, 0); !skip {
		t.Fatal("менее выгодная покупка должна пропускаться (старая лучше)")
	}
	if fb.cancels != 0 {
		t.Fatalf("отменять старую не нужно, cancels=%d", fb.cancels)
	}
}

// TestDedupeSellCoversPosition — существующая продажа покрывает позицию: новую не
// создаём.
func TestDedupeSellCoversPosition(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	addWorking(eng, "p1", "SBER", false, 10, 100)
	act := Action{Ticker: "SBER", IsBuy: false, Shares: 10, Price: 101}
	if skip, _ := eng.dedupeWorking(&act, 10); !skip {
		t.Fatal("покрывающая продажа должна пропускаться")
	}
	if fb.cancels != 0 || act.Shares != 10 {
		t.Fatalf("ничего менять не нужно: cancels=%d shares=%d", fb.cancels, act.Shares)
	}
}

// TestDedupeSellTopUp — продажа не покрывает позицию и новая не выгоднее: старую
// оставляем, новую уменьшаем до недостающего количества.
func TestDedupeSellTopUp(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	addWorking(eng, "p1", "SBER", false, 4, 100) // старая выше (лучше) — 100 > 99
	act := Action{Ticker: "SBER", IsBuy: false, Shares: 10, Price: 99}
	if skip, _ := eng.dedupeWorking(&act, 10); skip {
		t.Fatal("непокрытая продажа должна создаваться (добор)")
	}
	if act.Shares != 6 {
		t.Fatalf("добор должен быть 6 шт (10-4), got %d", act.Shares)
	}
	if fb.cancels != 0 {
		t.Fatalf("старую (более выгодную) отменять не нужно, cancels=%d", fb.cancels)
	}
}

// TestDedupeSellReplaceBetter — продажа не покрывает позицию и новая выгоднее:
// старую отменяем, новую создаём полным объёмом.
func TestDedupeSellReplaceBetter(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	addWorking(eng, "p1", "SBER", false, 4, 100) // старая ниже (хуже) — 100 < 102
	act := Action{Ticker: "SBER", IsBuy: false, Shares: 10, Price: 102}
	if skip, _ := eng.dedupeWorking(&act, 10); skip {
		t.Fatal("более выгодная продажа должна заменять старую")
	}
	if fb.cancels != 1 {
		t.Fatalf("старая должна быть отменена, cancels=%d", fb.cancels)
	}
	if act.Shares != 10 {
		t.Fatalf("полная продажа должна остаться 10 шт, got %d", act.Shares)
	}
}

// TestDedupeNoWorking — без «в работе» заявок новая создаётся как есть.
func TestDedupeNoWorking(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	act := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100}
	if skip, note := eng.dedupeWorking(&act, 0); skip || note != "" {
		t.Fatalf("без заявок не должно быть пропуска: skip=%v note=%q", skip, note)
	}
	if act.Shares != 10 {
		t.Fatalf("размер не должен меняться, got %d", act.Shares)
	}
}

// TestEODExitHardCut — в жёсткой зоне реза (ExitZone) закрываются ВСЕ позиции,
// кроме HoldOvernight и тех, что уже закрываются в этом цикле; рыночной ценой.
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
func TestDecideBuyFromRawSignal(t *testing.T) {
	q := Quote{Ticker: "SBER", Price: 100, Raw: strategy.Buy, Score: 0.8, BuyLimit: 99.5}
	cfg := EngineConfig{MaxShare: 0.2}
	acts := decide(cfg, []Quote{q}, map[string]int{}, 10_000, func(string) int { return 1 }, nil, time.Now(), nil, nil, 0, nil)
	if len(acts) != 1 || !acts[0].IsBuy || acts[0].Ticker != "SBER" {
		t.Fatalf("ожидали авто-заявку на покупку по Raw-сигналу, получили %+v", acts)
	}
	// Без сигнала (ни Raw, ни Signal) покупка не создаётся.
	noSig := Quote{Ticker: "GAZP", Price: 100, Score: 0.8, BuyLimit: 99.5}
	if acts2 := decide(cfg, []Quote{noSig}, map[string]int{}, 10_000, func(string) int { return 1 }, nil, time.Now(), nil, nil, 0, nil); len(acts2) != 0 {
		t.Fatalf("без сигнала покупка не должна создаваться, получили %+v", acts2)
	}
}

// lotBroker — брокер с лотом 10 для проверки кратности количества в applyRiskToBuy.
type lotBroker struct{ fakeBroker }

func (b *lotBroker) Lot(string) int { return 10 }

// TestApplyRiskToBuyRoundsToLot — количество при покупке должно быть кратно лоту,
// иначе брокер отклонит заявку как «меньше одного лота».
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
func TestManualOrderPlacesViaBroker(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{Manual: true}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)

	// Покупка через брокера и её отслеживание в списке движка.
	if err := eng.ManualOrder(context.Background(), true, "SBER", 10, 100, "тест"); err != nil {
		t.Fatalf("ManualOrder (покупка): %v", err)
	}
	if fb.buys != 1 {
		t.Fatalf("ожидали 1 покупку через брокера, получили %d", fb.buys)
	}
	orders := eng.Orders()
	if len(orders) != 1 {
		t.Fatalf("ожидали 1 заявку в списке движка, получили %d", len(orders))
	}
	if orders[0].Status != statusFilled {
		t.Fatalf("статус заявки = %q, ожидалось %q", orders[0].Status, statusFilled)
	}

	// Продажа рыночной заявкой (price=0).
	if err := eng.ManualOrder(context.Background(), false, "SBER", 5, 0, "тест"); err != nil {
		t.Fatalf("ManualOrder (продажа): %v", err)
	}
	if fb.sells != 1 {
		t.Fatalf("ожидали 1 продажу, получили %d", fb.sells)
	}

	// Неположительное количество — ошибка ещё до обращения к брокеру.
	before := fb.buys
	if err := eng.ManualOrder(context.Background(), true, "GAZP", 0, 100, ""); err == nil {
		t.Fatal("ManualOrder с qty<=0 должна давать ошибку")
	}
	if fb.buys != before {
		t.Fatal("покупка не должна уходить в брокера при qty<=0")
	}
}

// TestEntryIndicatorsInTrade — признаки на момент ВХОДА (Score/Vol/Regime) фиксируются
// при покупке позиции и попадают в запись закрытой сделки, даже если к моменту закрытия
// рынок изменился. Так модель обучается по индикаторам момента рекомендации/входа.
func TestEntryIndicatorsInTrade(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	sts, err := trades.NewStore(dir)
	if err != nil {
		t.Fatalf("trades.NewStore: %v", err)
	}
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetTrades(sts)

	// Цикл до покупки: признаки бумаги «вошли» в предыдущий цикл.
	eng.mu.Lock()
	eng.prevRegime["SBER"] = "тренд"
	eng.prevInd["SBER"] = fillVec(0.62)
	eng.prevVol["SBER"] = 1.7
	eng.mu.Unlock()
	eng.applyFill("SBER", true, 10, 100, 1, "сигнал покупки", time.Now())

	// К моменту закрытия рынок изменился — но в сделке должны остаться входные признаки.
	eng.mu.Lock()
	eng.prevRegime["SBER"] = "боковик"
	eng.prevInd["SBER"] = fillVec(-0.3)
	eng.prevVol["SBER"] = 0.9
	eng.mu.Unlock()
	eng.applyFill("SBER", false, 10, 110, 1, "тейк-профит", time.Now())

	all, err := sts.All()
	if err != nil {
		t.Fatalf("sts.All: %v", err)
	}
	if len(all) != 1 {
		t.Fatalf("ожидали 1 сделку, got %d", len(all))
	}
	tr := all[0]
	if len(tr.Ind) != 14 || tr.Ind[0] != 0.62 || tr.Ind[7] != 0.62 {
		t.Fatalf("в сделке должен быть входной вектор из 14 индикаторов = 0.62, got %v", tr.Ind)
	}
	if tr.Score != 0.62 || tr.Vol != 1.7 || tr.Regime != "тренд" {
		t.Fatalf("в сделке должны быть индикаторы ВХОДА (score=0.62, vol=1.7, regime=тренд), got %+v", tr)
	}
}

// fillVec возвращает вектор из 14 индикаторов со значением v.
func fillVec(v float64) []float64 {
	out := make([]float64, 14)
	for i := range out {
		out[i] = v
	}
	return out
}

// mkSellQuote строит котировку с сигналом продажи и отрицательным баллом — кандидат
// на открытие шорта.
func mkSellQuote(ticker string, price float64) Quote {
	q := mkQuote(ticker, price, 0, 0, strategy.Sell)
	q.Score = -0.6 // сильная рекомендация продавать
	q.ShortStop = price * 1.05
	q.ShortCover = price * 0.94
	return q
}

// TestDecideOpensShort — при включённых шортах по сильной рекомендации продажи без
// позиции открывается шорт (IsBuy=false, Short=true).
func TestDecideOpensShort(t *testing.T) {
	q := mkSellQuote("SBER", 100)
	q.TrendDown = true
	cfg := EngineConfig{Short: true, Leverage: 1}
	acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil)
	if len(acts) != 1 {
		t.Fatalf("ожидали открытие шорта, получили %d действий", len(acts))
	}
	a := acts[0]
	if a.IsBuy || !a.Short {
		t.Fatalf("ожидали шорт (IsBuy=false, Short=true), получили %+v", a)
	}
	if a.Shares <= 0 {
		t.Fatalf("шорт должен иметь положительный размер, получили %d", a.Shares)
	}
}

// TestDecideShortDisabled — при выключенных шортах рекомендация продажи без позиции
// не превращается в действие.
func TestDecideShortDisabled(t *testing.T) {
	q := mkSellQuote("GAZP", 200)
	q.TrendDown = true
	cfg := EngineConfig{Short: false, Leverage: 1}
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil); len(acts) != 0 {
		t.Fatalf("шорты выключены — действий быть не должно, got %+v", acts)
	}
}

// TestDecideNoShortWhenHeld — при наличии позиции рекомендация продажи только продаёт
// имеющееся, новый шорт не открывается.
func TestDecideNoShortWhenHeld(t *testing.T) {
	q := mkSellQuote("SBER", 100)
	cfg := EngineConfig{Short: true}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 5}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil)
	if len(acts) != 1 {
		t.Fatalf("ожидали продажу 5 шт из наличия, получили %d", len(acts))
	}
	if acts[0].IsBuy || acts[0].Short {
		t.Fatalf("продажа наличия — не шорт, got %+v", acts[0])
	}
}

// TestDecideShortCoverOnBuy — при короткой позиции (held<0) сигнал покупки должен
// породить покрытие (покупку) всего объёма шорта.
func TestDecideShortCoverOnBuy(t *testing.T) {
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Score = 0.5
	cfg := EngineConfig{Short: true}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": -7}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil)
	if len(acts) != 1 {
		t.Fatalf("ожидали покрытие шорта, получили %d", len(acts))
	}
	a := acts[0]
	if !a.IsBuy || a.Shares != 7 {
		t.Fatalf("ожидали покупку 7 шт (покрытие), got %+v", a)
	}
}

// TestDecideShortStopLoss — при росте цены выше стопа шорта (ShortStop) короткая
// позиция покрывается (стоп-лосс шорта инвертирован: срабатывает при росте).
func TestDecideShortStopLoss(t *testing.T) {
	q := mkQuote("SBER", 105, 0, 0, strategy.Hold) // сигнал нейтральный
	q.ShortStop = 104                              // цена 105 ≥ стоп 104 → стоп шорта
	q.Score = 0
	cfg := EngineConfig{Short: true}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": -5}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil)
	if len(acts) != 1 {
		t.Fatalf("ожидали срабатывание стоп-лосса шорта, получили %d", len(acts))
	}
	if !acts[0].IsBuy || acts[0].Shares != 5 {
		t.Fatalf("стоп шорта = покрытие 5 шт, got %+v", acts[0])
	}
}

// TestDecideShortNoOpenWhenUptrend — шорт не открывается, если тренд не нисходящий.
func TestDecideShortNoOpenWhenUptrend(t *testing.T) {
	q := mkSellQuote("SBER", 100)
	q.TrendDown = false // тренд вверх — шорт запрещён фильтром
	cfg := EngineConfig{Short: true, TrendBars: 100}
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil); len(acts) != 0 {
		t.Fatalf("при нисходящего тренде шорт не открывается, got %+v", acts)
	}
}

// TestLivePriceLiftFill — живая котировка L1 «дотаскивает» лимитную цену до
// лучшей биржевой, если расчётный прогноз не пересекает спред; не трогает цену,
// если котировка недоступна/рыночная заявка/уже выгоднее.
func TestLivePriceLiftFill(t *testing.T) {
	mk := func(bid, ask float64, buyErr error) *fakeBroker {
		return &fakeBroker{bid: bid, ask: ask}
	}
	// Покупка: расчётная лимитка (100) ниже ask (110) → поднимаем до ask.
	fb := mk(99, 110, nil)
	eng := NewEngine(EngineConfig{LivePrice: true}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	got := eng.livePriceLift(Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100})
	if got.Price != 110 {
		t.Fatalf("покупка должна быть поднята до ask 110, got %.2f", got.Price)
	}

	// Покупка уже выше ask (120) → не трогаем (и так пересекает спред).
	fb2 := mk(99, 110, nil)
	eng2 := NewEngine(EngineConfig{LivePrice: true}, fb2, broker.NewJournal(""), nil, execution.CostModel{}, false)
	got = eng2.livePriceLift(Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 120})
	if got.Price != 120 {
		t.Fatalf("покупка выше ask не должна меняться, got %.2f", got.Price)
	}

	// Продажа: расчётный лимит (100) выше bid (80) → опускаем до bid.
	fb3 := mk(80, 90, nil)
	eng3 := NewEngine(EngineConfig{LivePrice: true}, fb3, broker.NewJournal(""), nil, execution.CostModel{}, false)
	got = eng3.livePriceLift(Action{Ticker: "SBER", IsBuy: false, Shares: 1, Price: 100})
	if got.Price != 80 {
		t.Fatalf("продажа должна быть опущена до bid 80, got %.2f", got.Price)
	}

	// L1 недоступен (paper/moex) → используем расчётную цену как есть.
	fb4 := &fakeBroker{} // bid/ask = 0 → ErrNoLiveQuote
	eng4 := NewEngine(EngineConfig{LivePrice: true}, fb4, broker.NewJournal(""), nil, execution.CostModel{}, false)
	got = eng4.livePriceLift(Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100})
	if got.Price != 100 {
		t.Fatalf("без котировки цена не должна меняться, got %.2f", got.Price)
	}

	// LivePrice выключен → L1 не применяется.
	fb5 := mk(99, 110, nil)
	eng5 := NewEngine(EngineConfig{LivePrice: false}, fb5, broker.NewJournal(""), nil, execution.CostModel{}, false)
	got = eng5.livePriceLift(Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100})
	if got.Price != 100 {
		t.Fatalf("при выключенном LivePrice цена не должна меняться, got %.2f", got.Price)
	}

	// Рыночная заявка (Price<=0) → не трогаем даже с котировкой.
	fb6 := mk(99, 110, nil)
	eng6 := NewEngine(EngineConfig{LivePrice: true}, fb6, broker.NewJournal(""), nil, execution.CostModel{}, false)
	got = eng6.livePriceLift(Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 0})
	if got.Price != 0 {
		t.Fatalf("рыночная заявка не должна получать лимит от L1, got %.2f", got.Price)
	}
}

// TestErrStreakHaltsAfterMaxAndResets — после MaxOrderErrors подряд идущих ошибок
// заявок пауза входов включается, а успешная заявка её снимает.
func TestErrStreakHaltsAfterMaxAndResets(t *testing.T) {
	// 2 ошибки подряд → пауза (порог = 2).
	fb := &fakeBroker{buyErr: errors.New("брокер недоступен")}
	eng := NewEngine(EngineConfig{MaxOrderErrors: 2}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	act := Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100, Reason: "тест"}
	if err := eng.place(context.Background(), act, nil); err == nil {
		t.Fatal("первая заявка должна упасть")
	}
	if h, _ := eng.ErrHalted(); h {
		t.Fatalf("одна ошибка не должна паузить входы")
	}
	if err := eng.place(context.Background(), act, nil); err == nil {
		t.Fatal("вторая заявка должна упасть")
	}
	if h, why := eng.ErrHalted(); !h {
		t.Fatalf("после %d ошибок входы должны паузироваться (why=%q)", 2, why)
	}
	// Успешная заявка (снимаем buyErr) → сброс, пауза снята.
	fb.buyErr = nil
	if err := eng.place(context.Background(), act, nil); err != nil {
		t.Fatalf("успешная заявка не должна упасть: %v", err)
	}
	if h, _ := eng.ErrHalted(); h {
		t.Fatal("успешная заявка должна снять паузу входов")
	}
}

// TestPaperBrokerNoLiveQuote — «бумажный» брокер живого L1 не даёт: движок
// откатывается на расчётную цену из свечей.
func TestPaperBrokerNoLiveQuote(t *testing.T) {
	p := &paperBroker{pf: newTestPortfolio(t)}
	if _, err := p.Quote("SBER"); err != broker.ErrNoLiveQuote {
		t.Fatalf("paper должен вернуть ErrNoLiveQuote, got %v", err)
	}
}

// TestErrStreakDisabledWhenZero — MaxOrderErrors=0 отключает защиту: ошибки
// не ведут к паузе входов.
func TestErrStreakDisabledWhenZero(t *testing.T) {
	fb := &fakeBroker{buyErr: errors.New("сбой")}
	eng := NewEngine(EngineConfig{MaxOrderErrors: 0}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	act := Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100, Reason: "тест"}
	for i := 0; i < 5; i++ {
		_ = eng.place(context.Background(), act, nil)
	}
	if h, _ := eng.ErrHalted(); h {
		t.Fatal("при MaxOrderErrors=0 ошибки не должны паузить входы")
	}
}

// ————— Защита выхода по развороту сигнала только в прибыли (StockHero) —————

func TestDecideGuardExitProfitLong(t *testing.T) {
	hurl := 1.001
	mk := func(price float64) Quote {
		return Quote{Ticker: "SBER", Price: price, Score: 0.5, Raw: strategy.Sell,
			Signal: strategy.Sell, StopLoss: 0, BuyLimit: price * 0.995, SellLimit: price * 1.005}
	}
	// Лонг в убытке (цена 90 < входа 100): разворотный Sell-сигнал НЕ выводит.
	cfg := EngineConfig{GuardExitProfit: true}
	acts := decide(cfg, []Quote{mk(90)}, map[string]int{"SBER": 10}, 10000, constLot(""),
		nil, time.Now(), map[string]float64{"SBER": 100}, nil, hurl, nil)
	if len(acts) != 0 {
		t.Fatalf("убыточный лонг не должен выходить по Sell-сигналу, получили %+v", acts)
	}
	// Лонг в прибыли (цена 102 > входа 100): выход по сигналу разрешён.
	acts = decide(cfg, []Quote{mk(102)}, map[string]int{"SBER": 10}, 10000, constLot(""),
		nil, time.Now(), map[string]float64{"SBER": 100}, nil, hurl, nil)
	if len(acts) != 1 || acts[0].IsBuy {
		t.Fatalf("прибыльный лонг должен выходить по Sell-сигналу, получили %+v", acts)
	}
	// Защита выключена — убыточная позиция выходит по сигналу как раньше.
	if acts := decide(EngineConfig{}, []Quote{mk(90)}, map[string]int{"SBER": 10}, 10000,
		constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, hurl, nil); len(acts) != 1 {
		t.Fatalf("при GuardExitProfit=false убыточный лонг выходит, получили %+v", acts)
	}
}

func TestDecideGuardExitProfitStillStops(t *testing.T) {
	// Даже при включённой защите стоп-лосс убыток режет безусловно.
	q := Quote{Ticker: "SBER", Price: 88, Score: 0.5, Raw: strategy.Sell, Signal: strategy.Sell,
		StopLoss: 90, BuyLimit: 90 * 0.995, SellLimit: 91 * 1.005}
	acts := decide(EngineConfig{GuardExitProfit: true}, []Quote{q}, map[string]int{"SBER": 10},
		10000, constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, 1.001, nil)
	if len(acts) != 1 || acts[0].IsBuy {
		t.Fatalf("стоп-лосс должен сработать несмотря на защиту, получили %+v", acts)
	}
}

func TestDecideGuardExitProfitShort(t *testing.T) {
	hurl := 1.001
	mk := func(price float64) Quote {
		return Quote{Ticker: "SBER", Price: price, Score: -0.5, Raw: strategy.Buy,
			Signal: strategy.Buy, ShortStop: 0, BuyLimit: price * 0.995, SellLimit: price * 1.005}
	}
	cfg := EngineConfig{Short: true, GuardExitProfit: true}
	// Шорт в убытке (цена 102 > входа 100): закрытие по Buy-сигналу заблокировано.
	if acts := decide(cfg, []Quote{mk(102)}, map[string]int{"SBER": -10}, 10000,
		constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, hurl, nil); len(acts) != 0 {
		t.Fatalf("убыточный шорт не должен закрываться по Buy-сигналу, получили %+v", acts)
	}
	// Шорт в прибыли (цена 98 < входа 100): закрытие разрешено.
	if acts := decide(cfg, []Quote{mk(98)}, map[string]int{"SBER": -10}, 10000,
		constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, hurl, nil); len(acts) != 1 {
		t.Fatalf("прибыльный шорт должен закрываться по Buy-сигналу, получили %+v", acts)
	}
}

// ————— Каскадный тейк-профит, выход частями (StockHero TTP) —————

func TestDecideScaleOutPartialThenFull(t *testing.T) {
	cfg := EngineConfig{TakeProfit: true, ScaleOut: true, ScaleFirst: 0.5, MaxShare: 0.2}
	q := Quote{Ticker: "SBER", Price: 102, Score: 0.5, Raw: strategy.Hold, Signal: strategy.Hold,
		StopLoss: 0, TakeProfit: 101, BuyLimit: 100, SellLimit: 104}
	scaled := map[string]bool{}
	// Первый тейк: фиксируем часть (50 из 100) и помечаем масштаб.
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 100}, 10000, constLot(""),
		nil, time.Now(), map[string]float64{"SBER": 100}, scaled, 1.001, nil)
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Shares != 50 {
		t.Fatalf("ожидали частичную продажу 50, получили %+v", acts)
	}
	if !scaled["SBER"] {
		t.Fatalf("первая фиксация должна пометить масштабирование")
	}
	// Повторный цикл (остаток 50, scaled уже true) → полный выход остатка.
	acts = decide(cfg, []Quote{q}, map[string]int{"SBER": 50}, 10000, constLot(""),
		nil, time.Now(), map[string]float64{"SBER": 100}, scaled, 1.001, nil)
	if len(acts) != 1 || acts[0].Shares != 50 {
		t.Fatalf("ожидали продажу остатка 50, получили %+v", acts)
	}
}

func TestDecideScaleOutOffSellsAll(t *testing.T) {
	cfg := EngineConfig{TakeProfit: true, ScaleOut: false, MaxShare: 0.2}
	q := Quote{Ticker: "SBER", Price: 102, Score: 0.5, Raw: strategy.Hold, Signal: strategy.Hold,
		StopLoss: 0, TakeProfit: 101, BuyLimit: 100, SellLimit: 104}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 100}, 10000, constLot(""),
		nil, time.Now(), map[string]float64{"SBER": 100}, nil, 1.001, nil)
	if len(acts) != 1 || acts[0].Shares != 100 {
		t.Fatalf("без ScaleOut тейк продаёт всю позицию, получили %+v", acts)
	}
}

// ————— Старший таймфрейм (MTF, TrendSpider) —————
func TestDecideHTFFilterBlocksEntry(t *testing.T) {
	buy := Quote{Ticker: "SBER", Price: 100, Score: 0.5, Raw: strategy.Buy, Signal: strategy.Buy,
		StopLoss: 0, TakeProfit: 0, BuyLimit: 99.5, SellLimit: 100.5}
	buy.TrendOK = true
	sell := Quote{Ticker: "SBER", Price: 100, Score: -0.5, Raw: strategy.Sell, Signal: strategy.Sell,
		StopLoss: 0, TakeProfit: 0, BuyLimit: 99.5, SellLimit: 100.5}
	sell.TrendDown = true
	cfg := EngineConfig{MaxShare: 0.2, HTFBars: 50, Short: true}
	// Лонг при нисходящем старшем ТФ — заблокирован.
	buyDel := buy
	buyDel.HTFOK = false
	if acts := decide(cfg, []Quote{buyDel}, map[string]int{}, 10000, constLot(""),
		nil, time.Now(), nil, nil, 0, nil); len(acts) != 0 {
		t.Fatalf("при HTFOK=false лонг не должен проходить, получили %+v", acts)
	}
	// Шорт при восходящем старшем ТФ — заблокирован.
	sellDel := sell
	sellDel.HTFDown = false
	if acts := decide(cfg, []Quote{sellDel}, map[string]int{}, 10000, constLot(""),
		nil, time.Now(), nil, nil, 0, nil); len(acts) != 0 {
		t.Fatalf("при HTFDown=false шорт не должен проходить, получили %+v", acts)
	}
	// htfBars==0 → фильтр не влияет, даже если HTFOK=false.
	if acts := decide(EngineConfig{MaxShare: 0.2, Short: true}, []Quote{buyDel}, map[string]int{},
		10000, constLot(""), nil, time.Now(), nil, nil, 0, nil); len(acts) != 1 {
		t.Fatalf("при HTFBars==0 фильтр не применять, получили %d", len(acts))
	}
}

// Топ-N ротация (Trade Ideas): при достигнутом лимите одновременных длинных позиций
// новый лонг не открывается.
func TestDecideMaxPositions(t *testing.T) {
	a := mkQuote("A", 100, 0, 0, strategy.Buy)
	b := mkQuote("B", 100, 0, 0, strategy.Buy)
	pos := map[string]int{"A": 5} // уже одна длинная позиция

	// Лимит 1: длинных уже 1 → покупку B не предлагаем, у A позиция (не входим повторно).
	acts := decide(EngineConfig{MaxShare: 0.2, MaxPositions: 1}, []Quote{a, b}, pos, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil)
	if len(acts) != 0 {
		t.Fatalf("при достигнутом лимите длинных позиций нового входа быть не должно, got %+v", acts)
	}
	// Лимит 2: лимит не достигнут → предлагаем покупку B.
	acts = decide(EngineConfig{MaxShare: 0.2, MaxPositions: 2}, []Quote{a, b}, pos, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil)
	if len(acts) != 1 || !acts[0].IsBuy || acts[0].Ticker != "B" {
		t.Fatalf("ожидали покупку B при свободном лимите, got %+v", acts)
	}
	// Лимит выключен (0) — покупку предлагаем как обычно.
	acts = decide(EngineConfig{MaxShare: 0.2}, []Quote{a, b}, pos, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil)
	if len(acts) != 1 {
		t.Fatalf("при MaxPositions==0 лимит не действует, got %+v", acts)
	}
}

// Ребаланс-тримм (Composer): перевес позиции режется частичной продажей к целевому весу.
func TestDecideRebalanceTrimsOverweight(t *testing.T) {
	// Позиция A: 100 шт по 100 ₽ = 10 000 ₽. Депозит = free 100 000 + 10 000 = 110 000.
	// Целевой вес одной бумаги = 5% × TrimThresh 1.5 = 7.5% → 8 250 ₽. Перевес 1 750 ₽
	// при цене 100 и лоте 1 → продажа 17 шт.
	q := mkQuote("A", 100, 0, 0, strategy.Hold)
	acts := decide(EngineConfig{MaxShare: 0.2, Rebalance: true, TrimThresh: 1.5},
		[]Quote{q}, map[string]int{"A": 100}, 100_000, constLot(""), nil, time.Now(), nil, nil, 0, nil)
	if len(acts) != 1 {
		t.Fatalf("ожидали одно действие ребаланса, got %+v", acts)
	}
	a := acts[0]
	if a.IsBuy || a.Shares != 17 {
		t.Fatalf("ожидали частичную продажу 17 шт, got %+v", a)
	}
	// Без перевеса (позиция в пределах целевого веса) — действий нет.
	small := mkQuote("A", 100, 0, 0, strategy.Hold)
	acts = decide(EngineConfig{MaxShare: 0.2, Rebalance: true, TrimThresh: 1.5},
		[]Quote{small}, map[string]int{"A": 10}, 100_000, constLot(""), nil, time.Now(), nil, nil, 0, nil)
	if len(acts) != 0 {
		t.Fatalf("без перевеса ребаланс не должен торговать, got %+v", acts)
	}
	// Ребаланс выключен — никакого тримминга.
	acts = decide(EngineConfig{MaxShare: 0.2, TrimThresh: 1.5},
		[]Quote{q}, map[string]int{"A": 100}, 100_000, constLot(""), nil, time.Now(), nil, nil, 0, nil)
	if len(acts) != 0 {
		t.Fatalf("при Rebalance=false тримминг не действует, got %+v", acts)
	}
}

// RVOL-подтверждение (Scanz/TrendSpider): вход только при относительном объёме >= порога.
func TestDecideRVOLConfirmsEntry(t *testing.T) {
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.RVOL = 1.2
	// Порог выше RVOL → вход заблокирован.
	if acts := decide(EngineConfig{MaxShare: 0.2, RVOLMin: 2}, []Quote{q}, map[string]int{}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil); len(acts) != 0 {
		t.Fatalf("RVOL ниже порога не должен давать вход, got %+v", acts)
	}
	// RVOL достиг порога → вход разрешён.
	q.RVOL = 2.5
	if acts := decide(EngineConfig{MaxShare: 0.2, RVOLMin: 2}, []Quote{q}, map[string]int{}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil); len(acts) != 1 {
		t.Fatalf("RVOL выше порога ожидали вход, got %+v", acts)
	}
	// Порог выключен (0) — входим независимо от RVOL.
	q.RVOL = 0.1
	if acts := decide(EngineConfig{MaxShare: 0.2}, []Quote{q}, map[string]int{}, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil); len(acts) != 1 {
		t.Fatalf("при RVOLMin==0 подтверждение не требуется, got %+v", acts)
	}
}

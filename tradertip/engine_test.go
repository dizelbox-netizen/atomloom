package main

import (
	"context"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/strategy"
)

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
	acts := decide(cfg, quotes, map[string]int{}, 10000, lot, nil, time.Now())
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
	if acts := decide(cfg, quotes, map[string]int{}, 0, constLot(""), nil, time.Now()); len(acts) != 0 {
		t.Fatalf("без свободных денег не должно быть покупок, получили %+v", acts)
	}
}

func TestDecideNoReBuyWhenHeld(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2}
	quotes := []Quote{mkQuote("SBER", 100, 0, 0, strategy.Buy)}
	if acts := decide(cfg, quotes, map[string]int{"SBER": 5}, 10000, constLot(""), nil, time.Now()); len(acts) != 0 {
		t.Fatalf("при наличии позиции не покупаем повторно, получили %+v", acts)
	}
}

func TestDecideSellOnlyWhenHeld(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2}
	q := mkQuote("SBER", 100, 0, 0, strategy.Sell)
	q.Score = -0.5
	// нет позиции → ничего не продаём
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, constLot(""), nil, time.Now()); len(acts) != 0 {
		t.Fatalf("без позиции не продаём, получили %+v", acts)
	}
	// есть позиция → продаём всю
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 3}, 10000, constLot(""), nil, time.Now())
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Shares != 3 {
		t.Fatalf("ожидали продажу 3 шт, получили %+v", acts)
	}
}

func TestDecideStopLoss(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2}
	// сигнал Buy, но цена пробила стоп → всё равно продаём (защита).
	q := mkQuote("SBER", 90, 95, 0, strategy.Buy)
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 7}, 10000, constLot(""), nil, time.Now())
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Shares != 7 {
		t.Fatalf("стоп-лосс должен продать всю позицию, получили %+v", acts)
	}
}

func TestDecideTakeProfit(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2, TakeProfit: true}
	q := mkQuote("SBER", 130, 90, 120, strategy.Hold)
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 4}, 10000, constLot(""), nil, time.Now())
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Shares != 4 {
		t.Fatalf("тейк-профит должен продать позицию, получили %+v", acts)
	}
}

func TestDecideCooldownBlocksRebuy(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2, Cooldown: 10 * time.Minute}
	quotes := []Quote{mkQuote("SBER", 100, 0, 0, strategy.Buy)}
	last := map[string]time.Time{"SBER": time.Now().Add(-1 * time.Minute)}
	if acts := decide(cfg, quotes, map[string]int{}, 10000, constLot(""), last, time.Now()); len(acts) != 0 {
		t.Fatalf("cooldown должен заблокировать повторную покупку, получили %+v", acts)
	}
	// если cooldown истёк — покупаем
	last = map[string]time.Time{"SBER": time.Now().Add(-20 * time.Minute)}
	if acts := decide(cfg, quotes, map[string]int{}, 10000, constLot(""), last, time.Now()); len(acts) != 1 {
		t.Fatalf("после cooldown покупка должна пройти, получили %+v", acts)
	}
}

func TestDecideSkipsQuotesWithError(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2}
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Error = "нет данных"
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, constLot(""), nil, time.Now()); len(acts) != 0 {
		t.Fatalf("котировка с ошибкой не торгуется, получили %+v", acts)
	}
}

// fakeBroker — минимальный брокер для тестов ручного режима движка.
type fakeBroker struct {
	buys, sells int
	positions   []broker.Position
	balance     float64
}

func (f *fakeBroker) Name() string                        { return "fake" }
func (f *fakeBroker) Accounts() ([]broker.Account, error) { return nil, nil }
func (f *fakeBroker) Positions() ([]broker.Position, error) {
	return f.positions, nil
}
func (f *fakeBroker) Balance() (float64, error) { return f.balance, nil }
func (f *fakeBroker) Buy(t string, s int, p float64) (*broker.Order, error) {
	f.buys++
	return &broker.Order{ID: "b1", Ticker: t, IsBuy: true, Shares: s, Price: p, Status: broker.StatusFilled}, nil
}
func (f *fakeBroker) Sell(t string, s int, p float64) (*broker.Order, error) {
	f.sells++
	return &broker.Order{ID: "s1", Ticker: t, Shares: s, Price: p, Status: broker.StatusFilled}, nil
}
func (f *fakeBroker) OrderStatus(string) (string, error) { return broker.StatusFilled, nil }
func (f *fakeBroker) Lot(string) int                     { return 1 }

func TestEngineDefaultManual(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{Manual: true}, fb, broker.NewJournal(""))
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
	eng := NewEngine(EngineConfig{Manual: true}, fb, broker.NewJournal(""))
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
	eng := NewEngine(EngineConfig{Manual: true}, fb, broker.NewJournal(""))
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
	eng := NewEngine(EngineConfig{Manual: true}, fb, broker.NewJournal(""))
	if err := eng.Confirm(context.Background(), "nope"); err == nil {
		t.Fatalf("подтверждение несуществующей заявки должно вернуть ошибку")
	}
}

func TestEnginePlaceTracksRealOrder(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{Manual: false}, fb, broker.NewJournal(""))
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
	eng := NewEngine(EngineConfig{Manual: false}, wb, broker.NewJournal(""))
	eng.place(context.Background(), Action{Ticker: "GAZP", IsBuy: true, Shares: 10, Price: 200, Reason: "x"}, nil)
	if got := eng.Orders()[0].Status; got != statusWorking {
		t.Fatalf("лимитная заявка должна быть «в работе», got %q", got)
	}
	eng.refreshWorking(context.Background()) // когда брокер сообщит об исполнении
	if got := eng.Orders()[0].Status; got != statusFilled {
		t.Fatalf("после подтверждения исполнения статус должен стать «исполнена», got %q", got)
	}
}

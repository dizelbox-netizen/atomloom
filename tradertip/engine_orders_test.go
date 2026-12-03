package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"testing"
	"time"
	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

func TestLostRecently(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{AfterLossCooldown: 30 * time.Minute}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	now := time.Now()

	// Коoldown выключен → никогда не «недавно убыточно».
	if lost, _ := eng.lostRecently("SBER", now); lost {
		t.Fatalf("без записи об убытке lostRecently должен быть false")
	}

	// Фиксируем убыточное закрытие через applyFill (продажа по позиции в минус).
	eng.applyFill("SBER", true, 10, 100, 0, "вход", "", nil, now, false) // лонг по 100
	eng.applyFill("SBER", false, 10, 90, 0, "стоп", "", nil, now, false) // лонг продан по 90 → P/L = -100
	if lost, _ := eng.lostRecently("SBER", now); !lost {
		t.Fatalf("сразу после убытка lostRecently должен быть true")
	}
	if lost, _ := eng.lostRecently("SBER", now.Add(time.Hour)); lost {
		t.Fatalf("спустя час (дольше кулдауна) lostRecently должен быть false")
	}
	// При кулдауне перекрывающем интервал.
	eng2 := NewEngine(EngineConfig{AfterLossCooldown: 24 * time.Hour}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng2.applyFill("GAZP", true, 5, 50, 0, "вход", "", nil, now, false)
	eng2.applyFill("GAZP", false, 5, 45, 0, "стоп", "", nil, now, false)
	if lost, _ := eng2.lostRecently("GAZP", now.Add(2*time.Hour)); !lost {
		t.Fatalf("при кулдауне 24ч спустя 2ч lostRecently должен оставаться true")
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
	rk := risk.New(risk.Config{TradeOnGap: true})
	eng := NewEngine(EngineConfig{Manual: true}, fb, broker.NewJournal(""), rk, execution.CostModel{}, false)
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
	eng := newExecutionTestEngine(EngineConfig{Manual: true}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	if err := eng.Confirm(context.Background(), "nope"); err == nil {
		t.Fatalf("подтверждение несуществующей заявки должно вернуть ошибку")
	}
}
func TestEnginePlaceTracksRealOrder(t *testing.T) {
	fb := &fakeBroker{}
	eng := newExecutionTestEngine(EngineConfig{Manual: false}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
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

func TestEngineRefreshWorkingFillsOrder(t *testing.T) {
	wb := &workingBroker{}
	journal := broker.NewJournal("")
	eng := newExecutionTestEngine(EngineConfig{Manual: false}, wb, journal, nil, execution.CostModel{CommissionPct: .001, SlippagePct: .001}, false)
	eng.place(context.Background(), Action{Ticker: "GAZP", IsBuy: true, Shares: 10, Price: 200, Reason: "x"}, nil)
	if got := eng.Orders()[0].Status; got != statusWorking {
		t.Fatalf("лимитная заявка должна быть «в работе», got %q", got)
	}
	if entries := journal.Snapshot(); len(entries) != 1 || entries[0].FillPrice != 0 || entries[0].Commission != 0 {
		t.Fatalf("working order published an estimated fill or fee: %+v", entries)
	}
	eng.refreshWorking(context.Background()) // когда брокер сообщит об исполнении
	if got := eng.Orders()[0].Status; got != statusFilled {
		t.Fatalf("после подтверждения исполнения статус должен стать «исполнена», got %q", got)
	}
}

// hungBroker — брокер, у которого заявки «зависают» в работе (не исполняются), для
// проверки вотчдога отмены застарелых заявок.

func TestExpireWorking(t *testing.T) {
	hb := &hungBroker{}
	eng := newExecutionTestEngine(EngineConfig{Manual: false}, hb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	// Две «висящие» заявки: одна «состарена» на 2 часа, вторая свежая.
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "старая"}, nil)
	eng.mu.Lock()
	eng.pending[0].Updated = time.Now().Add(-2 * time.Hour)
	eng.mu.Unlock()
	eng.place(context.Background(), Action{Ticker: "GAZP", IsBuy: true, Shares: 5, Price: 200, Reason: "свежая"}, nil)

	// Полдень МСК — до рубежа 18:30, возраст не снимает заявки: лимитка держится,
	// пока не дойдёт до цены. Обе остаются в списке.
	noon := time.Date(2025, 1, 1, 12, 0, 0, 0, mskZone)
	eng.expireWorking(context.Background(), noon)
	if hb.cancels != 0 {
		t.Fatalf("до 18:30 отмен не ожидалось, получили %d", hb.cancels)
	}
	ords := eng.Orders()
	if len(ords) != 2 {
		t.Fatalf("обе заявки должны остаться в списке, получили: %+v", ords)
	}
}

// TestExpireWorkingBuyCutoff: свежая заявка на покупку, «висящая» в работе после 18:30
// МСК, снимается принудительно, даже если возраст меньше orderMaxAge; продажа не трогается.

func TestExpireWorkingBuyCutoff(t *testing.T) {
	hb := &hungBroker{}
	eng := newExecutionTestEngine(EngineConfig{Manual: false}, hb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "покупка"}, nil) // свежая покупка
	saleOrd := &PendingOrder{ID: "sale1", Ticker: "GAZP", IsBuy: false, Shares: 5, Price: 200,
		Status: statusWorking, OrderID: "g1", Updated: time.Now()}
	eng.mu.Lock()
	eng.pending = append(eng.pending, saleOrd)
	eng.mu.Unlock()

	// 19:00 МСК — после рубежа 18:30: покупка снимается, продажа остаётся.
	evening := time.Date(2025, 1, 1, 19, 0, 0, 0, mskZone)
	assureCancelledOrderFixture(t, eng)
	eng.expireWorking(context.Background(), evening)
	if hb.cancels != 1 {
		t.Fatalf("ожидали 1 отмену (покупку после 18:30), получили %d", hb.cancels)
	}
	ords := eng.Orders()
	if len(ords) != 1 || ords[0].Ticker != "GAZP" || ords[0].IsBuy {
		t.Fatalf("должна остаться только продажа GAZP, получили: %+v", ords)
	}
}

// TestExpireWorkingShortOpenCutoff: после рубежа 18:30 МСК висит и «входная» продажа —
// открытие шорта (p.Short==true, без покрывающего лонга). Как и покупка, она снимается
// принудительно (иначе резервировала бы маржу и висла через ночь), а защитная продажа,
// прикрывающая реальный лонг (p.Short==false), остаётся.

func TestExpireWorkingShortOpenCutoff(t *testing.T) {
	hb := &hungBroker{}
	eng := newExecutionTestEngine(EngineConfig{Manual: false}, hb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "покупка"}, nil) // свежая покупка
	shortOpen := &PendingOrder{ID: "s1", Ticker: "GAZP", IsBuy: false, Short: true, Shares: 5, Price: 200,
		Status: statusWorking, OrderID: "g1", Updated: time.Now()} // открытие шорта, без лонга
	protectSale := &PendingOrder{ID: "s2", Ticker: "LKOH", IsBuy: false, Shares: 4, Price: 700,
		Status: statusWorking, OrderID: "l1", Updated: time.Now()} // защитная продажа лонга (Short==false)
	eng.mu.Lock()
	eng.pending = append(eng.pending, shortOpen, protectSale)
	eng.mu.Unlock()

	// 19:00 МСК — после рубежа 18:30: снимаются покупка и шорт-вход, защитный выход остаётся.
	evening := time.Date(2025, 1, 1, 19, 0, 0, 0, mskZone)
	assureCancelledOrderFixture(t, eng)
	eng.expireWorking(context.Background(), evening)
	if hb.cancels != 2 {
		t.Fatalf("ожидали 2 отмены (покупка + шорт-вход после 18:30), получили %d", hb.cancels)
	}
	ords := eng.Orders()
	if len(ords) != 1 || ords[0].Ticker != "LKOH" || ords[0].IsBuy || ords[0].Short {
		t.Fatalf("должна остаться только защитная продажа LKOH, получили: %+v", ords)
	}
}

// TestCancelAllWorking: кнопка «Очистить» удаляет ВСЕ неисполненные заявки — «в работе»
// снимает через брокера, «предложенные» просто убирает из списка. Исполненные остаются.

func TestCancelAllWorking(t *testing.T) {
	hb := &hungBroker{}
	eng := newExecutionTestEngine(EngineConfig{Manual: true}, hb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "x"}, nil) // в работе
	eng.propose(Action{Ticker: "GAZP", IsBuy: true, Shares: 5, Price: 200, Reason: "y"})                           // предложена

	assureCancelledOrderFixture(t, eng)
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
	eng := newExecutionTestEngine(EngineConfig{Manual: true}, hb, broker.NewJournal(""), nil, execution.CostModel{}, false)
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

	assureCancelledOrderFixture(t, eng)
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
	eng := newExecutionTestEngine(EngineConfig{Manual: false}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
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
		{ID: "w2", Ticker: "GAZP", IsBuy: false, Shares: 5, FilledShares: 1, FilledPrice: 200, Price: 200, Status: broker.StatusPartial},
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

// TestSyncWorkingPartialLongSaleIsNotShort проверяет, что частично исполненная
// продажа лонга после рестарта не резервируется как маржинальный шорт.
func TestSyncWorkingPartialLongSaleIsNotShort(t *testing.T) {
	fb := &fakeBroker{
		positions: []broker.Position{{Ticker: "SBER", Qty: 5, AvgPrice: 100}},
		working: []broker.Order{{
			ID: "partial-exit", Ticker: "SBER", IsBuy: false,
			Shares: 10, FilledShares: 5, FilledPrice: 100, Price: 100, Status: broker.StatusPartial,
		}},
	}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	if err := eng.SyncWorking(context.Background()); err != nil {
		t.Fatal(err)
	}
	ords := eng.Orders()
	if len(ords) != 1 || ords[0].Short {
		t.Fatalf("остаток продажи лонга не должен считаться шортом: %+v", ords)
	}
}

// TestReserved — резервируются покупки и маржа активных шортов. После рестарта
// продажа без достаточного лонга считается шортом; предложенные без OrderID нет.

func TestReserved(t *testing.T) {
	fb := &fakeBroker{working: []broker.Order{
		{ID: "w1", Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Status: broker.StatusWorking}, // 1000 — резервирует
		{ID: "w2", Ticker: "GAZP", IsBuy: false, Shares: 5, Price: 200, Status: broker.StatusWorking}, // без лонга — шорт
	}}
	eng := NewEngine(EngineConfig{Leverage: 2}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SyncWorking(context.Background())
	// Заявку шорта создаёт сам движок и помечает Short; брокерский Order этого поля
	// не несет, поэтому в тесте добавляем её как рабочую запись движка.
	eng.mu.Lock()
	eng.pending = append(eng.pending, &PendingOrder{
		ID: "short1", Ticker: "LKOH", IsBuy: false, Short: true, Shares: 4, Price: 100,
		Status: statusWorking, OrderID: "w3", Updated: time.Now(),
	})
	eng.mu.Unlock()
	if v := eng.Reserved(); v != 1700 {
		t.Fatalf("Reserved должен быть 1700 (покупка 1000 + шорты LKOH 200 и GAZP 500), got %.2f", v)
	}
	// Предложенные без OrderID (ручной режим) не резервируют.
	eng.propose(Action{Ticker: "LKOH", IsBuy: true, Shares: 3, Price: 50, Reason: "x"})
	if v := eng.Reserved(); v != 1700 {
		t.Fatalf("предложенные не должны резервировать, got %.2f", v)
	}
}
func TestDedupeBuyReplaceBetter(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	addWorking(eng, "p1", "SBER", true, 10, 100)
	act := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 99.5}
	assureCancelledOrderFixture(t, eng)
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

// filledOnCancelBroker имитирует исполнение остатка в момент между запросом
// отмены и сменой статуса в движке.
type filledOnCancelBroker struct {
	fakeBroker
}

func (b *filledOnCancelBroker) CancelOrder(orderID string) error {
	b.fakeBroker.CancelOrder(orderID)
	return nil
}

func (b *filledOnCancelBroker) OrderState(orderID string) (*broker.OrderState, error) {
	if orderID == "bx-p1" {
		return &broker.OrderState{Status: broker.StatusFilled, FilledShares: 10, Price: 100}, nil
	}
	st, _ := b.fakeBroker.OrderStatus(orderID)
	return &broker.OrderState{Status: st}, nil
}

// TestDedupeBuySkipsIfReplacementFilled проверяет, что если старая покупка
// исполнилась прямо перед отменой, новая покупка не создает незапланированный добор.
func TestDedupeBuySkipsIfReplacementFilled(t *testing.T) {
	br := &filledOnCancelBroker{}
	eng := NewEngine(EngineConfig{}, br, broker.NewJournal(""), nil, execution.CostModel{}, false)
	addWorking(eng, "p1", "SBER", true, 10, 100)
	act := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 99.5}
	skip, note := eng.dedupeWorking(&act, 0)
	if !skip {
		t.Fatalf("после филла при замене новая покупка не нужна, note=%q", note)
	}
	if got := eng.ledger["SBER"].qty; got != 10 {
		t.Fatalf("после филла должно быть 10 шт, got %d", got)
	}
	if br.buys != 0 {
		t.Fatalf("новая покупка не должна уходить брокеру, buys=%d", br.buys)
	}
}

// TestDedupeSellSkipsIfReplacementFilled проверяет тот же случай для выхода:
// если продажа исполнилась при отмене, повторная продажа не создается.
func TestDedupeSellSkipsIfReplacementFilled(t *testing.T) {
	br := &filledOnCancelBroker{}
	eng := NewEngine(EngineConfig{}, br, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.applyFill("SBER", true, 10, 100, 0, "вход", "", nil, time.Now(), false)
	// Частичный выход уже учтён в леджере; брокер по-прежнему показывает заявку
	// как частично исполненную. Остаток исполнится прямо перед отменой.
	eng.applyFill("SBER", false, 5, 101, 0, "выход", "", nil, time.Now(), false)
	addWorking(eng, "p1", "SBER", false, 10, 101)
	eng.mu.Lock()
	for _, p := range eng.pending {
		if p.ID == "p1" {
			p.Filled = 5
		}
	}
	eng.mu.Unlock()
	act := Action{Ticker: "SBER", IsBuy: false, Shares: 10, Price: 102}
	skip, note := eng.dedupeWorking(&act, 10)
	if !skip {
		t.Fatalf("после филла при замене новая продажа не нужна, note=%q", note)
	}
	if got := eng.ledger["SBER"].qty; got != 0 {
		t.Fatalf("после филла позиция должна быть закрыта, got %d", got)
	}
	if br.sells != 0 {
		t.Fatalf("новая продажа не должна уходить брокеру, sells=%d", br.sells)
	}
}

// TestDedupeSellReplacesStaleHighSell — стоп-выход не должен глотаться висящей
// продажей, ждущей цену заметно выше рынка (AKRN 30.09: защитная заявка +1.8%,
// потерявшая после рестарта признак Protect, «покрывала» позицию и блокировала
// стоп-лосс весь день → закрытие на гэпе открытия с −3% вместо −1…−2%).
// Такая заявка снимается, и выход исполняется по актуальной цене; продажа в пределах
// порога (микродрейф стопа) продолжает считаться покрывающей — без отмен-чирканья.
func TestDedupeSellReplacesStaleHighSell(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.applyFill("AKRN", true, 4, 17420, 0, "вход", "", nil, time.Now(), false)
	addWorking(eng, "p1", "AKRN", false, 4, 17733.56)                    // висящая продажа +1.8%
	act := Action{Ticker: "AKRN", IsBuy: false, Shares: 4, Price: 17110} // стоп −1.8%
	assureCancelledOrderFixture(t, eng)
	skip, note := eng.dedupeWorking(&act, 4)
	if skip {
		t.Fatalf("стоп-выход не должен глотаться продажей выше рынка, note=%q", note)
	}
	if fb.cancels != 1 {
		t.Fatalf("висящая заявка выше рынка должна быть отменена, cancels=%d", fb.cancels)
	}
	if act.Shares != 4 {
		t.Fatalf("объём выхода не должен меняться при полной позиции, got %d", act.Shares)
	}
	// Порог: продажа чуть выше выхода считается покрывающей — без отмен.
	fb2 := &fakeBroker{}
	eng2 := NewEngine(EngineConfig{}, fb2, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng2.applyFill("AKRN", true, 4, 17420, 0, "вход", "", nil, time.Now(), false)
	addWorking(eng2, "p2", "AKRN", false, 4, 17120) // +0.06% выше выхода — в пределах порога
	act2 := Action{Ticker: "AKRN", IsBuy: false, Shares: 4, Price: 17110}
	if skip, _ := eng2.dedupeWorking(&act2, 4); !skip {
		t.Fatal("продажа в пределах порога считается покрывающей — замены не нужно")
	}
	if fb2.cancels != 0 {
		t.Fatalf("в пределах порога отмен быть не должно, cancels=%d", fb2.cancels)
	}
	// Если старая заявка исполнилась прямо перед отменой — новая продажа не нужна.
	br := &filledOnCancelBroker{}
	eng3 := NewEngine(EngineConfig{}, br, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng3.applyFill("AKRN", true, 4, 17420, 0, "вход", "", nil, time.Now(), false)
	addWorking(eng3, "p3", "AKRN", false, 4, 17733.56)
	eng3.mu.Lock()
	for _, p := range eng3.pending {
		if p.ID == "p3" {
			p.OrderID = "bx-p1"
		}
	}
	eng3.mu.Unlock()
	act3 := Action{Ticker: "AKRN", IsBuy: false, Shares: 4, Price: 17110}
	if skip, note := eng3.dedupeWorking(&act3, 4); !skip {
		t.Fatalf("если позиция закрылась при отмене — новая продажа не нужна, note=%q", note)
	}
	if br.sells != 0 {
		t.Fatalf("новая продажа не должна уходить брокеру, sells=%d", br.sells)
	}
}

// Market exits bypass price-proximity deduplication. Cancellation and submission
// are verified together in engine_urgent_exit_test.go under the order lock.
func TestDedupeMarketStopReplacesStaleHighSell(t *testing.T) {
	for _, price := range []float64{1775, 1873} {
		for _, last := range []float64{0, 1770} {
			fb := &fakeBroker{}
			eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
			eng.ledger["LENT"] = &ledgerPos{qty: 40, opened: 40, avg: 1839}
			eng.prevPrice["LENT"] = last
			addWorking(eng, "old", "LENT", false, 40, price)
			act := Action{Ticker: "LENT", Shares: 40}
			if skip, note := eng.dedupeWorking(&act, 40); skip {
				t.Fatalf("market stop swallowed: %s", note)
			}
			if fb.cancels != 0 {
				t.Fatal("cancellation must be serialized with submission")
			}
		}
	}
}

// TestDedupeBuyPartialReplaceUsesRemaining проверяет, что замена частично
// исполненной покупки уменьшает новый объем на уже исполненную часть.
func TestDedupeBuyPartialReplaceUsesRemaining(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.ledger["SBER"] = &ledgerPos{qty: 5, opened: 5, avg: 100, entryTime: time.Now()}
	eng.mu.Lock()
	eng.pending = append(eng.pending, &PendingOrder{
		ID: "p1", Ticker: "SBER", IsBuy: true, Shares: 10, Filled: 5, Price: 100,
		Status: statusPartial, OrderID: "bx-p1", Updated: time.Now(),
	})
	eng.mu.Unlock()
	act := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 99.5}
	assureCancelledOrderFixture(t, eng)
	skip, _ := eng.dedupeWorking(&act, 5)
	if skip {
		t.Fatal("более выгодная замена остатка должна создаваться")
	}
	if act.Shares != 5 {
		t.Fatalf("новая заявка должна быть на остаток 5 шт, got %d", act.Shares)
	}
	if fb.cancels != 1 {
		t.Fatalf("старая заявка должна быть отменена, cancels=%d", fb.cancels)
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

// TestDedupeSellPartialTopUpUsesRemaining проверяет, что при доборе продажи
// учитывается уже исполненный объем, а не исходный размер старой заявки.
func TestDedupeSellPartialTopUpUsesRemaining(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.mu.Lock()
	eng.pending = append(eng.pending, &PendingOrder{
		ID: "p1", Ticker: "SBER", IsBuy: false, Shares: 10, Filled: 8, Price: 100,
		Status: statusPartial, OrderID: "sx-p1", Updated: time.Now(),
	})
	eng.mu.Unlock()
	act := Action{Ticker: "SBER", IsBuy: false, Shares: 10, Price: 99}
	skip, _ := eng.dedupeWorking(&act, 10)
	if skip {
		t.Fatal("непокрытый остаток должен добираться")
	}
	if act.Shares != 8 {
		t.Fatalf("добор должен быть по остатку 8 шт, got %d", act.Shares)
	}
	if fb.cancels != 0 {
		t.Fatalf("старую (более выгодную) отменять не нужно, cancels=%d", fb.cancels)
	}
}

// TestDedupeSellPartialCoverSkips проверяет, что покрытие определяется по остатку,
// а не по исходному объему частично исполненной заявки.
func TestDedupeSellPartialCoverSkips(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.mu.Lock()
	eng.pending = append(eng.pending, &PendingOrder{
		ID: "p1", Ticker: "SBER", IsBuy: false, Shares: 10, Filled: 2, Price: 100,
		Status: statusPartial, OrderID: "sx-p1", Updated: time.Now(),
	})
	eng.mu.Unlock()
	act := Action{Ticker: "SBER", IsBuy: false, Shares: 8, Price: 101}
	skip, _ := eng.dedupeWorking(&act, 8)
	if !skip {
		t.Fatal("остаток 8 шт должен покрывать позицию 8 шт")
	}
	if fb.cancels != 0 {
		t.Fatalf("покрывающую заявку отменять не нужно, cancels=%d", fb.cancels)
	}
}

// TestDedupeSellReplaceBetter — продажа не покрывает позицию и новая выгоднее:
// старую отменяем, новую создаём полным объёмом.

func TestDedupeSellReplaceBetter(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	addWorking(eng, "p1", "SBER", false, 4, 100) // старая ниже (хуже) — 100 < 102
	act := Action{Ticker: "SBER", IsBuy: false, Shares: 10, Price: 102}
	assureCancelledOrderFixture(t, eng)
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

func TestManualOrderPlacesViaBroker(t *testing.T) {
	fb := &fakeBroker{}
	rk := risk.New(risk.Config{TradeOnGap: true})
	eng := NewEngine(EngineConfig{Manual: true}, fb, broker.NewJournal(""), rk, execution.CostModel{}, false)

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

	// Продажа рыночной заявкой (price=0) с известной текущей ценой.
	eng.prevPrice["SBER"] = 100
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
// заявок пауза входов включается и не обходится прямым вызовом place.

func TestErrStreakHaltsAfterMaxAndResets(t *testing.T) {
	// 2 ошибки подряд → пауза (порог = 2).
	fb := &fakeBroker{buyErr: errors.New("брокер недоступен"), reportedCommission: new(float64)}
	eng := newExecutionTestEngine(EngineConfig{MaxOrderErrors: 2, OrderErrorCooldown: time.Minute}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	act := Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100, Reason: "тест"}
	if err := eng.place(context.Background(), act, nil); err == nil {
		t.Fatal("первая заявка должна упасть")
	}
	if h, _ := eng.ErrHalted("SBER"); h {
		t.Fatalf("одна ошибка не должна паузить входы")
	}
	if err := eng.place(context.Background(), act, nil); err == nil {
		t.Fatal("вторая заявка должна упасть")
	}
	if h, why := eng.ErrHalted("SBER"); !h {
		t.Fatalf("после %d ошибок входы должны паузироваться (why=%q)", 2, why)
	}
	// Изоляция: ошибки по SBER не паузят входы по другим бумагам.
	if h, _ := eng.ErrHalted("LKOH"); h {
		t.Fatal("ошибки по SBER не должны паузить входы по LKOH")
	}
	// Восстановление брокера само по себе не разрешает обход паузы.
	fb.buyErr = nil
	before := fb.buys
	if err := eng.place(context.Background(), act, nil); err == nil || fb.buys != before {
		t.Fatal("direct place bypassed error halt")
	}
	// Повторный вход возможен после настроенного cooldown, без ожидания в тесте.
	eng.mu.Lock()
	eng.errHaltAtBy["SBER"] = time.Now().Add(-2 * time.Minute)
	eng.mu.Unlock()
	if err := eng.place(context.Background(), act, nil); err != nil {
		t.Fatalf("успешная заявка не должна упасть: %v", err)
	}
	if h, _ := eng.ErrHalted("SBER"); h {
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

// partialThenFullBroker имитирует частичный филл при выставлении и финальное
// исполнение при следующем опросе статуса.
type partialThenFullBroker struct {
	fakeBroker
}

func (b *partialThenFullBroker) Buy(t string, s int, p float64) (*broker.Order, error) {
	return &broker.Order{ID: "partial-full", Ticker: t, IsBuy: true,
		Shares: s, FilledShares: s / 2, Price: p, Status: broker.StatusPartial}, nil
}

func (b *partialThenFullBroker) OrderState(string) (*broker.OrderState, error) {
	return &broker.OrderState{Status: broker.StatusFilled, FilledShares: 10, Price: 100}, nil
}

// shortWorkingBroker имитирует шорт-заявку, исполненную только при опросе статуса.
type shortWorkingBroker struct {
	fakeBroker
}

func (b *shortWorkingBroker) Sell(t string, s int, p float64) (*broker.Order, error) {
	return &broker.Order{ID: "short-later", Ticker: t, IsBuy: false,
		Shares: s, FilledShares: 0, Price: p, Status: broker.StatusWorking}, nil
}

func (b *shortWorkingBroker) OrderState(string) (*broker.OrderState, error) {
	return &broker.OrderState{Status: broker.StatusFilled, FilledShares: 5, Price: 100}, nil
}

// TestRefreshWorkingSetsCooldownForShortEntry проверяет, что отложенный филл
// шорт-входа попадает в cooldown так же, как немедленный филл.
func TestRefreshWorkingSetsCooldownForShortEntry(t *testing.T) {
	eng := newExecutionTestEngine(EngineConfig{Short: true}, &shortWorkingBroker{}, broker.NewJournal(""),
		nil, execution.CostModel{}, false)
	if err := eng.place(context.Background(),
		Action{Ticker: "SBER", Short: true, Shares: 5, Price: 100, Reason: "шорт"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := eng.lastTrade["SBER"]; ok {
		t.Fatal("заявка еще в работе — cooldown ставить нельзя")
	}
	eng.refreshWorking(context.Background())
	if _, ok := eng.lastTrade["SBER"]; !ok {
		t.Fatal("исполненный шорт должен попасть в cooldown")
	}
}

// canceledPartialBroker имитирует частичный филл и последующую отмену остатка.
type canceledPartialBroker struct {
	fakeBroker
}

func (b *canceledPartialBroker) Buy(t string, s int, p float64) (*broker.Order, error) {
	return &broker.Order{ID: "partial-cancel", Ticker: t, IsBuy: true,
		Shares: s, FilledShares: s / 2, Price: p, Status: broker.StatusPartial}, nil
}

func (b *canceledPartialBroker) OrderState(string) (*broker.OrderState, error) {
	return &broker.OrderState{Status: "отменена", FilledShares: 8, Price: 100}, nil
}

// TestRefreshWorkingHandlesCanceledPartialFill проверяет, что после отмены заявки
// уже исполненная часть учитывается, а заявка не остается «в работе».
func TestRefreshWorkingHandlesCanceledPartialFill(t *testing.T) {
	eng := newExecutionTestEngine(EngineConfig{}, &canceledPartialBroker{}, broker.NewJournal(""),
		nil, execution.CostModel{}, false)
	if err := eng.place(context.Background(),
		Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "вход"}, nil); err != nil {
		t.Fatal(err)
	}
	eng.refreshWorking(context.Background())
	orders := eng.Orders()
	if len(orders) != 1 || orders[0].Status != statusCanceled || orders[0].Filled != 8 {
		t.Fatalf("частично исполненная отмена обработана неверно: %+v", orders)
	}
	if got := eng.ledger["SBER"].qty; got != 8 {
		t.Fatalf("после филла перед отменой должно быть 8 шт, got %d", got)
	}
}

// canceledInitialPartialBroker имитирует ответ брокера «отменена» с уже
// исполненными 8 шт из 10: такой филл нельзя потерять на этапе place.
type canceledInitialPartialBroker struct {
	fakeBroker
}

func (b *canceledInitialPartialBroker) Buy(t string, s int, p float64) (*broker.Order, error) {
	return &broker.Order{ID: "cancel-partial", Ticker: t, IsBuy: true,
		Shares: s, FilledShares: 8, Price: p, Status: "отменена"}, nil
}

func TestPlaceAppliesFillBeforeCancellation(t *testing.T) {
	eng := newExecutionTestEngine(EngineConfig{}, &canceledInitialPartialBroker{}, broker.NewJournal(""),
		nil, execution.CostModel{}, false)
	if err := eng.place(context.Background(),
		Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "вход"}, nil); err != nil {
		t.Fatal(err)
	}
	orders := eng.Orders()
	if len(orders) != 1 || orders[0].Status != statusCanceled || orders[0].Filled != 8 {
		t.Fatalf("филл перед отменой должен быть учтен: %+v", orders)
	}
	if got := eng.ledger["SBER"].qty; got != 8 {
		t.Fatalf("в леджере должно быть 8 шт, got %d", got)
	}
}

// protectRaceBroker имитирует защитную продажу, которая полностью исполнилась
// между refreshWorking и отменой перед обычным выходом.
type protectRaceBroker struct {
	fakeBroker
}

func (b *protectRaceBroker) CancelOrder(string) error { return nil }

func (b *protectRaceBroker) OrderState(string) (*broker.OrderState, error) {
	return &broker.OrderState{Status: broker.StatusFilled, FilledShares: 10, Price: 100}, nil
}

func TestPlaceSkipsExitClosedByProtect(t *testing.T) {
	br := &protectRaceBroker{}
	eng := newExecutionTestEngine(EngineConfig{ProtectTake: true, ProtectPct: 0.01}, br, broker.NewJournal(""),
		nil, execution.CostModel{}, false)
	eng.ledger["SBER"] = &ledgerPos{qty: 10, opened: 10, avg: 100, entryTime: time.Now()}
	eng.pending = append(eng.pending, &PendingOrder{
		ID: "protect", Ticker: "SBER", IsBuy: false, Shares: 10, Price: 101,
		Status: statusWorking, OrderID: "protect", Protect: true,
	})
	if err := eng.place(context.Background(),
		Action{Ticker: "SBER", IsBuy: false, Shares: 10, Price: 100, Reason: "стоп"}, nil); err != nil {
		t.Fatal(err)
	}
	// Защитная продажа закрыла 10 шт; повторная продажа не должна уходить брокеру.
	if br.sells != 0 {
		t.Fatalf("повторный выход не должен выставляться, sells=%d", br.sells)
	}
	if got := eng.ledger["SBER"].qty; got != 0 {
		t.Fatalf("после защитного филла должно быть 0 шт, got %d", got)
	}
}

// TestReservedUsesRemainingPartialShares проверяет, что частично исполненная
// заявка резервирует только еще не исполненный остаток.
func TestReservedUsesRemainingPartialShares(t *testing.T) {
	fb := &fakeBroker{working: []broker.Order{
		{ID: "w1", Ticker: "SBER", IsBuy: true, Shares: 20, FilledShares: 10, FilledPrice: 100,
			Price: 100, Status: broker.StatusWorking},
	}}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	if err := eng.SyncWorking(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := eng.Reserved(); got != 1000 {
		t.Fatalf("резерв должен быть по остатку 10 шт = 1000, got %.2f", got)
	}
}

// TestRefreshWorkingAppliesOnlyRemainingPartialFill защищает от двойного учета
// частичного исполнения: 5 шт применяются сразу, затем только недостающие 5 шт.
func TestRefreshWorkingAppliesOnlyRemainingPartialFill(t *testing.T) {
	eng := newExecutionTestEngine(EngineConfig{}, &partialThenFullBroker{}, broker.NewJournal(""),
		nil, execution.CostModel{}, false)
	if err := eng.place(context.Background(),
		Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "вход"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := eng.ledger["SBER"].qty; got != 5 {
		t.Fatalf("после частичного филла должно быть 5 шт, got %d", got)
	}
	eng.refreshWorking(context.Background())
	if got := eng.ledger["SBER"].qty; got != 10 {
		t.Fatalf("после финального филла должно быть 10 шт, got %d", got)
	}
	orders := eng.Orders()
	if len(orders) != 1 || orders[0].Filled != 10 || orders[0].Shares != 10 {
		t.Fatalf("счетчик филла должен быть закрыт, got %+v", orders)
	}
}

// TestPaperMarketExitUsesLastPrice проверяет, что рыночная защитная продажа (Price=0)
// в paper-брокере исполняется по последней расчетной цене, а не падает из-за price<=0.
func TestPaperMarketExitUsesLastPrice(t *testing.T) {
	pf := newTestPortfolio(t)
	pb := &paperBroker{pf: pf}
	eng := newExecutionTestEngine(EngineConfig{}, pb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	if err := eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 5, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	eng.mu.Lock()
	eng.prevPrice["SBER"] = 110
	eng.mu.Unlock()
	if err := eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: false, Shares: 5}, nil); err != nil {
		t.Fatalf("рыночный выход в paper не должен падать: %v", err)
	}
	if pf.Held("SBER") != 0 {
		t.Fatalf("позиция должна быть закрыта, held=%d", pf.Held("SBER"))
	}
	if got := pf.GetDeposit(); got != 100_050 {
		t.Fatalf("капитал после продажи = %.2f, ожидали 100550", got)
	}
}

// TestErrStreakDisabledWhenZero — MaxOrderErrors=0 отключает защиту: ошибки
// не ведут к паузе входов.

func TestErrStreakDisabledWhenZero(t *testing.T) {
	fb := &fakeBroker{buyErr: errors.New("сбой")}
	eng := newExecutionTestEngine(EngineConfig{MaxOrderErrors: 0}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	act := Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100, Reason: "тест"}
	for i := 0; i < 5; i++ {
		_ = eng.place(context.Background(), act, nil)
	}
	if h, _ := eng.ErrHalted("SBER"); h {
		t.Fatal("при MaxOrderErrors=0 ошибки не должны паузить входы")
	}
}

// ————— Защита выхода по развороту сигнала только в прибыли (StockHero) —————

// partialBuyBroker имитирует частичное исполнение покупки: заявку на 10 шт
// брокер исполняет на 5 шт.
type partialBuyBroker struct{ fakeBroker }

func (b *partialBuyBroker) Buy(t string, s int, p float64) (*broker.Order, error) {
	b.buys++
	return &broker.Order{ID: "partial", Ticker: t, IsBuy: true, Shares: s, FilledShares: s / 2, Price: p,
		Status: broker.StatusPartial}, nil
}

// TestPlaceScalesCommissionToPartialFill проверяет, что комиссия заявки относится
// к фактически исполненному объёму, а не к исходному количеству.
func TestPlaceScalesCommissionToPartialFill(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	sts, err := trades.NewStore(dir)
	if err != nil {
		t.Fatalf("trades.NewStore: %v", err)
	}
	fb := &partialBuyBroker{}
	journal := broker.NewJournal("")
	eng := newExecutionTestEngine(EngineConfig{}, fb, journal, nil,
		execution.CostModel{CommissionPct: 0.0005}, false)
	eng.SetTrades(sts)
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "вход"}, nil)
	if entries := journal.Snapshot(); len(entries) != 1 || entries[0].Shares != 5 || entries[0].Commission != .25 || entries[0].CommissionSource != "estimated" {
		t.Fatalf("partial fill lost its estimated commission source: %+v", entries)
	}
	eng.applyFill("SBER", false, 5, 110, execution.CostModel{CommissionPct: 0.0005}.Commission(110*5), "выход", "", nil, time.Now(), false)

	all, err := sts.All()
	if err != nil {
		t.Fatalf("sts.All: %v", err)
	}
	if len(all) != 1 {
		t.Fatalf("ожидали одну закрытую сделку, got %d", len(all))
	}
	want := 50 - execution.CostModel{CommissionPct: 0.0005}.Commission(100*5) -
		execution.CostModel{CommissionPct: 0.0005}.Commission(110*5)
	if diff := math.Abs(all[0].PnL - want); diff > 1e-9 {
		t.Fatalf("P/L частичного филла = %.4f, ожидали %.4f", all[0].PnL, want)
	}
}

// TestDedupeShortCoverReplaceUsesFullPosition проверяет, что при замене выгодной
// покупкой-покрытием маленькая старая заявка не ужимает выкуп всего шорта.
func TestDedupeShortCoverReplaceUsesFullPosition(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.ledger["SBER"] = &ledgerPos{qty: -10, opened: 10, avg: 102, entryTime: time.Now()}
	addWorking(eng, "p1", "SBER", true, 4, 103)
	act := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 101}
	assureCancelledOrderFixture(t, eng)
	skip, _ := eng.dedupeWorking(&act, -10)
	if skip {
		t.Fatal("покрытие шорта должно заменять старую заявку")
	}
	if act.Shares != 10 {
		t.Fatalf("выкуп должен закрыть весь шорт 10 шт, got %d", act.Shares)
	}
}

// TestDedupeShortCoverPartialReplaceUsesRemaining проверяет, что уже исполненная
// часть старой покупки-покрытия не дублируется при замене.
func TestDedupeShortCoverPartialReplaceUsesRemaining(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.ledger["SBER"] = &ledgerPos{qty: -10, opened: 10, avg: 102, entryTime: time.Now()}
	// Четыре штуки уже куплены для покрытия: леджер и счетчик филла согласованы.
	eng.applyFill("SBER", true, 4, 103, 0, "покрытие", "", nil, time.Now(), false)
	eng.mu.Lock()
	eng.pending = append(eng.pending, &PendingOrder{
		ID: "p1", Ticker: "SBER", IsBuy: true, Shares: 10, Filled: 4, Price: 103,
		Status: statusPartial, OrderID: "bx-p1", Updated: time.Now(),
	})
	eng.mu.Unlock()
	act := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 101}
	assureCancelledOrderFixture(t, eng)
	skip, _ := eng.dedupeWorking(&act, -10)
	if skip {
		t.Fatal("остаток покрытия должен заменяться")
	}
	if act.Shares != 6 {
		t.Fatalf("после частичного филла нужно покрыть 6 шт, got %d", act.Shares)
	}
}

// TestProposeKeepsStrategyForConfirm проверяет, что стратегия и вектор сил,
// зафиксированные в ручной рекомендации, доходят до исполненной заявки и сделки.
func TestProposeKeepsStrategyForConfirm(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "trades")
	store, err := trades.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	fb := &fakeBroker{}
	rk := risk.New(risk.Config{TradeOnGap: true})
	eng := NewEngine(EngineConfig{Manual: true}, fb, broker.NewJournal(""), rk, execution.CostModel{}, false)
	eng.SetTrades(store)
	eng.propose(Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100,
		Strategy: "пробой", Strats: []float64{0.8, -0.1}, Reason: "тест"})
	po := eng.PendingOrders()[0]
	if po.Strategy != "пробой" || len(po.Strats) != 2 {
		t.Fatalf("стратегия заявки потеряна: %+v", po)
	}
	if err := eng.Confirm(context.Background(), po.ID); err != nil {
		t.Fatal(err)
	}
	// Закрываем открытый лонг: сделка должна сохранить стратегию из подтвержденного входа.
	eng.applyFill("SBER", false, 10, 100, 0, "выход", "", nil, time.Now(), false)
	all, err := store.All()
	if err != nil || len(all) != 1 {
		t.Fatalf("ожидали одну сделку, got %v (%v)", all, err)
	}
	if all[0].Strategy != "пробой" || len(all[0].EntryStrats) != 2 {
		t.Fatalf("стратегия сделки потеряна: %+v", all[0])
	}
}

// TestDedupeShortTopUpReplaceKeepsNewSize проверяет, что приращение короткой
// позиции не превращается в ее покрытие при замене частично исполненной продажи.
func TestDedupeShortTopUpReplaceKeepsNewSize(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.ledger["SBER"] = &ledgerPos{qty: -10, opened: 10, avg: 100, entryTime: time.Now()}
	eng.mu.Lock()
	eng.pending = append(eng.pending, &PendingOrder{
		ID: "p1", Ticker: "SBER", IsBuy: false, Short: true, Shares: 10, Filled: 4,
		Price: 100, Status: statusPartial, OrderID: "sx-p1", Updated: time.Now(),
	})
	eng.mu.Unlock()
	act := Action{Ticker: "SBER", IsBuy: false, Short: true, Shares: 10, Price: 102}
	assureCancelledOrderFixture(t, eng)
	skip, _ := eng.dedupeWorking(&act, -10)
	if skip {
		t.Fatal("более выгодная продажа должна заменять старую")
	}
	if act.Shares != 10 {
		t.Fatalf("новое наращивание шорта должно остаться 10 шт, got %d", act.Shares)
	}
}

// TestManualEntryRespectsRiskHalt проверяет, что ручная покупка не может обойти
// дневной circuit breaker, а выход из позиции продолжает работать.
func TestManualEntryRespectsRiskHalt(t *testing.T) {
	fb := &fakeBroker{}
	eng := newExecutionTestEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.rk.Update(100_000, time.Now())
	eng.rk.Update(96_000, time.Now())
	if err := eng.ManualOrder(context.Background(), true, "SBER", 1, 100, "ручной вход"); err == nil {
		t.Fatal("ручной вход при halted должен блокироваться")
	}
	eng.ledger["SBER"] = &ledgerPos{qty: 1, opened: 1, avg: 100, entryTime: time.Now()}
	if err := eng.ManualOrder(context.Background(), false, "SBER", 1, 100, "ручной выход"); err != nil {
		t.Fatalf("ручной выход не должен блокироваться: %v", err)
	}
}

// TestManualShortRequiresShortEnabled проверяет, что продажа без позиции не может
// случайно открыть шорт при выключенной марже.
func TestManualShortRequiresShortEnabled(t *testing.T) {
	fb := &fakeBroker{}
	rk := risk.New(risk.Config{TradeOnGap: true})
	eng := NewEngine(EngineConfig{Manual: true}, fb, broker.NewJournal(""), rk, execution.CostModel{}, false)
	if err := eng.ManualOrder(context.Background(), false, "SBER", 1, 100, "ручная продажа"); err == nil {
		t.Fatal("шорт при выключенной марже должен блокироваться")
	}
	eng.SetShort(true)
	if err := eng.ManualOrder(context.Background(), false, "SBER", 1, 100, "ручной шорт"); err != nil {
		t.Fatalf("разрешенный шорт не должен блокироваться: %v", err)
	}
	orders := eng.Orders()
	if len(orders) == 0 || !orders[len(orders)-1].Short {
		t.Fatalf("разрешенный ручной шорт должен быть помечен Short: %+v", orders)
	}
}

// TestShortLeverageUsesRiskEngineConfig проверяет единый источник истины по плечу
// шорта: если риск-движку передали 2×, резерв и расчет должны видеть то же плечо.
func TestShortLeverageUsesRiskEngineConfig(t *testing.T) {
	rk := risk.New(risk.Config{ShortLeverage: 2})
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), rk, execution.CostModel{}, false)
	if got := eng.ShortLeverage(); got != 2 {
		t.Fatalf("плечо из риск-движка = %g, ожидали 2", got)
	}
}

// TestDedupeShortCoverTopUpUsesRemaining проверяет добор покупки, если активная
// заявка покрывает только часть шорта, а новая цена не выгоднее.
func TestDedupeShortCoverTopUpUsesRemaining(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.ledger["SBER"] = &ledgerPos{qty: -10, opened: 10, avg: 100, entryTime: time.Now()}
	addWorking(eng, "p1", "SBER", true, 4, 99)
	act := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100}
	skip, _ := eng.dedupeWorking(&act, -10)
	if skip {
		t.Fatal("частично покрывающую заявку нужно дополнять")
	}
	if act.Shares != 6 {
		t.Fatalf("добор покрытия должен быть 6 шт, got %d", act.Shares)
	}
	if fb.cancels != 0 {
		t.Fatalf("старую заявку отменять не нужно, cancels=%d", fb.cancels)
	}
}

// TestConfirmStaleProposedEntryRejectsIfOpened проверяет, что заявка, ожидавшая
// подтверждения, не исполнится, если позиция уже появилась из другого канала.
func TestConfirmStaleProposedEntryRejectsIfOpened(t *testing.T) {
	fb := &fakeBroker{}
	rk := risk.New(risk.Config{TradeOnGap: true})
	eng := NewEngine(EngineConfig{Manual: true}, fb, broker.NewJournal(""), rk, execution.CostModel{}, false)
	eng.propose(Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "x"})
	eng.ledger["SBER"] = &ledgerPos{qty: 10, opened: 10, avg: 100, entryTime: time.Now()}
	po := eng.PendingOrders()[0]
	if err := eng.Confirm(context.Background(), po.ID); err == nil {
		t.Fatal("устаревший вход должен отклоняться")
	}
	if fb.buys != 0 {
		t.Fatalf("устаревший вход не должен уходить брокеру, buys=%d", fb.buys)
	}
	if got := eng.Orders()[0].Status; got != statusCanceled {
		t.Fatalf("устаревшая предложенная заявка должна отменяться, got %s", got)
	}
}

// TestDedupeBuyReplaceKeepsDesiredSize проверяет, что маленькая старая заявка
// не ужимает новый более сильный сигнал при замене по выгодной цене.
func TestDedupeBuyReplaceKeepsDesiredSize(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	addWorking(eng, "p1", "SBER", true, 4, 100)
	act := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 99.5}
	assureCancelledOrderFixture(t, eng)
	skip, _ := eng.dedupeWorking(&act, 0)
	if skip {
		t.Fatal("выгодная покупка должна заменять старую заявку")
	}
	if act.Shares != 10 {
		t.Fatalf("новый желаемый объем должен остаться 10 шт, got %d", act.Shares)
	}
}

// TestDedupeBuyPartialReplaceUsesDesiredMinusFill проверяет, что при замене
// частично исполненной старой заявки учитывается фактический леджер, а не размер
// остатка исходной заявки.
func TestDedupeBuyPartialReplaceUsesDesiredMinusFill(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.ledger["SBER"] = &ledgerPos{qty: 2, opened: 2, avg: 100, entryTime: time.Now()}
	eng.mu.Lock()
	eng.pending = append(eng.pending, &PendingOrder{
		ID: "p1", Ticker: "SBER", IsBuy: true, Shares: 4, Filled: 2, Price: 100,
		Status: statusPartial, OrderID: "bx-p1", Updated: time.Now(),
	})
	eng.mu.Unlock()
	act := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 99.5}
	assureCancelledOrderFixture(t, eng)
	skip, _ := eng.dedupeWorking(&act, 2)
	if skip {
		t.Fatal("остаток желаемого объема должен заменяться")
	}
	if act.Shares != 8 {
		t.Fatalf("нужно докупить 8 шт до желаемых 10, got %d", act.Shares)
	}
}

// TestConfirmStaleShortCoverRejectsIfClosed проверяет, что предложенное покрытие
// шорта после его закрытия не превращается в новый лонг.
func TestConfirmStaleShortCoverRejectsIfClosed(t *testing.T) {
	fb := &fakeBroker{}
	rk := risk.New(risk.Config{TradeOnGap: true})
	eng := NewEngine(EngineConfig{Manual: true}, fb, broker.NewJournal(""), rk, execution.CostModel{}, false)
	eng.ledger["SBER"] = &ledgerPos{qty: -10, opened: 10, avg: 100}
	eng.propose(Action{Ticker: "SBER", IsBuy: true, Cover: true, Shares: 10,
		Price: 100, Reason: "закрытие шорта"})
	po := eng.PendingOrders()[0]
	delete(eng.ledger, "SBER") // broker position closed while the old confirmation was open
	if len(eng.PendingOrders()) != 0 {
		t.Fatal("closed-position proposal still advertised as actionable")
	}
	if err := eng.Confirm(context.Background(), po.ID); err == nil {
		t.Fatal("покрытие закрытого шорта должно отклоняться")
	}
	if fb.buys != 0 {
		t.Fatalf("покупка не должна уходить брокеру, buys=%d", fb.buys)
	}
	if got := eng.Orders()[0].Status; got != statusCanceled {
		t.Fatalf("устаревшее покрытие должно отменяться, got %s", got)
	}
}

// TestProposeUpdatesCoverSemantics проверяет, что при обновлении предложенной
// заявки не остается устаревшего признака входа/покрытия.
func TestProposeUpdatesCoverSemantics(t *testing.T) {
	eng := NewEngine(EngineConfig{Manual: true}, &fakeBroker{}, broker.NewJournal(""),
		nil, execution.CostModel{}, false)
	eng.propose(Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "вход"})
	eng.ledger["SBER"] = &ledgerPos{qty: -10, opened: 10, avg: 100} // a cover requires an inherited short position
	eng.propose(Action{Ticker: "SBER", IsBuy: true, Cover: true, Shares: 10, Price: 101,
		Reason: "закрытие шорта", Strategy: "выход"})

	po := eng.PendingOrders()[0]
	if !po.Cover || po.Short || po.Strategy != "выход" || po.Price != 101 {
		t.Fatalf("семантика предложенной заявки не обновлена: %+v", po)
	}
}

// TestValidateConfirmedRejectsLongEntryAfterShortAppears проверяет, что устаревший
// proposed-лонг не превращается в покрытие шорта.
func TestValidateConfirmedRejectsLongEntryAfterShortAppears(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	_, err := eng.validateConfirmed(Action{IsBuy: true, Shares: 10, Price: 100}, -5)
	if err == nil {
		t.Fatal("лонг-вход при открытой короткой позиции должен отклоняться")
	}
}

// TestRefreshFinalFillSetsCooldownForLateEntry проверяет, что филл, догнанный
// при отмене, включает cooldown так же, как немедленное исполнение входа.
func TestRefreshFinalFillSetsCooldownForLateEntry(t *testing.T) {
	br := &filledOnCancelBroker{}
	eng := NewEngine(EngineConfig{Cooldown: time.Hour}, br, broker.NewJournal(""),
		nil, execution.CostModel{}, false)
	addWorking(eng, "p1", "SBER", true, 10, 100)

	eng.mu.Lock()
	var po *PendingOrder
	for _, p := range eng.pending {
		if p.ID == "p1" {
			po = p
		}
	}
	eng.mu.Unlock()
	if po == nil {
		t.Fatal("заявка не найдена")
	}

	eng.refreshFinalFill(po)
	orders := eng.Orders()
	if len(orders) != 1 || orders[0].Filled != 10 {
		t.Fatalf("поздний филл не применен: %+v", orders)
	}
	eng.mu.Lock()
	_, ok := eng.lastTrade["SBER"]
	eng.mu.Unlock()
	if !ok {
		t.Fatal("поздний филл должен попасть в cooldown")
	}
}

// TestPlaceCancelsStaleProtectBeforeBuy проверяет, что перед новой покупкой
// старая защитная продажа снимается и не может закрыть новую позицию.
func TestPlaceCancelsStaleProtectBeforeBuy(t *testing.T) {
	fb := &fakeBroker{}
	eng := newExecutionTestEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.pending = append(eng.pending, &PendingOrder{
		ID: "stale", Ticker: "SBER", IsBuy: false, Shares: 10, Price: 101,
		Status: statusWorking, OrderID: "stale-ord", Protect: true,
	})
	assureCancelledOrderFixture(t, eng)
	if err := eng.place(context.Background(),
		Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "вход"}, nil); err != nil {
		t.Fatal(err)
	}
	if fb.cancels != 1 {
		t.Fatalf("старая защита должна быть снята, cancels=%d", fb.cancels)
	}
}

type protectedAdditionBroker struct {
	*snapshotBroker
}

func (b *protectedAdditionBroker) CancelOrder(id string) error {
	if id != "current-protect" {
		return fmt.Errorf("unexpected cancellation: %s", id)
	}
	b.cancels++
	b.working = nil
	return nil
}

func (b *protectedAdditionBroker) OrderState(id string) (*broker.OrderState, error) {
	if id != "current-protect" {
		return nil, fmt.Errorf("unexpected order lookup: %s", id)
	}
	status := statusWorking
	if b.cancels != 0 {
		status = statusCanceled
	}
	return &broker.OrderState{Status: status, Price: 105}, nil
}

func TestPlaceBuyAdditionKeepsCurrentProtect(t *testing.T) {
	for _, rejected := range []bool{true, false} {
		name := "filled"
		if rejected {
			name = "account read failed"
		}
		t.Run(name, func(t *testing.T) {
			b := &protectedAdditionBroker{snapshotBroker: validSnapshotBroker()}
			b.snapshot.Equity, b.snapshot.Cash, b.snapshot.AvailableCash = 100000, 99000, 99000
			b.snapshot.Positions = []broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 100}}
			b.working = []broker.Order{{ID: "current-protect", Ticker: "SBER", Shares: 10, Price: 105, Status: broker.StatusWorking}}
			fee := 0.2
			b.reportedCommission = &fee
			outage := errors.New("account read temporarily unavailable")
			if rejected {
				b.snapshotErr = outage
			}
			e := recoveryEngine(t, "", b, nil)
			e.ledger["SBER"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
			protect := &PendingOrder{ID: "protect", OrderID: "current-protect", Ticker: "SBER", Shares: 10, Price: 105, Status: statusWorking, Protect: true}
			e.pending = append(e.pending, protect)
			entry := freshnessAction(t, Action{Ticker: "SBER", IsBuy: true, Shares: 2, Price: 100.1}, time.Now())
			err := e.place(context.Background(), entry, nil)
			if rejected && !errors.Is(err, outage) || !rejected && err != nil {
				t.Fatalf("addition got wrong outcome: %v", err)
			}
			if b.cancels != 0 || protect.Status != statusWorking || len(b.working) != 1 {
				t.Fatalf("addition removed the existing position's protection: cancellations=%d status=%q", b.cancels, protect.Status)
			}
			wantBuys, wantShares := 1, 12
			if rejected {
				wantBuys, wantShares = 0, 10
			}
			if b.buys != wantBuys || e.heldShares("SBER") != wantShares {
				t.Fatalf("buys=%d, shares=%d", b.buys, e.heldShares("SBER"))
			}
			if !rejected && e.ledger["SBER"].commission != fee {
				t.Fatal("confirmed addition commission missing from the ledger")
			}
		})
	}
}

// TestProtectRejectReusesErrorOrder проверяет, что повторные отклонения защитной
// продажи брокером (напр. код 30034 — недостаточно средств) НЕ плодят новую строку
// «ошибка» в блоке «Заявки» каждый цикл: все попытки сливаются в одну запись, а после
// отклонения включается backoff (protectErr), чтобы не долбить брокера защитой каждые 30с.
func TestProtectRejectReusesErrorOrder(t *testing.T) {
	fb := &fakeBroker{sellErr: errors.New("rpc error: 30034 недостаточно средств")}
	eng := newExecutionTestEngine(EngineConfig{ProtectTake: true, ProtectPct: 0.015}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.mu.Lock()
	eng.ledger["RTKMP"] = &ledgerPos{qty: 670, avg: 41.55}
	eng.mu.Unlock()

	// Несколько последовательных отклонённых попыток выставить защиту по одной бумаге.
	eng.placeProtect("RTKMP", 41.55)
	eng.placeProtect("RTKMP", 41.55)
	eng.placeProtect("RTKMP", 41.55)

	errs := 0
	for _, p := range eng.Orders() {
		if p.Protect && p.Ticker == "RTKMP" && p.Status == statusError {
			errs++
			if p.ErrMsg == "" {
				t.Fatal("у ошибочной защитной заявки должен быть заполнен ErrMsg")
			}
		}
	}
	if errs != 1 {
		t.Fatalf("повторные отклонения защиты должны сливаться в ОДНУ запись, а не штамповать новые; errs=%d", errs)
	}
	if at := eng.protectErrAt("RTKMP"); at.IsZero() {
		t.Fatal("после отклонения защитной продажи должен стоять backoff (protectErr) для повторной попытки")
	}
	// Успешная постановка защиты сбрасывает backoff.
	eng.mu.Lock()
	eng.pending = nil // чистим ошибку: дальше защита «встаёт» нормально
	eng.mu.Unlock()
	fb.sellErr = nil
	eng.placeProtect("RTKMP", 41.55)
	if at := eng.protectErrAt("RTKMP"); !at.IsZero() {
		t.Fatal("после успешной постановки защиты backoff должен сбрасываться")
	}
}

// A surprising broker execution must retain its price in the actual order path.
type halvedFillBroker struct{ fakeBroker }

func (h *halvedFillBroker) Buy(t string, s int, p float64) (*broker.Order, error) {
	return &broker.Order{ID: "b-half", Ticker: t, IsBuy: true, Shares: s, FilledShares: s, Price: p * 0.5, Status: broker.StatusFilled}, nil
}

func (h *halvedFillBroker) Sell(t string, s int, p float64) (*broker.Order, error) {
	return &broker.Order{ID: "s-half", Ticker: t, Shares: s, FilledShares: s, Price: p * 0.5, Status: broker.StatusFilled}, nil
}

// The actual order path preserves the broker price even when it differs sharply
// from the submitted limit. Reconciliation must not manufacture a replacement.
func TestPlacePreservesBrokerFillPrice(t *testing.T) {
	hb := &halvedFillBroker{}
	eng := newExecutionTestEngine(EngineConfig{Manual: false}, hb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	limit := 100.0
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: limit, Reason: "сигнал покупки"}, nil)

	eng.mu.Lock()
	lp := eng.ledger["SBER"]
	eng.mu.Unlock()
	if lp == nil {
		t.Fatal("после исполнения покупки в леджере должна быть позиция")
	}
	if math.Abs(lp.avg-limit*0.5) > 0.5 {
		t.Fatalf("avg = %.2f, expected actual broker price %.2f", lp.avg, limit/2)
	}
}

// PruneOrders удаляет из списка движка конечные заявки (исполнена/отменена/ошибка)
// старше 15 минут — блок «Заявки» не должен тонуть в отменах/ошибках.
// Рабочие и предложенные вручную заявки любого возраста не трогаются.
func TestPruneOrdersDropsStaleTerminal(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	now := time.Now()
	mk := func(id, status string, updated time.Time) *PendingOrder {
		return &PendingOrder{ID: id, Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100,
			Status: status, Created: updated, Updated: updated}
	}
	eng.mu.Lock()
	eng.pending = []*PendingOrder{
		mk("old-filled", statusFilled, now.Add(-2*time.Hour)),
		mk("old-canceled", statusCanceled, now.Add(-90*time.Minute)),
		mk("mid-error", statusError, now.Add(-20*time.Minute)),
		mk("recent-canceled", statusCanceled, now.Add(-10*time.Minute)),
		mk("old-working", statusWorking, now.Add(-3*time.Hour)),
		mk("old-partial", statusPartial, now.Add(-3*time.Hour)),
		mk("old-proposed", statusProposed, now.Add(-3*time.Hour)),
	}
	eng.mu.Unlock()

	eng.pruneOrders(now)

	eng.mu.Lock()
	defer eng.mu.Unlock()
	got := map[string]bool{}
	for _, p := range eng.pending {
		got[p.ID] = true
	}
	for _, gone := range []string{"old-filled", "old-canceled", "mid-error"} {
		if got[gone] {
			t.Fatalf("конечная заявка %s старше 15 минут должна быть удалена", gone)
		}
	}
	for _, keep := range []string{"recent-canceled", "old-working", "old-partial", "old-proposed"} {
		if !got[keep] {
			t.Fatalf("заявка %s должна остаться в списке", keep)
		}
	}
}

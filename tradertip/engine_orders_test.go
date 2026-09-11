package main

import (
	"context"
	"errors"
	"testing"
	"time"
	"tradertip/internal/broker"
	"tradertip/internal/execution"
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
	eng.applyFill("SBER", true, 10, 100, 0, "вход", "", nil, now) // лонг по 100
	eng.applyFill("SBER", false, 10, 90, 0, "стоп", "", nil, now) // лонг продан по 90 → P/L = -100
	if lost, _ := eng.lostRecently("SBER", now); !lost {
		t.Fatalf("сразу после убытка lostRecently должен быть true")
	}
	if lost, _ := eng.lostRecently("SBER", now.Add(time.Hour)); lost {
		t.Fatalf("спустя час (дольше кулдауна) lostRecently должен быть false")
	}
	// При кулдауне перекрывающем интервал.
	eng2 := NewEngine(EngineConfig{AfterLossCooldown: 24 * time.Hour}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng2.applyFill("GAZP", true, 5, 50, 0, "вход", "", nil, now)
	eng2.applyFill("GAZP", false, 5, 45, 0, "стоп", "", nil, now)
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

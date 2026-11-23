package main

// Тесты защит агентского контура (16.10.2026, инцидент VSEH/GAZP):
// 1) агент не продаёт позиции, купленные движком (владение owner=engine);
// 2) повторная ручная/агентская заявка при активной заявке того же направления
//    не ставится — двойное исполнение уводило позицию в маржинальный шорт
//    (VSEH: две продажи 434 шт исполнились при позиции 434 → шорт −2170).

import (
	"context"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
)

// TestAgentOrderSellForeignPositionRejected: позиция куплена движком
// (owner=engine) — продажа агентом отклоняется, брокер не вызывается.
func TestAgentOrderSellForeignPositionRejected(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{Manual: false}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.mu.Lock()
	eng.ledger["SBER"] = &ledgerPos{qty: 100, avg: 90}
	eng.mu.Unlock()
	d := &dashboard{quotes: []Quote{{Ticker: "SBER", Price: 100}}, eng: eng, br: fb}
	_, err := d.agentOrderBody(context.Background(), []byte(`{"ticker":"SBER","side":"sell","reason":"тест"}`))
	if err == nil {
		t.Fatalf("продажа движковой позиции агентом должна отклоняться")
	}
	if !strings.Contains(err.Error(), "owner=engine") {
		t.Fatalf("ожидалась причина владения, got: %v", err)
	}
	if fb.sells != 0 {
		t.Fatalf("брокер не должен получить продажу, sells=%d", fb.sells)
	}
}

// TestAgentOrderSellOwnPositionAllowed: агентская позиция продаётся свободно.
func TestAgentOrderSellOwnPositionAllowed(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{Manual: false}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.mu.Lock()
	eng.ledger["SBER"] = &ledgerPos{qty: 100, avg: 90}
	eng.agentOwned["SBER"] = true
	eng.mu.Unlock()
	d := &dashboard{quotes: []Quote{{Ticker: "SBER", Price: 100}}, eng: eng, br: fb}
	ref := positionReferenceForTest(t, eng, "SBER", time.Now())
	out, err := d.agentOrderBody(context.Background(), []byte(`{"ticker":"SBER","side":"sell","reason":"выход","positionRef":"`+ref+`"}`))
	if err != nil {
		t.Fatalf("продажа собственной позиции агента не должна отклоняться: %v", err)
	}
	if m, ok := out.(map[string]any); !ok || m["ok"] != true {
		t.Fatalf("ожидался ok=true, got %+v", out)
	}
	if fb.sells != 1 {
		t.Fatalf("брокер должен получить одну продажу, sells=%d", fb.sells)
	}
}

// TestManualOrderDuplicateExitBlocked: активная заявка продажи «в работе»
// блокирует повторную ручную/агентскую продажу (двойное исполнение = шорт).
func TestManualOrderDuplicateExitBlocked(t *testing.T) {
	hb := &hungBroker{}
	eng := newExecutionTestEngine(EngineConfig{Manual: true}, hb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.mu.Lock()
	eng.ledger["VSEH"] = &ledgerPos{qty: 434, avg: 80.5}
	eng.mu.Unlock()
	addWorking(eng, "w1", "VSEH", false, 434, 80.4)
	if err := eng.ManualOrder(context.Background(), false, "VSEH", 434, 80.4, "выход"); err == nil {
		t.Fatalf("повторная продажа при активной заявке на выход должна отклоняться")
	}
	if hb.sells != 0 {
		t.Fatalf("брокер не должен получить вторую продажу, sells=%d", hb.sells)
	}
}

// TestManualOrderDuplicateCoverBlocked: зеркало для покрытия шорта — активная
// покупка блокирует вторую покупку-покрытие.
func TestManualOrderDuplicateCoverBlocked(t *testing.T) {
	hb := &hungBroker{}
	eng := newExecutionTestEngine(EngineConfig{Manual: true}, hb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.mu.Lock()
	eng.ledger["T"] = &ledgerPos{qty: -434, avg: 80.5}
	eng.mu.Unlock()
	addWorking(eng, "w2", "T", true, 434, 80.4)
	if err := eng.ManualOrder(context.Background(), true, "T", 434, 80.4, "покрытие"); err == nil {
		t.Fatalf("повторное покрытие при активной заявке должно отклоняться")
	}
	if hb.buys != 0 {
		t.Fatalf("брокер не должен получить второе покрытие, buys=%d", hb.buys)
	}
}

// TestAgentOrderDuplicateRejected — инцидент 19.10.2026 dup-probe: повторный
// агентский ордер тем же тикером+стороной в окне 120 с отклоняется как дубликат,
// брокер второй раз не вызывается.
func TestAgentOrderDuplicateRejected(t *testing.T) {
	fb := &fakeBroker{bid: 99, ask: 100}
	rk := risk.New(risk.Config{TradeOnGap: true})
	eng := NewEngine(EngineConfig{Manual: false}, fb, broker.NewJournal(""), rk, execution.CostModel{}, false)
	d := &dashboard{quotes: []Quote{{Ticker: "LSNG", Price: 100}}, eng: eng, br: fb}
	body := []byte(`{"ticker":"LSNG","side":"buy","qty":10,"reason":"вход"}`)
	if _, err := d.agentOrderBody(context.Background(), body); err != nil {
		t.Fatalf("первая покупка должна пройти: %v", err)
	}
	if fb.buys != 1 {
		t.Fatalf("первая покупка должна дойти до брокера, buys=%d", fb.buys)
	}
	_, err := d.agentOrderBody(context.Background(), body)
	if err == nil {
		t.Fatalf("повторный агентский ордер должен отклоняться как дубликат")
	}
	if !strings.Contains(err.Error(), "дубликат") {
		t.Fatalf("ожидалась причина «дубликат», got: %v", err)
	}
	if fb.buys != 1 {
		t.Fatalf("брокер не должен получить дубль, buys=%d", fb.buys)
	}
}

// TestAgentOrderDupWindowExpires — по истечении окна дедупликации ордер снова
// проходит (дубль-защита не вечная).
func TestAgentOrderDupWindowExpires(t *testing.T) {
	fb := &fakeBroker{bid: 99, ask: 100, reportedCommission: new(float64)}
	rk := risk.New(risk.Config{TradeOnGap: true})
	eng := NewEngine(EngineConfig{Manual: false}, fb, broker.NewJournal(""), rk, execution.CostModel{}, false)
	d := &dashboard{quotes: []Quote{{Ticker: "LSNG", Price: 100}}, eng: eng, br: fb}
	body := []byte(`{"ticker":"LSNG","side":"buy","qty":10,"reason":"вход"}`)
	if _, err := d.agentOrderBody(context.Background(), body); err != nil {
		t.Fatalf("первая покупка: %v", err)
	}
	d.agentOrdMu.Lock()
	d.agentOrdRecent["LSNG|buy"] = time.Now().Add(-agentDupWindow - time.Second)
	d.agentOrdMu.Unlock()
	if _, err := d.agentOrderBody(context.Background(), body); err != nil {
		t.Fatalf("после окна дедупа ордер должен проходить: %v", err)
	}
	if fb.buys != 2 {
		t.Fatalf("брокер должен получить две покупки, buys=%d", fb.buys)
	}
}

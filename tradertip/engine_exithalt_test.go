package main

// Файл engine_exithalt_test.go — kill-switch выходов (ExitRejectHalt) и дневной
// circuit breaker по убыточным выходам (MaxDailyLosers), аудит 22.10.2026.

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
)

// TestExitRejectHalt — после N подряд отклонений брокером (с кодом брокера)
// заявок на выход тикер «замораживается» до конца дня; сетевые сбои в счётчик
// не идут; чужие тикеры не затрагиваются; на смене дня стоп снимается;
// успешная заявка (clearOrderErrors) сбрасывает счётчик.
func TestExitRejectHalt(t *testing.T) {
	t.Parallel()
	e := NewEngine(EngineConfig{ExitRejectHalt: 3}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)

	exit := Action{Ticker: "A", IsBuy: false, Shares: 10, Price: 100}
	brkErr := errors.New("rpc error: code = Unknown desc = 30079")
	netErr := errors.New("rpc error: code = Unavailable desc = connection reset")

	// 2 отказа брокера + сетевой сбой между ними → счётчик 2, ещё не заморожено.
	e.noteExitReject(exit, brkErr)
	e.noteExitReject(exit, netErr)
	e.noteExitReject(exit, brkErr)
	if h, _ := e.ExitHalted("A"); h {
		t.Fatal("2 отказа брокером (порог 3) — стоп повторов не должен включиться")
	}
	if h, _ := e.ExitHalted("B"); h {
		t.Fatal("затронут чужой тикер")
	}
	// Третий подряд отказ брокером → заморозка с причиной.
	e.noteExitReject(exit, brkErr)
	h, why := e.ExitHalted("A")
	if !h {
		t.Fatal("3 отказа брокером подряд — повторы выхода должны остановиться")
	}
	if why == "" {
		t.Fatal("не записана причина заморозки")
	}
	// Смена дня (МСК) → стоп снимается автоматически.
	e.mu.Lock()
	e.exitHaltDayBy["A"] = "1999-01-01"
	e.mu.Unlock()
	if h, _ := e.ExitHalted("A"); h {
		t.Fatal("смена дня не сняла стоп повторов выхода")
	}
	// clearOrderErrors (успешная заявка) сбрасывает счётчик: после сброса
	// 2 отказа снова не должны замораживать.
	e.clearOrderErrors("A")
	e.noteExitReject(exit, brkErr)
	e.noteExitReject(exit, brkErr)
	if h, _ := e.ExitHalted("A"); h {
		t.Fatal("clearOrderErrors не сбросил счётчик отказов выхода")
	}
}

// TestExitHaltPlaceGate — place() по замороженному тикеру даже не доходит до
// брокера: отклонённую продажу не перевыставляют (AVAN: шторм 3171 заявок).
func TestExitHaltPlaceGate(t *testing.T) {
	t.Parallel()
	fb := &fakeBroker{sellErr: fmt.Errorf("rpc error: code = Unknown desc = 30079")}
	e := newExecutionTestEngine(EngineConfig{ExitRejectHalt: 2}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)

	exit := Action{Ticker: "A", IsBuy: false, Shares: 10, Price: 100}
	// Позиция в леджере — заявка признаётся выходом (exitByLedger).
	e.applyFill("A", true, 10, 100, 0, "вход", "", nil, time.Now(), false)
	for i := 0; i < 2; i++ {
		if err := e.place(context.Background(), exit, nil); err == nil {
			t.Fatalf("попытка %d: ожидался отказ брокера", i+1)
		}
	}
	if h, _ := e.ExitHalted("A"); !h {
		t.Fatal("2 отказа подряд (порог 2) — тикер должен быть заморожен")
	}
	before := fb.sells
	if err := e.place(context.Background(), exit, nil); err == nil {
		t.Fatal("ожидалась ошибка: повторы выхода остановлены")
	}
	if fb.sells != before {
		t.Fatalf("по замороженному тикеру снова вызван брокер (sells %d → %d)", before, fb.sells)
	}
}

// TestDayLosersBreaker — N убыточных закрытий за день (МСК) → дневной circuit
// breaker: новые входы остановлены; на смене дня счётчик сбрасывается.
func TestDayLosersBreaker(t *testing.T) {
	t.Parallel()
	e := NewEngine(EngineConfig{MaxDailyLosers: 2}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	now := time.Now()

	// Две убыточные сделки: вход 10 шт @100 → выход 10 шт @90 (PnL −100).
	for i := 0; i < 2; i++ {
		e.applyFill("SBER", true, 10, 100, 0, "вход", "", nil, now, false)
		e.applyFill("SBER", false, 10, 90, 0, "стоп-лосс", "", nil, now, true)
	}
	if !e.dayLosersExceeded(now) {
		t.Fatal("2 убыточные сделки (порог 2) — circuit breaker должен сработать")
	}
	// Следующий день (МСК) — сброс.
	if e.dayLosersExceeded(now.Add(24 * time.Hour)) {
		t.Fatal("circuit breaker не сбросился на смене дня")
	}
}

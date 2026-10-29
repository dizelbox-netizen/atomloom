package main

// Файл engine_state_phantom_test.go — тест автосверки ledger с журналом при
// восстановлении состояния (24.10.2026, фантом FESH: позиция 9 шт @ 58.77 жила
// в engine_state.json недели после того, как 21.10 22:02 все 9 шт были проданы
// по стоп-лоссу; средняя 58.77 не совпадала ни с одной журнальной покупкой).

import (
	"testing"
	"time"

	"tradertip/internal/broker"
)

// TestPhantomLedgerSweep — фантом распознаётся по правилу «исполненная продажа
// полного объёма ПОЗЖЕ последней исполненной покупки (или покупок нет вовсе)».
func TestPhantomLedgerSweep(t *testing.T) {
	t.Parallel()
	day := func(d int) time.Time { return time.Date(2026, 10, d, 12, 0, 0, 0, time.FixedZone("MSK", 3*60*60)) }
	st := &engineStateJSON{
		Ledger: map[string]ledgerPosJSON{
			"FESH": {Qty: 9, Avg: 58.77}, // фантом: средняя не совпадает с покупками
			"SBER": {Qty: 10, Avg: 274.0},
			"GAZP": {Qty: 10, Avg: 130.0},
			"MTLR": {Qty: 5, Avg: 43.0}, // продажа полного объёма ПОЗЖЕ покупки → фантом
		},
	}
	entries := []broker.Entry{
		{Time: day(6), Ticker: "FESH", IsBuy: true, Shares: 10, Price: 61.7, Status: statusFilled}, // цена мимо средней 58.77
		{Time: day(21), Ticker: "FESH", IsBuy: false, Shares: 9, Price: 71.39, Status: statusFilled},
		{Time: day(20), Ticker: "SBER", IsBuy: true, Shares: 10, Price: 274, Status: statusFilled},
		{Time: day(21), Ticker: "SBER", IsBuy: false, Shares: 5, Price: 280, Status: statusFilled}, // частичная — не фантом
		{Time: day(20), Ticker: "GAZP", IsBuy: true, Shares: 10, Price: 130, Status: statusFilled},
		{Time: day(19), Ticker: "GAZP", IsBuy: false, Shares: 10, Price: 135, Status: statusFilled}, // продажа РАНЬШЕ покупки — не фантом
		{Time: day(20), Ticker: "MTLR", IsBuy: true, Shares: 10, Price: 43, Status: statusFilled},
		{Time: day(22), Ticker: "MTLR", IsBuy: false, Shares: 10, Price: 43.2, Status: statusFilled},
		{Time: day(22), Ticker: "VTBR", IsBuy: false, Shares: 100, Price: 0.02, Status: statusFilled}, // нет в ledger — игнор
	}
	got := phantomLedgerTickers(st, entries)
	if len(got) != 2 || got[0] != "FESH" || got[1] != "MTLR" {
		t.Fatalf("ожидается фантом [FESH MTLR], получили %v", got)
	}
}

// TestPhantomLedgerSweepEmpty — без продаж фантомов нет; шорты не трогаем.
func TestPhantomLedgerSweepEmpty(t *testing.T) {
	t.Parallel()
	day := func(d int) time.Time { return time.Date(2026, 10, d, 12, 0, 0, 0, time.FixedZone("MSK", 3*60*60)) }
	st := &engineStateJSON{Ledger: map[string]ledgerPosJSON{
		"SBER": {Qty: -10, Avg: 274.0}, // шорт — вне проверки
	}}
	if got := phantomLedgerTickers(st, nil); len(got) != 0 {
		t.Fatalf("без журнальных продаж фантомов нет, получили %v", got)
	}
	entries := []broker.Entry{
		{Time: day(20), Ticker: "SBER", IsBuy: true, Shares: 10, Price: 274, Status: statusFilled},
	}
	if got := phantomLedgerTickers(st, entries); len(got) != 0 {
		t.Fatalf("шорты не проверяются (закрывающая покупка неотличима от докупки), получили %v", got)
	}
}

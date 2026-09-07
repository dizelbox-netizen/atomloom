package main

import (
	"testing"

	"tradertip/internal/trades"
)

func TestAdaptiveScaleSeries(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 3, Scale: 0.5, BlockWR: 0.35, MinTrades: 3})
	if !a.Enabled() {
		t.Fatal("контур должен быть включён при Streak>0")
	}
	if got := a.scale(); got != 1 {
		t.Fatalf("до убытков масштаб = %v, ждали 1", got)
	}
	// Две убыточные подряд — ещё не порог.
	a.account(trades.Trade{Ticker: "SBER", PnL: -10})
	a.account(trades.Trade{Ticker: "GAZP", PnL: -20})
	if got := a.scale(); got != 1 {
		t.Fatalf("после 2 убытков масштаб = %v, ждали 1 (порог 3)", got)
	}
	// Третья подряд — порог достигнут → входим мельче.
	a.account(trades.Trade{Ticker: "NLMK", PnL: -5})
	if got := a.scale(); got != 0.5 {
		t.Fatalf("после 3 убытков масштаб = %v, ждали 0.5", got)
	}
	// Прибыльная сделка сбрасывает серию.
	a.account(trades.Trade{Ticker: "MTLR", PnL: 30})
	if got := a.scale(); got != 1 {
		t.Fatalf("после прибыли масштаб = %v, ждали 1 (серия сброшена)", got)
	}
}

func TestAdaptiveScaleDisabled(t *testing.T) {
	// Без порога серии масштабирование не активно (только блокировка может быть).
	a := NewAdaptive(adaptiveConfig{Streak: 0, Scale: 0.3, BlockWR: 0.1, MinTrades: 2})
	a.account(trades.Trade{Ticker: "SBER", PnL: -10})
	a.account(trades.Trade{Ticker: "GAZP", PnL: -20})
	a.account(trades.Trade{Ticker: "NLMK", PnL: -5})
	if got := a.scale(); got != 1 {
		t.Fatalf("Streak=0 → масштаб всегда 1, получили %v", got)
	}
	if !a.Enabled() {
		t.Fatal("контур должен считаться включённым при BlockWR>0")
	}
}

func TestAdaptiveBlockedTicker(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: 0.5, BlockWR: 0.35, MinTrades: 3})
	// Три убыточные сделки по GAZP → Win Rate 0, P/L<0, сделок >=3 → заблокирован.
	for i := 0; i < 3; i++ {
		a.account(trades.Trade{Ticker: "GAZP", PnL: -10})
	}
	if !a.blocked("GAZP") {
		t.Fatal("GAZP с 3 убытками и WinRate 0 должен быть заблокирован")
	}
	// Тикер без сделок — не блокируется.
	if a.blocked("SBER") {
		t.Fatal("тикер без накопленной статистики не должен блокироваться")
	}
	// Прибыльная бумага даже с малым числом сделок не блокируется.
	a.account(trades.Trade{Ticker: "NLMK", PnL: 50})
	if a.blocked("NLMK") {
		t.Fatal("прибыльный тикер не должен блокироваться")
	}
}

func TestAdaptiveBlockDisabled(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: 0.5, BlockWR: 0, MinTrades: 3})
	for i := 0; i < 3; i++ {
		a.account(trades.Trade{Ticker: "GAZP", PnL: -10})
	}
	if a.blocked("GAZP") {
		t.Fatal("BlockWR=0 → блокировка должна быть выключена")
	}
}

func TestAdaptiveStatus(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: 0.5, BlockWR: 0.35, MinTrades: 3})
	a.account(trades.Trade{Ticker: "GAZP", PnL: -10})
	a.account(trades.Trade{Ticker: "GAZP", PnL: -10})
	// Две убыточные — серия достигла порога 2.
	s := a.status()
	if s.LossStreak != 2 || s.Losses != 2 {
		t.Fatalf("неверный статус: streak=%d losses=%d", s.LossStreak, s.Losses)
	}
	if s.Scale != 0.5 {
		t.Fatalf("неверный Scale в статусе: %v", s.Scale)
	}
	if !s.Enabled {
		t.Fatal("статус должен отмечать контур как включённый")
	}
}

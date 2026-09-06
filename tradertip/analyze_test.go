package main

import (
	"testing"

	"tradertip/internal/strategy"
)

// TestFinalizeGatesEntriesOutsideHours — вне торговых часов рекомендации НЕ предлагают
// новых входов (покупку лонг и шорт-продажу): их сигнал гасится в «держать». Выходы
// (продажа имеющегося, покрытие шорта) остаются доступными.
func TestFinalizeGatesEntriesOutsideHours(t *testing.T) {
	pf := newTestPortfolio(t)
	pf.SetShort(true)

	// Рекомендация ПОКУПАТЬ без позиции.
	buy := Quote{Ticker: "A", Price: 100, Raw: strategy.Buy}
	// Рекомендация ШОРТА (продажа без позиции, шорты включены).
	short := Quote{Ticker: "B", Price: 100, Raw: strategy.Sell}
	// Имеющаяся лонг-позиция с сигналом продажи — это выход, его предлагаем всегда.
	sellHeld := Quote{Ticker: "C", Price: 100, Raw: strategy.Sell}
	// Имеющийся шорт с сигналом покупки — покрытие (выход), предлагаем всегда.
	coverHeld := Quote{Ticker: "D", Price: 100, Raw: strategy.Buy}
	pf.Buy("C", 5, 100)
	pf.Sell("D", 3, 100) // откроем шорт D

	// Вне торговых часов (marketOpen=false).
	quotes := []Quote{buy, short, sellHeld, coverHeld}
	out, _ := finalize(quotes, pf, true, false)

	by := map[string]strategy.Signal{}
	for _, q := range out {
		by[q.Ticker] = q.Signal
	}
	if by["A"] != strategy.Hold {
		t.Fatalf("покупка лонг вне торговых часов не должна предлагаться, got %s", by["A"])
	}
	if by["B"] != strategy.Hold {
		t.Fatalf("шорт-продажа вне торговых часов не должна предлагаться, got %s", by["B"])
	}
	if by["C"] != strategy.Sell {
		t.Fatalf("выход из лонга должен оставаться Sell, got %s", by["C"])
	}
	if by["D"] != strategy.Buy {
		t.Fatalf("покрытие шорта должно оставаться Buy, got %s", by["D"])
	}

	// В торговые часы (marketOpen=true) — лонг-покупка и шорт снова предлагаются.
	quotes2 := []Quote{buy, short}
	out2, _ := finalize(quotes2, pf, true, true)
	by2 := map[string]strategy.Signal{}
	for _, q := range out2 {
		by2[q.Ticker] = q.Signal
	}
	if by2["A"] != strategy.Buy {
		t.Fatalf("в торговые часы покупка лонг должна предлагаться, got %s", by2["A"])
	}
	if by2["B"] != strategy.Sell {
		t.Fatalf("в торговые часы шорт должен предлагаться, got %s", by2["B"])
	}
}

// TestFinalizeNoShortWhenDisabledOutsideHours — шорт без включённого переключателя
// не превращается в рекомендацию ни в торговые, ни вне торговых часов.
func TestFinalizeNoShortWhenDisabled(t *testing.T) {
	pf := newTestPortfolio(t)
	q := Quote{Ticker: "A", Price: 100, Raw: strategy.Sell}
	out, _ := finalize([]Quote{q}, pf, false, true)
	if out[0].Signal != strategy.Hold {
		t.Fatalf("без шортов рекомендация шорта не предлагается, got %s", out[0].Signal)
	}
}

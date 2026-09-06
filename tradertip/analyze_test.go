package main

import (
	"testing"
	"time"

	"tradertip/internal/moex"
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
	out, _ := finalize(quotes, pf, true, false, false)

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
	out2, _ := finalize(quotes2, pf, true, true, false)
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
	out, _ := finalize([]Quote{q}, pf, false, true, false)
	if out[0].Signal != strategy.Hold {
		t.Fatalf("без шортов рекомендация шорта не предлагается, got %s", out[0].Signal)
	}
}

// RVOL (Scanz/TrendSpider): относительный объём = сумма объёма последних 5 свечей
// к предыдущим 5. При удвоенном объёме RVOL ≈ 2.
func TestQuoteRVOL(t *testing.T) {
	cs := make([]moex.Candle, 15)
	for i := range cs {
		cs[i].Close = 100
		cs[i].High, cs[i].Low = 101, 99
		cs[i].Begin = time.Now().Add(-time.Duration(15-i) * time.Hour)
		cs[i].Volume = 100
	}
	// последние 5 свечей — удвоенный объём.
	for i := 10; i < 15; i++ {
		cs[i].Volume = 200
	}
	q := baseQuote(strategy.NewComposite(), Stock{Ticker: "X"}, cs, 0, 0, 0, 0, nil)
	if q.RVOL < 1.9 || q.RVOL > 2.1 {
		t.Fatalf("ожидали RVOL≈2 (объём последних 5 вдвое выше), got %.3f", q.RVOL)
	}
}

// Инверсия по волатильности (Composer): при равной силе сигнала низковолатильной
// бумаге достаётся больший бюджет, чем высоковолатильной. Без инверсии — поровну.
func TestAllocateInverseVolLowVolGetsMore(t *testing.T) {
	low := Quote{Ticker: "LOW", Signal: strategy.Buy, Score: 0.5, Volatility: 0.1}
	high := Quote{Ticker: "HIG", Signal: strategy.Buy, Score: 0.5, Volatility: 1.0}

	// С инверсией — низкая волатильность получает больше.
	inv := allocateBuys([]Quote{low, high}, 100_000, 2000, true)
	if !(inv[0].BuyBudget > inv[1].BuyBudget) {
		t.Fatalf("инверсия должна дать большую долю низковолатильной бумаге: LOW=%.0f, HIG=%.0f", inv[0].BuyBudget, inv[1].BuyBudget)
	}
	// Без инверсии — поровну (равные баллы).
	flat := allocateBuys([]Quote{low, high}, 100_000, 2000, false)
	if flat[0].BuyBudget != flat[1].BuyBudget {
		t.Fatalf("без инверсии бюджеты должны быть равны: LOW=%.0f, HIG=%.0f", flat[0].BuyBudget, flat[1].BuyBudget)
	}
}

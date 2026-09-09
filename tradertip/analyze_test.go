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
	q := baseQuote(strategy.NewComposite(), Stock{Ticker: "X"}, cs, 0, 0, 0, 0, nil, 0)
	if q.RVOL < 1.9 || q.RVOL > 2.1 {
		t.Fatalf("ожидали RVOL≈2 (объём последних 5 вдвое выше), got %.3f", q.RVOL)
	}
}

// Страж «падающего ножа»: baseQuote считает краткосрочный имнульс DropPct за последние
// 10 свечей — отрицательный при падающем ряде, положительный при растущем.
func TestBaseQuoteDropPct(t *testing.T) {
	down := make([]moex.Candle, 15)
	for i := range down {
		down[i].Close = 110 - float64(i) // падающий ряд: последняя (96) ниже цены 10 свечей назад (106)
		down[i].High, down[i].Low = down[i].Close+1, down[i].Close-1
		down[i].Begin = time.Now().Add(-time.Duration(15-i) * time.Hour)
		down[i].Volume = 100
	}
	qd := baseQuote(strategy.NewComposite(), Stock{Ticker: "X"}, down, 0, 0, 0, 0, nil, 0)
	if qd.DropPct >= 0 {
		t.Fatalf("ожидали отрицательный имнульс на падающем ряде, got %.2f", qd.DropPct)
	}

	up := make([]moex.Candle, 15)
	for i := range up {
		up[i].Close = 100 + float64(i) // растущий ряд
		up[i].High, up[i].Low = up[i].Close+1, up[i].Close-1
		up[i].Begin = time.Now().Add(-time.Duration(15-i) * time.Hour)
		up[i].Volume = 100
	}
	qu := baseQuote(strategy.NewComposite(), Stock{Ticker: "X"}, up, 0, 0, 0, 0, nil, 0)
	if qu.DropPct <= 0 {
		t.Fatalf("ожидали положительный имнульс на растущем ряде, got %.2f", qu.DropPct)
	}
}

// Регрессия: вырожденное окно трендового/старшего таймфрейма (N=1) не должно
// блокировать входы. При N=1 SMA(1) = сама последняя цена, поэтому «цена выше
// SMA(1)» всегда ложна и отключила бы ВСЕ покупки/шорты, хотя рекомендации на
// дашборде продолжали бы показываться (движок и веб расходятся). Окно <2 = фильтр
// выключен (вход разрешён).
func TestTrendHTFFilterWindowOneDoesNotBlock(t *testing.T) {
	cs := make([]moex.Candle, 15)
	for i := range cs {
		cs[i].Close = 90 + float64(i) // восходящий ряд: последняя выше SMA
		cs[i].High, cs[i].Low = cs[i].Close+1, cs[i].Close-1
		cs[i].Begin = time.Now().Add(-time.Duration(15-i) * time.Hour)
		cs[i].Volume = 100
	}
	daily := make([]moex.Candle, 15)
	for i := range daily {
		daily[i].Close = 90 + float64(i)
		daily[i].Begin = time.Now().Add(-time.Duration(15-i) * 24 * time.Hour)
	}
	htfCloses := make([]float64, len(daily))
	for i, d := range daily {
		htfCloses[i] = d.Close
	}
	// Окно 1 (вырожденное) — как у сломанного дефолта v18: фильтр должен быть выключен
	// (вход разрешён), иначе при N=1 пропадали бы ВСЕ покупки/шорты.
	q1 := baseQuote(strategy.NewComposite(), Stock{Ticker: "X"}, cs, 0, 0, 1, 1, htfCloses, 0)
	if !q1.TrendOK || !q1.HTFOK {
		t.Fatalf("окно фильтра N=1 вырождено и должно быть выключено (вход разрешён), got TrendOK=%v HTFOK=%v", q1.TrendOK, q1.HTFOK)
	}
	// Нормальное окно 5: восходящий тренд — цена выше SMA(5), фильтр пропускает.
	q5 := baseQuote(strategy.NewComposite(), Stock{Ticker: "X"}, cs, 0, 0, 5, 5, htfCloses, 0)
	if !q5.TrendOK || !q5.HTFOK {
		t.Fatalf("при цене выше SMA(5) вход должен быть разрешён, got TrendOK=%v HTFOK=%v", q5.TrendOK, q5.HTFOK)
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

// Стоп по ATR с гарантированной шириной (пол): при спокойном ряде (малый ATR)
// стоп не должен сжиматься ниже пола minStopPct — иначе whipsaw (~0.2%) сливает
// позицию шумом. Без пола (minStopPct=0) стоп может быть сколь угодно узким.
func TestBaseQuoteATRStopFloor(t *testing.T) {
	mk := func(close float64, rng float64) []moex.Candle {
		cs := make([]moex.Candle, 20)
		for i := range cs {
			cs[i].Close = close
			cs[i].High, cs[i].Low = close+rng, close-rng
			cs[i].Begin = time.Now().Add(-time.Duration(20-i) * time.Hour)
			cs[i].Volume = 100
		}
		return cs
	}

	// Спокойный ряд: разброс свечей мал, ATR≈rng ≈ 0.2 → 2·ATR/last ≈ 0.4%.
	// С полом 4% стоп-дистанция должна быть НЕ ниже 4%.
	cs := mk(100, 0.2)
	q := baseQuote(strategy.NewComposite(), Stock{Ticker: "X"}, cs, 0, 0, 0, 0, nil, 0.04)
	dist := (100 - q.StopLoss) / 100
	if dist < 0.04-1e-6 {
		t.Fatalf("стоп-дистанция ниже пола 4%%: got %.4f (StopLoss=%.2f)", dist, q.StopLoss)
	}
	// Тейк должен быть шире стопа (1.5× с нижней границей 2%).
	takeDist := (q.TakeProfit - 100) / 100
	if takeDist < dist {
		t.Fatalf("тейк-дистанция должна быть >= стоп-дистанции: take=%.4f stop=%.4f", takeDist, dist)
	}

	// Без пола (minStopPct=0) узкий стоп разрешён.
	q0 := baseQuote(strategy.NewComposite(), Stock{Ticker: "X"}, cs, 0, 0, 0, 0, nil, 0)
	dist0 := (100 - q0.StopLoss) / 100
	if dist0 >= dist {
		t.Fatalf("без пола стоп должен быть уже, чем с полом: dist0=%.4f dist=%.4f", dist0, dist)
	}
}

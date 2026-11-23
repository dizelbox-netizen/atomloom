package main

import (
	"testing"
	"time"

	"tradertip/internal/intraday"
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
	out, _ := finalize(quotes, pf, true, false, false, 1, 0.05)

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
	out2, _ := finalize(quotes2, pf, true, true, false, 1, 0.05)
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
	out, _ := finalize([]Quote{q}, pf, false, true, false, 1, 0.05)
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
	q := baseQuote(strategy.NewComposite(), Stock{Ticker: "X"}, cs, 0, 0, 0, 0, nil, 0, nil, 0, strategy.MTFCandles{})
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
	qd := baseQuote(strategy.NewComposite(), Stock{Ticker: "X"}, down, 0, 0, 0, 0, nil, 0, nil, 0, strategy.MTFCandles{})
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
	qu := baseQuote(strategy.NewComposite(), Stock{Ticker: "X"}, up, 0, 0, 0, 0, nil, 0, nil, 0, strategy.MTFCandles{})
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
	q1 := baseQuote(strategy.NewComposite(), Stock{Ticker: "X"}, cs, 0, 0, 1, 1, htfCloses, 0, nil, 0, strategy.MTFCandles{})
	if !q1.TrendOK || !q1.HTFOK {
		t.Fatalf("окно фильтра N=1 вырождено и должно быть выключено (вход разрешён), got TrendOK=%v HTFOK=%v", q1.TrendOK, q1.HTFOK)
	}
	// Нормальное окно 5: восходящий тренд — цена выше SMA(5), фильтр пропускает.
	q5 := baseQuote(strategy.NewComposite(), Stock{Ticker: "X"}, cs, 0, 0, 5, 5, htfCloses, 0, nil, 0, strategy.MTFCandles{})
	if !q5.TrendOK || !q5.HTFOK {
		t.Fatalf("при цене выше SMA(5) вход должен быть разрешён, got TrendOK=%v HTFOK=%v", q5.TrendOK, q5.HTFOK)
	}
}

// Инверсия по волатильности (Composer): при равной силе сигнала низковолатильной
// бумаге достаётся больший бюджет, чем высоковолатильной. Без инверсии — поровну.
func TestAllocateInverseVolLowVolGetsMore(t *testing.T) {
	low := Quote{Ticker: "LOW", Signal: strategy.Buy, Score: 0.5, Volatility: 0.1}
	high := Quote{Ticker: "HIG", Signal: strategy.Buy, Score: 0.5, Volatility: 10.0}

	// С инверсией — низкая волатильность получает больше.
	inv := allocateBuys([]Quote{low, high}, 100_000, 2000, true, 0.05)
	if !(inv[0].BuyBudget > inv[1].BuyBudget) {
		t.Fatalf("инверсия должна дать большую долю низковолатильной бумаге: LOW=%.0f, HIG=%.0f", inv[0].BuyBudget, inv[1].BuyBudget)
	}
	// Без инверсии — поровну (равные баллы).
	flat := allocateBuys([]Quote{low, high}, 100_000, 2000, false, 0.05)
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
	q := baseQuote(strategy.NewComposite(), Stock{Ticker: "X"}, cs, 0, 0, 0, 0, nil, 0, nil, 0.04, strategy.MTFCandles{})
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
	q0 := baseQuote(strategy.NewComposite(), Stock{Ticker: "X"}, cs, 0, 0, 0, 0, nil, 0, nil, 0, strategy.MTFCandles{})
	dist0 := (100 - q0.StopLoss) / 100
	if dist0 >= dist {
		t.Fatalf("без пола стоп должен быть уже, чем с полом: dist0=%.4f dist=%.4f", dist0, dist)
	}
}

// Защитный тейк при покупке по стратегии «канал» (боковик) формируется из границ
// канала: цель — у ВЕРХНЕЙ границы (максимум торгов в канале), стоп — у НИЖНЕЙ
// (минимум), а не из общего 1.5×волатильности.
func TestBaseQuoteChannelTakeProfit(t *testing.T) {
	set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{"канал": true}})
	var cs []moex.Candle
	for i := 0; i < 24; i++ {
		c := 100.0
		if i%2 == 0 {
			c = 100.5
		} else {
			c = 99.5
		}
		cs = append(cs, moex.Candle{High: c + 0.5, Low: c - 0.5, Close: c, Volume: 1_000_000,
			Begin: time.Date(2026, 1, 1, 10, i, 0, 0, time.UTC)})
	}
	// Бар-нырок к нижней границе и бычье закрытие внутри канала → покупка по «каналу».
	cs = append(cs, moex.Candle{High: 99.5, Low: 98.9, Close: 99.3, Volume: 1_000_000,
		Begin: time.Date(2026, 1, 1, 10, 24, 0, 0, time.UTC)})
	// Канал ~[99.0, 101.0]: 20 баров до последнего дают lo=99, hi=101.
	q := baseQuote(set, Stock{Ticker: "X", Name: "X"}, cs, 0, 0, 0, 0, nil, 0, nil, 0.02, strategy.MTFCandles{})
	if q.Raw != strategy.Buy || q.Strategy != "канал" {
		t.Fatalf("ожидали покупку по «каналу», got Raw=%s Strategy=%q", q.Raw, q.Strategy)
	}
	if q.TakeProfit < q.Price {
		t.Fatalf("тейк канала должен быть выше входа: TP=%.2f price=%.2f", q.TakeProfit, q.Price)
	}
	// Тейк ≈ верхняя граница канала (~101), а не ~1.5×волатильность от входа.
	if d := (q.TakeProfit - q.Price) / q.Price; d < 0.01 {
		t.Fatalf("тейк канала должен быть заметно выше входа (≈верхняя граница ~101): got %.2f (%.2f%%)", q.TakeProfit, d*100)
	}
	// Стоп — у нижней границы канала, ниже входа (не выше рынка).
	if q.StopLoss >= q.Price {
		t.Fatalf("стоп канала должен быть ниже входа: SL=%.2f price=%.2f", q.StopLoss, q.Price)
	}
	if q.StopLoss <= 0 {
		t.Fatalf("стоп должен быть положительным, got %.2f", q.StopLoss)
	}
}

// «Пробой-ретест» считается только в первые 30 минут торговой сессии МСК (10:00–10:30):
// вне окна breakoutWindow ложен.
func TestBreakoutWindow(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	cases := []struct {
		hh, mm int
		want   bool
	}{
		{9, 59, false},  // до открытия
		{10, 0, true},   // ровно открытие
		{10, 15, true},  // середина окна
		{10, 29, true},  // последний момент окна
		{10, 30, false}, // ровно конец окна (полуинтервал)
		{11, 0, false},  // после окна
		{14, 0, false},  // середина дня
	}
	for _, c := range cases {
		now := time.Date(2026, 9, 11, c.hh, c.mm, 0, 0, msk)
		if got := breakoutWindow(now); got != c.want {
			t.Fatalf("breakoutWindow(%02d:%02d МСК) = %v, ожидали %v", c.hh, c.mm, got, c.want)
		}
	}
}

// TestBaseQuoteShortChannelStopFloor проверяет инверсию пола стопа для шорта:
// стратегический stop выше цены, но слишком близко; он должен подниматься до пола.
func TestBaseQuoteShortChannelStopFloor(t *testing.T) {
	set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{"канал": true}})
	var cs []moex.Candle
	for i := 0; i < 24; i++ {
		c := 100.0
		if i%2 == 0 {
			c = 100.5
		} else {
			c = 99.5
		}
		cs = append(cs, moex.Candle{High: c + 0.5, Low: c - 0.5, Close: c, Volume: 1_000_000,
			Begin: time.Date(2026, 1, 1, 10, i, 0, 0, time.UTC)})
	}
	// Бар на верхней границе и медвежье закрытие — сигнал шорта по «каналу».
	cs = append(cs, moex.Candle{High: 101.1, Low: 100.5, Close: 100.7, Volume: 1_000_000,
		Begin: time.Date(2026, 1, 1, 10, 24, 0, 0, time.UTC)})

	q := baseQuote(set, Stock{Ticker: "X"}, cs, 0, 0, 0, 0, nil, 0, nil, 0.02, strategy.MTFCandles{})
	if q.Raw != strategy.Sell || q.Strategy != "канал" {
		t.Fatalf("ожидали продажу по «каналу», got Raw=%s Strategy=%q", q.Raw, q.Strategy)
	}
	if q.ShortStop < q.Price*(1+0.02)-0.01 {
		t.Fatalf("стоп шорта должен быть поднят до пола 2%%: stop=%.2f price=%.2f", q.ShortStop, q.Price)
	}
	if q.ShortCover >= q.Price {
		t.Fatalf("цель шорта должна быть ниже входа: cover=%.2f price=%.2f", q.ShortCover, q.Price)
	}
}

// TestFinalizeShortUsesMarginNotLiability защищает расчет свободного капитала
// paper-портфеля: Deposit — equity, proceeds шорта в него не добавляются, поэтому
// вычитать полную стоимость шорта второй раз нельзя.
func TestFinalizeShortUsesMarginNotLiability(t *testing.T) {
	pf := newTestPortfolio(t)
	pf.SetShort(true)
	if err := pf.Sell("SBER", 10, 100); err != nil {
		t.Fatal(err)
	}
	q := Quote{Ticker: "SBER", Price: 100, Raw: strategy.Sell}
	out, free := finalize([]Quote{q}, pf, true, true, false, 1, 0.05)
	if len(out) != 1 || out[0].Signal != strategy.Sell {
		t.Fatalf("ожидали активный шорт: %+v", out)
	}
	if free != 99_000 {
		t.Fatalf("free capital = %.2f, want 99000 (1k занято маржей)", free)
	}
}

// TestSessionVwap — сессионный VWAP (сумма типичной цены × объём / суммарный объём)
// и отклонение последней цены от него. Проверяем численный расчёт, обработку нулевого
// объёма и неизменность при отсутствии данных.
func TestSessionVwap(t *testing.T) {
	at := time.Date(2026, 11, 6, 10, 0, 0, 0, mskZone)
	cs := []moex.Candle{
		{Begin: at, Open: 98, High: 100, Low: 96, Close: 98, Volume: 100},
		{Begin: at.Add(5 * time.Minute), Open: 99, High: 101, Low: 97, Close: 99, Volume: 200},
		{Begin: at.Add(10 * time.Minute), Open: 102, High: 103, Low: 99, Close: 102, Volume: 300},
	}
	// типичные: (100+96+98)/3=98; (101+97+99)/3=99; (103+99+102)/3=101.33̄
	// VWAP = (98*100 + 99*200 + 101.33̄*300)/(100+200+300)
	//      = (9800 + 19800 + 30400)/(600) = 60000/600 = 100
	quote := func(cs []moex.Candle) Quote {
		return baseQuote(nil, Stock{Ticker: "FIXTURE"}, cs, 0, 0, 0, 0, nil, 0, nil, 0, strategy.MTFCandles{}, intraday.VWAPContext{IntervalMinutes: 5, AsOf: at.Add(15 * time.Minute)})
	}
	q := quote(cs)
	vw, pct := q.Vwap, q.VwapPct
	if vw < 99.9 || vw > 100.1 {
		t.Fatalf("sessionVwap() = %.4f, ожидали ≈100", vw)
	}
	if pct < 1.9 || pct > 2.1 {
		t.Fatalf("pct = %.2f, ожидали ≈2.0 (цена 102 vs VWAP 100)", pct)
	}

	// Нулевой объём во всех свечах — VWAP недоступен (0,0).
	q0 := quote([]moex.Candle{{Begin: at, Open: 1, High: 1, Low: 1, Close: 1, Volume: 0}})
	vw0, pct0 := q0.Vwap, q0.VwapPct
	if vw0 != 0 || pct0 != 0 {
		t.Fatalf("при нулевом объёме ожидали (0,0), получили (%v,%v)", vw0, pct0)
	}

	// Часть свечей с нулевым объёмом — они не портят расчёт (пропускаются).
	cs2 := []moex.Candle{
		{Begin: at, Open: 9, High: 10, Low: 8, Close: 9, Volume: 0}, // известный нулевой объём
		{Begin: at.Add(5 * time.Minute), Open: 11, High: 12, Low: 10, Close: 11, Volume: 10},
	}
	vw2 := quote(cs2).Vwap
	if vw2 < 10.9 || vw2 > 11.1 {
		t.Fatalf("sessionVwap() c нулевым объёмом = %.4f, ожидали 11", vw2)
	}
}

// TestBaseQuoteH1Trend — «чёткий» часовой тренд (MTF-H1): цена относительно EMA(N)
// И наклон EMA. Одного условия мало: на боковике цена пилит вокруг EMA, и фильтр
// без наклона срабатывал бы на каждом колебании.
func TestBaseQuoteH1Trend(t *testing.T) {
	// Рабочий ряд: 50 плоских свечей (иначе baseQuote выходит раньше по «недостатку данных»).
	cs := make([]moex.Candle, 50)
	for i := range cs {
		cs[i].Close, cs[i].High, cs[i].Low, cs[i].Volume = 100, 101, 99, 100
		cs[i].Begin = time.Now().Add(-time.Duration(50-i) * time.Hour)
	}
	// Восходящий: цена растёт, EMA отстаёт снизу и растёт → «восходящий».
	up := make([]float64, 250)
	for i := range up {
		up[i] = 100 + float64(i)*0.1
	}
	qu := baseQuote(strategy.NewComposite(), Stock{Ticker: "X"}, cs, 0, 0, 0, 0, nil, 200, up, 0, strategy.MTFCandles{})
	if !qu.H1OK || qu.H1Down || qu.H1Trend != "восходящий" {
		t.Fatalf("растущий часовой ряд должен давать H1OK, got %+v (trend=%q)", qu, qu.H1Trend)
	}
	// Нисходящий: цена падает, EMA выше цены и снижается — «нисходящий».
	down := make([]float64, 250)
	for i := range down {
		down[i] = 130 - float64(i)*0.1
	}
	qd := baseQuote(strategy.NewComposite(), Stock{Ticker: "X"}, cs, 0, 0, 0, 0, nil, 200, down, 0, strategy.MTFCandles{})
	if !qd.H1Down || qd.H1OK || qd.H1Trend != "нисходящий" {
		t.Fatalf("падающий часовой ряд должен давать H1Down, got %+v (trend=%q)", qd, qd.H1Trend)
	}
	// Плоский ряд: цена на EMA, наклона нет — нейтрально (фильтр не активен).
	flat := make([]float64, 250)
	for i := range flat {
		flat[i] = 100
	}
	qf := baseQuote(strategy.NewComposite(), Stock{Ticker: "X"}, cs, 0, 0, 0, 0, nil, 200, flat, 0, strategy.MTFCandles{})
	if qf.H1OK || qf.H1Down || qf.H1Trend != "нейтральный" {
		t.Fatalf("плоский ряд должен быть нейтральным, got %+v (trend=%q)", qf, qf.H1Trend)
	}
	// Недостаток данных — фильтр не активен (оба флага false).
	qn := baseQuote(strategy.NewComposite(), Stock{Ticker: "X"}, cs, 0, 0, 0, 0, nil, 200, up[:50], 0, strategy.MTFCandles{})
	if qn.H1OK || qn.H1Down {
		t.Fatalf("при недостатке часовых данных фильтр должен быть неактивен, got %+v", qn)
	}
}

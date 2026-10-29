// Файл engine_proactlive.go — живая интеграция проактивного контура «план
// сессии» (B1/B2, internal/proactive) в торговый цикл (14.10.2026):
//   - proactiveCycle — кормление контролёра завершёнными барами, смена дня
//     (RollDay с результатом вчерашнего дня), приоритеты бумаг, риск-бюджет;
//   - proactiveMC — B5 Монте-Карло для кандидата входа (зеркало корзинного
//     mcGate): P(стоп раньше тейка) выше порога — заявка не ставится, иначе
//     множитель размера (MCScale) с полом 0.5.
//
// Контур по-прежнему НЕ генерирует сигналов: решает только decide().
package main

import (
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/proactive"
	"tradertip/internal/risk"
)

// proactiveCycle — кормление контролёра «план сессии» в начале каждого цикла.
// aggs (агрегаты предыдущих торговых дней) строятся из локальной истории 5-м
// баров и кэшируются до смены дня. prevDayPnL — реализованный P/L прошлого
// торгового дня (накоплен applyFill; после рестарта движка — 0, честная
// деградация: «суженный режим» просто не активируется). equity — капитал
// цикла (свободные + позиции) для дневного лимита убытка.
func (e *Engine) proactiveCycle(quotes []Quote, candlesBy map[string][]moex.Candle, interval int, equity float64, now time.Time) {
	pl := e.cfg.Proactive
	if pl == nil {
		return
	}
	step := interval
	if step <= 0 {
		step = 5
	}
	day := now.In(risk.MSK).Format("2006-01-02")
	e.mu.Lock()
	if e.proactFed == nil {
		e.proactFed = map[string]time.Time{}
	}
	prevDayPnL := e.proactDayPnL
	newDay := e.proactDay != day
	if newDay {
		e.proactDay, e.proactDayPnL = day, 0
	}
	e.mu.Unlock()
	if newDay {
		// Стык дня: результат вчерашнего дня — в суженный режим; приоритеты
		// бумаг (B1) — по обороту дня × стабильность; бюджет обновляется ниже.
		pl.RollDay(prevDayPnL)
		prio := map[string]float64{}
		for _, q := range quotes {
			if q.DayTurnover > 0 {
				prio[q.Ticker] = q.DayTurnover
			}
		}
		pl.SetPriorities(prio)
	}
	lossFrac := 0.0
	if e.rk != nil {
		lossFrac = e.rk.Config().MaxDailyLoss
	}
	if equity <= 0 {
		equity = e.deposit
	}
	pl.SetBudget(lossFrac, equity)
	// Агрегаты предыдущих торговых дней (поручение 26.10.2026 — устранение
	// «бумага вне плана дня» на всех не-пилотных входах): строятся из УЖЕ
	// загруженной истории 5-м баров (candlesBy содержит ≥2 календарных дней —
	// historyFrom даёт запас на выходные) один раз в день; без них контролёр
	// фиксирует план «вне плана» и режет все не-пилотные входы (Feed получал
	// aggs=nil, инцидент 26.10: 19 047 отказов за сессию).
	if e.proactAggsDay != day {
		aggs := make(map[string]map[string]proactive.DayAgg, len(quotes))
		for _, q := range quotes {
			if cs := candlesBy[q.Ticker]; len(cs) > 0 {
				aggs[q.Ticker] = proactive.DayAggs(cs)
			}
		}
		e.proactAggs, e.proactAggsDay = aggs, day
	}
	// Кормим ЗАВЕРШЁННЫЕ бары (Begin + шаг ≤ now); дедупликация по времени бара —
	// циклы идут чаще бара ТФ. После рестарта хвост дня докармливается заново.
	stepD := time.Duration(step) * time.Minute
	for _, q := range quotes {
		cs := candlesBy[q.Ticker]
		if len(cs) == 0 || q.Price <= 0 {
			continue
		}
		for _, c := range cs {
			if c.Begin.Add(stepD).After(now) {
				continue
			}
			if fed, ok := e.proactFed[q.Ticker]; ok && !c.Begin.After(fed) {
				continue
			}
			pl.Feed(q.Ticker, day, c.Begin.Add(stepD), c.Close, float64(c.Volume), e.proactAggs[q.Ticker])
			e.proactFed[q.Ticker] = c.Begin
		}
	}
}

// proactiveMC — MC-гейт кандидата входа живого движка (зеркало корзины):
// bootstrap приращений 5-м свечей → P(стоп раньше тейка). true — заявка НЕ
// ставится (P выше порога); иначе множитель размера (MCScale, пол 0.5).
// Третий возврат — P(стоп) для телеметрии NoteMC (и на отклонённых, и на
// прошедших). База — ветка контура (StopATR/TakeATR×ATR); без ветки — стоп
// позиции и 2R.
func proactiveMC(cfg *proactive.Cfg, candles []moex.Candle, price float64, br *proactive.Branch, stopDist float64, long bool, seed uint64) (bool, float64, float64) {
	if cfg == nil || cfg.MCSim <= 0 || price <= 0 {
		return false, 1, 0
	}
	takeDist := 0.0
	if br != nil {
		sf, tf := br.StopTakeFrac(price)
		if sf > 0 {
			stopDist = sf
		}
		takeDist = tf
	}
	if takeDist <= 0 {
		takeDist = 2 * stopDist
	}
	if stopDist <= 0 || takeDist <= 0 {
		return false, 1, 0
	}
	prices := make([]float64, 0, len(candles))
	for _, c := range candles {
		prices = append(prices, c.Close)
	}
	if len(prices) > 500 {
		prices = prices[len(prices)-500:]
	}
	incr := make([]float64, 0, len(prices))
	for i := 1; i < len(prices); i++ {
		if prices[i-1] > 0 {
			incr = append(incr, prices[i]/prices[i-1])
		}
	}
	if len(incr) < 50 {
		return false, 1, 0 // короткая история — гейт молчит (зеркало TestMCLittleData)
	}
	res := proactive.RunMC(incr, cfg.MCSim, 78, stopDist, takeDist, long, seed)
	if res.PStop > cfg.MCMaxPStop {
		return true, res.PStop, res.PStop
	}
	if !cfg.MCScale {
		return false, 1, res.PStop
	}
	scale := (1 - res.PStop) / 0.5
	if scale > 1 {
		scale = 1
	}
	if scale < 0.5 {
		scale = 0.5
	}
	return false, scale, res.PStop
}

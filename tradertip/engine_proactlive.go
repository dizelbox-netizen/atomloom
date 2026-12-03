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
	"sort"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/proactive"
	"tradertip/internal/risk"
)

// proactiveCycle — кормление контролёра «план сессии» в начале каждого цикла.
// Для бумаг, которые ещё ждут план, проверяется история из текущего цикла.
// Дневная база уже обновлена контуром риска.
func (e *Engine) proactiveCycle(quotes []Quote, candlesBy map[string][]moex.Candle, interval int, now time.Time) {
	pl := e.cfg.Proactive
	if pl == nil {
		return
	}
	day := now.In(risk.MSK).Format(time.DateOnly)
	e.mu.Lock()
	if e.proactFed == nil {
		e.proactFed = map[string]time.Time{}
	}
	newDay := e.proactDay != day
	if newDay {
		e.proactDay = day
	}
	e.mu.Unlock()
	feedProactivePlans(pl, e.proactFed, newDay, quotes, candlesBy, interval, now)
}

func feedProactivePlans(pl *proactive.Controller, fedBars map[string]time.Time, newDay bool, quotes []Quote, candlesBy map[string][]moex.Candle, interval int, now time.Time) {
	if interval <= 0 {
		interval = 5
	}
	local := now.In(risk.MSK)
	day := local.Format(time.DateOnly)
	dayStart := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, risk.MSK)
	pl.BeginSession(day)
	if newDay {
		// Стык дня: результат вчерашнего дня — в суженный режим; приоритеты
		// бумаг (B1) — по обороту дня × стабильность.
		prio := map[string]float64{}
		for _, q := range quotes {
			if q.DayTurnover > 0 {
				prio[q.Ticker] = q.DayTurnover
			}
		}
		pl.SetPriorities(prio)
	}
	// Кормим ЗАВЕРШЁННЫЕ бары (Begin + шаг ≤ now); дедупликация по времени бара —
	// циклы идут чаще бара ТФ. После рестарта хвост дня докармливается заново.
	stepD := time.Duration(interval) * time.Minute
	for _, q := range quotes {
		cs := candlesBy[q.Ticker]
		if len(cs) == 0 || q.Price <= 0 {
			continue
		}
		start := sort.Search(len(cs), func(i int) bool { return !cs[i].Begin.Before(dayStart) })
		end := sort.Search(len(cs), func(i int) bool { return cs[i].Begin.Add(stepD).After(now) })
		if start >= end {
			continue
		}
		needsPlan := pl.NeedsPlan(q.Ticker, day)
		var aggs map[string]proactive.DayAgg
		if needsPlan && start > 0 {
			aggs = proactive.DayAggs(cs[:start])
		}
		for _, c := range cs[start:end] {
			if fed := fedBars[q.Ticker]; c.Begin.Before(fed) || c.Begin.Equal(fed) && !needsPlan {
				continue
			}
			pl.Feed(q.Ticker, day, c.Begin.Add(stepD), c.Close, float64(c.Volume), aggs)
			fedBars[q.Ticker] = c.Begin
		}
	}
}

// proactiveMC requires an explicit observation for an enabled gate. Absence is
// unknown, never permission to trade. The report function is also used by Cycle.
func proactiveMC(cfg *proactive.Cfg, candles []moex.Candle, price float64, br *proactive.Branch, stopDist float64, long bool, seed uint64, obs ...proactive.MCObservation) (bool, float64, float64) {
	r := proactiveMCReport(cfg, candles, price, br, stopDist, long, seed, obs...)
	return r.Status == "NO_TRADE", r.Scale, r.PStop
}

func proactiveMCReport(cfg *proactive.Cfg, candles []moex.Candle, price float64, br *proactive.Branch, stopDist float64, long bool, seed uint64, obs ...proactive.MCObservation) proactive.MCGate {
	if cfg == nil || cfg.MCSim == 0 {
		return proactive.MCGate{Status: "DISABLED", Scale: 1}
	}
	if len(obs) != 1 {
		return proactive.MCGate{Status: "NO_TRADE", Reason: "mc_observation_missing"}
	}
	input := proactive.PrepareMC(candles, obs[0])
	stopDist, takeDist := proactive.MCBarrierFractions(price, br, stopDist)
	return proactive.EvaluateMC(*cfg, input, price, stopDist, takeDist, long, seed)
}

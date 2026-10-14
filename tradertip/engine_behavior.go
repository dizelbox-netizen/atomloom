package main

// engine_behavior.go — поведенческий слой в движке (15.10.2026): раз в торговый
// день из внутридневных свечей собирается дневной контекст каждой бумаги
// (гэп открытия, серия дневных закрытий, просадка от 20-дневного максимума) и
// против её 10-летнего паспорта поведения (internal/behavior) берётся Prior —
// ужесточение min-score и/или вето направления. Всё только ужесточение; бумага
// без измеренных правил даёт нейтральный Prior (молчание).

import (
	"log"
	"time"

	"tradertip/internal/behavior"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
)

// behaviorUpdate — пересчёт prior'ов поведения на смене дня МСК (единожды).
// Дневной контекст строится из ЗАГРУЖЕННЫХ движком свечей (candlesBy): если
// дней мало (глубокая --history), серия/просадка считаются по доступной
// глубине, при <2 полных днях prior не строится (честная деградация).
func (e *Engine) behaviorUpdate(candlesBy map[string][]moex.Candle, now time.Time) {
	if len(e.cfg.Behavior) == 0 {
		return
	}
	day := now.In(risk.MSK).Format("2006-01-02")
	if e.behDay == day {
		return
	}
	e.behDay = day
	for tk, sb := range e.cfg.Behavior {
		ctx, ok := behaviorDayCtx(candlesBy[tk], now)
		if !ok {
			continue
		}
		if p := sb.Prior(ctx); p.MinScoreAdd > 0 || p.VetoLong || p.VetoShort {
			e.behPriors[tk] = p
			if p.Why != "" {
				log.Printf("[behavior] %s: %s (min-score +%0.2f, вето лонг %v / шорт %v)",
					tk, p.Why, p.MinScoreAdd, p.VetoLong, p.VetoShort)
			}
		}
	}
}

// behaviorDayCtx — дневной контекст по внутридневным (или дневным) свечам.
func behaviorDayCtx(cs []moex.Candle, now time.Time) (behavior.DayCtx, bool) {
	if len(cs) == 0 {
		return behavior.DayCtx{}, false
	}
	// Группировка по торговым дням МСК: первый open, последний close.
	type da struct {
		open, close float64
	}
	days := map[string]*da{}
	var order []string
	for _, c := range cs {
		if c.Volume == 0 || c.Open <= 0 || c.Close <= 0 {
			continue
		}
		d := c.Begin.In(risk.MSK).Format("2006-01-02")
		agg := days[d]
		if agg == nil {
			agg = &da{open: c.Open, close: c.Close}
			days[d] = agg
			order = append(order, d)
		} else {
			agg.close = c.Close
		}
	}
	if len(order) < 2 {
		return behavior.DayCtx{}, false
	}
	today := now.In(risk.MSK).Format("2006-01-02")
	last := order[len(order)-1]
	yest := order[len(order)-2]
	var ctx behavior.DayCtx
	// Гэп: сегодняшнее открытие против вчерашнего закрытия (если день уже открыт).
	if last == today && days[today].open > 0 {
		if yc := days[yest].close; yc > 0 {
			ctx.GapPct = (days[today].open/yc - 1) * 100
		}
	}
	// Серия дневных закрытий (по последним полным дням; сегодня — если уже есть close
	// по текущему дню, он тоже участвует).
	closes := make([]float64, 0, len(order))
	for _, d := range order {
		closes = append(closes, days[d].close)
	}
	streak := 0
	for i := len(closes) - 1; i > 0; i-- {
		chg := closes[i] - closes[i-1]
		if chg == 0 {
			break
		}
		s := 1
		if chg < 0 {
			s = -1
		}
		if streak == 0 || s*streak > 0 {
			streak += s
		} else {
			break
		}
	}
	ctx.Streak = streak
	// Просадка от 20-дневного максимума закрытий (последние 21 полный день).
	hi := closes[len(closes)-1]
	from := len(closes) - 21
	if from < 0 {
		from = 0
	}
	for _, c := range closes[from:] {
		if c > hi {
			hi = c
		}
	}
	if hi > 0 {
		ctx.DDPct = (1 - closes[len(closes)-1]/hi) * 100
	}
	return ctx, true
}

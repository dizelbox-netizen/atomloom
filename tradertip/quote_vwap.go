package main

import (
	"time"
	"tradertip/internal/intraday"
	"tradertip/internal/strategy"
)

func quoteVWAPEntryIssue(q *Quote) string {
	o := q.VwapObservation
	if o == nil || !o.Available() || o.Policy != intraday.VWAPPolicy || o.Value != q.Vwap || o.ReferencePrice != q.Price {
		return "VWAP: нет полного подтверждённого окна закрытых свечей от 10:00 МСК"
	}
	if m := q.EntryMarket; m != nil {
		if m.IntervalMinutes != o.IntervalMinutes || !m.ObservedAt.Equal(o.AsOf) ||
			!m.BarBegin.Equal(o.ReferenceBegin) ||
			(o.IgnoredFormingBars == 0 && !m.BarBegin.Add(time.Duration(m.IntervalMinutes)*time.Minute).Equal(o.Through)) ||
			(o.IgnoredFormingBars == 1 && !m.BarBegin.Equal(o.Through)) {
			return "VWAP: расчёт относится к другой исходной котировке"
		}
	}
	return ""
}

func applyVWAPDisplayFilter(quotes []Quote) {
	for i := range quotes {
		q := &quotes[i]
		if q.Held == 0 && q.Error == "" {
			if issue := quoteVWAPEntryIssue(q); issue != "" {
				q.Signal, q.BuyBudget, q.ShortBudget, q.Reason = strategy.Hold, 0, 0, issue
			}
		}
	}
}

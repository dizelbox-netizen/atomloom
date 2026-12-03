package backtest

import (
	"time"

	"tradertip/internal/moex"
)

var basketTurnoverZone = time.FixedZone("MSK", 3*60*60)

func basketObservedTurnoverDay(at time.Time) time.Time {
	y, m, d := at.In(basketTurnoverZone).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, basketTurnoverZone)
}

func validateBasketObservedTurnover(a *BasketInputAudit, stocks []BasketStock, p BasketParams) {
	if p.ObservedTurnoverCurrency == "" {
		return
	}
	a.ObservedTurnoverCurrency = p.ObservedTurnoverCurrency
	a.Unverified = append(a.Unverified, "observed_turnover_currency_and_source_provenance")
	if p.ObservedTurnoverCurrency != "RUB" {
		a.note("", -1, "observed_turnover_requires_rub", true)
		return
	}
	if !finiteBasketValue(p.MinTurnover) || p.MinTurnover < 0 ||
		!finiteBasketValue(p.MaxOrderShare) || p.MaxOrderShare < 0 || p.MaxOrderShare > 1 {
		a.note("", -1, "invalid_observed_turnover_limits", true)
	}
	for _, s := range stocks {
		if s.IntervalMinutes <= 0 {
			a.note(s.Ticker, -1, "observed_turnover_requires_source_clock", true)
		}
		var day time.Time
		var daily float64
		for i, c := range s.Candles {
			if reason := moex.TradedValueIssue(c); reason != "" {
				a.note(s.Ticker, i, reason, true)
				continue
			}
			if date := basketObservedTurnoverDay(c.Begin); !date.Equal(day) {
				day, daily = date, 0
			}
			daily += c.TradedValue
			if !finiteBasketValue(daily) {
				a.note(s.Ticker, i, "observed_turnover_daily_overflow", true)
				break
			}
		}
	}
}

func medianObservedTurnoverPm(closed []moex.Candle, minutes int) float64 {
	const window = 12
	var values [window]float64
	start := max(0, len(closed)-window)
	for i, c := range closed[start:] {
		values[i] = c.TradedValue / float64(minutes)
	}
	return medianTurnovers(values[:len(closed)-start])
}

func basketOrderTurnoverBlocked(p BasketParams, daily, notional float64) bool {
	return p.MaxOrderShare > 0 && (daily > 0 || p.ObservedTurnoverCurrency != "") &&
		notional > p.MaxOrderShare*daily
}

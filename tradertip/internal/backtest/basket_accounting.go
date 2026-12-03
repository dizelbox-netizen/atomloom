package backtest

import (
	"math"
	"sort"

	"tradertip/internal/proactive"
)

// TradeFinancials belongs to one fully settled Basket lifecycle. GrossPnL is
// before commission and after the already modelled execution price penalties.
type TradeFinancials struct {
	Shares                                      int
	EntryNotional, GrossPnL, Commission, NetPnL float64
}

type BasketAccounting struct {
	Scope                                                          string
	ClosedNetPnL, ClosedGrossPnL, ClosedCommission                 float64
	OpenMarkedNetPnL, OpenRealizedNetPnL, OpenCommission           float64
	PaidCommission, Turnover, EquityChange, ReconciliationResidual float64
	Completed, Wins, Losses, Breakeven                             int
	Unattributed                                                   int
	NetGains, NetLosses                                            float64
	MeanNetPnL, AverageWin, AverageLoss, ProfitFactor              *float64
	ProfitFactorState                                              string
}

type BasketTickerFeedback struct {
	Ticker                             string
	Completed, NonLosses               int
	NetPnL                             float64
	LastLossBar, LastLossInstrumentBar int
}

type BasketFeedback struct {
	Scope         string
	CooldownClock string
	LossStreak    int
	Tickers       []BasketTickerFeedback
}

func basketAccounting(initial, equity, turnover, commissionRate float64, trades []Trade, positions []*bpos) BasketAccounting {
	a := BasketAccounting{Scope: "float64_mark_reconciliation_only", Turnover: turnover, EquityChange: equity - initial}
	for _, trade := range trades {
		f := trade.Financials
		if f == nil {
			a.Unattributed++
			continue
		} // legacy records must not become known zero-profit observations
		a.Completed++
		a.ClosedNetPnL += f.NetPnL
		a.ClosedGrossPnL += f.GrossPnL
		a.ClosedCommission += f.Commission
		if f.NetPnL > 0 {
			a.Wins++
			a.NetGains += f.NetPnL
		} else if f.NetPnL < 0 {
			a.Losses++
			a.NetLosses -= f.NetPnL
		} else {
			a.Breakeven++
		}
	}
	for _, pos := range positions {
		if pos.qty == 0 {
			continue
		}
		shares := math.Abs(float64(pos.qty))
		marked := (pos.last - pos.avg) * float64(pos.qty)
		a.OpenMarkedNetPnL += pos.realized + marked - pos.avg*shares*commissionRate
		a.OpenRealizedNetPnL += pos.realized
		a.OpenCommission += pos.comm
	}
	a.PaidCommission = a.ClosedCommission + a.OpenCommission
	a.ReconciliationResidual = a.EquityChange - a.ClosedNetPnL - a.OpenMarkedNetPnL
	value := func(v float64) *float64 { return &v }
	if a.Completed > 0 {
		a.MeanNetPnL = value(a.ClosedNetPnL / float64(a.Completed))
	}
	if a.Wins > 0 {
		a.AverageWin = value(a.NetGains / float64(a.Wins))
	}
	if a.Losses > 0 {
		a.AverageLoss = value(-a.NetLosses / float64(a.Losses))
	}
	switch {
	case a.Unattributed > 0:
		a.ProfitFactorState = "incomplete_trade_financials"
		a.MeanNetPnL, a.AverageWin, a.AverageLoss = nil, nil, nil
	case a.Completed == 0:
		a.ProfitFactorState = "no_closed_trades"
	case a.NetLosses > 0:
		a.ProfitFactorState = "finite"
		a.ProfitFactor = value(a.NetGains / a.NetLosses)
	case a.NetGains > 0:
		a.ProfitFactorState = "no_losses"
	default:
		a.ProfitFactorState = "no_nonzero_outcomes"
	}
	return a
}

func basketFeedback(streak int, positions map[string]*bpos) BasketFeedback {
	f := BasketFeedback{Scope: "settled_simulation_lifecycles", CooldownClock: "actual_own_instrument_filled_bars", LossStreak: streak}
	for ticker, pos := range positions {
		if pos.nTr > 0 {
			f.Tickers = append(f.Tickers, BasketTickerFeedback{Ticker: ticker, Completed: pos.nTr, NonLosses: pos.winsTr, NetPnL: pos.pnlAll, LastLossBar: pos.lastLoss, LastLossInstrumentBar: pos.lastLossLocal})
		}
	}
	sort.Slice(f.Tickers, func(i, j int) bool { return f.Tickers[i].Ticker < f.Tickers[j].Ticker })
	return f
}

// Current/future dates must never alter today's ranking. Session completeness
// of these aggregates is a separate data-quality requirement.
func prioritiesBefore(day string, data map[string]map[string]proactive.DayAgg) map[string]float64 {
	out := map[string]float64{}
	for ticker, days := range data {
		keys := make([]string, 0, len(days))
		for date := range days {
			if date < day {
				keys = append(keys, date)
			}
		}
		sort.Strings(keys)
		for _, date := range keys {
			agg := days[date]
			out[ticker] += proactive.PriorityOf(agg, agg.VWAP*agg.MedianVol*78)
		}
	}
	return out
}

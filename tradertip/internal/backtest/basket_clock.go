package backtest

import (
	"math"
	"time"

	"tradertip/internal/moex"
)

const basketClockModel = "basket-multiclock-participation-v1"

// Both tapes are historical observations. No clock configuration authorizes
// broker execution or certifies queue position, a calendar or financial edge.
type BasketExecutionInputAudit struct {
	SignalRows, ExecutionRows int
	ExecutionDataID           string
	Fine                      *BasketInputAudit
}

type BasketExecutionOrder struct {
	ID                                       int
	Ticker, Status, Reason                   string
	SignalAt, RequestAt, ExpiresAt, ClosedAt time.Time
	Submitted, Filled, Cancelled, Remaining  int
	PriceBound, Stop, Take                   float64
	LimitTick, LimitMetadataID               string `json:",omitempty"`
}

type BasketClockAudit struct {
	Model                                                        string
	ExecutionMinutes, EntryTTLMinutes, SignalRows, ExecutionRows int
	SignalMinutes                                                map[string]int
	Orders                                                       []BasketExecutionOrder
	ReservedCashAtDataEnd                                        float64
	PortfolioReturnAvailable, EconomicsValidated, LiveAuthorized bool
}

func basketHasExecutionClock(c *BasketLiquidity) bool {
	return c != nil && c.ExecutionIntervalMinutes > 0
}

func basketExecutionStocks(stocks []BasketStock, c *BasketLiquidity) []BasketStock {
	if !basketHasExecutionClock(c) {
		return stocks
	}
	out := make([]BasketStock, len(stocks))
	for i, s := range stocks {
		out[i] = s
		out[i].Candles = s.ExecutionCandles
		out[i].ExecutionCandles = nil
		out[i].IntervalMinutes = c.ExecutionIntervalMinutes
		out[i].WarmupBars, out[i].AI = 0, nil
		out[i].NetForecasts = nil
	}
	return out
}

func validateBasketExecutionClock(a *BasketInputAudit, stocks []BasketStock, p BasketParams) {
	c := p.Liquidity
	if !basketHasExecutionClock(c) {
		if c != nil && (c.ExecutionIntervalMinutes != 0 || c.EntryTTLMinutes != 0) {
			a.note("", -1, "execution_clock_or_ttl_incomplete", true)
		}
		for _, s := range stocks {
			if len(s.ExecutionCandles) > 0 {
				a.note(s.Ticker, -1, "execution_tape_without_clock", true)
			}
		}
		return
	}
	step := c.ExecutionIntervalMinutes
	if step > 1440 || 1440%step != 0 || c.EntryTTLMinutes < step || c.EntryTTLMinutes > 1440 || c.EntryTTLMinutes%step != 0 || c.ParticipationWindowMinutes <= 0 || c.ParticipationWindowMinutes%step != 0 {
		a.note("", -1, "invalid_execution_clock_or_ttl", true)
		return
	}
	if p.Short || p.Leverage > 1 || p.Risk.ShortLeverage > 1 {
		a.note("", -1, "execution_clock_requires_cash_long", true)
	}
	if len(stocks) == 0 { // Profile parsing validates declarations, not absent tapes.
		return
	}
	for _, s := range stocks {
		if s.IntervalMinutes < step || s.IntervalMinutes > 1440 || s.IntervalMinutes%step != 0 || 1440%s.IntervalMinutes != 0 {
			a.note(s.Ticker, -1, "incompatible_signal_execution_intervals", true)
			return
		}
		if len(s.ExecutionCandles) == 0 || len(s.Candles) == 0 {
			a.note(s.Ticker, -1, "execution_clock_history_empty", true)
			return
		}
	}
	fine := basketExecutionStocks(stocks, c)
	sub := p
	liquidity := *c
	liquidity.ExecutionIntervalMinutes, liquidity.EntryTTLMinutes = 0, 0
	sub.Liquidity, sub.Signals, sub.EntryPolicy = &liquidity, nil, nil
	if sub.EntryQuality != nil && sub.EntryQuality.Rule == "net_expectation" {
		sub.EntryQuality = nil // ranking applies to the outer signal tape
	}
	fa := ValidateBasketInputs(fine, sub)
	a.Execution = &BasketExecutionInputAudit{SignalRows: a.Rows, ExecutionRows: fa.Rows, ExecutionDataID: signalCacheDataID(fine), Fine: &fa}
	if fa.FatalCount > 0 {
		a.note("", -1, "execution_tape_rejected", true)
		return
	}
	for _, s := range stocks {
		minutes := map[int64]moex.Candle{}
		start := s.Candles[0].Begin
		end := s.Candles[len(s.Candles)-1].Begin.Add(time.Duration(s.IntervalMinutes) * time.Minute)
		for i, candle := range s.ExecutionCandles {
			if !candle.Begin.Equal(participationBucket(candle.Begin, step)) || candle.Begin.Before(start) || candle.Begin.Add(time.Duration(step)*time.Minute).After(end) {
				a.note(s.Ticker, i, "execution_time_outside_signal_span_or_grid", true)
			}
			minutes[candle.Begin.Unix()] = candle
		}
		for i, coarse := range s.Candles {
			if !coarse.Begin.Equal(participationBucket(coarse.Begin, s.IntervalMinutes)) {
				a.note(s.Ticker, i, "signal_clock_unaligned", true)
				continue
			}
			var agg moex.Candle
			complete := true
			for j := 0; j < s.IntervalMinutes/step; j++ {
				fine, ok := minutes[coarse.Begin.Add(time.Duration(j*step)*time.Minute).Unix()]
				if !ok {
					a.note(s.Ticker, i, "execution_missing_inside_signal", true)
					complete = false
					break
				}
				if j == 0 {
					agg = fine
				} else {
					if fine.Volume > (1<<53)-agg.Volume {
						a.note(s.Ticker, i, "execution_aggregate_volume_overflow", true)
						complete = false
						break
					}
					agg.High, agg.Low, agg.Close = math.Max(agg.High, fine.High), math.Min(agg.Low, fine.Low), fine.Close
					agg.AddVolume(fine)
				}
			}
			if complete && (agg.Open != coarse.Open || agg.High != coarse.High || agg.Low != coarse.Low || agg.Close != coarse.Close || agg.Volume != coarse.Volume) {
				a.note(s.Ticker, i, "execution_aggregate_differs_from_signal", true)
			}
			if complete && p.ObservedTurnoverCurrency != "" && !moex.TurnoverValuesEqual(agg.TradedValue, coarse.TradedValue) {
				a.note(s.Ticker, i, "execution_turnover_differs_from_signal", true)
			}
		}
	}
}

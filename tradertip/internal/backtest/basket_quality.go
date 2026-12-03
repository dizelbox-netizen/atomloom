package backtest

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
)

// BasketQualityConfig is an opt-in BACKTEST entry restriction. It has no
// publisher, broker adapter or authority to change position/risk limits.
// ReturnScale estimates the size of fluctuations, never expected profit.
type BasketQualityConfig struct {
	Rule                      string // cost_coverage, thin_control, no_trade or net_expectation
	LookbackBars, HorizonBars int
	MinCoverage               float64
	KeepPermille              int
	Seed                      uint64
	NetRanking                *BasketNetRanking `json:",omitempty"`
}

type BasketQualityEvent struct {
	Ticker, Reason                              string
	At, ObservationThrough                      time.Time
	Allowed, Measured                           bool
	HistoryBars                                 int
	ReturnScale, CostFloor, LogCostFloor, Ratio float64
	NetEstimate                                 *BasketNetEstimate `json:",omitempty"`
}

type BasketQualityAudit struct {
	Schema, Scope      string
	Configuration      BasketQualityConfig
	Evaluated, Allowed int
	Rejected           map[string]int
	Events             []BasketQualityEvent
}

func (c BasketQualityConfig) valid() bool {
	if c.Rule == "net_expectation" {
		return c.LookbackBars == 0 && c.HorizonBars == 0 && c.MinCoverage == 0 && c.KeepPermille == 0 && c.Seed == 0 && c.NetRanking.valid()
	}
	if c.NetRanking != nil {
		return false
	}
	switch c.Rule {
	case "cost_coverage":
		return c.LookbackBars >= 2 && c.LookbackBars <= 400 && c.HorizonBars > 0 && c.HorizonBars <= 400 &&
			finiteBasketValue(c.MinCoverage) && c.MinCoverage >= 1 && c.MinCoverage <= 100 && c.KeepPermille == 0 && c.Seed == 0
	case "thin_control":
		return c.LookbackBars == 0 && c.HorizonBars == 0 && c.MinCoverage == 0 && c.KeepPermille > 0 && c.KeepPermille < 1000
	case "no_trade":
		return c.LookbackBars == 0 && c.HorizonBars == 0 && c.MinCoverage == 0 && c.KeepPermille == 0 && c.Seed == 0
	}
	return false
}

// BasketRoundTripCostFloor is the reference-price rise required to pay model
// fees and adverse price factors. It excludes tick rounding, range adversity,
// liquidity and uncertainty, so it is a lower bound, not a fill forecast.
func BasketRoundTripCostFloor(cost execution.CostModel, buyBias, sellBias float64) (float64, bool) {
	for _, v := range []float64{cost.CommissionPct, cost.SpreadPct, cost.SlippagePct, buyBias, sellBias} {
		if !finiteBasketValue(v) || v < 0 || v >= 1 {
			return 0, false
		}
	}
	penalty := cost.SpreadPct + cost.SlippagePct
	if penalty >= 1 {
		return 0, false
	}
	buy := (1 + buyBias) * (1 + penalty) * (1 + cost.CommissionPct)
	sell := (1 - sellBias) * (1 - penalty) * (1 - cost.CommissionPct)
	v := buy/sell - 1
	return v, finiteBasketValue(v) && v >= 0
}

// AssessBasketEntryQuality accepts only a prefix of already closed source
// candles. Its last observation must end exactly at the signal decision.
// Gaps and session boundaries invalidate the trailing volatility window.
func AssessBasketEntryQuality(c BasketQualityConfig, ticker string, at time.Time, intervalMinutes int,
	closed []moex.Candle, cost execution.CostModel, buyBias, sellBias float64) BasketQualityEvent {
	e := BasketQualityEvent{Ticker: ticker, At: at, Reason: "invalid_quality_input"}
	if !c.valid() || ticker == "" || at.IsZero() {
		return e
	}
	switch c.Rule {
	case "net_expectation":
		if intervalMinutes <= 0 || intervalMinutes > 1440 {
			return e
		}
		return c.NetRanking.assess(e)
	case "no_trade":
		e.Reason = "no_trade_control"
		return e
	case "thin_control":
		h := sha256.Sum256([]byte(fmt.Sprintf("basket-thin-v1|%s|%d|%d|%d", ticker, at.Unix(), at.Nanosecond(), c.Seed)))
		e.Allowed = int(binary.BigEndian.Uint64(h[:8])%1000) < c.KeepPermille
		e.Reason = "thin_control_rejected"
		if e.Allowed {
			e.Reason = ""
		}
		return e
	}
	if intervalMinutes <= 0 || intervalMinutes > 1440 || len(closed) < c.LookbackBars+1 {
		e.Reason = "insufficient_closed_history"
		return e
	}
	window := closed[len(closed)-c.LookbackBars-1:]
	e.HistoryBars = len(window)
	duration := time.Duration(intervalMinutes) * time.Minute
	e.ObservationThrough = window[len(window)-1].Begin.Add(duration)
	if !e.ObservationThrough.Equal(at) {
		e.Reason = "history_not_current_and_closed"
		return e
	}
	msk := time.FixedZone("MSK", 3*60*60)
	day := window[0].Begin.In(msk).Format("2006-01-02")
	squares := 0.0
	for i, bar := range window {
		if bar.Begin.IsZero() || bar.Begin.Add(duration).After(at) || !finiteBasketValue(bar.Close) || bar.Close <= 0 {
			e.Reason = "invalid_or_future_history"
			return e
		}
		if bar.Begin.In(msk).Format("2006-01-02") != day || i > 0 && !bar.Begin.Equal(window[i-1].Begin.Add(duration)) {
			e.Reason = "discontinuous_session_history"
			return e
		}
		if i > 0 {
			r := math.Log(bar.Close / window[i-1].Close)
			squares += r * r
		}
	}
	floor, ok := BasketRoundTripCostFloor(cost, buyBias, sellBias)
	if !ok || floor <= 0 {
		e.Reason = "positive_cost_floor_required"
		return e
	}
	e.ReturnScale = math.Sqrt(squares / float64(c.LookbackBars) * float64(c.HorizonBars))
	e.CostFloor, e.LogCostFloor = floor, math.Log1p(floor)
	e.Ratio = e.ReturnScale / e.LogCostFloor
	if !finiteBasketValue(e.Ratio) || !finiteBasketValue(e.ReturnScale) {
		e.ReturnScale, e.CostFloor, e.LogCostFloor, e.Ratio = 0, 0, 0, 0
		e.Reason = "invalid_return_scale"
		return e
	}
	e.Measured = true
	e.Allowed = e.Ratio >= c.MinCoverage
	e.Reason = "insufficient_cost_coverage"
	if e.Allowed {
		e.Reason = ""
	}
	return e
}

func validateBasketQuality(a *BasketInputAudit, stocks []BasketStock, p BasketParams) {
	if p.EntryQuality == nil {
		return
	}
	if !p.EntryQuality.valid() || p.Short {
		a.note("", -1, "invalid_long_only_entry_quality", true)
	}
	if p.EntryQuality.Rule == "cost_coverage" {
		if floor, ok := BasketRoundTripCostFloor(p.Cost, p.BuyBias, p.SellBias); !ok || floor <= 0 {
			a.note("", -1, "positive_quality_cost_floor_required", true)
		}
		for _, s := range stocks {
			if s.IntervalMinutes <= 0 || s.IntervalMinutes > 1440 {
				a.note(s.Ticker, -1, "quality_source_interval_required", true)
			}
		}
	}
	if p.EntryQuality.Rule == "net_expectation" {
		if p.Liquidity == nil || p.Liquidity.ExecutionIntervalMinutes <= 0 || !p.Intraday {
			a.note("", -1, "net_ranking_requires_intraday_execution_clock", true)
		}
		for _, s := range stocks {
			if s.IntervalMinutes <= 0 || s.IntervalMinutes >= 1440 {
				a.note(s.Ticker, -1, "net_ranking_requires_signal_clock", true)
			}
		}
	}
}

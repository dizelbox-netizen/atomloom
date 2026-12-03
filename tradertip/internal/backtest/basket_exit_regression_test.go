package backtest

import (
	"math"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

type exitCausalControl struct{}

type exitTrailingControl struct{}

func (exitTrailingControl) Signal(p []float64) (strategy.Signal, string) {
	if len(p) == 30 {
		return strategy.Buy, "trailing control"
	}
	return strategy.Hold, ""
}

func (exitCausalControl) Signal(p []float64) (strategy.Signal, string) {
	if len(p) == 1 {
		return strategy.Buy, "control entry"
	}
	if len(p) == 2 {
		return strategy.Sell, "observed close exit"
	}
	return strategy.Hold, ""
}

func exitCausalParams() BasketParams {
	p := entryCausalParams()
	p.MinStopPct, p.Risk.PerTradeRisk = .5, .1
	return p
}

func TestBasketExitRegressionSignalUsesSubsequentOpen(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 110), entryCausalCandle(at.Add(2*time.Minute), 90, 90)}
	r := RunBasket(exitCausalControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, exitCausalParams())
	// Ten shares entered at 100, exit signal close=110, executable open=90.
	if len(r.Trades) != 1 || r.Trades[0].ExitTime != 2 || math.Abs(r.Full.Capital-9900) > 1e-8 {
		t.Fatalf("close decision filled before its executable future price: %+v", r)
	}
}

func TestBasketExitRegressionTerminalSignalCannotCreateFill(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 110)}
	r := RunBasket(exitCausalControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, exitCausalParams())
	if len(r.Trades) != 0 || len(r.Positions) != 1 || r.Cash != 9000 || r.Full.Capital != 10100 {
		t.Fatalf("terminal signal fabricated liquidation rather than open mark: %+v", r)
	}
}

func TestBasketExitRegressionTrailingCannotUseFutureCloseOnPastLow(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	var cs []moex.Candle
	for i := 0; i < 30; i++ {
		cs = append(cs, entryCausalCandle(at.Add(time.Duration(i)*time.Minute), 100, 100))
	}
	cs = append(cs, moex.Candle{Begin: at.Add(30 * time.Minute), Open: 100, High: 110, Low: 95, Close: 110, Volume: 100000},
		moex.Candle{Begin: at.Add(31 * time.Minute), Open: 110, High: 110, Low: 105, Close: 110, Volume: 100000})
	p := entryCausalParams()
	p.MinStopPct, p.Trailing, p.IntraBarStopTake = .1, true, true
	p.ATRTrailK = .001
	r := RunBasket(exitTrailingControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
	// Standing stop at entry is 90. Close=110 may raise it to 99 for the
	// following bar, but cannot make the current low=95 trigger that new stop.
	if len(r.Trades) != 0 || len(r.Positions) != 1 {
		t.Fatalf("future close revised a past standing stop: %+v", r)
	}
}

func TestBasketExitRegressionDailyHaltSurvivesRecovery(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	var a []moex.Candle
	for i, px := range []float64{100, 100, 80, 100, 100} {
		a = append(a, entryCausalCandle(at.Add(time.Duration(i)*time.Minute), px, px))
	}
	stocks := []BasketStock{
		{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: a},
		{Ticker: "D", Lot: 1, IntervalMinutes: 1, Candles: []moex.Candle{entryCausalCandle(at.Add(3*time.Minute), 100, 100), entryCausalCandle(at.Add(4*time.Minute), 100, 100)}},
	}
	p := exitCausalParams()
	p.Risk.MaxPosShare, p.Risk.MaxDailyLoss = .2, .01
	r := RunBasket(entryOnceCausal{}, stocks, p)
	if r.EntryExecution.Filled != 1 {
		t.Fatalf("same-session recovery released the daily risk latch: %+v", r.EntryExecution)
	}
}

func TestBasketExitRegressionDataEndIsNotScheduledSessionExit(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 110)}
	p := exitCausalParams()
	p.Intraday = true
	r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
	if len(r.Trades) != 0 || len(r.Positions) != 1 || r.Cash != 9000 || r.Full.Capital != 10100 {
		t.Fatalf("last observed morning row was treated as executable EOD: %+v", r)
	}
}

func TestBasketExitRegressionTargetTouchDoesNotGuaranteeFill(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100),
		{Begin: at.Add(time.Minute), Open: 100, High: 120, Low: 100, Close: 110, Volume: 100000},
		{Begin: at.Add(2 * time.Minute), Open: 110, High: 119, Low: 110, Close: 110, Volume: 100000}}
	p := entryCausalParams()
	p.MinStopPct, p.IntraBarStopTake = .1, true
	r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
	if len(r.Trades) != 0 || len(r.Positions) != 1 {
		t.Fatalf("touch of a target was treated as guaranteed fill: %+v", r)
	}
}

func TestBasketExitRegressionScheduledExitUsesObservedOpen(t *testing.T) {
	at := time.Date(2026, 1, 12, 22, 9, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 100),
		entryCausalCandle(time.Date(2026, 1, 12, 22, 40, 0, 0, msk), 90, 120)}
	p := exitCausalParams()
	p.Intraday = true
	r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
	if len(r.Trades) != 1 || r.Trades[0].ExitTime != 2 || r.Full.Capital != 9900 {
		t.Fatalf("scheduled exit used future close instead of observed open: %+v", r)
	}
}

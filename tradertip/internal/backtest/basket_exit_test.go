package backtest

import (
	"math"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

func exitFilled(r *BasketResult) []BasketExitEvent {
	var events []BasketExitEvent
	for _, e := range r.ExitEvents {
		if e.Status == "filled" {
			events = append(events, e)
		}
	}
	return events
}

func TestBasketExitPartialCashAndTwoSidedFeesByHand(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 120), entryCausalCandle(at.Add(2*time.Minute), 110, 105), entryCausalCandle(at.Add(3*time.Minute), 80, 80)}
	p := entryCausalParams()
	p.EntryJournal = true
	p.MinStopPct = .05
	p.TakeProfit = true
	p.ScaleOut = true
	p.ScaleFirst = .5
	p.ManageWinners = true
	p.Cost = execution.CostModel{CommissionPct: .001}
	r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
	// Buy 10*100 + 1 fee; sell 5*110 - .55 fee; sell 5*80 - .4 fee.
	// Net P/L = -51.95, final cash = 9948.05, ReturnPct = -5.195%.
	fills := exitFilled(r)
	if len(r.Trades) != 1 || len(fills) != 2 || fills[0].Price != 110 || fills[0].Shares != 5 || fills[1].Price != 80 || fills[1].Shares != 5 || math.Abs(r.Cash-9948.05) > 1e-8 || math.Abs(r.Full.Capital-r.Cash) > 1e-8 || math.Abs(r.Trades[0].ReturnPct+5.195) > 1e-9 || len(r.Positions) != 0 {
		t.Fatalf("partial cash/fees differ from hand calculation: %+v fills=%+v", r, fills)
	}
}

func TestBasketExitWaitsForOwnInstrumentOpening(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	stocks := []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 110), entryCausalCandle(at.Add(3*time.Minute), 90, 90)}}, {Ticker: "B", Lot: 1, IntervalMinutes: 1, Candles: []moex.Candle{entryCausalCandle(at.Add(2*time.Minute), 300, 300)}}}
	p := exitCausalParams()
	p.EntryJournal = true
	r := RunBasket(exitCausalControl{}, stocks, p)
	fills := exitFilled(r)
	if len(fills) != 1 || fills[0].ExecutionBar != 3 || fills[0].DecisionBar != 1 || fills[0].Price != 90 || r.Full.Capital != 9900 {
		t.Fatalf("foreign time executed an exit: %+v fills=%+v", r, fills)
	}
}

func TestBasketExitMissingOpenRetainsRiskReduction(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 110), {Begin: at.Add(2 * time.Minute), Open: 0, High: 90, Low: 90, Close: 90, Volume: 100000}, entryCausalCandle(at.Add(3*time.Minute), 80, 80)}
	p := exitCausalParams()
	p.EntryJournal = true
	p.IntraBarStopTake = true
	r := RunBasket(exitCausalControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
	fills := exitFilled(r)
	if len(fills) != 1 || fills[0].ExecutionBar != 3 || fills[0].Price != 80 || r.ExitExecution.Deferred["missing_or_invalid_open"] != 1 || r.ExitExecution.Deferred["invalid_intrabar_range"] != 1 || len(r.ExitExecution.Pending) != 0 || r.Full.Capital != 9800 {
		t.Fatalf("missing open lost/fabricated reduction: %+v fills=%+v", r, fills)
	}
}

func TestBasketExitTerminalIntentAndObservationBoundsRemainExplicit(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 110)}
	p := exitCausalParams()
	p.EntryJournal = true
	r := RunBasket(exitCausalControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
	if len(r.ExitExecution.Pending) != 1 || r.ExitExecution.Pending[0].EntryBar != 1 || r.ExitExecution.Pending[0].DecisionBar != 1 || r.ExitExecution.Pending[0].Target != 0 || len(r.ExitEvents) != 1 || r.ExitEvents[0].ExecutionBar != -1 || !r.ExitEvents[0].ExecutionBarBegin.IsZero() || r.ExitEvents[0].Reason != "reversal_signal" {
		t.Fatalf("unexecuted exit/provenance hidden: %+v", r)
	}
}

func TestBasketExitBothStandingLevelsChooseStopAndActualGap(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	for _, gap := range []bool{false, true} {
		cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 100), {Begin: at.Add(2 * time.Minute), Open: 100, High: 130, Low: 80, Close: 110, Volume: 100000}}
		if gap {
			cs[2].Open = 80
		}
		p := entryCausalParams()
		p.EntryJournal = true
		p.MinStopPct = .1
		p.IntraBarStopTake = true
		r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
		fills := exitFilled(r)
		want, phase := 90., "intrabar"
		if gap {
			want, phase = 80, "open"
		}
		if len(fills) != 1 || fills[0].Price != want || fills[0].Phase != phase || r.Full.Capital != 10000+10*(want-100) {
			t.Fatalf("standing ambiguity/gap: gap=%v result=%+v fills=%+v", gap, r, fills)
		}
	}
}

func TestBasketExitUnobservedSessionDoesNotInventYesterdayFill(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 110), entryCausalCandle(at.Add(24*time.Hour), 80, 80)}
	p := exitCausalParams()
	p.EntryJournal = true
	p.Intraday = true
	r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
	fills := exitFilled(r)
	if len(fills) != 1 || fills[0].ExecutionBar != 2 || fills[0].Price != 80 || fills[0].Reason != "missed_intraday_session_exit" || r.ExitExecution.OvernightCarryViolations != 1 || !r.ExitExecution.DailyHaltedAtDataEnd || r.Full.Capital != 9800 {
		t.Fatalf("missing session exit was backfilled at an unavailable price: %+v fills=%+v", r, fills)
	}
}

func TestBasketExitDailyLatchResetsOnlyOnNewSession(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	var a []moex.Candle
	for i, px := range []float64{100, 100, 80, 100} {
		a = append(a, entryCausalCandle(at.Add(time.Duration(i)*time.Minute), px, px))
	}
	a = append(a, entryCausalCandle(at.Add(24*time.Hour), 100, 100), entryCausalCandle(at.Add(24*time.Hour+time.Minute), 100, 100))
	stocks := []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: a}, {Ticker: "D", Lot: 1, IntervalMinutes: 1, Candles: []moex.Candle{entryCausalCandle(at.Add(24*time.Hour), 100, 100), entryCausalCandle(at.Add(24*time.Hour+time.Minute), 100, 100)}}}
	p := exitCausalParams()
	p.Risk.MaxPosShare = .2
	p.Risk.MaxDailyLoss = .01
	r := RunBasket(entryOnceCausal{}, stocks, p)
	if r.EntryExecution.Filled != 2 || r.ExitExecution.DailyHaltedAtDataEnd {
		t.Fatalf("daily latch did not reset on new session: %+v", r)
	}
}

func TestBasketExitDeclaredAvailabilityDefersOverlappingOpen(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(5*time.Minute), 100, 110), entryCausalCandle(at.Add(6*time.Minute), 90, 90), entryCausalCandle(at.Add(10*time.Minute), 80, 80)}
	p := exitCausalParams()
	p.EntryJournal = true
	r := RunBasket(exitCausalControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 5, Candles: cs}}, p)
	fills := exitFilled(r)
	// Contradictory overlapping source intervals now invalidate the entire
	// experiment before a position opens; they are not repaired mid-trade.
	if len(fills) != 0 || r.EntryExecution.Filled != 0 || r.Dates != 0 || r.InputAudit.FailureCodes["overlapping_bars"] == 0 || r.Full.InputError == "" {
		t.Fatalf("overlapping tape reached execution: %+v fills=%+v", r, fills)
	}
}

type exitReentryControl struct{}

func (exitReentryControl) Signal(p []float64) (strategy.Signal, string) {
	if len(p) == 1 || len(p) == 4 {
		return strategy.Buy, "entry"
	}
	if len(p) == 2 {
		return strategy.Sell, "exit"
	}
	return strategy.Hold, ""
}

func TestBasketExitStandingStopSupersedesIntentWithoutClosingNewLifecycle(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 110), entryCausalCandle(at.Add(2*time.Minute), 80, 80), entryCausalCandle(at.Add(3*time.Minute), 100, 100), entryCausalCandle(at.Add(4*time.Minute), 100, 100)}
	p := entryCausalParams()
	p.EntryJournal = true
	p.MinStopPct = .1
	p.IntraBarStopTake = true
	r := RunBasket(exitReentryControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
	fills := exitFilled(r)
	if len(r.Trades) != 1 || len(fills) != 1 || fills[0].Reason != "standing_gap_stop" || r.ExitExecution.Superseded != 1 || len(r.ExitExecution.Pending) != 0 || len(r.Positions) != 1 || r.Positions[0].EntryBar != 4 {
		t.Fatalf("stale exit reached a new lifecycle: %+v fills=%+v", r, fills)
	}
}

func TestBasketExitEntryFeesCanTripDailyLatchWithinOpeningBatch(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 100)}
	p := exitCausalParams()
	p.Cost = execution.CostModel{CommissionPct: .01}
	p.Risk.MaxPosShare = .2
	p.Risk.MaxDailyLoss = .001
	r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}, {Ticker: "B", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
	if r.EntryExecution.Filled != 1 || r.EntryExecution.Rejected["daily_loss_halt"] != 1 || !r.ExitExecution.DailyHaltedAtDataEnd || r.Full.Capital != 9980 {
		t.Fatalf("opening batch bypassed fee-triggered risk latch: %+v", r)
	}
}

func TestBasketExitOpeningDrawdownSurvivesCloseRecovery(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 100), entryCausalCandle(at.Add(2*time.Minute), 80, 100)}
	p := exitCausalParams()
	p.Risk.MaxDailyLoss = .01
	r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
	if math.Abs(r.Full.MaxDrawdown-.02) > 1e-12 || !r.ExitExecution.DailyHaltedAtDataEnd || r.Full.Capital != 10000 {
		t.Fatalf("opening drawdown erased by close recovery: %+v", r)
	}
}

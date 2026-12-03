package backtest

import (
	"encoding/json"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

func TestExitProgressRetriesUpgradesAndPartialFillsKeepFirstClock(t *testing.T) {
	at := participationAt()
	p := newBasketExitProgress(true, true)
	p.request("A", 1, 5, 10, "trim", at, at.Add(2*time.Minute))
	p.request("A", 1, 5, 10, "retry", at.Add(time.Minute), at.Add(3*time.Minute))
	p.request("A", 1, 0, 10, "stop", at.Add(2*time.Minute), at.Add(4*time.Minute))
	p.attempt("A", 1, 10, 10, at.Add(3*time.Minute), "zero_capacity")
	p.attempt("A", 1, 10, 6, at.Add(5*time.Minute), "partial")
	a := p.snapshot(at.Add(5 * time.Minute))
	if a.Requests != 1 || len(a.Pending) != 1 || !a.Pending[0].FirstKnownAt.Equal(at) || !a.Pending[0].FirstEligibleAt.Equal(at.Add(2*time.Minute)) || *a.Pending[0].AgeSinceDecisionSeconds != 300 || a.Pending[0].Target != 0 || a.PartialFills != 1 || a.ZeroFillAttempts != 1 {
		t.Fatal(a)
	}
	p.attempt("A", 1, 6, 0, at.Add(6*time.Minute), "filled")
	a = p.snapshot(at.Add(6 * time.Minute))
	if a.Requests != 1 || a.Completed != 1 || a.Attempts != 3 || len(a.Pending) != 0 || *a.MaximumCompletedDecisionToTargetSeconds != 360 || !a.Consistent {
		t.Fatal(a)
	}
}

func TestExitProgressPartialTargetIsNotReportedAsPositionClosed(t *testing.T) {
	at := participationAt()
	p := newBasketExitProgress(true, false)
	p.request("A", 1, 5, 10, "trim", at, at)
	p.attempt("A", 1, 10, 5, at.Add(time.Minute), "filled")
	a := p.snapshot(at.Add(time.Minute))
	if a.Completed != 1 || len(a.Pending) != 0 || a.Events[len(a.Events)-1].Status != "target_satisfied" {
		t.Fatal(a)
	}
	p.request("A", 1, 0, 5, "close_later", at.Add(2*time.Minute), at.Add(2*time.Minute))
	if b := p.snapshot(at.Add(3 * time.Minute)); b.Requests != 2 || b.Pending[0].ID == a.Events[0].ID || *b.Pending[0].AgeSinceDecisionSeconds != 60 {
		t.Fatal(b)
	}
}

func TestExitProgressUnknownClocksAreNotInventedAndErrorsLatch(t *testing.T) {
	at := participationAt()
	p := newBasketExitProgress(true, true)
	p.request("A", 1, 0, 10, "unknown", time.Time{}, time.Time{})
	a := p.snapshot(at)
	if a.UnknownClockRequests != 1 || a.Pending[0].AgeSinceDecisionSeconds != nil {
		t.Fatal(a)
	}
	positions := map[string]*bpos{"A": {ticker: "A", openBar: 1, qty: 10}}
	if r := p.check(at, positions, "test"); r.Allow || r.Reason != "unreconciled_reduction_state" {
		t.Fatal(r)
	}
	p.attempt("A", 2, 10, 0, at, "wrong_lifecycle")
	p.invalidate("A", "removed", at)
	if r := p.check(at, positions, "test"); r.Allow || p.snapshot(at).Consistent {
		t.Fatal(r)
	}
}

func TestExitProgressSnapshotIsDetachedAndJournalOptional(t *testing.T) {
	at := participationAt()
	p := newBasketExitProgress(true, true)
	p.request("A", 1, 0, 10, "close", at, at)
	p.attempt("A", 1, 10, 0, at.Add(time.Minute), "filled")
	a := p.snapshot(at.Add(time.Minute))
	*a.MaximumCompletedDecisionToTargetSeconds = 999
	*a.Events[1].AgeSinceDecisionSeconds = 999
	a.Guard.ByStage["injected"] = 1
	b := p.snapshot(at.Add(time.Minute))
	if *b.MaximumCompletedDecisionToTargetSeconds != 60 || *b.Events[1].AgeSinceDecisionSeconds != 60 || b.Guard.ByStage["injected"] != 0 {
		t.Fatal(b)
	}
	q := newBasketExitProgress(false, false)
	q.request("A", 1, 0, 10, "close", at, at)
	q.attempt("A", 1, 10, 0, at.Add(time.Minute), "filled")
	c := q.snapshot(at.Add(time.Minute))
	if c.Completed != 1 || c.Attempts != 1 || len(c.Events) != 0 {
		t.Fatal(c)
	}
}

type exitProgressControl struct{ BBuyAt int }

func (c exitProgressControl) Signal(prices []float64) (strategy.Signal, string) {
	if prices[0] == 100 {
		if len(prices) == 1 {
			return strategy.Buy, "entry"
		}
		if len(prices) == 2 {
			return strategy.Sell, "reduce"
		}
	} else if len(prices) == c.BBuyAt {
		return strategy.Buy, "second instrument"
	}
	return strategy.Hold, ""
}

func exitProgressStocks(count int, bTicker string) []BasketStock {
	a, b := clockTape(count), clockTape(count)
	for i := range a {
		if i >= 10 {
			a[i].Volume = 0
		}
		b[i] = entryCausalCandle(b[i].Begin, 200, 200)
		b[i].Volume = 100
	}
	stocks := []BasketStock{clockStock("A", a)}
	if bTicker != "" {
		stocks = append(stocks, clockStock(bTicker, b))
	}
	return stocks
}

func TestExitProgressZeroLiquidityRetainsPositionAndPendingAge(t *testing.T) {
	p := clockParams()
	r := RunBasket(exitProgressControl{}, exitProgressStocks(40, ""), p)
	if r.Full.InputError != "" || r.Cash != 9100 || len(r.Positions) != 1 || r.Positions[0].Shares != 9 || r.EntryExecution.Filled != 1 || len(r.Trades) != 0 {
		t.Fatal(r.Full.InputError, r.Cash, r.Positions)
	}
	a := r.ExitProgress
	if !a.Consistent || a.Requests != 1 || a.Completed != 0 || a.Attempts != 30 || a.ZeroFillAttempts != 30 || len(a.Pending) != 1 || *a.Pending[0].AgeSinceDecisionSeconds != 1800 || a.Pending[0].Remaining != 9 {
		t.Fatal(a)
	}
}

func TestExitProgressPartialLiquidationLatencyAndNoFakeCash(t *testing.T) {
	fine := clockTape(50)
	for i := 10; i < 40; i++ {
		fine[i].Volume = 0
	}
	for i, v := range []int{20, 30, 40} {
		fine[40+i].Volume = v
	}
	p := clockParams()
	r := RunBasket(exitProgressControl{}, []BasketStock{clockStock("A", fine)}, p)
	a := r.ExitProgress
	if r.Full.InputError != "" || r.Cash != 10000 || len(r.Trades) != 1 || len(r.Positions) != 0 || math.Abs(r.Accounting.ReconciliationResidual) > 1e-9 || !a.Consistent || a.Completed != 1 || a.Attempts != 33 || a.ZeroFillAttempts != 30 || a.PartialFills != 2 || *a.MaximumCompletedDecisionToTargetSeconds != 1980 {
		t.Fatal(r.Full.InputError, r.Cash, r.Accounting, a)
	}
}

func TestExitProgressGuardBlocksSignalAndRechecksBeforeSubmission(t *testing.T) {
	for _, tc := range []struct {
		ticker string
		buyAt  int
		stage  string
	}{{"B", 3, "signal"}, {"0B", 2, "submission"}} {
		t.Run(tc.stage, func(t *testing.T) {
			stocks, p := exitProgressStocks(40, tc.ticker), clockParams()
			base := RunBasket(exitProgressControl{BBuyAt: tc.buyAt}, stocks, p)
			p.BlockEntriesOnPendingExit = true
			r := RunBasket(exitProgressControl{BBuyAt: tc.buyAt}, stocks, p)
			if base.Full.InputError != "" || r.Full.InputError != "" || base.EntryExecution.Filled != 2 || r.EntryExecution.Filled != 1 || len(r.Positions) != 1 || r.Cash != 9100 || !r.ExitProgress.Consistent || r.ExitProgress.Guard.Blocked == 0 {
				t.Fatal(base.EntryExecution, r.EntryExecution, r.Full.InputError, r.ExitProgress)
			}
			if tc.stage == "signal" && r.Admission.Rejected["pending_exit_guard"] != 1 {
				t.Fatal(r.Admission)
			}
			if tc.stage == "submission" && (r.Admission.Scheduled != 2 || r.EntryExecution.Rejected["pending_risk_reduction"] != 1) {
				t.Fatal(r.Admission, r.EntryExecution)
			}
		})
	}
}

func TestExitProgressGuardCancelsOnlyFutureWorkingRemainder(t *testing.T) {
	for _, lastAllowed := range []int{8, 9} {
		stocks, p := exitProgressStocks(40, "B"), clockParams()
		p.Liquidity.EntryTTLMinutes = 15
		p.BlockEntriesOnPendingExit = true
		for i := 5; i <= lastAllowed; i++ {
			stocks[1].ExecutionCandles[i].Volume = 0
		}
		stocks[1] = clockStock("B", stocks[1].ExecutionCandles)
		r := RunBasket(exitProgressControl{BBuyAt: 1}, stocks, p)
		if r.Full.InputError != "" || !r.ExitProgress.Consistent {
			t.Fatal(r.Full.InputError, r.ExitProgress)
		}
		var order BasketExecutionOrder
		for _, o := range r.Clock.Orders {
			if o.Ticker == "B" {
				order = o
			}
		}
		if lastAllowed == 9 && (order.Filled != 0 || order.Cancelled != 4 || order.Reason != "pending_risk_reduction" || !order.ClosedAt.Equal(participationAt().Add(10*time.Minute))) {
			t.Fatal("future remainder bypassed guard", order)
		}
		if lastAllowed == 8 && (order.Filled != 4 || order.Cancelled != 0 || r.EntryExecution.Filled != 2) {
			t.Fatal("future exit decision retroactively cancelled an admitted fill", order, r.EntryExecution)
		}
	}
}

func TestExitProgressGuardRequiresKnownClockAndDefaultParametersStayCompatible(t *testing.T) {
	p := entryCausalParams()
	raw, err := json.Marshal(p)
	if err != nil || strings.Contains(string(raw), "BlockEntriesOnPendingExit") {
		t.Fatal(string(raw), err)
	}
	p.BlockEntriesOnPendingExit = true
	r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, Candles: []moex.Candle{entryCausalCandle(participationAt(), 100, 100)}}}, p)
	if r.Full.InputError == "" || r.InputAudit.FailureCodes["pending_exit_guard_requires_source_clock"] != 1 || r.EntryExecution.Filled != 0 {
		t.Fatal(r.Full.InputError, r.InputAudit)
	}
}

func TestExitProgressFutureLiquidityCannotChangePastJournal(t *testing.T) {
	var histories [][]BasketReductionProgressEvent
	for _, restore := range []int{30, 40} {
		fine := clockTape(50)
		for i := 10; i < restore; i++ {
			fine[i].Volume = 0
		}
		r := RunBasket(exitProgressControl{}, []BasketStock{clockStock("A", fine)}, clockParams())
		var prefix []BasketReductionProgressEvent
		for _, e := range r.ExitProgress.Events {
			if !e.At.After(participationAt().Add(25 * time.Minute)) {
				prefix = append(prefix, e)
			}
		}
		histories = append(histories, prefix)
	}
	if len(histories[0]) == 0 || !reflect.DeepEqual(histories[0], histories[1]) {
		t.Fatal("future liquidity changed past reduction observations")
	}
}

func TestExitProgressRecordedLKOHCaseMaintains144MinuteAge(t *testing.T) {
	raw, err := os.ReadFile("testdata/exit-progress-case.json")
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		DecisionAvailableAt time.Time         `json:"decision_available_at"`
		DecisionToExit      float64           `json:"decision_to_confirmed_exit_minutes"`
		First               BasketEntryEvent  `json:"first_entry"`
		Exits               []BasketExitEvent `json:"exit_events"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	p := newBasketExitProgress(true, true)
	p.request(c.First.Ticker, c.First.ExecutionBar, 0, c.First.Shares, "max_hold_bars", c.DecisionAvailableAt, c.DecisionAvailableAt)
	remaining := c.First.Shares
	for _, e := range c.Exits {
		if e.Status == "queued" {
			continue
		}
		p.attempt(c.First.Ticker, c.First.ExecutionBar, remaining, e.Remaining, e.AvailableAt, e.Reason)
		remaining = e.Remaining
	}
	a := p.snapshot(c.Exits[len(c.Exits)-1].AvailableAt)
	if !a.Consistent || a.Requests != 1 || a.Completed != 1 || a.ZeroFillAttempts != 142 || a.Attempts != 143 || *a.MaximumCompletedDecisionToTargetSeconds != 144*60 || c.DecisionToExit != 144 {
		t.Fatal(a)
	}
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("EL1_CASE=" + string(b))
}

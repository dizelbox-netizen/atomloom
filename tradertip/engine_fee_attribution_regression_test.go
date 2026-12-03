package main

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/trades"
)

func TestFeeAttributionRegressionEstimatedPrefixCannotConfirmIncrement(t *testing.T) {
	for _, total := range []float64{0, 1, 3, 4} {
		e := recoveryEngine(t, "", &fakeBroker{}, nil)
		e.cost = execution.CostModel{CommissionPct: .001}
		p := &PendingOrder{OrderID: "one-order", Ticker: "A", Shares: 10, Filled: 10, FilledCommission: 3, FeeSource: "estimated"}
		e.mu.Lock()
		fee, source := e.cumulativeFeeLocked(p, 5, 100, &total)
		e.mu.Unlock()
		if fee != .5 || source != "estimated" || p.FilledCommission != 3.5 || len(e.accountingIssues) == 0 {
			t.Errorf("total=%v: unknown old fee attributed to new fill: fee=%v source=%s cumulative=%v holds=%v", total, fee, source, p.FilledCommission, e.accountingIssues)
		}
	}
}

func TestFeeAttributionRegressionLegacyPrefixCannotConfirmIncrement(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.cost = execution.CostModel{CommissionPct: .001}
	p := &PendingOrder{OrderID: "legacy", Ticker: "A", Shares: 10, Filled: 10}
	reported := 2.
	e.mu.Lock()
	fee, source := e.cumulativeFeeLocked(p, 5, 100, &reported)
	e.mu.Unlock()
	if fee != .5 || source != "estimated" || p.FilledCommission != .5 || len(e.accountingIssues) == 0 {
		t.Fatalf("entire legacy cumulative fee assigned to last fill: %v %s %+v", fee, source, p)
	}
}

func TestFeeAttributionRegressionExecutedPriceNotRepricedForCommission(t *testing.T) {
	for _, buy := range []bool{true, false} {
		e := recoveryEngine(t, "", &fakeBroker{}, nil)
		e.cost = execution.CostModel{CommissionPct: .001, SpreadPct: .01, SlippagePct: .02}
		p := &PendingOrder{Ticker: "A", IsBuy: buy, Shares: 10, Filled: 10}
		e.mu.Lock()
		fee, source := e.cumulativeFeeLocked(p, 10, 100, nil)
		e.mu.Unlock()
		if fee != 1 || source != "estimated" {
			t.Errorf("buy=%v: fee=%v, expected RUB 1 from actual RUB 1000 notional", buy, fee)
		}
	}
}

func TestFeeAttributionRegressionLateNanorubleRevisionIsObserved(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	p := &PendingOrder{Ticker: "A", OrderID: "nano", Shares: 10, Filled: 10, FilledCommission: 1, FeeSource: "broker"}
	reported := 1.000000001
	e.mu.Lock()
	fee, _ := e.cumulativeFeeLocked(p, 0, 0, &reported)
	e.mu.Unlock()
	if fee != 0 || p.FilledCommission != 1 || len(e.accountingIssues) == 0 {
		t.Fatal("broker money revision hidden by micro-ruble tolerance")
	}
}

func TestFeeAttributionRegressionSmallDecreaseCannotBecomeNewFee(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.cost = execution.CostModel{CommissionPct: .001}
	p := &PendingOrder{Ticker: "A", OrderID: "decrease", Shares: 10, Filled: 10, FilledCommission: 1, FeeSource: "broker"}
	reported := .999999999
	e.mu.Lock()
	fee, source := e.cumulativeFeeLocked(p, 5, 100, &reported)
	e.mu.Unlock()
	if fee != .5 || source != "estimated" || p.FilledCommission != 1.5 || len(e.accountingIssues) == 0 {
		t.Fatal("small cumulative decrease was assigned to new execution")
	}
}

func TestFeeAttributionRegressionCorrectionCannotCreateProfitInNextPosition(t *testing.T) {
	store, err := trades.NewStore(filepath.Join(t.TempDir(), "history"))
	if err != nil {
		t.Fatal(err)
	}
	e := recoveryEngine(t, "", &fakeBroker{}, store)
	e.cost = execution.CostModel{CommissionPct: .001}
	at := time.Now().Add(-time.Hour)
	apply := func(buy bool, fee float64, source string, when time.Time) {
		e.fillMu.Lock()
		defer e.fillMu.Unlock()
		e.applyFillSerial("A", buy, 5, 100, fee, "fixture", "", nil, when, true, source)
	}
	// The first half of the still-working buy has already been sold. A late
	// cumulative report covers both this closed life and the next fill.
	apply(true, 1, "estimated", at)
	apply(false, 0, "broker", at.Add(time.Minute))
	p := &PendingOrder{OrderID: "continuing-buy", Ticker: "A", IsBuy: true, Shares: 10, Filled: 10, FilledNotional: 1000, FilledCommission: 1, FeeSource: "estimated"}
	zero := 0.
	e.mu.Lock()
	fee, source := e.cumulativeFeeLocked(p, 5, 100, &zero)
	e.mu.Unlock()
	apply(true, fee, source, at.Add(2*time.Minute))
	apply(false, 0, "broker", at.Add(3*time.Minute))
	all, err := store.All()
	if err != nil || len(all) != 2 {
		t.Fatalf("missing lifecycle outcomes: %+v %v", all, err)
	}
	for _, tr := range all {
		if tr.ExitTime == at.Add(3*time.Minute).Format(time.RFC3339Nano) {
			if math.Abs(tr.PnL+.5) > 1e-12 || tr.CommissionSource != "estimated_or_unknown" || tr.AccountingIssue == "" {
				t.Fatalf("earlier fee refund created profit in unrelated position: %+v", tr)
			}
		} else if tr.ExitTime != at.Add(time.Minute).Format(time.RFC3339Nano) || tr.PnL != -1 {
			t.Fatal("previous closed fact was rewritten")
		}
	}
}

package main

import (
	"fmt"
	"sync/atomic"
	"time"
	"tradertip/internal/trades"
)

var outcomeFixtureOrder atomic.Uint64

// Declared before the synthetic fill, never reconstructed from account history.
// Caller owns fillMu, as with the production recorded-fill transaction.
func (e *Engine) fixtureNativeFill(ticker string, buy bool, shares int, price, fee float64, reason, strategy string, strats []float64, at time.Time, noShort bool, decision *trades.EntryDecision) {
	o := &orderFillEvidence{OrderID: fmt.Sprintf("declared-fixture-%d", outcomeFixtureOrder.Add(1)), Ticker: ticker, Buy: buy, RequestedShares: shares, CumulativeShares: shares, CumulativeNotional: price * float64(shares), CumulativeCommission: fee, EntryDecision: trades.CopyEntryDecision(decision)}
	if decision != nil {
		o.PolicyID, o.PolicyContextID = decision.PolicyID, decision.PolicyContextID
	}
	e.applyFillRecordedSerial(ticker, buy, shares, price, fee, reason, strategy, strats, at, noShort, "broker", o)
}

// This test-only builder records explicitly declared synthetic executions.
// It must never be applied to imported or real historical observations.
func syntheticOutcomeCash(tr trades.Trade) trades.Trade {
	entry, e1 := time.Parse(time.RFC3339Nano, tr.EntryTime)
	exit, e2 := time.Parse(time.RFC3339Nano, tr.ExitTime)
	if e1 != nil || e2 != nil {
		panic("synthetic execution clock unavailable")
	}
	tr.CashFlow = trades.NewLifecycleCash(tr.Ticker, tr.IsShort, 0, 0)
	source := "estimated"
	if tr.CommissionSource == "broker" {
		source = "broker"
	}
	for i, leg := range []struct {
		price, fee float64
		at         time.Time
	}{{tr.EntryPrice, tr.Commission / 2, entry}, {tr.ExitPrice, tr.Commission - tr.Commission/2, exit}} {
		event := trades.LifecycleCashEvent{Entry: i == 0, Shares: tr.Qty, OriginalShares: tr.Qty, Price: leg.price, Fee: leg.fee, OriginalFee: leg.fee, FeeSource: source, At: leg.at.Format(time.RFC3339Nano), OrderID: tr.ID + []string{"-entry", "-exit"}[i], RequestedShares: tr.Qty, CumulativeShares: tr.Qty, CumulativeNotional: leg.price * float64(tr.Qty)}
		if err := tr.CashFlow.Record(event); err != nil {
			panic(err)
		}
	}
	tr.PnLPctBasis = trades.LifecycleNotionalReturn
	return tr
}

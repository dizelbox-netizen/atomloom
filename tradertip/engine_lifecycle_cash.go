package main

import (
	"time"

	"tradertip/internal/trades"
)

// Called with mu inside fillMu, immediately alongside each allocated ledger
// delta. Aggregates are independent of the remaining-position average.
func (e *Engine) recordLifecycleCashLocked(ticker string, lp *ledgerPos, short, entry bool, shares int, price, fee float64, originalShares int, originalFee float64, source string, at time.Time, order *orderFillEvidence) {
	if lp.cashFlow == nil {
		seed := lp.qty
		if seed < 0 {
			seed = -seed
		}
		lp.cashFlow = trades.NewLifecycleCash(ticker, short, seed, lp.opened)
		// Preserve the known saved fee total without inventing missing executions.
		lp.cashFlow.SeedFeesRub = lp.commission
		if lp.commission != 0 || lp.realized != 0 {
			lp.cashFlow.Issue = "prior_lifecycle_cash_unavailable"
		}
		if lp.cashFlow.Seal() != nil {
			e.accountingHaltLocked(ticker, "invalid legacy lifecycle cash seed")
		}
	}
	event := trades.LifecycleCashEvent{Entry: entry, Shares: shares, OriginalShares: originalShares, Price: price, Fee: fee, OriginalFee: originalFee, FeeSource: source, At: at.Format(time.RFC3339Nano)}
	if order != nil {
		event.OrderID, event.RequestedShares, event.CumulativeShares, event.CumulativeNotional = order.OrderID, order.RequestedShares, order.CumulativeShares, order.CumulativeNotional
	}
	if err := lp.cashFlow.Record(event); err != nil {
		e.accountingHaltLocked(ticker, "invalid lifecycle cash execution; actual position preserved")
	}
}

func (e *Engine) checkLifecycleCashLocked(ticker string, lp *ledgerPos, at time.Time) {
	if lp == nil || lp.cashFlow == nil || lp.qty == 0 {
		return
	}
	remaining := lp.qty
	if remaining < 0 {
		remaining = -remaining
	}
	if err := lp.cashFlow.Position(ticker, lp.qty < 0, lp.opened, remaining, lp.avg, lp.realized, lp.commission, at); err != nil {
		e.accountingHaltLocked(ticker, "lifecycle cash differs from position; actual amounts preserved")
	}
}

func (e *Engine) restoreLifecycleCashLocked() {
	for ticker, lp := range e.ledger {
		e.checkLifecycleCashLocked(ticker, lp, time.Now())
	}
}

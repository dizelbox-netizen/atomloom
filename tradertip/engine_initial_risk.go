package main

import (
	"time"

	"tradertip/internal/trades"
)

// Capture each entered long execution from its original consumed order plan.
// Current/trailing stops are deliberately not inputs to this denominator.
// Caller owns mu within fillMu, before the same ledger checkpoint is written.
func (e *Engine) recordInitialLongRiskLocked(ticker string, lp *ledgerPos, previousQty, shares int, price float64, at time.Time, order *orderFillEvidence) {
	if lp.initialRisk == nil {
		lp.initialRisk = &trades.InitialRiskBasis{Schema: trades.InitialRiskSchema, Convention: trades.InitialRiskConvention, Ticker: ticker}
		if lp.opened != shares || previousQty < 0 {
			lp.initialRisk.Issue = "prior_entry_risk_unavailable"
		}
	} else if lp.initialRisk.Integrity(ticker, lp.initialRisk.OpenedShares, at) != nil {
		e.accountingHaltLocked(ticker, "invalid original initial-risk record; financial fill preserved")
		return // Never reseal a corrupted saved source into valid provenance.
	}
	b := lp.initialRisk
	b.OpenedShares = lp.opened
	issue := ""
	if previousQty < 0 {
		issue = "reversal_risk_unavailable"
	} else if order == nil {
		issue = "original_order_sizing_unavailable"
	} else if len(b.Legs) >= trades.MaxInitialRiskLegs {
		issue = "initial_risk_evidence_over_budget"
	} else {
		leg := trades.InitialRiskLeg{OrderID: order.OrderID, At: at.Format(time.RFC3339Nano), Shares: shares, RequestedShares: order.RequestedShares,
			CumulativeShares: order.CumulativeShares, CumulativeNotional: order.CumulativeNotional, LimitPrice: order.SizingLimitPrice, StopDist: order.SizingStopDist, FillPrice: price}
		value, err := leg.NominalRisk()
		if err != nil || !fillNumber(b.NominalRub+value) {
			issue = "positive_original_nominal_risk_unavailable"
		} else {
			b.Legs = append(b.Legs, leg)
			b.NominalRub += value
		}
	}
	if b.Issue == "" {
		b.Issue = issue
	}
	if b.Seal() != nil || b.Integrity(ticker, lp.opened, at) != nil {
		e.accountingHaltLocked(ticker, "invalid execution initial-risk source; financial fill preserved")
	}
}

func (e *Engine) restoreInitialRiskLocked() {
	for ticker, lp := range e.ledger {
		if lp == nil || lp.initialRisk == nil {
			continue
		}
		if lp.qty <= 0 || lp.initialRisk.Integrity(ticker, lp.opened, time.Now()) != nil {
			e.accountingHaltLocked(ticker, "invalid saved initial-risk source; reductions remain available")
		}
	}
}

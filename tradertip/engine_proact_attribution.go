package main

import (
	"time"
	"tradertip/internal/filljournal"
	"tradertip/internal/proactive"
)

// Empty metadata is legacy/unknown, never inferred from another order's ticker.
func validProactiveAttribution(branch string, multiplier float64) bool {
	return filljournal.ValidProactive(branch, multiplier)
}

// Caller holds e.mu. Only a position's opening fill may establish its branch;
// additional fills/orders cannot relabel an existing position's outcome.
func (e *Engine) stampProactiveFillLocked(ticker string, buy bool, shares int, lp *ledgerPos, order *orderFillEvidence, at time.Time) {
	delete(e.cfg.ProactBranches, ticker)
	delete(e.cfg.ProactExits, ticker)
	if order == nil {
		return
	}
	if order.OrderID == "" || order.Ticker != ticker || order.Buy != buy ||
		order.CumulativeShares < shares || !validProactiveAttribution(order.ProactBranch, order.ProactMul) {
		e.accountingHaltLocked(ticker, "invalid order strategy attribution; reconciliation required")
		return
	}
	lp.proactBranch, lp.proactMul = order.ProactBranch, order.ProactMul
	if order.ProactExit != nil {
		if !order.ProactExit.Matches(ticker, order.ProactBranch, buy, at) {
			e.accountingHaltLocked(ticker, "invalid original proactive exit attribution")
			return
		}
		lp.proactExit = proactive.CopyEntryExit(order.ProactExit)
		if e.cfg.ProactExits == nil {
			e.cfg.ProactExits = map[string]*proactive.EntryExit{}
		}
		e.cfg.ProactExits[ticker] = proactive.CopyEntryExit(lp.proactExit)
	}
	if order.ProactBranch != "" {
		if e.cfg.ProactBranches == nil {
			e.cfg.ProactBranches = map[string]string{}
		}
		e.cfg.ProactBranches[ticker] = order.ProactBranch
	}
}

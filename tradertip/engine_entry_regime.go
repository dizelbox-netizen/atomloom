package main

import (
	"fmt"
	"time"
)

// A historical-regime veto applies to increasing a long position. It never
// prevents selling a long or covering an existing short. Legacy files without
// causal metadata are diagnostics only in the AI2 strategy providers.
func (e *Engine) checkHistoricalRegime(a Action, now time.Time) error {
	if !a.IsBuy || e.ai2Store == nil {
		return nil
	}
	e.mu.Lock()
	q := 0
	if p := e.ledger[a.Ticker]; p != nil {
		q = p.qty
	}
	e.mu.Unlock()
	if q < 0 && a.Shares <= -q {
		return nil
	}
	return e.historicalLongEntryIssue(a.Ticker, now)
}

// Shared denial for an increasing long. Preparation has no sized Action, so
// classify reductions before calling this helper. It grants no entry authority.
func (e *Engine) historicalLongEntryIssue(ticker string, now time.Time) error {
	if e.ai2Store == nil {
		return nil
	}
	return historicalLongEntryVeto(ticker, e.ai2Store.RecommendationByTickerAt(ticker, now), now)
}

// Pure existing veto semantics. Cached diagnostics can deny an advisory entry;
// they never grant execution authority or require a source reload.
func historicalLongEntryVeto(ticker string, r *AI2Rec, now time.Time) error {
	if r == nil || r.SchemaVersion != "causal-v2" || r.ExecutionApproval != "approved" {
		return nil
	}
	if r.NoBuy {
		if now.Before(r.AsOf) || !now.Before(r.ValidUntil) {
			return &historicalLongEntryVetoError{cause: fmt.Errorf("%s: no-buy decision requires a fresh forecast", ticker)}
		}
		return &historicalLongEntryVetoError{cause: fmt.Errorf("%s: historical regime forbids new long entries: %s", ticker, r.NoBuyReason)}
	}
	return nil
}

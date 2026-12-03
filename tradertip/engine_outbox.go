package main

import (
	"errors"
	"log"
	"os"
	"time"

	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

const closedTradePublicationPendingReason = "closed trade publication pending"

// Retry before reading prices or the broker balance. Either dependency can
// stop the cycle before its usual checkpoint.
func (e *Engine) retryPendingClosedTrades() {
	e.mu.Lock()
	pending := len(e.closedOutbox) != 0
	e.mu.Unlock()
	if pending {
		e.saveState()
	}
}

// Closed trades are published only after the same checkpoint has recorded the
// new position and consumed order quantity. A crash between publication and
// acknowledgement replays the SAME trade ID and exit date into trades.Store.
// Caller holds fillMu, never e.mu. Financial admission precedes the outbox
// acknowledgement, including recovery. Research callbacks are not replayed.
func (e *Engine) flushClosedOutboxSerial() bool {
	return e.flushClosedOutboxOriginSerial("OUTBOX")
}

func (e *Engine) flushClosedOutboxOriginSerial(origin string) bool {
	if e.fillRecoveryBlocked() {
		return false
	}
	e.mu.Lock()
	pending := append(e.closedOutbox[:0:0], e.closedOutbox...)
	store, provider, policyRequired := e.trades, e.tuneP, e.policyRequired
	e.mu.Unlock()
	if len(pending) == 0 {
		return true
	}
	// Keep the checkpoint intact when its execution clock is ahead of this
	// process. Neither history nor any financial consumer can use it yet.
	now := time.Now()
	for _, closed := range pending {
		if exit, err := time.Parse(time.RFC3339Nano, closed.ExitTime); err == nil && exit.After(now) {
			return false
		}
	}
	if store == nil {
		e.mu.Lock()
		e.accountingHaltLocked("*", "closed-trade outbox has no history store")
		e.mu.Unlock()
		return false
	}
	reporter, _ := provider.(tune.FinancialTradeReporter)
	for _, closed := range pending {
		if err := store.Add(closed); err != nil {
			var pathError *os.PathError
			var linkError *os.LinkError
			if errors.As(err, &pathError) || errors.As(err, &linkError) {
				// The saved outbox already holds new entries until this
				// publication and its adaptive intake can be retried.
				log.Printf("[trades] запись закрытия отложена: %v", err)
				return false
			}
			e.mu.Lock()
			e.accountingHaltLocked(closed.Ticker, "cannot publish closed trade: "+err.Error())
			e.mu.Unlock()
			return false
		}
		// Store publication alone does not deliver a late outcome outside the
		// startup history window. Keep the original outbox pending until its
		// adaptive intake and independent financial hold have been applied.
		// Duplicate delivery is checked by the controller, not learned twice.
		if e.accountAdaptiveOutcomeOrigin(closed, origin) == "outcome_not_available" {
			return false // The clock can move between preflight and publication.
		}
		if reporter != nil || provider == nil && policyRequired {
			at := time.Now()
			reason := trades.LearningOutcomeExclusion(closed, at)
			if reason == "outcome_not_available" {
				return false
			}
			if reason == "" && (reporter == nil || !e.reportPolicyTrade(reporter, closed, at)) {
				return false
			}
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closedOutbox = nil
	if err := e.saveStateLocked(false, nil); err != nil {
		e.closedOutbox = pending
		return false
	}
	return true
}

func (e *Engine) reportPolicyTrade(reporter tune.FinancialTradeReporter, closed trades.Trade, at time.Time) bool {
	err := reporter.ReportTrade(closed, at)
	if err != nil {
		log.Printf("[auto-tune] trade outcome rejected: %v", err)
		e.HoldNewEntries("financial outcome reporter rejected history: " + err.Error())
	}
	e.latchPolicyFailure(reporter)
	return err == nil
}

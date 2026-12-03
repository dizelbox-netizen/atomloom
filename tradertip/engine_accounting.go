package main

// Accounting holds do not expire with an order retry cooldown. Reconciliation is
// an explicit operation; a restart or a winning trade cannot clear an incident.
import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"
)

var errWorkingOrderSyncPending = errors.New("сверка рабочих заявок с брокером ещё не завершена")

type accountingHold struct {
	Version               int                            `json:"version,omitempty"`
	Sequence              int                            `json:"sequence,omitempty"`
	Previous              string                         `json:"previous,omitempty"`
	Digest                string                         `json:"digest,omitempty"`
	Cause                 string                         `json:"cause,omitempty"`
	Uncertain             bool                           `json:"uncertain_order,omitempty"`
	Ticker                string                         `json:"ticker"`
	Reason                string                         `json:"reason"`
	At                    time.Time                      `json:"at"`
	Resolution            *quantityReconciliation        `json:"quantityResolution,omitempty"`
	AdaptiveResolution    *adaptiveAttributionResolution `json:"adaptiveAttributionResolution,omitempty"`
	StartupReadResolution *startupReadResolution         `json:"startupReadResolution,omitempty"`
}

func appendAccountingJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return appendAccountingBytes(path, append(b, '\n'))
}

func appendAccountingBytes(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if n, err := f.Write(b); err != nil {
		return err
	} else if n != len(b) {
		return io.ErrShortWrite
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	// Persist the directory entry as well as bytes, including a newly created journal.
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

// Caller holds e.mu. The append-only sidecar survives a crash before saveState.
func (e *Engine) accountingHaltLocked(ticker, reason string) {
	e.ensureAccountingOriginalLocked()
	if e.accountingIssues == nil {
		e.accountingIssues = make(map[string]string)
	}
	if e.accountingIssues[ticker] != "" {
		// Source initialization may have just latched a generic unknown-order
		// restriction. Keep the actual triggering failure in trade diagnostics
		// as well, without clearing uncertainty or rewriting its bad source.
		if ticker == "*" && e.accountingIssues[ticker] == accountingSourceUnknownReason && reason != "" && reason != accountingSourceUnknownReason {
			combined := reason + "; " + accountingSourceUnknownReason
			if len(combined) <= 8192 {
				e.accountingIssues[ticker] = combined
			}
		}
		return
	}
	err := e.appendOriginalAccountingLocked(accountingHold{Ticker: ticker, Reason: reason, At: time.Now().UTC()})
	e.accountingIssues[ticker] = reason
	log.Printf("[accounting] %s: %s; new entries halted", ticker, reason)
	if err != nil {
		log.Printf("[accounting] CRITICAL: cannot persist reconciliation hold: %v", err)
	}
}

func (e *Engine) restoreAccountingHolds() {
	if e.statePath == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.reloadAccountingOriginalLocked()
}

// Evidence includes the fee source; estimates are never broker confirmations.
func (e *Engine) appendFillLocked(ticker string, buy bool, shares int, price, fee float64, feeSource, reason string, at time.Time, order *orderFillEvidence) error {
	if e.statePath == "" {
		return nil
	}
	record := fillJournalRecord{Ticker: ticker, Buy: buy, Shares: shares, Price: price, Fee: fee, FeeSource: feeSource, Reason: reason, At: at, Order: order}
	if order != nil {
		record.Version = 1
	}
	if err := record.validate(); err != nil {
		return err
	}
	return e.appendCheckpointedFillLocked(record)
}

// Last common boundary for engine, agent and manual requests. A disputed cash
// balance blocks entries across the account. Existing exposure may be reduced.
func (e *Engine) checkAccountingOrder(a Action) error {
	_, err := e.checkAccountingOrderObserved(a, false, "")
	return err
}

// During exit cancellation the original requested size is deliberately stale:
// confirmed late fills are applied before the final reduction is bounded. At
// that intermediate point reject uncertain orders, while financial-only holds
// remain latched. The resized submission still passes checkAccountingOrder.
func (e *Engine) checkAccountingUncertainty(ticker string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.checkAccountingUncertaintyLocked(ticker)
}

func (e *Engine) checkAccountingUncertaintyLocked(ticker string) error {
	if e.workingSyncPending {
		return errWorkingOrderSyncPending
	}
	_ = e.checkPendingStateLocked()
	if e.orderUncertainLocked(ticker) {
		issues, uncertain := e.accountingOrderViewLocked()
		_, err := evaluateAccountingOrder(Action{Ticker: ticker}, 0, issues, uncertain)
		return err
	}
	return nil
}

func (e *Engine) uncertainExecutionLocked(ticker, requestID string) {
	e.ensureAccountingOriginalLocked()
	reason := "uncertain broker submission " + requestID + "; reconcile orders and positions"
	if e.uncertainTickers == nil {
		e.uncertainTickers = map[string]bool{}
	}
	if e.accountingIssues == nil {
		e.accountingIssues = map[string]string{}
	}
	latched := e.accountingIssues[ticker]
	if latched == "" {
		latched = reason
	}
	err := e.appendOriginalAccountingLocked(accountingHold{Ticker: ticker, Reason: latched, Cause: reason, At: time.Now().UTC(), Uncertain: true})
	e.accountingIssues[ticker], e.uncertainTickers[ticker] = latched, true
	if err != nil {
		log.Printf("[accounting] cannot persist uncertain request: %v", err)
	}
}

// Before accepting a changed broker snapshot, retain both versions. A position
// snapshot cannot reconstruct an execution price, fee or realized result.
func (e *Engine) recordPositionDiscrepancyLocked(ticker string, lp *ledgerPos, qty int, average float64) {
	e.suspendExitLocked(ticker, "broker position changed without matching executions; reconcile first")
	e.accountingHaltLocked(ticker, "position differs from checkpoint; execution history must be reconciled")
	e.uncertainExecutionLocked(ticker, "position/execution-discrepancy")
	if e.statePath == "" {
		return
	}
	if err := appendAccountingJSON(e.statePath+".reconciliation.jsonl", struct {
		Ticker             string    `json:"ticker"`
		At                 time.Time `json:"at"`
		PreviousQty        int       `json:"previous_qty"`
		PreviousAverage    float64   `json:"previous_average"`
		PreviousRealized   float64   `json:"previous_realized"`
		PreviousCommission float64   `json:"previous_commission"`
		BrokerQty          int       `json:"broker_qty"`
		BrokerAverage      float64   `json:"broker_average"`
	}{ticker, time.Now().UTC(), lp.qty, lp.avg, lp.realized, lp.commission, qty, average}); err != nil {
		e.accountingHaltLocked("*", "cannot preserve reconciliation evidence: "+err.Error())
	}
}

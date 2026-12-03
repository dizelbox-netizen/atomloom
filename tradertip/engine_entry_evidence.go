package main

import (
	"fmt"
	"math"
	"time"

	"tradertip/internal/broker"
)

type entryLedgerEvidence struct {
	quantity                      int
	average, commission, realized float64
	version                       positionVersion
}

// Scale the tightest existing positive owner bound. An absent bound is never
// filled with a convenient default; callers validate both configured fractions.
func entryCapitalFraction(order, position float64) float64 {
	if order > 0 && position > 0 {
		return math.Min(order, position)
	}
	if order > 0 {
		return order
	}
	return position
}

// Private, detached evidence of one completed broker preflight. It cannot be
// supplied by an API client, model or strategy and never grants trading rights.
type brokerEntryEvidence struct {
	owner                           *Engine // private receipt ownership, never serialized
	accountingChecks                []accountingControlRead
	kellyChecks                     []kellyEntryCheck // request-owned under orderMu, immutable after adapter return
	kellySources                    map[string]string
	kellySourceBytes                int
	kellyIssue                      string
	preflight                       *entryPreflightObservation
	checks                          []entryEvidenceCheck   // owned snapshots; guarded by Engine.mu
	adaptiveChecks                  []adaptiveCapitalCheck // original state at each independent cap recheck
	captureIssue                    string
	ticker                          string
	buy                             bool
	shares                          int
	price, upperPrice, baseFraction float64
	stopDist                        float64
	startedAt                       time.Time
	account                         broker.AccountSnapshot
	quotes                          []broker.Quote
	positionEpoch                   uint64
	positionRunID                   string
	ledger                          map[string]entryLedgerEvidence
}

// Caller holds mu. Include flat tombstones and revisions: a close/reopen with
// unchanged final quantity must still invalidate the old capital observation.
func (e *Engine) entryEvidenceLedgerLocked() (map[string]entryLedgerEvidence, error) {
	result := make(map[string]entryLedgerEvidence, len(e.ledger))
	for ticker, p := range e.ledger {
		if p == nil {
			return nil, fmt.Errorf("invalid local ledger for broker evidence")
		}
		result[ticker] = entryLedgerEvidence{p.qty, p.avg, p.commission, p.realized, e.positionVersions[ticker]}
	}
	return result, nil
}

func (b *brokerEntryEvidence) validate(a Action, now time.Time) error {
	if b == nil || b.ticker != a.Ticker || b.buy != a.IsBuy || b.shares != a.Shares || b.price != a.Price || b.stopDist != a.StopDist ||
		b.shares <= 0 || b.price <= 0 || b.upperPrice < b.price || math.IsNaN(b.upperPrice) || math.IsInf(b.upperPrice, 0) ||
		b.baseFraction < 0 || b.baseFraction > 1 || math.IsNaN(b.baseFraction) || math.IsInf(b.baseFraction, 0) ||
		b.account.Valuation != "broker_market" || b.account.Equity <= 0 || b.ledger == nil || len(b.quotes) == 0 {
		return fmt.Errorf("verified broker evidence does not match this entry")
	}
	if b.preflight != nil && b.preflight.Schema == entryPreflightRunSchema && !validPositionRunID(b.positionRunID) {
		return fmt.Errorf("native broker evidence runtime identity unavailable")
	}
	if b.startedAt.IsZero() || now.Before(b.startedAt) || now.Sub(b.startedAt) > broker.AccountSnapshotTTL {
		return fmt.Errorf("broker preflight observation expired or clock moved backwards")
	}
	if err := b.account.Validate(now); err != nil {
		return err
	}
	for _, quote := range b.quotes {
		if !broker.ValidEntryQuote(quote, now) {
			return fmt.Errorf("broker quote used by entry preflight is no longer fresh")
		}
	}
	return nil
}

// Repeat independently of adaptive scaling. Reads no endpoint and never
// refreshes timestamps: an expired preflight requires a new decision/check.
func (e *Engine) checkBrokerEntryEvidence(a Action, basis *brokerEntryEvidence, now time.Time) error {
	return e.checkBrokerEntryEvidenceWithClock(a, basis, func() time.Time { return now })
}

// Production dispatch samples the server clock after obtaining the state lock.
func (e *Engine) checkCurrentBrokerEntryEvidence(a Action, basis *brokerEntryEvidence) error {
	return e.checkBrokerEntryEvidenceWithClock(a, basis, time.Now)
}

func (e *Engine) checkBrokerEntryEvidenceWithClock(a Action, basis *brokerEntryEvidence, clock func() time.Time) error {
	return e.checkBrokerEntryEvidenceObservedWithClock(a, basis, clock, nil)
}

func (e *Engine) checkBrokerEntryEvidenceObservedWithClock(a Action, basis *brokerEntryEvidence, clock func() time.Time, observed **entryEvidenceCheck) error {
	if basis == nil {
		if _, required := e.br.(broker.AccountSnapshotter); required {
			return fmt.Errorf("verified broker entry evidence required")
		}
		return nil // existing deterministic test/replay contract
	}
	if basis.owner != e {
		return fmt.Errorf("broker entry evidence belongs to another runtime")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	at := clock()
	check := entryEvidenceCheck{At: at, Action: financialAction(a), PositionEpoch: e.positionEpoch, PositionRunID: e.positionSigner.prefix, Outcome: "allowed"}
	if basis.preflight != nil {
		ledger, err := e.entryEvidenceLedgerLocked()
		if err != nil {
			check.Issue = "current_ledger_unavailable"
		} else {
			check.Ledger = preflightLedger(ledger)
			if check.Ledger == nil {
				check.Issue = "current_ledger_over_budget"
			}
		}
		defer func() {
			if observed != nil {
				copy := check
				*observed = &copy
			}
			if len(basis.checks) >= maxEntryEvidenceChecks {
				basis.captureIssue = "entry_checks_over_budget"
				return
			}
			basis.checks = append(basis.checks, check)
		}()
	}
	if err := basis.validate(a, at); err != nil {
		check.Outcome = "basis_invalid"
		return fmt.Errorf("entry denied by broker evidence: %w", err)
	}
	stop := entryStopObservation{}
	if err := e.checkEntryStopRiskObserved(a, basis.account.Equity, &stop); err != nil {
		check.StopRisk = &stop
		check.Outcome = "stop_risk_denied"
		return err
	}
	check.StopRisk = &stop
	if !validPositionRunID(basis.positionRunID) || !e.positionSigner.ready || e.positionSigner.prefix != basis.positionRunID ||
		e.positionEpoch != basis.positionEpoch || len(e.ledger) != len(basis.ledger) {
		check.Outcome = "ledger_changed"
		return fmt.Errorf("local accounting changed after broker preflight")
	}
	for ticker, expected := range basis.ledger {
		p := e.ledger[ticker]
		if p == nil || (entryLedgerEvidence{p.qty, p.avg, p.commission, p.realized, e.positionVersions[ticker]}) != expected {
			check.Outcome = "ledger_changed"
			return fmt.Errorf("local accounting changed after broker preflight")
		}
	}
	return nil
}

// Independent of strategy scaling and rechecked after the durable intent.
// A zero distance remains unspecified for legacy/manual orders; it grants no
// risk or LIVE approval. Risk reductions do not acquire an entry-sizing gate.
func (e *Engine) checkEntryStopRisk(a Action, equity float64) error {
	return e.checkEntryStopRiskObserved(a, equity, nil)
}

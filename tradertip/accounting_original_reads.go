package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

type accountingControlRead struct {
	PositionRunID                      string               `json:",omitempty"`
	Position                           *cycleLedgerPosition `json:",omitempty"`
	PositionEpoch                      uint64               `json:",omitempty"`
	Schema, Stage                      string
	StartedAt, CapturedAt, CompletedAt time.Time
	Action                             entryFinancialAction
	Held                               int
	State                              *accountingSafetyState
	Source                             *accountingOriginalRef `json:",omitempty"`
	Outcome                            string
	Issue, SourceIssue                 string `json:",omitempty"`
}

func evaluateAccountingOrder(a Action, held int, issues map[string]string, uncertain map[string]bool) (string, error) {
	if uncertain["*"] || uncertain[a.Ticker] {
		return "uncertain_denied", fmt.Errorf("%s: unresolved broker order; another order could duplicate exposure", a.Ticker)
	}
	if len(issues) == 0 {
		return "allowed_no_hold", nil
	}
	if a.Shares > 0 && ((held > 0 && !a.IsBuy && a.Shares <= held) || (held < 0 && a.IsBuy && a.Shares <= -held)) {
		return "allowed_reduction", nil
	}
	keys := make([]string, 0, len(issues))
	for ticker := range issues {
		keys = append(keys, ticker)
	}
	sort.Strings(keys)
	return "entry_denied", fmt.Errorf("account requires reconciliation: %s: %s", keys[0], issues[keys[0]])
}

func (e *Engine) accountingReferenceAtReadLocked(state *accountingSafetyState) (*accountingOriginalRef, string) {
	j := e.accountingOriginal
	if j == nil || j.failed {
		return nil, "original_hold_source_unavailable"
	}
	actual, err := json.Marshal(state)
	ref := j.reference()
	if err != nil || adaptiveSourceHash(actual) != ref.StateSHA256 {
		return nil, "checkpoint_or_unobserved_restrictions_not_in_original_prefix"
	}
	return ref, ""
}

func (e *Engine) checkAccountingOrderObserved(a Action, capture bool, stage string) (*accountingControlRead, error) {
	started := time.Now()
	e.mu.Lock()
	if e.workingSyncPending {
		e.mu.Unlock()
		return nil, errWorkingOrderSyncPending
	}
	if ad := e.adaptiveSource(); ad != nil {
		ad.mu.Lock()
		failed := ad.sourceErr
		ad.mu.Unlock()
		if failed {
			e.holdAdaptiveReviewLocked()
		}
	}
	_ = e.checkPendingStateLocked()
	held := 0
	if p := e.ledger[a.Ticker]; p != nil {
		held = p.qty
	}
	issues, uncertain := e.accountingOrderViewLocked()
	code, err := evaluateAccountingOrder(a, held, issues, uncertain)
	if !capture {
		e.mu.Unlock()
		return nil, err
	}
	r := &accountingControlRead{Schema: "consumed-independent-hold-v3-run-position", Stage: stage, StartedAt: started, PositionRunID: e.positionSigner.prefix,
		Action: financialAction(a), Held: held, Outcome: code}
	position := cycleLedgerPosition{Quantity: held}
	if p := e.ledger[a.Ticker]; p != nil {
		version := e.positionVersions[a.Ticker]
		position = cycleLedgerPosition{held, p.avg, p.commission, p.realized, version.Life, version.Revision}
	}
	r.Position, r.PositionEpoch = &position, e.positionEpoch
	var stateErr error
	r.State, stateErr = e.accountingSafetyCheckpointLocked()
	if stateErr != nil {
		r.Issue = "original_restriction_state_unavailable"
	} else {
		e.addPendingAccountingHoldsLocked(r.State)
		r.Source, r.SourceIssue = e.accountingReferenceAtReadLocked(r.State)
	}
	r.CapturedAt = time.Now()
	e.mu.Unlock()
	r.CompletedAt = time.Now()
	return r, err
}

func verifyAccountingControlRead(r accountingControlRead) error {
	if r.Schema != "consumed-independent-hold-v1" && r.Schema != "consumed-independent-hold-v2-position" && r.Schema != "consumed-independent-hold-v3-run-position" || r.Stage == "" || len(r.Stage) > 64 || r.Issue != "" ||
		r.StartedAt.IsZero() || r.CapturedAt.Before(r.StartedAt) || r.CompletedAt.Before(r.CapturedAt) || r.State == nil || validateAccountingSafetyState(r.State) != nil {
		return fmt.Errorf("original independent hold read unavailable or reordered")
	}
	if r.Schema == "consumed-independent-hold-v3-run-position" && !validPositionRunID(r.PositionRunID) || r.Schema != "consumed-independent-hold-v3-run-position" && r.PositionRunID != "" {
		return fmt.Errorf("independent hold runtime identity/schema unavailable")
	}
	if r.Schema == "consumed-independent-hold-v2-position" || r.Schema == "consumed-independent-hold-v3-run-position" {
		if r.Position == nil || r.Position.Quantity != r.Held || !finiteReplay(r.Position.Average) || !finiteReplay(r.Position.Commission) || !finiteReplay(r.Position.Realized) {
			return fmt.Errorf("independent hold read position unavailable or inconsistent")
		}
	} else if r.Position != nil || r.PositionEpoch != 0 {
		return fmt.Errorf("legacy independent hold read supplied unversioned position")
	}
	code, _ := evaluateAccountingOrder(r.Action.action(), r.Held, r.State.Issues, r.State.Uncertain)
	if code != r.Outcome {
		return fmt.Errorf("independent hold read outcome differs from captured inputs")
	}
	if r.Source != nil && (r.SourceIssue != "" || r.Source.LatestAt.After(r.CapturedAt)) {
		return fmt.Errorf("independent hold reference invalid or not yet available")
	}
	return nil
}

// Request-owned receipts; no broker, store or source-file read is introduced
// into final guards. An unavailable origin remains unverified, never invented.
func (e *Engine) checkAccountingOrderEvidence(a Action, basis *brokerEntryEvidence, stage string) error {
	capture := basis != nil && basis.preflight != nil
	r, err := e.checkAccountingOrderObserved(a, capture, stage)
	if !capture {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if r == nil {
		basis.captureIssue = "independent_hold_checks_unavailable_or_over_budget"
		return err
	}
	if len(basis.accountingChecks) >= maxEntryEvidenceChecks || verifyAccountingControlRead(*r) != nil {
		basis.captureIssue = "independent_hold_checks_unavailable_or_over_budget"
		return fmt.Errorf("independent hold checks unavailable or over budget")
	}
	basis.accountingChecks = append(basis.accountingChecks, *r)
	return err
}

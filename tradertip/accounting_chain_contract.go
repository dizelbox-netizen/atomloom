package main

import (
	"fmt"
	"reflect"
	"time"
)

type accountingPairCoverage struct {
	ContractBound, PositionBound, RunIdentityBound, FinalStagesComplete bool
}

func accountingReadPositionMatches(r accountingControlRead, o *entryPreflightObservation) bool {
	return (r.Schema == "consumed-independent-hold-v2-position" || r.Schema == "consumed-independent-hold-v3-run-position") && r.Position != nil &&
		r.PositionEpoch == o.PositionEpoch && *r.Position == o.Ledger[r.Action.Ticker] && r.Held == r.Position.Quantity
}

func accountingReadRunMatches(r accountingControlRead, o *entryPreflightObservation) bool {
	return r.Schema == "consumed-independent-hold-v3-run-position" && o.Schema == entryPreflightRunSchema &&
		sameObservedRun(true, o.PositionRunID, r.PositionRunID)
}

func verifyAccountingPrepared(r entryPreflightRecord) error {
	if r.AccountingRequired == nil {
		if r.AccountingAdapterGuardRequired != nil || r.Preflight != nil && r.Preflight.Schema == entryPreflightRunSchema {
			return fmt.Errorf("independent hold adapter contract has no required declaration")
		}
	} else if !*r.AccountingRequired || r.AccountingAdapterGuardRequired == nil || len(r.AccountingChecks) != 1 {
		return fmt.Errorf("mandatory original independent hold preflight missing")
	}
	if len(r.AccountingChecks) == 0 {
		return nil // explicit legacy absence, not complete source coverage
	}
	if len(r.AccountingChecks) != 1 || r.Preflight == nil {
		return fmt.Errorf("independent hold preparation has repeated or unavailable reads")
	}
	c := r.AccountingChecks[0]
	if (c.Schema == "consumed-independent-hold-v3-run-position") != (r.Preflight.Schema == entryPreflightRunSchema) {
		return fmt.Errorf("independent hold preparation runtime identity/schema differs")
	}
	if verifyAccountingControlRead(c) != nil || c.Stage != "after_broker_evidence" || c.Action != r.Preflight.Action ||
		c.StartedAt.Before(r.Preflight.CompletedAt) || c.CompletedAt.After(r.At) || !accountingOutcomeAllowed(c.Outcome) ||
		c.Held != r.Preflight.Ledger[c.Action.Ticker].Quantity {
		return fmt.Errorf("independent hold preparation differs from original action, position or clocks")
	}
	if r.AccountingRequired != nil && !accountingReadPositionMatches(c, r.Preflight) {
		return fmt.Errorf("mandatory independent hold preparation lacks original position identity")
	}
	if r.Preflight.Schema == entryPreflightRunSchema && !accountingReadRunMatches(c, r.Preflight) {
		return fmt.Errorf("native independent hold preparation lacks original runtime identity")
	}
	return nil
}

func accountingOutcomeAllowed(outcome string) bool {
	return outcome == "allowed_no_hold" || outcome == "allowed_reduction"
}

func sameBoolDeclaration(a, b *bool) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// Pure validation of original request-owned checks. A valid partial unsent
// chain remains partial; a successful effect requires complete allowed guards.
func verifyAccountingPreflightPair(first, last entryPreflightRecord) (accountingPairCoverage, error) {
	coverage := accountingPairCoverage{ContractBound: first.AccountingRequired != nil, PositionBound: true, RunIdentityBound: first.Preflight != nil && first.Preflight.Schema == entryPreflightRunSchema}
	if err := verifyAccountingPrepared(first); err != nil {
		return coverage, err
	}
	if !sameBoolDeclaration(first.AccountingRequired, last.AccountingRequired) ||
		!sameBoolDeclaration(first.AccountingAdapterGuardRequired, last.AccountingAdapterGuardRequired) ||
		len(last.AccountingChecks) > maxEntryEvidenceChecks || len(last.AccountingChecks) < len(first.AccountingChecks) {
		return coverage, fmt.Errorf("independent hold final contract or original prefix differs")
	}
	if len(first.AccountingChecks) == 0 {
		if len(last.AccountingChecks) != 0 {
			return coverage, fmt.Errorf("independent hold final reads lack their prepared prefix")
		}
		coverage.ContractBound, coverage.PositionBound, coverage.RunIdentityBound = false, false, false
		return coverage, nil
	}
	for i, c := range first.AccountingChecks {
		if !reflect.DeepEqual(c, last.AccountingChecks[i]) {
			return coverage, fmt.Errorf("independent hold prepared read replaced during dispatch")
		}
	}
	prior := time.Time{}
	nextStage := "after_broker_evidence"
	denied, sawAdapter := false, false
	for i, c := range last.AccountingChecks {
		if verifyAccountingControlRead(c) != nil || c.Action != first.Preflight.Action || c.Stage != nextStage || denied ||
			!prior.IsZero() && c.StartedAt.Before(prior) || c.CompletedAt.After(last.At) ||
			i > 0 && c.StartedAt.Before(first.At) || last.AdapterCalled && c.CompletedAt.After(last.ResponseAt) {
			return coverage, fmt.Errorf("independent hold final action, stage, clocks or decision differ")
		}
		prior = c.CompletedAt
		if c.Schema == "consumed-independent-hold-v1" && c.Held != first.Preflight.Ledger[c.Action.Ticker].Quantity {
			return coverage, fmt.Errorf("legacy independent hold scalar differs from original position")
		}
		coverage.PositionBound = coverage.PositionBound && accountingReadPositionMatches(c, first.Preflight)
		coverage.RunIdentityBound = coverage.RunIdentityBound && accountingReadRunMatches(c, first.Preflight)
		denied = !accountingOutcomeAllowed(c.Outcome)
		switch c.Stage {
		case "after_broker_evidence":
			nextStage = "pre_dispatch_begin"
		case "pre_dispatch_begin":
			nextStage = "pre_dispatch_end"
		case "pre_dispatch_end", "adapter_guard_end":
			nextStage = "adapter_guard_begin"
		case "adapter_guard_begin":
			sawAdapter = true
			nextStage = "adapter_guard_end"
		}
	}
	adapterRequired := sawAdapter
	if first.AccountingAdapterGuardRequired != nil {
		adapterRequired = *first.AccountingAdapterGuardRequired
		if sawAdapter && !adapterRequired {
			return coverage, fmt.Errorf("independent hold adapter checks contradict original declaration")
		}
	}
	final := last.AccountingChecks[len(last.AccountingChecks)-1]
	coverage.FinalStagesComplete = !denied && (adapterRequired && final.Stage == "adapter_guard_end" || !adapterRequired && final.Stage == "pre_dispatch_end")
	possibleEffect := last.AdapterCalled && last.Outcome != "adapter_guard_unsent"
	if possibleEffect && (!coverage.FinalStagesComplete || first.AccountingRequired != nil && !coverage.PositionBound || first.Preflight.Schema == entryPreflightRunSchema && !coverage.RunIdentityBound) {
		return coverage, fmt.Errorf("adapter effect lacks complete allowed independent hold guards and original position")
	}
	return coverage, nil
}

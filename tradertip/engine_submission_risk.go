package main

import (
	"fmt"
	"math"
	"strings"
	"time"
	"tradertip/internal/risk"
)

func (e *Engine) validateOrderInput(a Action) error {
	if !validProactiveMCID(a.ProactMCID) {
		return fmt.Errorf("invalid MC order reference")
	}
	if err := e.validateProactiveExitAction(a, time.Now()); err != nil {
		return err
	}
	if strings.TrimSpace(a.Ticker) == "" || a.Shares <= 0 || a.Price < 0 || math.IsNaN(a.Price) || math.IsInf(a.Price, 0) {
		return fmt.Errorf("invalid order ticker, quantity or price")
	}
	if !validProactiveAttribution(a.ProactBranch, a.ProactMul) {
		return fmt.Errorf("invalid order strategy attribution")
	}
	lot := e.br.Lot(a.Ticker)
	if lot <= 0 || a.Shares%lot != 0 {
		return fmt.Errorf("%s: quantity must be an exact positive lot multiple (%d)", a.Ticker, lot)
	}
	return nil
}

func (e *Engine) validateProactiveExitAction(a Action, at time.Time) error {
	if p := a.ProactExit; p != nil {
		if a.ProactMul <= 0 || !p.Matches(a.Ticker, a.ProactBranch, a.IsBuy, at) || a.EntryDecision != nil && p.CapturedAt.After(a.EntryDecision.At) {
			return fmt.Errorf("invalid original proactive exit action")
		}
	} else if e.cfg.Proactive != nil && a.ProactBranch != "" {
		return fmt.Errorf("original proactive exit plan missing; new branch entry refused")
	}
	return nil
}

// Called under orderMu immediately before submission, including manual and
// agent requests. Upstream checks may be stale by the time they acquire the lock.
func (e *Engine) checkSubmissionRisk(a Action, ref *PendingOrder, now time.Time) error {
	if err := e.checkSubmissionSafety(a, ref, now); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	held := 0
	if p := e.ledger[a.Ticker]; p != nil {
		held = p.qty
	}
	if manualEntry(a, held) {
		return e.entryAttemptBlockedLocked(now)
	}
	return nil
}

// Caller holds orderMu. Unlike checking eligibility for a NEW attempt, this is
// also safe after the current attempt was durably reserved. Never reapply the
// interval/attempt quota to that same reservation: only current authorization,
// position, accepted-entry quota and safety state are checked here.
func (e *Engine) checkSubmissionSafety(a Action, ref *PendingOrder, now time.Time) error {
	return e.checkSubmissionSafetyObserved(a, ref, now, nil, "", false)
}

func (e *Engine) checkSubmissionSafetyObserved(a Action, ref *PendingOrder, now time.Time, basis *brokerEntryEvidence, stage string, reduceOnly bool) error {
	e.mu.Lock()
	if err := e.checkPendingStateLocked(); err != nil {
		e.mu.Unlock()
		return err
	}
	if err := e.checkPositionActionLocked(a); err != nil {
		e.mu.Unlock()
		return err
	}
	if ref != nil && ref.Status != statusProposed && !(a.Protect && ref.Status == statusError) {
		e.mu.Unlock()
		return fmt.Errorf("order reference has already been processed")
	}
	held := 0
	if p := e.ledger[a.Ticker]; p != nil {
		held = p.qty
	}
	if err := e.checkAutomaticManualControlLocked(a, held); err != nil {
		e.mu.Unlock()
		return err
	}
	// A stale exit must never turn into an entry after another request fills.
	// Covers are reduce-only; a deliberate reversal requires a separate entry.
	if (a.Protect && (a.IsBuy || held <= 0 || a.Shares > held)) ||
		(a.Cover && (!a.IsBuy || held >= 0 || a.Shares > -held)) ||
		(!a.IsBuy && !a.Short && (held <= 0 || a.Shares > held)) {
		e.mu.Unlock()
		return fmt.Errorf("%s: exit quantity exceeds the current position", a.Ticker)
	}
	entry := manualEntry(a, held)
	if reduceOnly && entry {
		e.mu.Unlock()
		return positionReferenceError()
	}
	if _, closing := e.exitContinuations[a.Ticker]; (entry || a.Protect) && closing {
		e.mu.Unlock()
		return fmt.Errorf("%s: entry or protection blocked until pending exit is resolved", a.Ticker)
	}
	remaining := 0
	for _, p := range e.pending {
		if p == ref || p.Ticker != a.Ticker || p.IsBuy != a.IsBuy ||
			(p.Status != statusWorking && p.Status != statusPartial) {
			continue
		}
		n := p.Shares - p.Filled
		if n <= 0 {
			continue
		}
		if entry {
			e.mu.Unlock()
			return fmt.Errorf("%s: same-side order still working", a.Ticker)
		}
		if n > int(^uint(0)>>1)-remaining {
			e.mu.Unlock()
			return fmt.Errorf("invalid outstanding quantity")
		}
		remaining += n
	}
	provider := e.tuneP
	e.mu.Unlock()
	if !entry {
		capacity := held
		if capacity < 0 {
			capacity = -capacity
		}
		if remaining > capacity-a.Shares {
			return fmt.Errorf("%s: outstanding exits plus this order exceed the position", a.Ticker)
		}
		return nil
	}
	if reason := e.pilotQuotaRestriction(a, now); reason != "" {
		return fmt.Errorf("%s: %s (pilot entry quota)", a.Ticker, reason)
	}
	if err := e.checkConfiguredEntryMinimum(a); err != nil {
		return err
	}
	if basis != nil {
		if err := e.checkKellyGateObserved(a, basis, now, stage); err != nil {
			return err
		}
	} else {
		if _, err := e.currentKellyControl(now); err != nil {
			return err
		}
	}
	if err := e.checkProactiveMCEntry(a, now); err != nil {
		return err
	}
	if pl := e.cfg.Proactive; pl != nil {
		pl.BeginSession(now.In(risk.MSK).Format("2006-01-02"))
		if ok, reason := pl.EntryBudgetAllowed(); !ok {
			return fmt.Errorf("proactive entry budget: %s", reason)
		}
	}
	if !a.IsBuy && !e.ShortEnabled() {
		return fmt.Errorf("%s: short entries are disabled", a.Ticker)
	}
	if ref != nil && ref.PortfolioSelectionID != e.portfolioSelectionID() {
		return fmt.Errorf("%s", stalePortfolioProposal)
	}
	if err := e.checkEntryRelease(now, a); err != nil {
		return err
	}
	if reason := e.latchPolicyFailure(provider); reason != "" {
		return fmt.Errorf("new entry denied by policy safety hold: %s", reason)
	}
	// This check also retains a failure observed before a provider was detached.
	if err := e.checkAccountingOrder(a); err != nil {
		return err
	}
	if err := e.checkExecutionProfile(a, ref, now); err != nil {
		return err
	}
	if err := e.checkEntryFreshness(a, now); err != nil {
		return err
	}
	if _, err := e.adaptiveEntryControl(a); err != nil {
		return err
	}
	if err := e.checkBehaviorEntry(a, now); err != nil {
		return err
	}
	if err := e.checkEntryTime(a.Ticker, now); err != nil {
		return err
	}
	if e.entryQuotaExhausted(now) {
		return fmt.Errorf("entry blocked by daily entry quota (exhausted or count unknown)")
	}
	if e.dayLosersExceeded(now) {
		return fmt.Errorf("entry blocked by daily losing-trade limit")
	}
	if e.cfg.MaxOrderErrors > 0 {
		if halted, why := e.ErrHalted(a.Ticker); halted {
			return fmt.Errorf("entry blocked: %s", why)
		}
	}
	return nil
}

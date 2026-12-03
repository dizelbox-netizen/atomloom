package backtest

import (
	"fmt"
	"sort"
	"time"

	"tradertip/internal/risk"
)

// BasketExitProgress separates a persistent reduction from its repeated
// physical-window attempts. Durations are observed model-clock durations,
// never broker receipt times or a promise of liquidation by a deadline.
type BasketExitProgress struct {
	Schema, Scope                            string
	Consistent, Journal                      bool
	Requests, Completed, Invalidated         int
	Attempts, ZeroFillAttempts, PartialFills int
	UnknownClockRequests                     int
	MaximumCompletedDecisionToTargetSeconds  *float64 `json:",omitempty"`
	Pending                                  []BasketReductionProgress
	Events                                   []BasketReductionProgressEvent `json:",omitempty"`
	Guard                                    BasketReductionGuardAudit
}

type BasketReductionProgress struct {
	ID, EntryBar, Target, Remaining int
	Ticker, FirstReason, Reason     string
	FirstKnownAt, FirstEligibleAt   time.Time
	LastUpdateAt, LastAttemptAt     time.Time
	LastProgressAt                  time.Time
	Attempts, ZeroFills, Filled     int
	AgeSinceDecisionSeconds         *float64 `json:",omitempty"`
	AgeSinceEligibleSeconds         *float64 `json:",omitempty"`
}

type BasketReductionProgressEvent struct {
	ID, EntryBar, Target, Remaining, Shares int
	Ticker, Status, Reason                  string
	At                                      time.Time
	AgeSinceDecisionSeconds                 *float64 `json:",omitempty"`
}

type BasketReductionGuardAudit struct {
	Enabled, RestrictionOnly bool
	Evaluated, Blocked       int
	Rejected                 map[string]int
	ByStage                  map[string]int
}

type basketExitProgressTracker struct {
	audit  BasketExitProgress
	active map[string]*BasketReductionProgress
}

func newBasketExitProgress(journal, guard bool) *basketExitProgressTracker {
	return &basketExitProgressTracker{audit: BasketExitProgress{Schema: "basket-reduction-progress-v1",
		Scope: "observed_model_reductions_not_broker_reconciliation_or_execution_guarantee", Consistent: true, Journal: journal,
		Guard: BasketReductionGuardAudit{Enabled: guard, RestrictionOnly: true, Rejected: map[string]int{}, ByStage: map[string]int{}}},
		active: map[string]*BasketReductionProgress{}}
}

func reductionAge(first, now time.Time) *float64 {
	if first.IsZero() || now.IsZero() || now.Before(first) {
		return nil
	}
	value := now.Sub(first).Seconds()
	return &value
}

func (t *basketExitProgressTracker) event(p *BasketReductionProgress, status, reason string, at time.Time, shares int) {
	if t.audit.Journal {
		t.audit.Events = append(t.audit.Events, BasketReductionProgressEvent{ID: p.ID, EntryBar: p.EntryBar,
			Target: p.Target, Remaining: p.Remaining, Shares: shares, Ticker: p.Ticker,
			Status: status, Reason: reason, At: at, AgeSinceDecisionSeconds: reductionAge(p.FirstKnownAt, at)})
	}
}

func (t *basketExitProgressTracker) request(ticker string, entryBar, target, remaining int, reason string, known, eligible time.Time) {
	if ticker == "" || remaining <= 0 || target < 0 || target >= remaining || (!known.IsZero() && !eligible.IsZero() && eligible.Before(known)) {
		t.audit.Consistent = false
		return
	}
	if old := t.active[ticker]; old != nil {
		if old.EntryBar != entryBar {
			t.invalidate(ticker, "position_lifecycle_changed", known)
		} else {
			if !known.IsZero() && ((!old.LastUpdateAt.IsZero() && known.Before(old.LastUpdateAt)) || (!old.LastAttemptAt.IsZero() && known.Before(old.LastAttemptAt))) {
				t.audit.Consistent = false
				return
			}
			old.Remaining = remaining
			if target < old.Target {
				old.Target, old.Reason, old.LastUpdateAt = target, reason, known
				t.event(old, "upgraded", reason, known, 0)
			}
			// Retrying the same or a weaker reduction cannot reset its age.
			return
		}
	}
	t.audit.Requests++
	p := &BasketReductionProgress{ID: t.audit.Requests, EntryBar: entryBar, Ticker: ticker,
		Target: target, Remaining: remaining, FirstReason: reason, Reason: reason,
		FirstKnownAt: known, FirstEligibleAt: eligible, LastUpdateAt: known}
	if known.IsZero() {
		t.audit.UnknownClockRequests++
	}
	t.active[ticker] = p
	t.event(p, "requested", reason, known, 0)
}

func (t *basketExitProgressTracker) attempt(ticker string, entryBar, before, remaining int, at time.Time, reason string) {
	p := t.active[ticker]
	if p == nil || p.EntryBar != entryBar || at.IsZero() || before <= 0 || remaining < 0 || remaining > before ||
		(!p.FirstKnownAt.IsZero() && at.Before(p.FirstKnownAt)) || (!p.LastAttemptAt.IsZero() && at.Before(p.LastAttemptAt)) {
		t.audit.Consistent = false
		return
	}
	filled := before - remaining
	p.Remaining, p.LastAttemptAt = remaining, at
	p.Attempts++
	t.audit.Attempts++
	if filled == 0 {
		p.ZeroFills++
		t.audit.ZeroFillAttempts++
	} else {
		p.Filled += filled
		p.LastProgressAt = at
		if remaining > p.Target {
			t.audit.PartialFills++
		}
	}
	t.event(p, "attempt", reason, at, filled)
	if remaining <= p.Target {
		t.audit.Completed++
		duration := reductionAge(p.FirstKnownAt, at)
		if duration != nil && (t.audit.MaximumCompletedDecisionToTargetSeconds == nil || *duration > *t.audit.MaximumCompletedDecisionToTargetSeconds) {
			t.audit.MaximumCompletedDecisionToTargetSeconds = duration
		}
		status := "target_satisfied"
		if remaining == 0 {
			status = "position_closed"
		}
		t.event(p, status, reason, at, 0)
		delete(t.active, ticker)
	}
}

func (t *basketExitProgressTracker) invalidate(ticker, reason string, at time.Time) {
	if p := t.active[ticker]; p != nil {
		t.audit.Invalidated++
		t.event(p, "invalidated", reason, at, 0)
		delete(t.active, ticker)
	}
}

func (t *basketExitProgressTracker) check(now time.Time, positions map[string]*bpos, stage string) risk.EntryResult {
	if !t.audit.Guard.Enabled {
		return risk.EntryResult{Allow: true}
	}
	view := risk.ReductionSnapshot{Consistent: t.audit.Consistent}
	for ticker, p := range t.active {
		st := positions[ticker]
		if st == nil || st.openBar != p.EntryBar || st.qty == 0 {
			view.Consistent = false
			continue
		}
		shares := st.qty
		if shares < 0 {
			shares = -shares
		}
		view.Pending = append(view.Pending, risk.PendingReduction{Ticker: ticker,
			Lifecycle: fmt.Sprint(p.EntryBar), Shares: shares, Target: p.Target, KnownAt: p.FirstKnownAt})
	}
	result := risk.CheckPendingReductions(view, now)
	t.audit.Guard.Evaluated++
	t.audit.Guard.ByStage[stage]++
	if !result.Allow {
		t.audit.Guard.Blocked++
		t.audit.Guard.Rejected[result.Reason]++
	}
	return result
}

func (t *basketExitProgressTracker) snapshot(at time.Time) *BasketExitProgress {
	a := t.audit
	a.Events = append([]BasketReductionProgressEvent(nil), t.audit.Events...)
	copyNumber := func(v *float64) *float64 {
		if v == nil {
			return nil
		}
		x := *v
		return &x
	}
	a.MaximumCompletedDecisionToTargetSeconds = copyNumber(a.MaximumCompletedDecisionToTargetSeconds)
	for i := range a.Events {
		a.Events[i].AgeSinceDecisionSeconds = copyNumber(a.Events[i].AgeSinceDecisionSeconds)
	}
	a.Guard.Rejected, a.Guard.ByStage = map[string]int{}, map[string]int{}
	for k, v := range t.audit.Guard.Rejected {
		a.Guard.Rejected[k] = v
	}
	for k, v := range t.audit.Guard.ByStage {
		a.Guard.ByStage[k] = v
	}
	for _, p := range t.active {
		value := *p
		value.AgeSinceDecisionSeconds = reductionAge(p.FirstKnownAt, at)
		value.AgeSinceEligibleSeconds = reductionAge(p.FirstEligibleAt, at)
		a.Pending = append(a.Pending, value)
	}
	sort.Slice(a.Pending, func(i, j int) bool { return a.Pending[i].Ticker < a.Pending[j].Ticker })
	return &a
}

package main

import (
	"fmt"
	"time"
)

func (c *decisionCycleAudit) executionCandidates(e *Engine, at time.Time, actions []Action, decisions *cycleDecisionBuilder) {
	if c == nil {
		return
	}
	r := decisionAuditRecord{Cycle: c.id, Stage: "execution_candidates", ActionIndex: -1, Actions: actions,
		Confirmations: decisions.auditConfirmations()}
	if e.sessionSchedule != nil && len(actions) > 0 {
		r.SessionClocks = make(map[string]sessionClockDecision)
		for _, a := range actions {
			if _, ok := r.SessionClocks[a.Ticker]; !ok {
				r.SessionClocks[a.Ticker] = e.sessionDecision(a.Ticker, at)
			}
		}
	}
	_ = c.journal.write(r)
}

func (c *decisionCycleAudit) sessionRefused(index int, a Action, w sessionClockDecision) {
	if c != nil {
		_ = c.journal.write(decisionAuditRecord{Cycle: c.id, Stage: "execution_outcome", ActionIndex: index, Actions: []Action{a}, Outcome: "session_entry_denied", SessionClocks: map[string]sessionClockDecision{a.Ticker: w}})
	}
}

func validateSessionClockRecord(r decisionAuditRecord) error {
	if len(r.SessionClocks) == 0 {
		return nil
	}
	candidate := r.Stage == "execution_candidates"
	refusal := r.Stage == "execution_outcome" && (r.Outcome == "session_entry_denied" || (r.Failure != nil && r.Failure.Code == "session_schedule"))
	if !candidate && !refusal {
		return fmt.Errorf("session observation outside decision")
	}
	tickers := map[string]bool{}
	for _, a := range r.Actions {
		tickers[a.Ticker] = true
	}
	if len(tickers) != len(r.SessionClocks) {
		return fmt.Errorf("incomplete session observation")
	}
	for ticker, w := range r.SessionClocks {
		if !tickers[ticker] || w.At.IsZero() || (w.Source != "configured_msk" && w.Source != "reviewed_tqbr_and_configured_msk") ||
			(w.CalendarID != "" && !decisionValidHash(w.CalendarID)) || (w.RecordID != "" && !decisionValidHash(w.RecordID)) ||
			(w.EntryAllowed && (refusal || w.Reason != "")) || (!w.EntryAllowed && w.Reason == "") {
			return fmt.Errorf("invalid session observation")
		}
		if w.EntryAllowed && w.Source == "reviewed_tqbr_and_configured_msk" && (w.RecordID == "" || w.CalendarID == "" || w.ObservedAt.IsZero() ||
			w.ReceivedAt.Before(w.ObservedAt) || w.ReceivedAt.After(w.At) || !w.At.Before(w.ValidUntil) || !w.At.Before(w.EntryDeadline) || w.EntryDeadline.After(w.PhaseUntil)) {
			return fmt.Errorf("inconsistent session admission")
		}
		if w.ReviewedOpen != nil && (w.Source != "reviewed_tqbr_and_configured_msk" || w.CalendarID == "" || w.RecordID == "" ||
			w.ReviewedOpen.IsZero() || w.ReviewedOpen.After(w.At) || !w.At.Before(w.PhaseUntil) || !w.At.Before(w.ValidUntil) ||
			w.ReceivedAt.Before(w.ObservedAt) || w.ReceivedAt.After(w.At)) {
			return fmt.Errorf("inconsistent reviewed opening")
		}
	}
	return nil
}

func validReviewedDecisionOpening(w sessionClockDecision) bool {
	return w.Source == "reviewed_tqbr_and_configured_msk" && decisionValidHash(w.CalendarID) &&
		decisionValidHash(w.RecordID) && w.ReviewedOpen != nil && !w.ReviewedOpen.IsZero() &&
		!w.ReviewedOpen.After(w.At) && w.At.Before(w.PhaseUntil) && w.At.Before(w.ValidUntil) &&
		!w.ObservedAt.IsZero() && !w.ReceivedAt.Before(w.ObservedAt) && !w.ReceivedAt.After(w.At) &&
		!w.EntryDeadline.IsZero() && !w.EntryDeadline.After(w.PhaseUntil) &&
		(w.EntryAllowed && w.Reason == "" && w.At.Before(w.EntryDeadline) ||
			!w.EntryAllowed && w.Reason == "calendar_entry_cutoff" && !w.At.Before(w.EntryDeadline))
}

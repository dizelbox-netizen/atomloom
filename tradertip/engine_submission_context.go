package main

import (
	"context"
	"fmt"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

// Context is transport lifetime, not a new persisted request or trading permit.
// It clips existing evidence and published clock rules; no timestamp is renewed.
func (e *Engine) submissionContext(parent context.Context, a Action, limit float64, held int, basis *brokerEntryEvidence, observedAt time.Time) (context.Context, context.CancelFunc, error) {
	return e.submissionContextAt(parent, a, limit, held, basis, observedAt, time.Now())
}

func (e *Engine) submissionContextAt(parent context.Context, a Action, limit float64, held int, basis *brokerEntryEvidence, observedAt, now time.Time) (context.Context, context.CancelFunc, error) {
	if err := parent.Err(); err != nil {
		return nil, nil, err
	}
	deadline, _ := parent.Deadline()
	clip := func(at time.Time) {
		if !at.IsZero() && (deadline.IsZero() || at.Before(deadline)) {
			deadline = at
		}
	}
	if _, verified := e.br.(broker.AccountSnapshotter); verified {
		clip(observedAt.Add(broker.AccountSnapshotTTL))
	}
	if manualEntry(a, held) {
		if profile := e.portfolioProfile; profile != nil {
			clip(profile.grant.Review().ExpiresAt)
		}
		if err := e.checkEntryFreshness(a, now); err != nil {
			return nil, nil, err
		}
		if basis != nil {
			clip(basis.startedAt.Add(broker.AccountSnapshotTTL))
			clip(basis.account.RetrievedAt.Add(broker.AccountSnapshotTTL))
			for _, q := range basis.quotes {
				clip(q.At.Add(broker.EntryQuoteTTL))
			}
		}
		if d := a.EntryDecision; d != nil {
			clip(d.At.Add(trades.EntrySignalTTL))
			if m := d.Market; m != nil {
				clip(m.ObservedAt.Add(trades.EntrySignalTTL))
				clip(m.BarBegin.Add(time.Duration(m.IntervalMinutes)*time.Minute + trades.EntrySignalTTL))
				for _, dep := range m.Dependencies {
					clip(dep.ObservedAt.Add(trades.EntrySignalTTL))
					clip(dep.BarBegin.Add(time.Duration(dep.IntervalMinutes)*time.Minute + trades.EntrySignalTTL))
				}
			}
			if d.Behavior != nil {
				clip(d.Behavior.ValidUntil)
			}
		}
		if a.PolicyContextID != "" {
			clip(now.In(risk.MSK).Truncate(time.Hour).Add(time.Hour))
		}
		if e.sessionSchedule != nil {
			w := e.sessionDecision(a.Ticker, now)
			if err := w.entryError(); err != nil {
				return nil, nil, err
			}
			clip(w.ValidUntil)
			clip(w.EntryDeadline)
		}
		if err := e.checkEntryTimeWithClock(a.Ticker, limit > 0, func() time.Time { return now }); err != nil {
			return nil, nil, err
		}
		// Existing session/cutoff/blackout rules change on minute boundaries.
		// Only scan the already bounded lifetime (at most15s for native brokers).
		if !deadline.IsZero() {
			if deadline.After(now.Add(trades.EntrySignalTTL)) {
				return nil, nil, fmt.Errorf("submission clock horizon lacks a bounded entry observation")
			}
			for at := now.Truncate(time.Minute).Add(time.Minute); !at.After(deadline); at = at.Add(time.Minute) {
				if err := e.checkEntryTimeWithClock(a.Ticker, limit > 0, func() time.Time { return at }); err != nil {
					clip(at)
					break
				}
			}
		}
	}
	if deadline.IsZero() {
		child, cancel := context.WithCancel(parent)
		return child, cancel, nil
	}
	if !now.Before(deadline) {
		return nil, nil, fmt.Errorf("submission evidence deadline expired")
	}
	child, cancel := context.WithDeadline(parent, deadline)
	return child, cancel, nil
}

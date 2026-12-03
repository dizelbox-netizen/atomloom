//go:build go1.25

package main

import (
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"tradertip/internal/trades"
)

func TestAdaptiveOutboxDefersFutureCloseAcrossRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		root := t.TempDir()
		state := filepath.Join(root, "engine.json")
		store, err := trades.NewStore(filepath.Join(root, "trades"))
		if err != nil {
			t.Fatal(err)
		}
		first := admittedLearningTrade("first-available-loss", -10, time.Now().Add(-time.Second))
		if err := store.Add(first); err != nil {
			t.Fatal(err)
		}
		open := func() (*Engine, *adaptive) {
			eng := recoveryEngine(t, state, &fakeBroker{}, store)
			ad := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02})
			eng.SetAdaptive(ad)
			return eng, ad
		}
		e, _ := open()
		closeAt := time.Now().Add(3 * time.Second)
		waiting := admittedLearningTrade("not-yet-available-loss", -20, closeAt)
		e.closedOutbox = []trades.Trade{waiting}
		adaptiveOutboxCheckpointOnly(t, e)

		// A restarted controller opens a new source epoch at its own wall time.
		time.Sleep(time.Second)
		r, a := open()
		r.RestoreState()
		r.retryPendingClosedTrades()
		saved, err := LoadEngineState(state)
		if err != nil || len(saved.ClosedOutbox) != 1 || saved.ClosedOutbox[0].ID != waiting.ID {
			t.Fatalf("recovery acknowledged a close before its timestamp: %v, %+v", err, saved)
		}
		rows, err := store.All()
		if err != nil || len(rows) != 1 || a.status().LossStreak != 1 || a.scale() != 1 ||
			a.status().NeedsRebuild || a.status().Admission.Excluded["outcome_not_available"] != 0 {
			t.Fatalf("future close reached history or adaptive intake: rows=%+v state=%+v err=%v", rows, a.status(), err)
		}
		entry := Action{Ticker: "OTHER", IsBuy: true, Shares: 1}
		if r.checkAccountingOrder(entry) == nil {
			t.Fatal("new risk was allowed during the pending close")
		}

		time.Sleep(time.Until(closeAt))
		r.retryPendingClosedTrades()
		r.retryPendingClosedTrades()
		check := func(eng *Engine, controller *adaptive) {
			t.Helper()
			s := controller.status()
			if s.Losses != 2 || s.LossStreak != 2 || s.Scale != .02 ||
				s.Admission.Accepted != 2 || s.Admission.Excluded["duplicate"] != 0 || s.NeedsRebuild {
				t.Fatalf("second loss did not transition to reduced size exactly once: %+v", s)
			}
			if err := eng.checkAccountingOrder(entry); err != nil {
				t.Fatalf("temporary outbox restriction remained after intake: %v", err)
			}
			if control, err := eng.adaptiveEntryControl(entry); err != nil || control.scale != .02 {
				t.Fatalf("next entry did not read the restored multiplier: %+v, %v", control, err)
			}
		}
		check(r, a)
		rows, err = store.All()
		saved, loadErr := LoadEngineState(state)
		if err != nil || loadErr != nil || len(rows) != 2 || len(saved.ClosedOutbox) != 0 {
			t.Fatalf("settled history was not published and acknowledged once: %v, %v, rows=%+v", err, loadErr, rows)
		}
		time.Sleep(time.Nanosecond)
		restored, replay := open()
		restored.RestoreState()
		check(restored, replay)
	})
}

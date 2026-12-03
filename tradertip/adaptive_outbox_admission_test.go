package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

func adaptiveOutboxRejected(t *testing.T) trades.Trade {
	t.Helper()
	tr := admittedLearningTrade("committed-late-outcome", -10, time.Now().AddDate(0, 0, -20))
	tr.CommissionSource = "estimated"
	return tr
}

func adaptiveOutboxEngine(t *testing.T, enabled bool) (*Engine, *adaptive, string, *trades.Store) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "engine.json")
	store := adaptiveHoldRecoveryStore(t)
	e := recoveryEngine(t, path, &fakeBroker{}, store)
	cfg := adaptiveConfig{Scale: .5}
	if enabled {
		cfg.Streak = 2
	}
	a := NewAdaptive(cfg)
	e.SetAdaptive(a)
	e.saveState()
	return e, a, path, store
}

func adaptiveOutboxCheckpointOnly(t *testing.T, e *Engine) {
	t.Helper()
	e.fillMu.Lock()
	err := e.saveStateSerial()
	e.fillMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	saved, err := LoadEngineState(e.statePath)
	if err != nil || len(saved.ClosedOutbox) != 1 {
		t.Fatal("fixture must crash before publishing/acknowledging the queued close", err)
	}
}

func TestAdaptiveOutboxAdmissionPrecedesAcknowledgement(t *testing.T) {
	e, a, path, _ := adaptiveOutboxEngine(t, true)
	bad := adaptiveOutboxRejected(t)
	e.mu.Lock()
	e.closedOutbox = []trades.Trade{bad}
	e.mu.Unlock()
	adaptiveOutboxCheckpointOnly(t, e)
	e.fillMu.Lock()
	ok := e.flushClosedOutboxSerial()
	e.fillMu.Unlock()
	if !ok {
		t.Fatal("fixture publication failed")
	}
	saved, err := LoadEngineState(path)
	if err != nil || saved.Adaptive == nil || !saved.Adaptive.NeedsRebuild || !a.status().NeedsRebuild || len(saved.ClosedOutbox) != 0 {
		t.Fatal("outbox acknowledged before the original adaptive intake became durable", err, a.status())
	}
}

func TestAdaptiveOutboxRecoveryDeliversLateOutcomeWithoutResearchCallback(t *testing.T) {
	for _, published := range []bool{false, true} {
		t.Run(map[bool]string{false: "before-store-publication", true: "after-store-publication"}[published], func(t *testing.T) {
			e, _, path, store := adaptiveOutboxEngine(t, true)
			bad := adaptiveOutboxRejected(t)
			e.mu.Lock()
			e.closedOutbox = []trades.Trade{bad}
			e.mu.Unlock()
			adaptiveOutboxCheckpointOnly(t, e)
			if published {
				if err := store.Add(bad); err != nil {
					t.Fatal(err)
				}
			}
			r := recoveryEngine(t, path, &fakeBroker{}, store)
			a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
			r.SetAdaptive(a)
			if a.status().NeedsRebuild || a.status().Admission.Accepted != 1 {
				t.Fatal("late source must be outside the initial fourteen-day slice")
			}
			callbacks := 0
			r.onClosed = func(trades.Trade) { callbacks++ }
			r.RestoreState()
			if !a.status().NeedsRebuild || r.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) == nil {
				t.Fatal("recovery discarded a committed outcome outside the startup slice", a.status())
			}
			if a.status().Admission.Excluded["unconfirmed_commission"] != 1 || callbacks != 0 {
				t.Fatal("original intake was missing/repeated or research side effects replayed", a.status(), callbacks)
			}
			r.RestoreState()
			rows, err := store.All()
			if err != nil || len(rows) != 2 || callbacks != 0 || a.status().Admission.Excluded["unconfirmed_commission"] != 1 {
				t.Fatal("acknowledged recovery repeated the callback or changed source rows", err, len(rows), callbacks)
			}
		})
	}
}

func TestAdaptiveOutboxRecoveryDoesNotLoseUnpublishedConfirmedLoss(t *testing.T) {
	for _, published := range []bool{false, true} {
		t.Run(map[bool]string{false: "unpublished-confirmed-loss", true: "published-confirmed-loss"}[published], func(t *testing.T) {
			e, _, path, store := adaptiveOutboxEngine(t, true)
			loss := admittedLearningTrade("second-confirmed-loss", -10, time.Now().Add(-time.Second))
			e.mu.Lock()
			e.closedOutbox = []trades.Trade{loss}
			e.mu.Unlock()
			adaptiveOutboxCheckpointOnly(t, e)
			if published {
				if err := store.Add(loss); err != nil {
					t.Fatal(err)
				}
			}
			r := recoveryEngine(t, path, &fakeBroker{}, store)
			a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
			r.SetAdaptive(a)
			r.RestoreState()
			r.RestoreState()
			if a.status().NeedsRebuild || a.status().Losses != 2 || a.status().LossStreak != 2 || a.scale() != .5 || a.status().Admission.Accepted != 2 {
				t.Fatal("recovery lost or counted twice a confirmed loss and resumed excessive sizing", a.status())
			}
			if r.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) != nil {
				t.Fatal("confirmed idempotent delivery fabricated an independent incident")
			}
		})
	}
}

func TestAdaptiveOutboxRetriesHistoryIOWithoutPermanentEntryHold(t *testing.T) {
	for _, corrupt := range []bool{false, true} {
		name := "temporary history write failure"
		if corrupt {
			name = "corrupt history"
		}
		t.Run(name, func(t *testing.T) {
			now := time.Now().Truncate(time.Second)
			store, err := trades.NewStore(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Add(admittedLearningTrade("first-close", -10, now)); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "engine.json")
			e := recoveryEngine(t, path, &fakeBroker{}, store)
			a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02})
			e.SetAdaptive(a)
			e.closedOutbox = []trades.Trade{admittedLearningTrade("second-close", -20, now)}
			adaptiveOutboxCheckpointOnly(t, e)
			newEntry := Action{Ticker: "OTHER", IsBuy: true, Shares: 1}
			if err := e.checkAccountingOrder(newEntry); err == nil {
				t.Error("pending close allowed an entry before the daily streak could be updated")
			}
			var blocked bool
			for _, item := range (&dashboard{eng: e}).executionStatusAt(now).Restrictions {
				blocked = blocked || item.Scope == "*" && item.Code == "CLOSED_TRADE_PUBLICATION_PENDING"
			}
			if !blocked {
				t.Error("local status hid the unfinished history publication")
			}
			read, err := e.checkAccountingOrderObserved(newEntry, true, "test_pending_publication")
			if err == nil || read.State == nil || read.State.Issues["*"] != closedTradePublicationPendingReason ||
				verifyAccountingControlRead(*read) != nil {
				t.Fatal("entry audit did not capture the same pending publication used by the guard", err)
			}
			dayFile := filepath.Join(store.Dir(), now.In(risk.MSK).Format("2006/01/02")+".json")
			backup := dayFile + ".backup"
			if err := os.Rename(dayFile, backup); err != nil {
				t.Fatal(err)
			}
			if corrupt {
				err = os.WriteFile(dayFile, []byte("{"), 0600)
			} else {
				err = os.Mkdir(dayFile, 0700)
			}
			if err != nil {
				t.Fatal(err)
			}
			e.saveState()
			if err := e.checkAccountingOrder(newEntry); err == nil {
				t.Fatal("failed publication allowed a new entry")
			}
			if status := a.status(); status.Admission.Accepted != 1 || status.LossStreak != 1 || status.Scale != 1 {
				t.Fatal("failed history write partially delivered an outcome", status)
			}
			e.ledger["OPEN"] = &ledgerPos{qty: 2}
			if err := e.checkAccountingOrder(Action{Ticker: "OPEN", Shares: 1}); err != nil {
				t.Fatal("waiting for close history blocked a protective sale", err)
			}
			if err := e.checkAccountingOrder(Action{Ticker: "OPEN", Shares: 3}); err == nil {
				t.Fatal("waiting for close history allowed a sell above the confirmed position")
			}
			delete(e.ledger, "OPEN")
			if err := os.Remove(dayFile); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(backup, dayFile); err != nil {
				t.Fatal(err)
			}
			e.saveState()
			if status := a.status(); status.Admission.Accepted != 2 || status.LossStreak != 2 || status.Scale != .02 {
				t.Fatal("recovered close did not switch sizing to two percent", status)
			}
			if err := e.checkAccountingOrder(newEntry); (err != nil) != corrupt {
				t.Fatalf("wrong restriction after successful history retry: %v", err)
			} else if corrupt && !strings.Contains(err.Error(), "cannot publish closed trade") {
				t.Fatal("successful retry cleared or replaced the prior history integrity incident", err)
			}
			restarted := recoveryEngine(t, path, &fakeBroker{}, store)
			restored := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02})
			restarted.SetAdaptive(restored)
			restarted.RestoreState()
			rows, err := store.All()
			if err != nil || len(rows) != 2 || restored.status().Admission.Accepted != 2 || restored.scale() != .02 {
				t.Fatal("history or streak was not restored exactly once", len(rows), err, restored.status())
			}
			if err := restarted.checkAccountingOrder(newEntry); (err != nil) != corrupt {
				t.Fatal("restart changed the original new-entry restriction", err)
			}
		})
	}
}

func TestAdaptiveOutboxKeepsOriginalQueueIfAcknowledgementFails(t *testing.T) {
	e, a, path, store := adaptiveOutboxEngine(t, true)
	e.closedOutbox = []trades.Trade{admittedLearningTrade("close-before-ack", -10, time.Now().Add(-time.Second))}
	adaptiveOutboxCheckpointOnly(t, e)
	backup := path + ".before-ack"
	if err := os.Rename(path, backup); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	e.fillMu.Lock()
	ok := e.flushClosedOutboxSerial()
	e.fillMu.Unlock()
	rows, err := store.All()
	if ok || err != nil || len(rows) != 2 || len(e.closedOutbox) != 1 || a.status().Admission.Accepted != 2 {
		t.Fatal("failed checkpoint lost the acknowledgement work or repeated the outcome", ok, err, len(rows), a.status())
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(backup, path); err != nil {
		t.Fatal(err)
	}
	e.saveState()
	saved, err := LoadEngineState(path)
	if err != nil || len(saved.ClosedOutbox) != 0 || a.status().Admission.Accepted != 2 ||
		a.status().Admission.Excluded["duplicate"] != 1 {
		t.Fatal("acknowledgement retry did not deduplicate the previously published close", err, a.status())
	}
}

func TestAdaptiveOutboxCycleRetriesBeforeBrokerRead(t *testing.T) {
	store, err := trades.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := validSnapshotBroker()
	b.snapshotErr = errors.New("broker balance temporarily unavailable")
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, b, store)
	a := NewAdaptive(adaptiveConfig{Streak: 1, Scale: .02})
	e.SetAdaptive(a)
	e.closedOutbox = []trades.Trade{admittedLearningTrade("close-before-broker-read", -10, time.Now())}
	adaptiveOutboxCheckpointOnly(t, e)
	e.Cycle(context.Background(), nil, nil, nil, 5, 1, 0, 0)
	rows, err := store.All()
	if err != nil || len(rows) != 1 || a.scale() != .02 || len(e.closedOutbox) != 0 {
		t.Fatal("failed broker read prevented a pending financial publication", err, len(rows), a.status())
	}
	if s := e.CycleObservation(); s.State != "blocked" || s.Stage != "account" || b.buys+b.sells+b.cancels != 0 {
		t.Fatal("the retry bypassed broker preconditions or submitted an order", s)
	}
}

func TestAdaptiveOutboxClosedMarketPublishesWithoutBrokerRead(t *testing.T) {
	store, err := trades.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := &preopenBudgetBroker{snapshotBroker: validSnapshotBroker()}
	b.snapshotErr = errors.New("broker balance temporarily unavailable")
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, store)
	a := NewAdaptive(adaptiveConfig{Streak: 1, Scale: .02})
	e.SetAdaptive(a)
	now := time.Now()
	e.closedOutbox = []trades.Trade{admittedLearningTrade("close-after-session", -10, now)}
	adaptiveOutboxCheckpointOnly(t, e)

	for i := 0; i < 2; i++ {
		if !e.maintainClosedMarket(context.Background(), nil, nil, behaviorMidnight(now)) {
			t.Fatal("flat overnight account should stay in maintenance")
		}
	}
	rows, err := store.All()
	if err != nil || len(rows) != 1 || len(e.closedOutbox) != 0 || a.scale() != .02 {
		t.Fatal("overnight maintenance left a confirmed close unpublished", err, len(rows), a.status())
	}
	if b.reads != 0 || b.buys+b.sells+b.cancels != 0 {
		t.Fatal("local publication required an unnecessary broker call", b.reads)
	}
	saved, err := LoadEngineState(e.statePath)
	if err != nil || len(saved.ClosedOutbox) != 0 || a.status().Admission.Accepted != 1 {
		t.Fatal("maintenance did not acknowledge the close exactly once", err, a.status())
	}
}

func TestAdaptiveOutboxRejectedCallbackPersistsIndependentHoldBeforeCheckpoint(t *testing.T) {
	e, a, path, store := adaptiveOutboxEngine(t, false)
	bad := adaptiveOutboxRejected(t)
	if err := store.Add(bad); err != nil {
		t.Fatal(err)
	}
	e.accountAdaptiveOutcome(bad)
	if !a.status().NeedsRebuild {
		t.Fatal("fixture did not reject the source")
	}
	// Deliberately crash before another normal checkpoint. Disabled sizing is
	// not permission to erase an observed financial uncertainty after restart.
	saved, err := LoadEngineState(path)
	if err != nil || saved.Adaptive.NeedsRebuild || saved.AdaptiveRequired {
		t.Fatal("fixture accidentally persisted the new controller flag", err)
	}
	r := recoveryEngine(t, path, &fakeBroker{}, store)
	r.RestoreState()
	if r.adaptiveSource() != nil || r.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) == nil {
		t.Fatal("independent denial disappeared before checkpoint or required a learner")
	}
}

func TestAdaptiveOutboxInitialHistoryRestrictionIsIndependentOfEnabledFlag(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	store := adaptiveHoldRecoveryStore(t)
	bad := adaptiveOutboxRejected(t)
	bad.ExitTime = time.Now().Add(-time.Second).Format(time.RFC3339Nano)
	if err := store.Add(bad); err != nil {
		t.Fatal(err)
	}
	e := recoveryEngine(t, path, &fakeBroker{}, store)
	a := NewAdaptive(adaptiveConfig{Scale: .5})
	e.SetAdaptive(a)
	if a.Enabled() || !a.status().NeedsRebuild {
		t.Fatal("fixture did not produce a restricted, disabled controller")
	}
	if e.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) == nil {
		t.Fatal("disabled adaptive sizing bypassed a known history restriction")
	}
}

func TestAdaptiveOutboxCheckpointRestrictionSurvivesAbsentController(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	a := NewAdaptive(adaptiveConfig{Scale: .5})
	a.account(adaptiveOutboxRejected(t))
	state := a.stateJSON()
	if err := SaveEngineState(path, engineStateJSON{Adaptive: &state}); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	if r.adaptiveSource() != nil || r.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) == nil {
		t.Fatal("an explicit checkpoint restriction became permission when the optional controller was absent")
	}
}

func TestAdaptiveOutboxReviewJournalFailureRetainsMemoryAndCheckpointDenial(t *testing.T) {
	e, a, path, _ := adaptiveOutboxEngine(t, false)
	// Fail only the independent journal, not the checkpoint. The known
	// temporary-directory fixture is removed to model later storage recovery.
	if err := os.Mkdir(path+".holds.jsonl", 0700); err != nil {
		t.Fatal(err)
	}
	e.accountAdaptiveOutcome(adaptiveOutboxRejected(t))
	if !a.status().NeedsRebuild || e.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) == nil {
		t.Fatal("journal I/O failure restored permission in memory")
	}
	e.saveState()
	saved, err := LoadEngineState(path)
	if err != nil || saved.Adaptive == nil || !saved.Adaptive.NeedsRebuild {
		t.Fatal("checkpoint failed to retain the independent denial", err)
	}
	if err := os.Remove(path + ".holds.jsonl"); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	if r.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) == nil {
		t.Fatal("repaired storage and absent optional controller cleared the checkpointed restriction")
	}
}

func TestAdaptiveOutboxHealthyDuplicateAndFutureDoNotCreateIndependentHold(t *testing.T) {
	e, a, _, _ := adaptiveOutboxEngine(t, true)
	good := admittedLearningTrade("another-committed-outcome", 10, time.Now().Add(-time.Second))
	e.accountAdaptiveOutcome(good)
	e.accountAdaptiveOutcome(good)
	future := trades.CopyTrade(good)
	future.ExitTime = time.Now().Add(time.Hour).Format(time.RFC3339Nano)
	future.CommissionSource = "estimated"
	e.accountAdaptiveOutcome(future)
	if a.status().NeedsRebuild || a.status().Admission.Accepted != 2 || a.status().Admission.Excluded["duplicate"] != 1 || a.status().Admission.Excluded["outcome_not_available"] != 1 || e.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) != nil {
		t.Fatal("confirmed/identical/future transport created a false financial incident", a.status())
	}
}

func TestAdaptiveOutboxIndependentHoldPreservesProtectiveReduction(t *testing.T) {
	b := &fakeBroker{}
	e := manualReduceFixture(t, 10, b)
	e.SetStatePath(filepath.Join(t.TempDir(), "engine.json"))
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	e.SetAdaptive(a)
	e.accountAdaptiveOutcome(adaptiveOutboxRejected(t))
	if e.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) == nil {
		t.Fatal("fixture did not independently deny new exposure")
	}
	if err := e.ReducePosition(context.Background(), "A", 4, "long"); err != nil || b.buys != 0 || b.sells != 1 {
		t.Fatal("independent admission hold blocked a bounded protective sale", err)
	}
}

func TestAdaptiveOutboxAdmissionDoesNotInvertCheckpointLocks(t *testing.T) {
	e, a, _, _ := adaptiveOutboxEngine(t, true)
	e.mu.Lock()
	locked := true
	defer func() {
		if locked {
			e.mu.Unlock()
		}
	}()
	done := make(chan struct{})
	go func() { e.accountAdaptiveOutcome(adaptiveOutboxRejected(t)); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for !a.status().NeedsRebuild && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	sourceRead := make(chan struct{})
	go func() { _ = e.adaptiveSource(); close(sourceRead) }()
	readable := false
	select {
	case <-sourceRead:
		readable = true
	case <-time.After(5 * time.Second):
	}
	e.mu.Unlock()
	locked = false
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("admission remained deadlocked with checkpoint locks")
	}
	if !readable || e.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) == nil {
		t.Fatal("durable denial inverted engine/adaptive lock ordering or was absent")
	}
}

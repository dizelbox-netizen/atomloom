package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

func adaptiveHoldRecoveryStore(t *testing.T) *trades.Store {
	t.Helper()
	store, err := trades.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Add(admittedLearningTrade("current-window", -10, time.Now().Add(-time.Minute))); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestAdaptiveRecoveryChecksConfirmedCheckpointOutcomesAgainstStore(t *testing.T) {
	for _, name := range []string{"complete history", "missing confirmed loss", "changed confirmed loss", "newer confirmed close"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			stateName, historyDir := filepath.Join(root, "engine.json"), filepath.Join(root, "history")
			fee := 0.5
			b := &fakeBroker{reportedCommission: &fee}
			open := func() (*Engine, *trades.Store) {
				t.Helper()
				store, err := trades.NewStore(historyDir)
				if err != nil {
					t.Fatal(err)
				}
				e := recoveryEngine(t, stateName, b, store)
				e.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02}))
				return e, store
			}
			now := time.Now().In(risk.MSK)
			first := admittedLearningTrade("closed-first", -5, now)
			second := admittedLearningTrade("closed-second", -6, now)
			e, store := open()
			for _, tr := range []trades.Trade{first, second} {
				if err := store.Add(tr); err != nil {
					t.Fatal(err)
				}
				e.accountAdaptiveOutcome(tr)
			}
			// The recent history must be reconciled without requiring outcomes
			// that were outside the next restart's read window.
			old := admittedLearningTrade("old-outcome", 3, now.AddDate(0, 0, -16))
			if err := store.Add(old); err != nil {
				t.Fatal(err)
			}
			e.accountAdaptiveOutcome(old)
			if s := e.adaptiveSource().status(); s.Scale != .02 || s.Admission.Accepted != 3 {
				t.Fatalf("expected two recognized current-day losses before restart: %+v", s)
			}
			e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
			e.saveState()

			path := filepath.Join(historyDir, now.Format("2006/01/02")+".json")
			var originalHistory []byte
			wantHold := name == "missing confirmed loss" || name == "changed confirmed loss"
			if wantHold {
				var err error
				originalHistory, err = os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				rows := []trades.Trade{first}
				if name == "changed confirmed loss" {
					rows = append(rows, admittedLearningTrade(second.ID, 10, now))
				}
				snapshot, err := json.Marshal(rows)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, snapshot, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if name == "newer confirmed close" {
				if err := store.Add(admittedLearningTrade("observed-after-checkpoint", -4, now)); err != nil {
					t.Fatal(err)
				}
			}

			r, _ := open()
			r.RestoreState()
			s := r.adaptiveSource().status()
			if wantHold {
				if !s.NeedsRebuild || s.Scale != 0 {
					t.Fatalf("restart permitted new risk despite inconsistent confirmed history: %+v", s)
				}
				if err := r.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}); err == nil || !strings.Contains(err.Error(), "trade history") {
					t.Fatalf("missing persistent adaptive history hold: %v", err)
				}
				// The journal must keep the independent hold even if the process
				// stops before it can save another engine checkpoint.
				if err := os.WriteFile(path, originalHistory, 0600); err != nil {
					t.Fatal(err)
				}
				restarted, _ := open()
				restarted.RestoreState()
				if s := restarted.adaptiveSource().status(); s.NeedsRebuild || s.Scale != .02 {
					t.Fatalf("healthy rows should match the original checkpoint after repair: %+v", s)
				}
				if err := restarted.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}); err == nil || !strings.Contains(err.Error(), "trade history") {
					t.Fatalf("restart cleared independent hold after the trade store was repaired: %v", err)
				}
				restarted.prevPrice["A"] = 100
				if err := restarted.ReducePosition(context.Background(), "A", 4, "long"); err != nil || b.buys != 0 || b.sells != 1 || restarted.ledger["A"].qty != 6 {
					t.Fatalf("independent hold blocked reduction of the owned position: %v", err)
				}
				return
			}
			accepted := 2
			if name == "newer confirmed close" {
				accepted++
			}
			if s.NeedsRebuild || s.Scale != .02 || s.Admission.Accepted != accepted || s.LossStreak != accepted {
				t.Fatalf("healthy store did not preserve the confirmed recent losses: %+v", s)
			}
		})
	}
}

func adaptiveHoldRecoveryCheckpoint(t *testing.T, resets bool) adaptiveStateJSON {
	t.Helper()
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	bad := admittedLearningTrade("outside-current-window", -10, time.Now().AddDate(0, 0, -20))
	bad.CommissionSource = "estimated"
	a.account(bad)
	state := a.stateJSON()
	if !state.NeedsRebuild || len(state.History) != 0 {
		t.Fatal("fixture must retain a hold whose rejected input is absent from accepted history")
	}
	if resets {
		state.TickerResets = map[string]time.Time{"OTHER": time.Now().Add(-time.Hour)}
	}
	return state
}

func TestAdaptiveHoldRecoveryRetainsCheckpointHoldAfterStoreLoad(t *testing.T) {
	for _, resets := range []bool{false, true} {
		t.Run(map[bool]string{false: "without-ticker-reset", true: "with-ticker-reset"}[resets], func(t *testing.T) {
			r := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
			if !r.loadRecent(adaptiveHoldRecoveryStore(t), time.Now().AddDate(0, 0, -14)) || r.status().NeedsRebuild {
				t.Fatal("fresh valid history must load without manufacturing a hold")
			}
			r.restoreResets(adaptiveHoldRecoveryCheckpoint(t, resets))
			if !r.status().NeedsRebuild || r.scale() != 0 || !r.blocked("UNRELATED") || r.status().Admission.Accepted != 1 {
				t.Fatal("store-loaded recovery erased the saved safety restriction or replaced current history", r.status())
			}
			view, err := r.snapshot(time.Now())
			if err != nil || !view.Info().EntryBlocked {
				t.Fatal("captured state must retain recovered restriction", err)
			}
		})
	}
}

func TestAdaptiveHoldRecoveryNativeRestartRetainsPriorWindowRestriction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	saved := adaptiveHoldRecoveryCheckpoint(t, false)
	if err := SaveEngineState(path, engineStateJSON{Adaptive: &saved}); err != nil {
		t.Fatal(err)
	}
	e := recoveryEngine(t, path, &fakeBroker{}, adaptiveHoldRecoveryStore(t))
	r := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	e.SetAdaptive(r)
	if !e.adStoreLoaded || r.status().NeedsRebuild {
		t.Fatal("fixture did not take the actual store-loaded startup branch")
	}
	e.RestoreState()
	if !r.status().NeedsRebuild || r.scale() != 0 || !r.blocked("UNRELATED") {
		t.Fatal("native restart authorized new risk after dropping a saved quarantine", r.status())
	}
	e.saveState()
	again, err := LoadEngineState(path)
	if err != nil || again.Adaptive == nil || !again.Adaptive.NeedsRebuild {
		t.Fatal("subsequent checkpoint failed to retain the recovered hold", err)
	}
}

func TestAdaptiveHoldRecoveryFreshStoreCannotClearExistingRestriction(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	a.restore(adaptiveHoldRecoveryCheckpoint(t, false))
	if !a.loadRecent(adaptiveHoldRecoveryStore(t), time.Now().AddDate(0, 0, -14)) {
		t.Fatal("verified store load unexpectedly failed")
	}
	if !a.status().NeedsRebuild || a.scale() != 0 || a.status().Admission.Accepted != 1 {
		t.Fatal("successful window reload became permission to clear existing review", a.status())
	}
}

func TestAdaptiveHoldRecoveryHealthyCheckpointKeepsCurrentHistory(t *testing.T) {
	r := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	r.loadRecent(adaptiveHoldRecoveryStore(t), time.Now().AddDate(0, 0, -14))
	empty := NewAdaptive(r.cfg)
	r.restoreResets(empty.stateJSON())
	if r.status().NeedsRebuild || r.scale() != 1 || r.status().Admission.Accepted != 1 || r.status().Losses != 1 {
		t.Fatal("healthy empty account checkpoint replaced verified cross-account history", r.status())
	}
}

func TestAdaptiveHoldRecoveryDoesNotBlockProtectiveReduction(t *testing.T) {
	r := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	r.loadRecent(adaptiveHoldRecoveryStore(t), time.Now().AddDate(0, 0, -14))
	r.restoreResets(adaptiveHoldRecoveryCheckpoint(t, false))
	if !r.status().NeedsRebuild {
		t.Fatal("fixture did not preserve the safety hold")
	}
	b := &fakeBroker{}
	e := manualReduceFixture(t, 10, b)
	e.SetAdaptive(r)
	if err := e.ReducePosition(context.Background(), "A", 4, "long"); err != nil || b.buys != 0 || b.sells != 1 {
		t.Fatal("recovered entry hold blocked protective reduction", err)
	}
}

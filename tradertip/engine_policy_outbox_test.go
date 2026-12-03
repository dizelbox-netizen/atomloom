package main

import (
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

func TestPolicyOutboxRestoresConfirmedFinancialOutcome(t *testing.T) {
	for stage, label := range []string{"before publication", "after trade publication", "after policy publication"} {
		t.Run(label, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "engine.json")
			store, err := trades.NewStore(filepath.Join(dir, "trades"))
			if err != nil {
				t.Fatal(err)
			}
			at := time.Now().Add(-time.Second)
			closed := admittedLearningTrade("confirmed-close", -11, at)
			e := recoveryEngine(t, path, &fakeBroker{}, store)
			e.closedOutbox = []trades.Trade{closed}
			adaptiveOutboxCheckpointOnly(t, e)
			if stage >= 1 {
				if err := store.Add(closed); err != nil {
					t.Fatal(err)
				}
			}
			if stage >= 2 {
				provider, err := tune.NewLiveProvider(dir, tune.ModeObserve, false)
				if err != nil {
					t.Fatal(err)
				}
				err = provider.ReportTrade(closed, at)
				provider.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			for launch := 0; launch < 2; launch++ {
				provider, err := tune.NewLiveProvider(dir, tune.ModeObserve, false)
				if err != nil {
					t.Fatal(err)
				}
				r := recoveryEngine(t, path, &fakeBroker{}, store)
				r.SetParamProvider(provider)
				callbacks := 0
				r.onClosed = func(trades.Trade) { callbacks++ }
				r.RestoreState()
				metrics, _ := provider.Rolling()
				provider.Close()
				saved, err := LoadEngineState(path)
				if err != nil || saved == nil || len(saved.ClosedOutbox) != 0 || callbacks != 0 {
					t.Fatalf("launch %d: unexpected outbox checkpoint or live callback: %v, %d", launch, err, callbacks)
				}
				if metrics.N != 1 || metrics.PnL != closed.PnL {
					t.Fatalf("launch %d: financial close missing or repeated after recovery: %+v", launch, metrics)
				}
			}
			rows, err := store.All()
			if err != nil || len(rows) != 1 || rows[0].Commission != closed.Commission {
				t.Fatalf("history lost or duplicated the confirmed commission: %v, %+v", err, rows)
			}
		})
	}
}

func TestPolicyOutboxKeepsPartialFillCloseDuringPolicyFailure(t *testing.T) {
	for _, label := range []string{"required provider unavailable", "financial write rejected"} {
		t.Run(label, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "engine.json")
			store, err := trades.NewStore(filepath.Join(dir, "trades"))
			if err != nil {
				t.Fatal(err)
			}
			e := recoveryEngine(t, path, &fakeBroker{}, store)
			e.policyRequired = true
			if label == "financial write rejected" {
				e.SetParamProvider(&policyReporterSpy{fail: true})
			}
			entryAt := time.Now().Add(-2 * time.Minute)
			e.fillMu.Lock()
			e.fixtureNativeFill("A", true, 10, 100, 1, "entry", "", nil, entryAt, true, e.fixtureEntryDecision("A", true, 100, "", nil, entryAt))
			e.fixtureNativeFill("A", false, 4, 95, .4, "partial exit", "", nil, entryAt.Add(time.Minute), true, nil)
			e.fillMu.Unlock()
			if rows, err := store.All(); err != nil || len(rows) != 0 {
				t.Fatalf("partially open position entered the close history: %v, %+v", err, rows)
			}
			e.fillMu.Lock()
			e.fixtureNativeFill("A", false, 6, 98, .6, "final exit", "", nil, time.Now(), true, nil)
			e.fillMu.Unlock()
			saved, err := LoadEngineState(path)
			if err != nil || saved == nil || len(saved.ClosedOutbox) != 1 {
				t.Fatalf("financial policy failure lost the pending close: %v", err)
			}
			closed := saved.ClosedOutbox[0]
			if closed.PnL != -34 || closed.Commission != 2 || e.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) == nil {
				t.Fatalf("incorrect result or missing entry restriction: PnL=%v commission=%v", closed.PnL, closed.Commission)
			}
			provider, err := tune.NewLiveProvider(dir, tune.ModeObserve, false)
			if err != nil {
				t.Fatal(err)
			}
			defer provider.Close()
			r := recoveryEngine(t, path, &fakeBroker{}, store)
			r.SetParamProvider(provider)
			r.RestoreState()
			r.retryPendingClosedTrades()
			metrics, _ := provider.Rolling()
			saved, err = LoadEngineState(path)
			if err != nil || saved == nil || len(saved.ClosedOutbox) != 0 || metrics.N != 1 || metrics.PnL != -34 {
				t.Fatalf("recovery lost or repeated the partial fills: %v, %+v", err, metrics)
			}
			if label == "financial write rejected" && r.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) == nil {
				t.Fatal("recovered intake cleared the financial review restriction")
			}
		})
	}
}

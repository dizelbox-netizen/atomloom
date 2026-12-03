package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/trades"
)

type attributionRepairBroker struct {
	quantityRepairBroker
	orders map[string]broker.Order
}

func (b *attributionRepairBroker) SelectedAccountID() string { return "selected" }

func (b *attributionRepairBroker) LookupSubmission(ctx context.Context, r broker.OrderRequest) (broker.SubmissionObservation, error) {
	o, err := b.quantityRepairBroker.LookupSubmission(ctx, r)
	o.Order = b.orders[r.RequestID]
	return o, err
}

func attributionRepairFixture(t *testing.T) (*Engine, *attributionRepairBroker, trades.Trade) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "selected")
	store, err := trades.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	b := &attributionRepairBroker{orders: map[string]broker.Order{}}
	b.changeSnapshot = func(s *broker.AccountSnapshot) {
		s.Positions = []broker.Position{}
		s.Equity = s.Cash
	}
	e := recoveryEngine(t, filepath.Join(dir, "engine.json"), b, store)
	e.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02}))
	e.RestoreState()
	decision, err := trades.SealEntryDecision(trades.EntryDecision{
		Ticker: "A", Buy: true, At: time.Now(), Strategy: "api-request", ReferencePrice: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	cash := trades.NewLifecycleCash("A", false, 0, 0)
	var entry, exit time.Time
	for _, action := range []struct {
		buy, fills bool
		price      float64
	}{
		{true, false, 99}, {true, true, 100}, {false, false, 101}, {false, true, 99},
	} {
		request, err := e.beginSubmission(Action{Ticker: "A", IsBuy: action.buy, Shares: 10}, action.price)
		if err != nil {
			t.Fatal(err)
		}
		fee := 0.0
		order := broker.Order{ID: "exchange-" + request.RequestID, Ticker: "A", IsBuy: action.buy,
			Shares: 10, Price: action.price, Status: statusCanceled, Commission: &fee}
		if action.fills {
			at := time.Now().UTC()
			fee = .5
			order.FilledShares, order.FilledPrice, order.Status = 10, action.price, statusFilled
			fill := &orderFillEvidence{OrderID: order.ID, Ticker: "A", Buy: action.buy, RequestedShares: 10,
				CumulativeShares: 10, CumulativeNotional: 10 * action.price, CumulativeCommission: fee}
			if action.buy {
				fill.EntryDecision, entry = decision, at
			} else {
				exit = at
			}
			e.mu.Lock()
			err = e.appendFillLocked("A", action.buy, 10, action.price, fee, "broker", "fixture", at, fill)
			e.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			if err := cash.Record(trades.LifecycleCashEvent{Entry: action.buy, Shares: 10, OriginalShares: 10,
				Price: action.price, Fee: fee, OriginalFee: fee, FeeSource: "broker", At: at.Format(time.RFC3339Nano),
				OrderID: order.ID, RequestedShares: 10, CumulativeShares: 10, CumulativeNotional: 10 * action.price}); err != nil {
				t.Fatal(err)
			}
		}
		b.orders[request.RequestID] = order
		e.finishSubmission(request.RequestID, "A", order.ID)
	}
	original := trades.Trade{ID: "agent-close", Ticker: "A", Qty: 10, EntryPrice: 100, ExitPrice: 99,
		EntryTime: entry.Format(time.RFC3339Nano), ExitTime: exit.Format(time.RFC3339Nano),
		PnL: -11, PnLPct: -1.1, Commission: 1, CommissionSource: "broker", PnLPctBasis: trades.LifecycleNotionalReturn,
		CashFlow: cash, EntryDecision: decision, ContextSource: "snapshot", Strategy: "ИИ-агент"}
	if reason := trades.LearningOutcomeExclusion(original, time.Now()); reason != "invalid_entry_decision" {
		t.Fatalf("fixture lacks exact attribution failure: %s", reason)
	}
	if err := store.Add(original); err != nil {
		t.Fatal(err)
	}
	e.accountAdaptiveOutcome(original)
	if err := e.saveStateSerial(); err != nil {
		t.Fatal(err)
	}
	return e, b, original
}

func TestAdaptiveAttributionRepairReplaysAndCountsLossOnce(t *testing.T) {
	ctx := context.Background()
	e, b, original := attributionRepairFixture(t)
	path, store := e.statePath, e.trades
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	held, err := os.ReadFile(path + ".holds.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	check := func(e *Engine) {
		t.Helper()
		rows, err := store.All()
		if err != nil || len(rows) != 1 || !trades.SameLearningRecord(rows[0], original) {
			t.Fatalf("original outcome changed: %v", err)
		}
		s := e.adaptiveSource().status()
		if e.requiresReconciliation() || s.NeedsRebuild || s.Admission.Accepted != 1 || s.Losses != 1 || s.Scale != 1 {
			t.Fatalf("one verified loss must be counted once: %+v", s)
		}
		raw, ref, err := e.adaptiveSource().sourceEvidence()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := replayAdaptiveSource(raw, *ref); err != nil {
			t.Fatalf("adaptive transition did not reproduce: %v", err)
		}
	}
	if err := e.ReconcileAdaptiveAttribution(ctx, "selected", original.ID); err != nil {
		t.Fatal(err)
	}
	check(e)
	if err := e.ReconcileAdaptiveAttribution(ctx, "selected", original.ID); err != nil {
		t.Fatal(err)
	}
	resolved, err := os.ReadFile(path + ".holds.jsonl")
	if err != nil || !bytes.HasPrefix(resolved, held) || bytes.Count(resolved, []byte{'\n'}) != 2 {
		t.Fatalf("original hold changed or resolution was duplicated: %v", err)
	}
	if b.lookups != 4 || b.snapshots != 2 || b.orderReads != 2 || b.buys+b.sells+b.cancels != 0 {
		t.Fatal("reconciliation did not limit itself to broker reads")
	}
	// Restore the earlier checkpoint to simulate a crash after the append.
	if err := os.WriteFile(path, old, 0600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		e = recoveryEngine(t, path, b, store)
		e.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02}))
		e.RestoreState()
		check(e)
		if err := e.saveStateSerial(); err != nil {
			t.Fatal(err)
		}
	}
	second := admittedLearningTrade("second-loss", -3, time.Now())
	if err := store.Add(second); err != nil {
		t.Fatal(err)
	}
	e.accountAdaptiveOutcome(second)
	if s := e.adaptiveSource().status(); s.LossStreak != 2 || s.Scale != .02 {
		t.Fatalf("next confirmed loss must preserve the 50x size reduction: %+v", s)
	}
	e.mu.Lock()
	e.accountingHaltLocked("B", "unrelated broker accounting")
	e.mu.Unlock()
	if err := e.saveStateSerial(); err != nil {
		t.Fatal(err)
	}
	e = recoveryEngine(t, path, b, store)
	e.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02}))
	e.RestoreState()
	if s := e.adaptiveSource().status(); s.NeedsRebuild || s.Losses != 2 || s.Scale != .02 || !e.requiresReconciliation() {
		t.Fatalf("restart lost either verified losses or the independent restriction: %+v", s)
	}
}

func TestAdaptiveAttributionRejectsDisputedInputs(t *testing.T) {
	for _, scenario := range []string{"other-hold", "fee", "working", "journal", "live"} {
		t.Run(scenario, func(t *testing.T) {
			e, b, original := attributionRepairFixture(t)
			switch scenario {
			case "other-hold":
				e.mu.Lock()
				e.accountingHaltLocked("B", "unresolved broker accounting")
				e.mu.Unlock()
			case "fee":
				for id, order := range b.orders {
					if order.FilledShares > 0 {
						changed := *order.Commission + .01
						order.Commission = &changed
						b.orders[id] = order
					}
				}
			case "working":
				b.working = true
			case "journal":
				path := e.statePath + ".submissions.jsonl"
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, raw[:len(raw)-1], 0600); err != nil {
					t.Fatal(err)
				}
			case "live":
				b.live = true
			}
			path := e.statePath + ".holds.jsonl"
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := e.ReconcileAdaptiveAttribution(context.Background(), "selected", original.ID); err == nil {
				t.Fatal("disputed evidence accepted")
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(after, before) || !e.adaptiveSource().status().NeedsRebuild {
				t.Fatalf("failed reconciliation removed a hold: %v", err)
			}
		})
	}
}

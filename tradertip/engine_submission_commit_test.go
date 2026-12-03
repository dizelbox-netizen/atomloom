package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"tradertip/internal/risk"
	"tradertip/internal/tune"
)

// Deterministic interleaving at the existing context checkpoint. The callback
// models a risk/analytics worker changing state while the intent was fsynced;
// there is no production test hook, sleep, broker connection or trader startup.
type intentInterleavingContext struct {
	context.Context
	path        string
	once        sync.Once
	afterIntent func()
}

func (c *intentInterleavingContext) Err() error {
	if _, err := os.Stat(c.path + ".submissions.jsonl"); err == nil {
		c.once.Do(c.afterIntent)
	}
	return c.Context.Err()
}

// These scenarios instrument Err at precise points inside the serialized
// transaction. A standard deadline child does not forward each Err call to its
// parent. Exercise the same critical section under the production serializer;
// the public command deadline/admission is covered by TestEngineLifetime.
func placeAtSubmissionCheckpoints(e *Engine, ctx context.Context, a Action) error {
	return e.withOrderLock(ctx, func() error { return e.placeSerial(ctx, a, nil) })
}

func TestCommittedSubmissionRechecksSafetyAfterIntent(t *testing.T) {
	for _, kind := range []string{"daily-risk", "accounting-hold", "unknown-execution", "policy-revision"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			b := &fakeBroker{}
			e := recoveryEngine(t, path, b, nil)
			e.cfg.MaxEntriesDay, e.cfg.MaxEntryAttemptsDay, e.cfg.MinEntryInterval = 1, 1, time.Hour
			a := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100}
			var p *tune.LiveProvider
			if kind == "policy-revision" {
				p = profileProvider(t, true, false)
				e.SetParamProvider(p)
				a = profileAction(t, e, p)
			}
			interleaved := false
			ctx := &intentInterleavingContext{Context: context.Background(), path: path, afterIntent: func() {
				pending, err := readPendingSubmissions(path + ".submissions.jsonl")
				if err != nil || len(pending) != 1 {
					t.Fatalf("interleaving did not follow durable intent: %v %d", err, len(pending))
				}
				interleaved = true
				switch kind {
				case "daily-risk":
					e.rk.SetState(risk.State{Day: time.Now(), Halted: true, HaltReason: "post-intent risk stop"})
					e.saveState()
				case "accounting-hold":
					e.HoldNewEntries("post-intent safety stop")
				case "unknown-execution":
					e.mu.Lock()
					e.uncertainExecutionLocked("*", "other-order")
					e.mu.Unlock()
				case "policy-revision":
					if err := p.SetMode(tune.ModeOff); err != nil {
						t.Fatal(err)
					}
				}
			}}
			err := placeAtSubmissionCheckpoints(e, ctx, a)
			if !interleaved {
				t.Fatalf("scenario stopped before intended interleaving: %v", err)
			}
			if err == nil || b.buys != 0 || e.entryCountSnapshot() != 0 {
				t.Fatalf("post-intent %s reached broker: err=%v buys=%d entries=%d", kind, err, b.buys, e.entryCountSnapshot())
			}
			pending, readErr := readPendingSubmissions(path + ".submissions.jsonl")
			if readErr != nil || len(pending) != 0 {
				t.Fatalf("locally rejected intent left unresolved: %v %+v", readErr, pending)
			}
			if e.entryAttempts != 1 {
				t.Fatal("conservative reserved attempt was refunded or counted twice")
			}
			restored := recoveryEngine(t, path, b, nil)
			restored.cfg.MaxEntryAttemptsDay = 1
			restored.RestoreState()
			if restored.entryAttempts != 1 || restored.entryCountSnapshot() != 0 || restored.uncertainTickers["SBER"] {
				t.Fatal("recovery lost the spent attempt or invented an uncertain own order")
			}
			if kind == "daily-risk" && !restored.rk.State().Halted {
				t.Fatal("recovery cleared the independent risk stop")
			}
			if kind == "accounting-hold" && len(restored.accountingIssues) == 0 {
				t.Fatal("recovery cleared the safety hold")
			}
			if kind == "unknown-execution" && !restored.uncertainTickers["*"] {
				t.Fatal("completing the local intent cleared another unresolved order")
			}
		})
	}
}

func TestCommittedSubmissionDoesNotRejectItsOwnReservedAttempt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &fakeBroker{}
	e := recoveryEngine(t, path, b, nil)
	e.cfg.MaxEntriesDay, e.cfg.MaxEntryAttemptsDay, e.cfg.MinEntryInterval = 1, 1, time.Hour
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil); err != nil {
		t.Fatal("own reserved attempt was rejected:", err)
	}
	if e.entryAttempts != 1 || e.entryCountSnapshot() != 1 || b.buys != 1 {
		t.Fatal("valid attempt was counted twice")
	}
	if err := e.place(context.Background(), Action{Ticker: "B", IsBuy: true, Shares: 1, Price: 100}, nil); err == nil || b.buys != 1 {
		t.Fatal("reservation leaked into a later order")
	}
}

func TestCommittedSubmissionEntryHaltStillAllowsReduction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &fakeBroker{}
	e := recoveryEngine(t, path, b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	interleaved := false
	ctx := &intentInterleavingContext{Context: context.Background(), path: path, afterIntent: func() {
		interleaved = true
		e.HoldNewEntries("post-intent entry halt")
		e.rk.SetState(risk.State{Day: time.Now(), Halted: true, HaltReason: "entry halt"})
	}}
	if err := placeAtSubmissionCheckpoints(e, ctx, Action{Ticker: "A", Shares: 5, Price: 100}); err != nil {
		t.Fatal("entry-only hold blocked reduction:", err)
	}
	if !interleaved || b.sells != 1 || e.ledger["A"].qty != 5 || e.entryAttempts != 0 {
		t.Fatal("reduction did not preserve existing accounting")
	}
}

func TestCommittedSubmissionNewUncertaintyBlocksReduction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &fakeBroker{}
	e := recoveryEngine(t, path, b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	ctx := &intentInterleavingContext{Context: context.Background(), path: path, afterIntent: func() {
		e.mu.Lock()
		e.uncertainExecutionLocked("A", "competing-reduction")
		e.mu.Unlock()
	}}
	if err := placeAtSubmissionCheckpoints(e, ctx, Action{Ticker: "A", Shares: 5, Price: 100}); err == nil {
		t.Fatal("uncertain competing exit did not stop reduction")
	}
	if b.sells != 0 || e.ledger["A"].qty != 10 || e.entryAttempts != 0 {
		t.Fatal("unverified reduction reached broker or changed the position")
	}
	pending, err := readPendingSubmissions(path + ".submissions.jsonl")
	if err != nil || len(pending) != 0 || !e.uncertainTickers["A"] {
		t.Fatal("local completion hid the competing uncertain order")
	}
}

func TestCommittedSubmissionCancellationCompletesUnsentIntent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &fakeBroker{}
	e := recoveryEngine(t, path, b, nil)
	e.cfg.MaxEntryAttemptsDay = 1
	base, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx := &intentInterleavingContext{Context: base, path: path, afterIntent: cancel}
	if err := placeAtSubmissionCheckpoints(e, ctx, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled intent was not rejected: %v", err)
	}
	pending, err := readPendingSubmissions(path + ".submissions.jsonl")
	if err != nil || len(pending) != 0 || b.buys != 0 || e.entryAttempts != 1 {
		t.Fatal("canceled unsent intent produced exposure, uncertainty or a budget refund")
	}
}

func TestCommittedSubmissionGuardCoversRequestOrderBroker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &identityBroker{t: t, path: path}
	e := recoveryEngine(t, path, b, nil)
	ctx := &intentInterleavingContext{Context: context.Background(), path: path, afterIntent: func() {
		e.HoldNewEntries("halt after durable client ID")
	}}
	if err := placeAtSubmissionCheckpoints(e, ctx, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}); err == nil {
		t.Fatal("durable client-ID submission bypassed final hold")
	}
	events := readSubmissionEvents(t, path)
	if len(b.requests) != 0 || b.buys+b.sells != 0 || len(events) != 2 || !events[0].BrokerBound || !events[1].Done || events[1].BrokerOrderID != "" {
		t.Fatal("locally rejected broker-bound intent was sent or falsely reported as executed")
	}
}

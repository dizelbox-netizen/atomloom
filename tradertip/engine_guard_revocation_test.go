package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/risk"
	"tradertip/internal/tune"
)

type revocationEngineBroker struct {
	*snapshotBroker
	t                  *testing.T
	path               string
	beforePost         func()
	entered, effects   int
	request            broker.OrderRequest
	uncertainAfterPost bool
}

func (b *revocationEngineBroker) SubmitOrder(broker.OrderRequest) (*broker.Order, error) {
	b.t.Fatal("context-aware broker was called through the legacy interface")
	return nil, nil
}

func (b *revocationEngineBroker) SubmitOrderContext(ctx context.Context, r broker.OrderRequest) (*broker.Order, error) {
	b.entered++
	b.request = r
	events := readSubmissionEvents(b.t, b.path)
	if len(events) != 1 || events[0].Request == nil || *events[0].Request != r || events[0].ID != r.RequestID {
		b.t.Fatal("adapter received a different request from durable intent")
	}
	before, bounded := ctx.Deadline()
	if !bounded {
		b.t.Fatal("engine did not preserve the evidence deadline")
	}
	if b.beforePost != nil {
		b.beforePost()
	}
	if err := broker.CheckSubmissionGuard(ctx, r); err != nil {
		return nil, err
	}
	if after, ok := ctx.Deadline(); !ok || !before.Equal(after) {
		b.t.Fatal("safety recheck renewed the original deadline")
	}
	b.effects++
	if b.uncertainAfterPost {
		return nil, &broker.UncertainExecutionError{RequestID: r.RequestID, Cause: context.DeadlineExceeded}
	}
	return &broker.Order{ID: "exchange-" + r.RequestID, Ticker: r.Ticker, IsBuy: r.IsBuy, Shares: r.Shares, Price: r.Limit, Status: broker.StatusWorking}, nil
}

func TestGuardRevocationEngineLateHoldsBlockEntry(t *testing.T) {
	for _, kind := range []string{"daily-risk", "accounting", "unknown", "policy", "ledger"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.json")
			b := &revocationEngineBroker{snapshotBroker: validSnapshotBroker(), t: t, path: path}
			e := recoveryEngine(t, path, b, nil)
			e.cfg.MaxEntriesDay, e.cfg.MaxEntryAttemptsDay, e.cfg.MinEntryInterval = 1, 1, time.Hour
			e.cfg.MaxOrderErrors = 1
			a := Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}
			var p *tune.LiveProvider
			if kind == "policy" {
				// Keep the existing ten-share policy fixture within unchanged
				// concentration limits by supplying sufficient synthetic capital.
				b.snapshot.Equity, b.snapshot.Cash, b.snapshot.AvailableCash = 100000, 100000, 100000
				p = profileProvider(t, true, false)
				e.SetParamProvider(p)
				a = profileAction(t, e, p)
			}
			a = freshnessAction(t, a, time.Now())
			b.beforePost = func() {
				switch kind {
				case "daily-risk":
					e.rk.SetState(risk.State{Day: time.Now(), Halted: true, HaltReason: "late risk stop"})
					e.saveState()
				case "accounting":
					e.HoldNewEntries("late accounting stop")
				case "unknown":
					e.mu.Lock()
					e.uncertainExecutionLocked("*", "competing-request")
					e.mu.Unlock()
				case "policy":
					if err := p.SetMode(tune.ModeOff); err != nil {
						t.Fatal(err)
					}
				case "ledger":
					e.mu.Lock()
					e.ledger["B"] = &ledgerPos{qty: 1, avg: 100}
					e.mu.Unlock()
				}
			}
			err := e.place(context.Background(), a, nil)
			if b.entered != 1 || err == nil || b.effects != 0 || e.entryAttempts != 1 || e.entryCountSnapshot() != 0 {
				t.Fatalf("late %s reached Post: entered=%d effects=%d attempts=%d entries=%d err=%v", kind, b.entered, b.effects, e.entryAttempts, e.entryCountSnapshot(), err)
			}
			if halted, why := e.ErrHalted(a.Ticker); halted {
				t.Fatal("local refusal was counted as a broker rejection:", why)
			}
			pending, readErr := readPendingSubmissions(path + ".submissions.jsonl")
			events := readSubmissionEvents(t, path)
			if readErr != nil || len(pending) != 0 || len(events) != 2 || !events[1].Done || events[1].BrokerOrderID != "" {
				t.Fatal("unsent guard refusal invented an exchange order or uncertainty", readErr)
			}
			restored := recoveryEngine(t, path, b, nil)
			restored.RestoreState()
			if restored.entryAttempts != 1 || restored.entryCountSnapshot() != 0 || restored.uncertainTickers[a.Ticker] {
				t.Fatal("recovery changed own unsent outcome or spent attempt")
			}
			if kind == "daily-risk" && !restored.rk.State().Halted {
				t.Fatal("risk stop was cleared by restart")
			}
			if kind == "accounting" && len(restored.accountingIssues) == 0 {
				t.Fatal("accounting hold was cleared by restart")
			}
			if kind == "unknown" && !restored.uncertainTickers["*"] {
				t.Fatal("completion erased a competing uncertain order")
			}
		})
	}
}

func TestGuardRevocationEngineReductionPreservesEntryOnlyHold(t *testing.T) {
	for _, unknown := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "state.json")
		b := &revocationEngineBroker{snapshotBroker: validSnapshotBroker(), t: t, path: path}
		b.snapshot.Positions = []broker.Position{{Ticker: "A", Qty: 10, AvgPrice: 100}}
		b.positions = append([]broker.Position(nil), b.snapshot.Positions...)
		e := recoveryEngine(t, path, b, nil)
		e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
		b.beforePost = func() {
			e.HoldNewEntries("late entry-only hold")
			e.rk.SetState(risk.State{Day: time.Now(), Halted: true, HaltReason: "entry halt"})
			if unknown {
				e.mu.Lock()
				e.uncertainExecutionLocked("A", "competing-reduction")
				e.mu.Unlock()
			}
		}
		err := e.place(context.Background(), Action{Ticker: "A", Shares: 5, Price: 100}, nil)
		if b.entered != 1 || (err != nil) != unknown || b.effects != map[bool]int{false: 1, true: 0}[unknown] || e.entryAttempts != 0 || e.ledger["A"].qty != 10 {
			t.Fatalf("reduction guard classification: unknown=%v effects=%d err=%v", unknown, b.effects, err)
		}
		pending, readErr := readPendingSubmissions(path + ".submissions.jsonl")
		if readErr != nil || len(pending) != 0 || e.uncertainTickers["A"] != unknown {
			t.Fatal("reduction completion lost competing uncertainty", readErr)
		}
	}
}

func TestGuardRevocationEngineValidReservationAndUnknownOutcome(t *testing.T) {
	for _, unknown := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "state.json")
		b := &revocationEngineBroker{snapshotBroker: validSnapshotBroker(), t: t, path: path, uncertainAfterPost: unknown}
		e := recoveryEngine(t, path, b, nil)
		e.cfg.MaxEntriesDay, e.cfg.MaxEntryAttemptsDay, e.cfg.MinEntryInterval = 1, 1, time.Hour
		a := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, time.Now())
		err := e.place(context.Background(), a, nil)
		var uncertain *broker.UncertainExecutionError
		if errors.As(err, &uncertain) != unknown || (err != nil) != unknown || b.entered != 1 || b.effects != 1 || e.entryAttempts != 1 {
			t.Fatalf("own reservation rejected or result changed: %v", err)
		}
		pending, readErr := readPendingSubmissions(path + ".submissions.jsonl")
		if readErr != nil || (len(pending) == 1) != unknown || e.uncertainTickers["A"] != unknown {
			t.Fatal("wrong intent lifecycle after actual effect", readErr)
		}
		if unknown && uncertain.RequestID != b.request.RequestID {
			t.Fatal("uncertain submission lost the durable UUID")
		}
		restored := recoveryEngine(t, path, b, nil)
		restored.RestoreState()
		if restored.entryAttempts != 1 || restored.uncertainTickers["A"] != unknown {
			t.Fatal("restart lost reservation or uncertainty")
		}
	}
}

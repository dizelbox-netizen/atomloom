package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
)

type quantityRepairBroker struct {
	fakeBroker
	live                           bool
	snapshots, lookups, orderReads int
	changeSnapshot                 func(*broker.AccountSnapshot)
	changeOrder                    func(*broker.SubmissionObservation)
	working                        bool
	readError                      bool
	onLastSnapshot                 func()
}

func (b *quantityRepairBroker) Live() bool { return b.live }
func (b *quantityRepairBroker) SubmitOrder(broker.OrderRequest) (*broker.Order, error) {
	return nil, errors.New("unexpected order submission in reconciliation")
}
func (b *quantityRepairBroker) AccountSnapshot() (broker.AccountSnapshot, error) {
	b.snapshots++
	if b.readError {
		return broker.AccountSnapshot{}, errors.New("broker unavailable")
	}
	s := broker.AccountSnapshot{AccountID: "selected", RetrievedAt: time.Now().UTC(), Cash: 1000000, AvailableCash: 1000000, Equity: 1310000, Valuation: "broker_market", Positions: []broker.Position{{Ticker: "A", Qty: 3100, AvgPrice: 100}}}
	if b.changeSnapshot != nil {
		b.changeSnapshot(&s)
	}
	if b.snapshots == 2 && b.onLastSnapshot != nil {
		b.onLastSnapshot()
	}
	return s, nil
}
func (b *quantityRepairBroker) WorkingOrders() ([]broker.Order, error) {
	b.orderReads++
	if b.working {
		return []broker.Order{{ID: "unexpected", Ticker: "A", Shares: 1, Status: statusWorking}}, nil
	}
	return nil, nil
}
func (b *quantityRepairBroker) LookupSubmission(_ context.Context, r broker.OrderRequest) (broker.SubmissionObservation, error) {
	b.lookups++
	o := broker.SubmissionObservation{RequestID: r.RequestID, AccountID: "selected", RetrievedAt: time.Now().UTC(), Order: broker.Order{ID: "exchange-" + r.RequestID, Ticker: r.Ticker, IsBuy: r.IsBuy, Shares: r.Shares, FilledShares: r.Shares, FilledPrice: 100, Price: r.Limit, Status: statusFilled, Commission: new(float64)}}
	if b.changeOrder != nil {
		b.changeOrder(&o)
	}
	return o, nil
}

func quantityRepairFixture(t *testing.T) (*Engine, *quantityRepairBroker) {
	t.Helper()
	b := &quantityRepairBroker{}
	path := filepath.Join(t.TempDir(), "selected", "engine.json")
	e := recoveryEngine(t, path, b, nil)
	e.RestoreState()
	e.ledger["A"] = &ledgerPos{qty: 3100, opened: 6400, avg: 100, entryTime: time.Now().Add(-time.Hour)}
	for _, shares := range []int{3200, 100} {
		r, err := e.beginSubmission(Action{Ticker: "A", Shares: shares}, 100)
		if err != nil {
			t.Fatal(err)
		}
		o := &orderFillEvidence{OrderID: "exchange-" + r.RequestID, Ticker: "A", RequestedShares: shares, CumulativeShares: shares, CumulativeNotional: float64(shares) * 100}
		e.mu.Lock()
		err = e.appendFillLocked("A", false, shares, 100, 0, "broker", "synthetic partial exit", time.Now().UTC(), o)
		e.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		e.finishSubmission(r.RequestID, "A", o.OrderID)
	}
	e.mu.Lock()
	e.accountingHaltLocked("A", "original entry costs unknown")
	e.accountingHaltLocked("*", "adaptive financial admission requires independent review")
	e.uncertainExecutionLocked("A", "checkpoint/journal-discrepancy")
	e.mu.Unlock()
	if err := e.saveStateSerial(); err != nil {
		t.Fatal(err)
	}
	return e, b
}

func TestQuantityReconciliationPreservesMoneyHoldsAndReplaysAfterRestart(t *testing.T) {
	e, b := quantityRepairFixture(t)
	before, _ := os.ReadFile(e.statePath + ".holds.jsonl")
	if err := e.ReconcileJournalQuantity(context.Background(), "A", "selected"); err != nil {
		t.Fatal(err)
	}
	if b.lookups != 2 || b.snapshots != 2 || b.orderReads != 2 || b.buys+b.sells+b.cancels != 0 {
		t.Fatal("unexpected broker effects", b)
	}
	after, _ := os.ReadFile(e.statePath + ".holds.jsonl")
	if !bytes.HasPrefix(after, before) || len(after) == len(before) {
		t.Fatal("original evidence rewritten or not extended")
	}
	j, err := parseAccountingOriginal(after)
	if err != nil || j.state.Uncertain["A"] || j.state.QuantityResolutions["A"] == 0 || len(j.state.Issues) != 2 {
		t.Fatal("resolution failed to replay", err)
	}
	for i := 0; i < 2; i++ {
		if i > 0 {
			e = recoveryEngine(t, e.statePath, b, nil)
			e.RestoreState()
		}
		if e.uncertainTickers["A"] || e.ledger["A"].qty != 3100 || e.accountingIssues["A"] != "original entry costs unknown" || e.accountingIssues["*"] == "" {
			t.Fatal("quantity repair changed history or failed restart")
		}
		if err := e.checkAccountingOrder(Action{Ticker: "A", Shares: 100}); err != nil {
			t.Fatal("verified reduction blocked", err)
		}
		if err := e.checkAccountingOrder(Action{Ticker: "A", IsBuy: true, Shares: 1}); err == nil {
			t.Fatal("repair authorised a new entry")
		}
		read, err := e.checkAccountingOrderObserved(Action{Ticker: "A", Shares: 100}, true, "repair-test")
		if err != nil || read.Source == nil {
			t.Fatal("original guard state no longer has a source", err)
		}
		raw, _, err := e.accountingOriginalEvidence()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := replayAccountingOriginal(raw, read); err != nil {
			t.Fatal("repair lost offline guard replay", err)
		}
	}
}

func TestQuantityReconciliationCrashAfterAppendAndNewIncident(t *testing.T) {
	e, b := quantityRepairFixture(t)
	old, err := os.ReadFile(e.statePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.ReconcileJournalQuantity(context.Background(), "A", "selected"); err != nil {
		t.Fatal(err)
	}
	// Simulate a crash between durable resolution append and checkpoint commit.
	if err := os.WriteFile(e.statePath, old, 0600); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, e.statePath, b, nil)
	r.RestoreState()
	if r.uncertainTickers["A"] || r.uncertainTickers["*"] {
		t.Fatal("stale exact source resurrected repaired heuristic", r.uncertainTickers)
	}
	if err := r.saveStateSerial(); err != nil {
		t.Fatal("old checkpoint cannot acknowledge durable resolution", err)
	}
	r.mu.Lock()
	r.uncertainExecutionLocked("A", "real-unknown-request")
	r.mu.Unlock()
	if err := r.saveStateSerial(); err != nil {
		t.Fatal(err)
	}
	r = recoveryEngine(t, e.statePath, b, nil)
	r.RestoreState()
	if !r.uncertainTickers["A"] || r.checkAccountingOrder(Action{Ticker: "A", Shares: 100}) == nil {
		t.Fatal("old resolution cleared a later real incident")
	}
	if err := r.ReconcileJournalQuantity(context.Background(), "A", "selected"); err == nil {
		t.Fatal("heuristic repair accepted real unknown request")
	}
}

func TestQuantityReconciliationImportedUnknownEntryTimeIsNotInvented(t *testing.T) {
	e, _ := quantityRepairFixture(t)
	e.ledger["A"].entryTime = time.Time{}
	if err := e.saveStateSerial(); err != nil {
		t.Fatal(err)
	}
	if err := e.ReconcileJournalQuantity(context.Background(), "A", "selected"); err != nil {
		t.Fatal(err)
	}
	st, err := LoadEngineState(e.statePath)
	if err != nil || !st.Ledger["A"].EntryTime.IsZero() || st.AccountingSafety.Issues["A"] != "original entry costs unknown" {
		t.Fatal("repair invented financial entry provenance", err)
	}
	r := recoveryEngine(t, e.statePath, e.br, nil)
	r.RestoreState()
	if r.uncertainTickers["A"] || !r.ledger["A"].entryTime.IsZero() {
		t.Fatal("imported quantity did not recover without inventing time")
	}
}

func TestQuantityReconciliationRefusesUnknownOrChangedState(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Engine, *quantityRepairBroker)
	}{
		{"live", func(e *Engine, b *quantityRepairBroker) { b.live = true }},
		{"unexplained lifecycle size", func(e *Engine, b *quantityRepairBroker) { e.ledger["A"].opened++ }},
		{"unknown request", func(e *Engine, b *quantityRepairBroker) {
			e.mu.Lock()
			e.uncertainExecutionLocked("A", "unknown")
			e.mu.Unlock()
		}},
		{"global uncertainty", func(e *Engine, b *quantityRepairBroker) {
			e.mu.Lock()
			e.uncertainExecutionLocked("*", "unknown")
			e.mu.Unlock()
		}},
		{"offline", func(e *Engine, b *quantityRepairBroker) { b.readError = true }},
		{"working broker order", func(e *Engine, b *quantityRepairBroker) { b.working = true }},
		{"working local order", func(e *Engine, b *quantityRepairBroker) { addWorking(e, "local", "A", false, 100, 100) }},
		{"different quantity", func(e *Engine, b *quantityRepairBroker) {
			b.changeSnapshot = func(s *broker.AccountSnapshot) { s.Positions[0].Qty++ }
		}},
		{"different account", func(e *Engine, b *quantityRepairBroker) {
			b.changeSnapshot = func(s *broker.AccountSnapshot) { s.AccountID = "other" }
		}},
		{"stale snapshot", func(e *Engine, b *quantityRepairBroker) {
			b.changeSnapshot = func(s *broker.AccountSnapshot) { s.RetrievedAt = s.RetrievedAt.Add(-time.Hour) }
		}},
		{"unverified valuation", func(e *Engine, b *quantityRepairBroker) {
			b.changeSnapshot = func(s *broker.AccountSnapshot) { s.Valuation = "entry_cost" }
		}},
		{"working native order", func(e *Engine, b *quantityRepairBroker) {
			b.changeOrder = func(o *broker.SubmissionObservation) { o.Order.Status = statusPartial; o.Order.FilledShares = 1 }
		}},
		{"wrong native identity", func(e *Engine, b *quantityRepairBroker) {
			b.changeOrder = func(o *broker.SubmissionObservation) { o.Order.ID = "other" }
		}},
		{"wrong native account", func(e *Engine, b *quantityRepairBroker) {
			b.changeOrder = func(o *broker.SubmissionObservation) { o.AccountID = "other" }
		}},
		{"missing broker fee", func(e *Engine, b *quantityRepairBroker) {
			b.changeOrder = func(o *broker.SubmissionObservation) { o.Order.Commission = nil }
		}},
		{"wrong broker fee", func(e *Engine, b *quantityRepairBroker) {
			b.changeOrder = func(o *broker.SubmissionObservation) { v := 1.; o.Order.Commission = &v }
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, b := quantityRepairFixture(t)
			tt.change(e, b)
			if err := e.ReconcileJournalQuantity(context.Background(), "A", "selected"); err == nil {
				t.Fatal("unverified reconciliation accepted")
			}
			if !e.uncertainTickers["A"] || b.buys+b.sells+b.cancels != 0 {
				t.Fatal("failed repair changed exposure or cleared uncertainty")
			}
		})
	}
	t.Run("late cancellation", func(t *testing.T) {
		e, b := quantityRepairFixture(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		b.onLastSnapshot = cancel
		if err := e.ReconcileJournalQuantity(ctx, "A", "selected"); !errors.Is(err, context.Canceled) || !e.uncertainTickers["A"] {
			t.Fatal(err)
		}
	})
	t.Run("append failure", func(t *testing.T) {
		e, b := quantityRepairFixture(t)
		b.onLastSnapshot = func() {
			if err := os.WriteFile(e.statePath+".holds.jsonl", []byte("invalid\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := e.ReconcileJournalQuantity(context.Background(), "A", "selected"); err == nil || !e.uncertainTickers["A"] || !e.uncertainTickers["*"] {
			t.Fatal("failed durable append acquired permission", err)
		}
	})
	t.Run("checkpoint failure after durable append", func(t *testing.T) {
		e, b := quantityRepairFixture(t)
		b.onLastSnapshot = func() {
			if err := os.WriteFile(e.statePath, []byte("invalid\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := e.ReconcileJournalQuantity(context.Background(), "A", "selected"); err == nil || !e.uncertainTickers["A"] {
			t.Fatal("failed checkpoint acquired permission", err)
		}
		raw, err := os.ReadFile(e.statePath + ".holds.jsonl")
		if err != nil {
			t.Fatal(err)
		}
		j, err := parseAccountingOriginal(raw)
		if err != nil || !j.state.Uncertain["A"] || j.state.QuantityResolutions["A"] == 0 {
			t.Fatal("append/checkpoint failure lost either incident or resolution", err)
		}
	})
}

func TestQuantityReconciliationRejectsCoherentEvidenceMutations(t *testing.T) {
	e, _ := quantityRepairFixture(t)
	if err := e.ReconcileJournalQuantity(context.Background(), "A", "selected"); err != nil {
		t.Fatal(err)
	}
	raw, _, err := e.accountingOriginalEvidence()
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name   string
		change func([]accountingHold)
	}{
		{"other prior cause", func(rows []accountingHold) { rows[len(rows)-2].Cause = "real unknown" }},
		{"legacy uncertainty", func(rows []accountingHold) { rows[len(rows)-2].Version = 0; rows[len(rows)-2].Cause = "" }},
		{"changed quantity", func(rows []accountingHold) { rows[len(rows)-1].Resolution.Quantity++ }},
		{"invented opened quantity", func(rows []accountingHold) { rows[len(rows)-1].Resolution.Opened++ }},
		{"removed native history", func(rows []accountingHold) {
			r := rows[len(rows)-1].Resolution
			r.Submissions = ""
			r.Observations = nil
		}},
		{"unmatched observation", func(rows []accountingHold) {
			rows[len(rows)-1].Resolution.Observations = rows[len(rows)-1].Resolution.Observations[:1]
		}},
		{"erased local fills", func(rows []accountingHold) { rows[len(rows)-1].Resolution.Fills = "" }},
		{"rewrite financial hold", func(rows []accountingHold) { rows[len(rows)-1].Reason = "new excuse" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rows := originalHoldRows(t, raw)
			tt.change(rows)
			if _, err := parseAccountingOriginal(coherentHoldRows(rows)); err == nil {
				t.Fatal("invalid repair accepted after recomputing hash chain")
			}
		})
	}
}

func TestQuantityReconciliationCheckpointCannotForgeOrLosePermission(t *testing.T) {
	e, _ := quantityRepairFixture(t)
	old, err := LoadEngineState(e.statePath)
	if err != nil {
		t.Fatal(err)
	}
	next := *old
	next.AccountingSafety = copyAccountingSafety(old.AccountingSafety)
	delete(next.AccountingSafety.Uncertain, "A")
	next.AccountingSafety.QuantityResolutions = map[string]int{"A": 100}
	if err := SaveEngineState(e.statePath, next); err == nil {
		t.Fatal("checkpoint invented a resolution")
	}
	if err := e.ReconcileJournalQuantity(context.Background(), "A", "selected"); err != nil {
		t.Fatal(err)
	}
	st, err := LoadEngineState(e.statePath)
	if err != nil {
		t.Fatal(err)
	}
	delete(st.AccountingSafety.Issues, "A")
	if err := SaveEngineState(e.statePath, *st); err == nil {
		t.Fatal("quantity resolution removed financial hold")
	}
}

func TestQuantityReconciliationHTTPStrictInputsAndOrigin(t *testing.T) {
	e, _ := quantityRepairFixture(t)
	d := &dashboard{eng: e}
	h := d.handler()
	for _, body := range []string{`null`, `{"ticker":"A","account":null}`, `{"ticker":"A","account":"wrong"}`, `{"ticker":"A","account":"selected","clearAll":true}`, `{"ticker":"A","ticker":"B","account":"selected"}`} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/accounting/reconcile-quantity", strings.NewReader(body)))
		if w.Code != 400 || !e.uncertainTickers["A"] {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "http://localhost/api/accounting/reconcile-quantity", strings.NewReader(`{"ticker":"A","account":"selected"}`))
	req.Header.Set("Origin", "http://foreign.example")
	h.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	w = httptest.NewRecorder()
	raw, _ := json.Marshal(map[string]string{"ticker": "A", "account": "selected"})
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/accounting/reconcile-quantity", bytes.NewReader(raw)))
	if w.Code != 200 || e.uncertainTickers["A"] {
		t.Fatal(w.Code, w.Body.String())
	}
}

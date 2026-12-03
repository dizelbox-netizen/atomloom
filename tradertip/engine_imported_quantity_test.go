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
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
)

func importedQuantityFixture(t *testing.T) (*Engine, *quantityRepairBroker) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "selected", "state.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{".submissions.jsonl", ".fills.jsonl"} {
		if err := os.WriteFile(path+suffix, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, uncertain := range []bool{false, true} {
		if err := appendAccountingJSON(path+".holds.jsonl", accountingHold{Ticker: "I", Reason: journalDiscrepancyCause, Uncertain: uncertain, At: time.Now().Add(-time.Hour).UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	b := &quantityRepairBroker{changeSnapshot: func(s *broker.AccountSnapshot) {
		s.Positions = []broker.Position{{Ticker: "I", Qty: 9, AvgPrice: 58.77}}
	}}
	e := recoveryEngine(t, path, b, nil)
	e.RestoreState()
	e.ledger["I"] = &ledgerPos{qty: 9, opened: 9, avg: 58.77, commissionEstimated: true}
	e.mu.Lock()
	e.uncertainExecutionLocked("I", "checkpoint/journal-discrepancy")
	e.accountingHaltLocked("*", "original independent financial review")
	e.mu.Unlock()
	if err := e.saveStateSerial(); err != nil {
		t.Fatal(err)
	}
	return e, b
}

func importedCoherentRows(rows []accountingHold) []byte {
	var raw []byte
	for i, row := range rows {
		if row.Version > 0 {
			row.Sequence = i + 1
			row.Previous = adaptiveSourceHash(raw)
			row.Digest = accountingHoldDigest(row)
		}
		line, _ := json.Marshal(row)
		raw = append(raw, append(line, '\n')...)
	}
	return raw
}

func TestImportedQuantityVerificationPreservesUnknownFinanceAndAllowsOnlyReduction(t *testing.T) {
	e, b := importedQuantityFixture(t)
	before, _ := LoadEngineState(e.statePath)
	rawBefore, _ := os.ReadFile(e.statePath + ".holds.jsonl")
	if err := e.ReconcileJournalQuantity(context.Background(), "I", "selected"); err == nil {
		t.Fatal("native partial-sale repair accepted an imported holding")
	}
	if err := e.VerifyImportedJournalQuantity(context.Background(), "I", "selected"); err != nil {
		t.Fatal(err)
	}
	after, err := LoadEngineState(e.statePath)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before.Ledger, after.Ledger) || !reflect.DeepEqual(before.AccountingSafety.Issues, after.AccountingSafety.Issues) || after.AccountingSafety.Uncertain["I"] {
		t.Fatal("imported verification changed historical finance or retained heuristic uncertainty")
	}
	if b.lookups != 0 || b.snapshots != 2 || b.orderReads != 2 || b.buys+b.sells+b.cancels != 0 {
		t.Fatal("unexpected broker mutation or invented native history")
	}
	for _, a := range []Action{{Ticker: "I", IsBuy: true, Shares: 1}, {Ticker: "OTHER", IsBuy: true, Shares: 1}, {Ticker: "I", Shares: 10}} {
		if e.checkAccountingOrder(a) == nil {
			t.Fatal("verification granted new exposure", a)
		}
	}
	if err := e.checkAccountingOrder(Action{Ticker: "I", Shares: 9}); err != nil {
		t.Fatal("verified current reduction blocked", err)
	}
	raw, _, err := e.accountingOriginalEvidence()
	if err != nil || !bytes.HasPrefix(raw, rawBefore) {
		t.Fatal("original legacy source rewritten", err)
	}
	rows := originalHoldRows(t, raw)
	proof := rows[len(rows)-1].Resolution
	if proof == nil || proof.Version != 2 || !proof.OriginalFinanceUnknown || len(proof.Observations) != 0 || !proof.EntryTime.IsZero() {
		t.Fatal("verification invented execution evidence")
	}
	read, err := e.checkAccountingOrderObserved(Action{Ticker: "I", Shares: 9}, true, "imported-test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := replayAccountingOriginal(raw, read); err != nil {
		t.Fatal("original guard no longer replayable", err)
	}
	if err := e.VerifyImportedJournalQuantity(context.Background(), "I", "selected"); err == nil {
		t.Fatal("replayed operation appended another resolution")
	}
	r := recoveryEngine(t, e.statePath, b, nil)
	r.RestoreState()
	if r.uncertainTickers["I"] || r.ledger["I"].qty != 9 || !r.ledger["I"].commissionEstimated || !r.ledger["I"].entryTime.IsZero() {
		t.Fatal("restart fabricated provenance or lost current quantity")
	}
	s, _ := b.AccountSnapshot()
	refs := r.publishPositionReferences(s, r.positionPublicationBasis(), time.Now())
	if refs["I"].Reference == "" {
		t.Fatal("verified imported holding has no signed reduction reference", refs)
	}
}

func TestImportedQuantityVerificationCrashAndNewUnknownIncident(t *testing.T) {
	e, b := importedQuantityFixture(t)
	old, _ := os.ReadFile(e.statePath)
	if err := e.VerifyImportedJournalQuantity(context.Background(), "I", "selected"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.statePath, old, 0600); err != nil {
		t.Fatal(err)
	} // exact stale checkpoint after a crash
	r := recoveryEngine(t, e.statePath, b, nil)
	r.RestoreState()
	if r.uncertainTickers["I"] || r.checkAccountingOrder(Action{Ticker: "I", Shares: 9}) != nil {
		t.Fatal("exact old checkpoint resurrected repaired heuristic")
	}
	if err := r.saveStateSerial(); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	r.uncertainExecutionLocked("I", "genuinely-unknown-request")
	r.mu.Unlock()
	if err := r.saveStateSerial(); err != nil {
		t.Fatal(err)
	}
	r = recoveryEngine(t, e.statePath, b, nil)
	r.RestoreState()
	if !r.uncertainTickers["I"] || r.checkAccountingOrder(Action{Ticker: "I", Shares: 1}) == nil {
		t.Fatal("old quantity proof erased new unknown request")
	}
	if err := r.VerifyImportedJournalQuantity(context.Background(), "I", "selected"); err == nil {
		t.Fatal("unknown execution was reclassified as an imported holding")
	}
}

func TestImportedQuantityVerificationRejectsKnownHistoryAndUncertainSources(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(*Engine, *quantityRepairBroker)
	}{
		{"LIVE", func(e *Engine, b *quantityRepairBroker) { b.live = true }},
		{"known entry time", func(e *Engine, b *quantityRepairBroker) { e.ledger["I"].entryTime = time.Now().Add(-time.Hour) }},
		{"known cash fees", func(e *Engine, b *quantityRepairBroker) { e.ledger["I"].commissionEstimated = false }},
		{"known partial exit", func(e *Engine, b *quantityRepairBroker) { e.ledger["I"].opened = 10 }},
		{"realized history", func(e *Engine, b *quantityRepairBroker) { e.ledger["I"].realized = 1 }},
		{"actual unknown request", func(e *Engine, b *quantityRepairBroker) {
			e.mu.Lock()
			e.uncertainExecutionLocked("I", "network-timeout")
			e.mu.Unlock()
		}},
		{"global uncertainty", func(e *Engine, b *quantityRepairBroker) {
			e.mu.Lock()
			e.uncertainExecutionLocked("*", "unavailable-source")
			e.mu.Unlock()
		}},
		{"current working order", func(e *Engine, b *quantityRepairBroker) { b.working = true }},
		{"changed quantity", func(e *Engine, b *quantityRepairBroker) {
			b.changeSnapshot = func(s *broker.AccountSnapshot) {
				s.Positions = []broker.Position{{Ticker: "I", Qty: 8, AvgPrice: 58.77}}
			}
		}},
		{"different account", func(e *Engine, b *quantityRepairBroker) {
			before := b.changeSnapshot
			b.changeSnapshot = func(s *broker.AccountSnapshot) { before(s); s.AccountID = "other" }
		}},
		{"old snapshot", func(e *Engine, b *quantityRepairBroker) {
			before := b.changeSnapshot
			b.changeSnapshot = func(s *broker.AccountSnapshot) { before(s); s.RetrievedAt = s.RetrievedAt.Add(-time.Hour) }
		}},
		{"unavailable broker", func(e *Engine, b *quantityRepairBroker) { b.readError = true }},
		{"target native intent", func(e *Engine, b *quantityRepairBroker) {
			r, err := e.beginSubmission(Action{Ticker: "I", Shares: 1}, 59)
			if err != nil {
				t.Fatal(err)
			}
			e.finishSubmission(r.RequestID, "I", "known-exchange")
		}},
		{"other unfinished native intent", func(e *Engine, b *quantityRepairBroker) {
			if _, err := e.beginSubmission(Action{Ticker: "OTHER", Shares: 1}, 10); err != nil {
				t.Fatal(err)
			}
		}},
		{"legacy fill stream", func(e *Engine, b *quantityRepairBroker) {
			e.mu.Lock()
			err := e.appendFillLocked("OTHER", true, 1, 10, 0, "estimated", "legacy unbound fixture", time.Now(), nil)
			e.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e, b := importedQuantityFixture(t)
			tt.change(e, b)
			if err := e.VerifyImportedJournalQuantity(context.Background(), "I", "selected"); err == nil {
				t.Fatal("unverified imported capacity accepted")
			}
			if !e.uncertainTickers["I"] || b.buys+b.sells+b.cancels != 0 {
				t.Fatal("failed verification changed exposure or cleared uncertainty")
			}
		})
	}
	t.Run("canceled caller", func(t *testing.T) {
		e, b := importedQuantityFixture(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		b.onLastSnapshot = cancel
		if err := e.VerifyImportedJournalQuantity(ctx, "I", "selected"); !errors.Is(err, context.Canceled) || !e.uncertainTickers["I"] {
			t.Fatal(err)
		}
	})
	t.Run("source append failure", func(t *testing.T) {
		e, b := importedQuantityFixture(t)
		b.onLastSnapshot = func() {
			if err := os.WriteFile(e.statePath+".holds.jsonl", []byte("invalid\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := e.VerifyImportedJournalQuantity(context.Background(), "I", "selected"); err == nil || !e.uncertainTickers["I"] || !e.uncertainTickers["*"] {
			t.Fatal("failed append permitted reduction", err)
		}
	})
}

func TestImportedQuantityVerificationRejectsCoherentlyAlteredProofs(t *testing.T) {
	e, _ := importedQuantityFixture(t)
	if err := e.VerifyImportedJournalQuantity(context.Background(), "I", "selected"); err != nil {
		t.Fatal(err)
	}
	raw, _, _ := e.accountingOriginalEvidence()
	for _, tt := range []struct {
		name   string
		change func([]accountingHold)
	}{
		{"legacy actual unknown", func(rows []accountingHold) {
			rows[1].Reason = "uncertain broker submission real-request; reconcile orders and positions"
		}},
		{"missing legacy time", func(rows []accountingHold) { rows[1].At = time.Time{} }},
		{"native cause different", func(rows []accountingHold) { rows[2].Cause = "unknown native request" }},
		{"invented financial provenance", func(rows []accountingHold) { rows[len(rows)-1].Resolution.OriginalFinanceUnknown = false }},
		{"partial-exit mode smuggling", func(rows []accountingHold) { rows[len(rows)-1].Resolution.Version = 1 }},
		{"changed broker quantity", func(rows []accountingHold) { rows[len(rows)-1].Resolution.After.Positions[0].Qty++ }},
		{"rewrite original financial restriction", func(rows []accountingHold) { rows[len(rows)-1].Reason = "clean" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rows := originalHoldRows(t, raw)
			tt.change(rows)
			if _, err := parseAccountingOriginal(importedCoherentRows(rows)); err == nil {
				t.Fatal("altered imported quantity proof accepted")
			}
		})
	}
}

func TestImportedQuantityVerificationHTTPStrictBoundary(t *testing.T) {
	e, _ := importedQuantityFixture(t)
	h := (&dashboard{eng: e}).handler()
	for _, body := range []string{`null`, `{"ticker":"I","account":null}`, `{"ticker":"I","account":"other"}`, `{"ticker":"I","account":"selected","version":2}`, `{"ticker":"I","ticker":"X","account":"selected"}`} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/accounting/verify-imported-quantity", strings.NewReader(body)))
		if w.Code != 400 || !e.uncertainTickers["I"] {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "http://localhost/api/accounting/verify-imported-quantity", strings.NewReader(`{"ticker":"I","account":"selected"}`))
	req.Header.Set("Origin", "https://foreign.example")
	h.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/accounting/verify-imported-quantity", strings.NewReader(`{"ticker":"I","account":"selected"}`)))
	if w.Code != 200 || e.uncertainTickers["I"] {
		t.Fatal(w.Code, w.Body.String())
	}
}

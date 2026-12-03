package main

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

func kellyFinalEngine(t *testing.T) (*Engine, *snapshotBroker, *trades.Store, Action) {
	t.Helper()
	b := validSnapshotBroker()
	s := kellyRawStore(t, kellyTenLosses(time.Now()))
	e := recoveryEngine(t, "", b, s)
	e.cfg.KellyCap, e.cfg.MaxShare = true, .2
	rc := e.rk.Config()
	rc.MaxPosShare = .2
	e.rk = risk.New(rc)
	if f := e.kellySizeFactor(); f != .2 {
		t.Fatal("calibration positive control", f)
	}
	a := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 3, Price: 100, StopDist: .05}, time.Now())
	return e, b, s, a
}

func TestKellyFinalControlInvalidationAndRefresh(t *testing.T) {
	for _, kind := range []string{"add", "read-error", "outbox", "restore", "risk-change", "cold"} {
		t.Run(kind, func(t *testing.T) {
			e, _, s, _ := kellyFinalEngine(t)
			if _, err := e.currentKellyControl(time.Now()); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "add":
				if err := s.Add(kellyFinancialTrade("new", -10, time.Now().Add(-time.Second))); err != nil {
					t.Fatal(err)
				}
				// An analytics read marks the new source ready, but cannot update
				// Kelly's admitted dataset or reuse the former generation.
				if _, err := s.All(); err != nil {
					t.Fatal(err)
				}
			case "read-error":
				if err := os.WriteFile(filepath.Join(s.Dir(), "2026", "11", "11.json"), []byte("[broken"), 0600); err != nil {
					t.Fatal(err)
				}
				if _, err := s.All(); err == nil {
					t.Fatal("corruption fixture missing")
				}
			case "outbox":
				e.mu.Lock()
				e.closedOutbox = append(e.closedOutbox, kellyFinancialTrade("unpublished", -10, time.Now()))
				e.mu.Unlock()
			case "restore":
				e.RestoreState()
			case "risk-change":
				rc := e.rk.Config()
				rc.PerTradeRisk /= 2
				e.rk = risk.New(rc)
			case "cold":
				e.mu.Lock()
				e.kellyControl = nil
				e.mu.Unlock()
			}
			if _, err := e.currentKellyControl(time.Now()); err == nil {
				t.Fatal("invalidated calibration remained armed", kind)
			}
			if kind == "add" || kind == "restore" || kind == "risk-change" || kind == "cold" {
				if f := e.kellySizeFactor(); f != .2 {
					t.Fatal("new complete admission failed", f)
				}
				if _, err := e.currentKellyControl(time.Now()); err != nil {
					t.Fatal("fresh admission could not rearm", err)
				}
			}
		})
	}
}

func TestKellyFinalOriginalReadCannotPublishAfterCloseOrOutbox(t *testing.T) {
	e, _, s, _ := kellyFinalEngine(t)
	_, read := e.kellySizeFactorObserved(true)
	e.mu.Lock()
	e.invalidateKellyControlLocked()
	e.mu.Unlock()
	e.publishKellyControl(s, read)
	if _, err := e.currentKellyControl(time.Now()); err == nil {
		t.Fatal("read overtaken by a close published stale calibration")
	}
	e.mu.Lock()
	e.closedOutbox = append(e.closedOutbox, kellyFinancialTrade("pending", -10, time.Now()))
	e.mu.Unlock()
	_, pending := e.kellySizeFactorObserved(true)
	if pending.ControlID != "" {
		t.Fatal("unpublished outcome allowed fresh capability")
	}
	if _, err := e.currentKellyControl(time.Now()); err == nil {
		t.Fatal("pending outcome was ignored")
	}
}

func TestKellyFinalSourceReplacementRequiresControlledRelease(t *testing.T) {
	for _, detach := range []bool{false, true} {
		e, _, original, a := kellyFinalEngine(t)
		e.SetTrades(original)
		if err := e.checkSubmissionSafety(a, nil, time.Now()); err != nil {
			t.Fatal("same-pointer attachment changed state", err)
		}
		var next *trades.Store
		if !detach {
			next = kellyRawStore(t, []trades.Trade{})
		}
		e.SetTrades(next)
		if e.trades != original || e.checkSubmissionSafety(a, nil, time.Now()) == nil {
			t.Fatal("history replacement bypassed controlled release")
		}
	}
}

func TestKellyFinalNoHistoryIOAndBusyStateDefersImmediately(t *testing.T) {
	e, _, s, a := kellyFinalEngine(t)
	basis, err := e.checkBrokerAccountEvidence(a, false)
	if err != nil {
		t.Fatal(err)
	}
	// A filesystem edit alone is not an observed generation change. The final
	// path must not discover it by performing I/O under order/adapter locks.
	if err := os.WriteFile(filepath.Join(s.Dir(), "2026", "11", "11.json"), []byte("[broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := e.checkKellyCapital(a, basis, time.Now()); err != nil {
		t.Fatal("final guard read filesystem instead of observed source state", err)
	}
	_, _ = s.All()
	if err := e.checkKellyCapital(a, basis, time.Now()); err == nil {
		t.Fatal("known source failure ignored")
	}
	e.mu.Lock()
	done := make(chan error, 1)
	go func() { _, err := e.currentKellyControl(time.Now()); done <- err }()
	select {
	case err := <-done:
		e.mu.Unlock()
		if err == nil {
			t.Fatal("busy state allowed entry")
		}
	case <-time.After(time.Second):
		e.mu.Unlock()
		t.Fatal("final Kelly guard blocked on Engine.mu")
	}
}

func TestKellyFinalCapitalAndStopRiskUseSeparateTightBounds(t *testing.T) {
	for _, kind := range []string{"allowed", "capital", "stop-risk", "no-stop", "nan-stop", "missing-basis", "missing-bound"} {
		t.Run(kind, func(t *testing.T) {
			e, _, _, a := kellyFinalEngine(t)
			switch kind {
			case "capital":
				a.Shares = 4 // 4*100.1 > 10000*.2*.2 = 400 RUB
			case "stop-risk":
				a.StopDist = .07 // 3*(100.1-93) = 21.3 > 20 RUB
			case "no-stop":
				a.StopDist = 0
			case "nan-stop":
				a.StopDist = math.NaN()
			}
			basis, err := e.checkBrokerAccountEvidence(a, false)
			if err != nil {
				// NaN stop is already refused upstream. This positive refusal
				// still proves it cannot reach the final capital admission.
				if kind == "nan-stop" {
					return
				}
				t.Fatal(err)
			}
			if kind == "missing-basis" {
				basis = nil
			}
			if kind == "missing-bound" {
				basis.baseFraction = 0
			}
			err = e.checkKellyCapital(a, basis, time.Now())
			if (err == nil) != (kind == "allowed") {
				t.Fatal("wrong Kelly admission", kind, err)
			}
			if kind == "allowed" && a.Shares != 3 {
				t.Fatal("already sized quantity multiplied again")
			}
		})
	}
}

func TestKellyFinalFutureOutcomeExpiresUnchangedCalibration(t *testing.T) {
	e, _, s, _ := kellyFinalEngine(t)
	deadline := time.Now().Add(time.Minute)
	if err := s.Add(kellyFinancialTrade("future", -10, deadline)); err != nil {
		t.Fatal(err)
	}
	if f := e.kellySizeFactor(); f != .2 {
		t.Fatal(f)
	}
	if _, err := e.currentKellyControl(deadline.Add(-time.Nanosecond)); err != nil {
		t.Fatal("future row prematurely invalidated causal prefix", err)
	}
	if _, err := e.currentKellyControl(deadline); err == nil {
		t.Fatal("newly available outcome reused unchanged old calibration")
	}
}

func TestKellyFinalReductionsDoNotRequireCalibration(t *testing.T) {
	for _, cover := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "state.json")
		b := &revocationEngineBroker{snapshotBroker: validSnapshotBroker(), t: t, path: path}
		e := recoveryEngine(t, path, b, nil)
		e.cfg.KellyCap = true
		qty := 10
		if cover {
			qty = -10 // legacy position; this test never opens a short
		}
		b.snapshot.Positions = []broker.Position{{Ticker: "A", Qty: qty, AvgPrice: 100}}
		b.positions = append([]broker.Position(nil), b.snapshot.Positions...)
		e.ledger["A"] = &ledgerPos{qty: qty, opened: 10, avg: 100}
		err := e.place(context.Background(), Action{Ticker: "A", IsBuy: cover, Cover: cover, Shares: 5, Price: 100}, nil)
		if err != nil || b.effects != 1 || e.entryAttempts != 0 {
			t.Fatal("entry-only Kelly check obstructed reduction", cover, err, b.effects)
		}
	}
}

func TestKellyFinalLateHistoryDenialCompletesUnsentIntent(t *testing.T) {
	for _, late := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "engine.json")
		b := &preflightContextBroker{executionOriginBroker: &executionOriginBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}, t: t, path: path}}
		store := kellyRawStore(t, kellyTenLosses(time.Now()))
		e := recoveryEngine(t, path, b, store)
		e.cfg.KellyCap, e.cfg.MaxShare = true, .2
		rc := e.rk.Config()
		rc.MaxPosShare = .2
		e.rk = risk.New(rc)
		if err := configureDecisionAudit(e, filepath.Join(filepath.Dir(path), "audit"), decisionParametersCode(), 8<<20); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = e.closeDecisionAudit() })
		if f := e.kellySizeFactor(); f != .2 {
			t.Fatal(f)
		}
		if late {
			b.beforeGuard = func() {
				if err := store.Add(kellyFinancialTrade("during-wait", -10, time.Now().Add(-time.Second))); err != nil {
					t.Fatal(err)
				}
			}
		}
		err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "SBER", IsBuy: true, Shares: 3, Price: 100, StopDist: .05}, time.Now()), nil)
		if (err != nil) != late || e.entryAttempts != 1 {
			t.Fatal("wrong entry/attempt result", late, err, e.entryAttempts)
		}
		pending, err := readPendingSubmissions(path + ".submissions.jsonl")
		if err != nil || len(pending) != 0 {
			t.Fatal("local refusal left uncertain intent", err)
		}
		raw, err := os.ReadFile(path + ".entry-preflights.jsonl")
		if err != nil {
			t.Fatal(err)
		}
		submissions, err := os.ReadFile(path + ".submissions.jsonl")
		if err != nil {
			t.Fatal(err)
		}
		pairs, err := readEntryPreflights(bytes.NewReader(raw), maxEntryPreflightJournalBytes)
		if err != nil || len(pairs) != 1 {
			t.Fatal("preflight journal damaged", err)
		}
		concluded := pairs[0].Concluded
		if late {
			if len(b.requests) != 0 || b.cash != 10000 || e.entryCountSnapshot() != 0 || concluded.Outcome != "adapter_guard_unsent" {
				t.Fatal("refusal invented an execution", len(b.requests), b.cash, concluded.Outcome)
			}
		} else if len(b.requests) != 1 || b.cash != 9700 || concluded.Outcome != "adapter_returned_ok" {
			t.Fatal("healthy final control failed", len(b.requests), b.cash, concluded.Outcome)
		}
		// Kelly is a distinct guard; it must not mislabel a successful broker
		// evidence check as basis_denied in the older adaptive receipt.
		for _, check := range concluded.AdaptiveChecks {
			if check.Outcome != "allowed_unscaled" {
				t.Fatal("Kelly refusal corrupted adaptive attribution", check.Outcome)
			}
		}
		result, err := verifyEntryPreflightBundle(raw, submissions, decisionParametersCode(), maxEntryPreflightJournalBytes)
		if err != nil || result.ExecutionAuthorized || result.FullExecutionReady || result.LiveApproved {
			t.Fatal("legacy financial receipt became invalid or overclaimed Kelly coverage", err)
		}
		if root := os.Getenv("TRADERTIP_KELLY_FINAL_EXPORT"); root != "" {
			name := "allowed"
			if late {
				name = "late-unsent"
			}
			folder := filepath.Join(root, name)
			if err := os.MkdirAll(folder, 0700); err != nil {
				t.Fatal(err)
			}
			report, _ := json.Marshal(result)
			observation, _ := json.Marshal(map[string]any{"shares": 3, "price": 100, "capital": 10000, "baseFraction": .2, "factor": .2, "stopDist": .05, "externalBrokerRequests": len(b.requests), "cash": b.cash, "outcome": concluded.Outcome, "kellyFinalReceiptVerified": result.Bindings[0].KellyFinalControlVerified})
			for file, value := range map[string][]byte{"preflights.jsonl": raw, "submissions.jsonl": submissions, "result.json": report, "observation.json": observation} {
				if err := os.WriteFile(filepath.Join(folder, file), value, 0600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

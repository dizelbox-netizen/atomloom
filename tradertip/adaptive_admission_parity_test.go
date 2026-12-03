package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/trades"
)

func TestAdaptiveAdmissionIndependentMissingFeeHoldSurvivesBeforeCheckpoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	pending := &PendingOrder{Ticker: "A", OrderID: "actual-execution-without-fee", Shares: 2, Filled: 2}
	e.mu.Lock()
	_, source := e.cumulativeFeeLocked(pending, 2, 100, nil)
	e.mu.Unlock()
	if source != "estimated" || e.accountingIssues["A"] == "" {
		t.Fatal("unconfirmed cost became a broker fact or lacked independent hold")
	}
	// Deliberately do not save a checkpoint: the append-only hold must survive
	// a crash in the interval before normal execution-state persistence.
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	if r.adaptiveSource() != nil || r.accountingIssues["A"] == "" || r.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) == nil {
		t.Fatal("independent fee uncertainty disappeared without a learner/checkpoint")
	}
}

func TestAdaptiveAdmissionIndependentMissingFeeDoesNotFabricateUnfilledCost(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	pending := &PendingOrder{Ticker: "A", OrderID: "not-executed", Shares: 2}
	e.mu.Lock()
	fee, _ := e.cumulativeFeeLocked(pending, 0, 0, nil)
	e.mu.Unlock()
	if fee != 0 || len(e.accountingIssues) != 0 || pending.FilledCommission != 0 {
		t.Fatal("no executed shares must not create a fee incident")
	}
}

func TestAdaptiveAdmissionIndependentExplicitZeroFeeRemainsConfirmed(t *testing.T) {
	b := &workflowTestBroker{cash: 10000}
	e := recoveryEngine(t, "", b, nil)
	e.cfg.MaxShare = .1
	for _, action := range []Action{{Ticker: "SBER", IsBuy: true, Shares: 2, Price: 100}, {Ticker: "SBER", Shares: 2, Price: 100}, {Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100}} {
		if action.IsBuy {
			action = freshnessAction(t, action, time.Now())
		}
		if err := e.place(context.Background(), action, nil); err != nil {
			t.Fatal("explicitly confirmed zero fee was treated as missing", err)
		}
	}
	if len(e.accountingIssues) != 0 || b.requests != 3 || b.quantity != 1 || b.cash != 9900 {
		t.Fatal("confirmed zero-fee roundtrip changed independent accounting", e.accountingIssues)
	}
}

func TestAdaptiveAdmissionParityOnlineAndStoreReview(t *testing.T) {
	for _, kind := range []string{"valid", "duplicate", "future", "future-conflict", "unknown-costs", "accounting", "cash", "clock", "identity-conflict", "execution-conflict"} {
		t.Run(kind, func(t *testing.T) {
			at := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)
			good := admittedLearningTrade("source", -10, at)
			rows := []trades.Trade{good}
			bad := admittedLearningTrade("unconfirmed", -10, at.Add(time.Minute))
			wantHold := true
			switch kind {
			case "valid":
				wantHold = false
			case "duplicate":
				rows = append(rows, good)
				wantHold = false
			case "future", "future-conflict":
				bad.ExitTime = time.Now().Add(time.Hour).Format(time.RFC3339Nano)
				bad.AccountingIssue = "future labels must not affect present risk"
				if kind == "future-conflict" {
					bad.ID = good.ID
				}
				rows = append(rows, bad)
				wantHold = false
			case "unknown-costs":
				bad.CommissionSource = "estimated"
				rows = append(rows, bad)
			case "accounting":
				bad.AccountingIssue = "unresolved execution"
				rows = append(rows, bad)
			case "cash":
				bad.CashFlow = nil
				rows = append(rows, bad)
			case "clock":
				bad.EntryTime = "unavailable"
				rows = append(rows, bad)
			case "identity-conflict":
				bad.ID = good.ID
				rows = append(rows, bad)
			case "execution-conflict":
				bad = trades.CopyTrade(good)
				bad.ID = "reused-source"
				rows = append(rows, bad)
			}
			cfg := adaptiveConfig{Streak: 2, Scale: .5}
			online, batch := NewAdaptive(cfg), NewAdaptive(cfg)
			for _, row := range rows {
				online.account(row)
			}
			if !batch.loadRecent(kellyRawStore(t, rows), at.Add(-time.Hour)) {
				t.Fatal("fixture store failed")
			}
			if online.status().NeedsRebuild != wantHold || batch.status().NeedsRebuild != wantHold {
				t.Fatal("online and rebuild chose different uncertainty policies", online.status(), batch.status())
			}
			if wantHold {
				if online.scale() != 0 || batch.scale() != 0 || !online.blocked("OTHER") || !batch.blocked("OTHER") {
					t.Fatal("incomplete outcome allowed risk on another ticker")
				}
			} else {
				a, b := online.status(), batch.status()
				if a.Wins != b.Wins || a.Losses != b.Losses || a.LossStreak != b.LossStreak || a.Scale != b.Scale || a.Admission.Accepted != 1 {
					t.Fatal("harmless intake changed admitted financial state", a, b)
				}
			}
		})
	}
}

func TestAdaptiveAdmissionHoldSurvivesCheckpointDayAndTickerReset(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 1, Scale: .5, BlockWR: .5, MinTrades: 1})
	a.account(admittedLearningTrade("good", -10, time.Now().Add(-time.Second)))
	bad := admittedLearningTrade("bad", 100, time.Now().Add(-time.Second))
	bad.AccountingIssue = "unresolved execution"
	a.account(bad)
	if !a.unblock("A") || a.scale() != 0 {
		t.Fatal("manual ticker reset erased financial uncertainty")
	}
	r := NewAdaptive(a.cfg)
	r.restore(a.stateJSON())
	r.onDayStart(time.Now())
	if !r.status().NeedsRebuild || r.scale() != 0 || !r.blocked("B") {
		t.Fatal("restart or day callback released unknown outcomes", r.status())
	}
	// A healthy older checkpoint cannot clear a hold observed later in memory.
	healthy := NewAdaptive(a.cfg)
	r.restore(healthy.stateJSON())
	if !r.status().NeedsRebuild || r.scale() != 0 {
		t.Fatal("older healthy checkpoint cleared current review")
	}
}

func TestAdaptiveAdmissionQuarantineAllowsProtectiveLongReduction(t *testing.T) {
	b := &fakeBroker{}
	e := manualReduceFixture(t, 10, b)
	a := NewAdaptive(adaptiveConfig{Streak: 1, Scale: .5})
	e.SetAdaptive(a)
	bad := admittedLearningTrade("unknown-costs", -10, time.Now().Add(-time.Second))
	bad.CommissionSource = "estimated"
	e.accountAdaptiveOutcome(bad)
	if !a.status().NeedsRebuild {
		t.Fatal("negative control did not hold entries")
	}
	if err := e.ReducePosition(context.Background(), "A", 4, "long"); err != nil || b.buys != 0 || b.sells != 1 {
		t.Fatal("review blocked protective sale", err)
	}
}

func TestAdaptiveAdmissionVerifiedSnapshotCannotClearIntakeHold(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	bad := admittedLearningTrade("unknown-costs", -10, time.Now().Add(-time.Second))
	bad.CommissionSource = "estimated"
	a.account(bad)
	view, err := a.snapshot(time.Now())
	if err != nil || view.VerifyOutcomes([]trades.Trade{}, time.Now()) != nil {
		t.Fatal("accepted aggregate arithmetic must remain replayable", err)
	}
	block, scale, err := view.ReadNative("A", time.Now())
	if err != nil || !block || scale != 0 {
		t.Fatal("valid empty admitted dataset cleared rejected-outcome hold", err)
	}
}

func TestAdaptiveAdmissionAPIExplainsRejectedEconomics(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	bad := admittedLearningTrade("unknown-costs", -10, time.Now().Add(-time.Second))
	bad.CommissionSource = "estimated"
	a.account(bad)
	d := &dashboard{eng: &Engine{ad: a}}
	w := httptest.NewRecorder()
	d.apiAdaptiveHandler(w, httptest.NewRequest(http.MethodGet, "/api/adaptive", nil))
	var result adaptiveResp
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.NeedsRebuild || result.Scale != 0 || len(result.Table) != 0 || result.Admission.InputRecords != 1 || result.Admission.Accepted != 0 || result.Admission.Excluded["unconfirmed_commission"] != 1 || !strings.Contains(result.Note, "комиссия не подтверждена брокером — 1") {
		t.Fatal("API did not distinguish rejected economics from an empty learning history", result)
	}
	// Returned diagnostics must be detached and deterministic.
	before := a.status()
	result.Admission.Excluded["unconfirmed_commission"] = 0
	if !reflect.DeepEqual(before, a.status()) {
		t.Fatal("API copy changed controller")
	}
	input := trades.LearningAdmission{InputRecords: 2, Accepted: 1, Excluded: map[string]int{"<img src=x onerror=alert(1)>": 1}}
	if strings.Contains(adaptiveAdmissionNote(input), "<img") || strings.Contains(adaptiveAdmissionNote(input), "onerror") {
		t.Fatal("untrusted diagnostic leaked into user-facing reason")
	}
}

func TestAdaptiveAdmissionActualBrowser(t *testing.T) {
	node, script, output := os.Getenv("TRADERTIP_ADMISSION_NODE"), os.Getenv("TRADERTIP_ADMISSION_BROWSER"), os.Getenv("TRADERTIP_ADMISSION_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated browser required")
	}
	root := t.TempDir()
	b := &workflowTestBroker{cash: 10000}
	e := recoveryEngine(t, filepath.Join(root, "engine.json"), b, nil)
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	e.SetAdaptive(a)
	bad := admittedLearningTrade("unknown-costs", -10, time.Now().Add(-time.Second))
	bad.CommissionSource = "estimated"
	e.accountAdaptiveOutcome(bad)
	e.noteReject("SYNTHETIC", "BUY", `<img src=x onerror="window.admissionInjection=1"> unknown outcome blocks entry`)
	source := workflowTestSource{}
	d := &dashboard{eng: e, br: b, jn: e.jn, pf: &Portfolio{Deposit: 10000}, ctx: context.Background(), stocks: []Stock{{Ticker: "A"}}, client: source, histClient: source, ind: mandatoryChoiceIndicator{}, interval: 1, history: 2, histCache: map[string]histEntry{}, tuneDataDir: filepath.Join(root, "tune")}
	handler := d.handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "read-only synthetic fixture", http.StatusMethodNotAllowed)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, script, server.URL, output)
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	raw, err := command.CombinedOutput()
	t.Log(string(raw))
	if err != nil {
		t.Fatal("adaptive admission browser", err)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.requests != 0 || b.quantity != 0 || b.cash != 10000 || !a.status().NeedsRebuild {
		t.Fatal("read-only UI changed financial state")
	}
}

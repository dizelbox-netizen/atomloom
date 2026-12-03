package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/risk"
)

// KF1 interfaces only: this file runs against the retained pre-fix archive.
func TestKellyReceiptActualCycleNeedsIndependentFinalCoverage(t *testing.T) {
	in := runtimeChainFixture(t, true, "kelly-losses")
	r, err := verifyRuntimeChain(in)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(r)
	var wire map[string]any
	_ = json.Unmarshal(raw, &wire)
	a := wire["cycles"].([]any)[0].(map[string]any)["actions"].([]any)[0].(map[string]any)
	if a["kellyFinalControlVerified"] != true {
		t.Error("actual filled Kelly entry has no independent original final-control coverage")
	}
}

func TestKellyReceiptLateRefusalNeedsOriginalKellyReason(t *testing.T) {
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
	b.beforeGuard = func() {
		if err := store.Add(kellyFinancialTrade("new-close", -10, time.Now().Add(-time.Second))); err != nil {
			t.Fatal(err)
		}
	}
	err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "SBER", IsBuy: true, Shares: 3, Price: 100, StopDist: .05}, time.Now()), nil)
	if err == nil || len(b.requests) != 0 {
		t.Fatal("refusal positive control missing", err)
	}
	raw, err := os.ReadFile(path + ".entry-preflights.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var last map[string]json.RawMessage
	for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte{'\n'}) {
		if err := json.Unmarshal(line, &last); err != nil {
			t.Fatal(err)
		}
	}
	var checks []map[string]any
	_ = json.Unmarshal(last["kellyChecks"], &checks)
	if len(checks) == 0 || checks[len(checks)-1]["Outcome"] != "control_stale" {
		t.Error("native unsent refusal has no original Kelly source-change observation")
	}
}

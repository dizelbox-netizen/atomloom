package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func rejectedProactiveFixture(t *testing.T) (string, []byte) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "tune"), 0700); err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"rules":[{"name":"synthetic-research","action":"hold","n":7,"pValue":0.9}],"rulesBuiltAt":"synthetic"}`)
	if err := os.WriteFile(filepath.Join(dir, "tune/proactive.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	return dir, raw
}

func TestProactiveStartupSafetyOnlySandboxDashboardCanDegrade(t *testing.T) {
	for _, tc := range []struct {
		name                               string
		dashboard, sandbox, live, degraded bool
	}{
		{"sandbox web", true, true, false, true}, {"sandbox headless", false, true, false, false},
		{"production web", true, false, true, false}, {"sandbox plus live", true, true, true, false}, {"no sandbox", true, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, raw := rejectedProactiveFixture(t)
			s, blocked, err := proactiveSettingsForRuntime(dir, true, tc.dashboard, tc.sandbox, tc.live)
			if blocked != tc.degraded || (err == nil) != tc.degraded || s.Rules != nil || s.Config.Enabled || s.Evidence.Available || s.Evidence.Reason != "INVALID_RULE_FIELDS" {
				t.Fatal("rejected source gained runtime authority", blocked, err, s.Evidence)
			}
			if s.Evidence.ExecutionAuthorized || s.Evidence.LiveApproved || s.Evidence.ValidatedOOS {
				t.Fatal("diagnostics granted admission")
			}
			got, err := os.ReadFile(filepath.Join(dir, "tune/proactive.json"))
			if err != nil || !bytes.Equal(got, raw) {
				t.Fatal("startup rewrote research file")
			}
		})
	}
}

func TestProactiveStartupSafetyPersistsEntryHoldAndAllowsVerifiedReduction(t *testing.T) {
	dir, _ := rejectedProactiveFixture(t)
	s, blocked, err := proactiveSettingsForRuntime(dir, true, true, true, false)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.saveState()
	e.RestoreState()
	applyStartupProactiveSafety(e, s, blocked)
	entry := Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}
	if e.checkSubmissionRisk(entry, nil, time.Now()) == nil || !strings.Contains(e.accountingIssues["*"], "proactive startup") {
		t.Fatal("untrusted source permitted entry")
	}
	e.ledger["A"] = &ledgerPos{qty: 10}
	if err := e.checkSubmissionRisk(Action{Ticker: "A", Shares: 5, Price: 100}, nil, time.Now()); err != nil {
		t.Fatal("entry-only hold blocked verified reduction", err)
	}
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	applyStartupProactiveSafety(r, s, false)
	if r.checkSubmissionRisk(entry, nil, time.Now()) == nil || !strings.Contains(r.accountingIssues["*"], "proactive startup") {
		t.Fatal("restart or disabled module cleared durable hold")
	}
}

func TestProactiveStartupSafetyPanelRetainsConsumedFailureAfterFileRepair(t *testing.T) {
	dir, _ := rejectedProactiveFixture(t)
	if err := os.WriteFile(filepath.Join(dir, "tune/proactive.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{tuneDataDir: dir, proactiveStartupIssue: "INVALID_RULE_FIELDS"}
	w := httptest.NewRecorder()
	d.apiProactiveStateHandler(w, httptest.NewRequest("GET", "/api/proactive/state", nil))
	var got proactiveStateResp
	if json.Unmarshal(w.Body.Bytes(), &got) != nil || w.Code != 200 || got.CfgAvailable || got.Cfg != nil || got.Live.Connected || !strings.Contains(got.Live.Note, "INVALID_RULE_FIELDS") || !strings.Contains(got.Live.Note, "Новые входы заблокированы") {
		t.Fatal("panel hid consumed failure", w.Body.String())
	}
}

func TestProactiveStartupSafetyValidOrDisabledSourceDoesNotAddHold(t *testing.T) {
	for _, on := range []bool{false, true} {
		dir := t.TempDir()
		s, blocked, err := proactiveSettingsForRuntime(dir, on, true, true, false)
		if err != nil || blocked {
			t.Fatal("missing/disabled documented source rejected", err)
		}
		e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), &fakeBroker{}, nil)
		applyStartupProactiveSafety(e, s, blocked)
		if e.requiresReconciliation() {
			t.Fatal("valid source gained hold")
		}
	}
}

func TestProactiveStartupSafetyWiredInBothBranchesBeforeBrokerSync(t *testing.T) {
	raw, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	needle := "applyStartupProactiveSafety(eng, startupProactive, proactiveStartupBlocked)"
	parts := strings.Split(text, needle)
	if len(parts) != 3 {
		t.Fatal("both runtime branches must apply safety")
	}
	for i := 0; i < 2; i++ {
		before := parts[i]
		if strings.LastIndex(before, "eng.RestoreState()") < strings.LastIndex(before, "eng.SyncWorking(ctx)") {
			t.Fatal("hold applied after broker synchronization")
		}
		if !strings.Contains(parts[i+1], "eng.SyncWorking(ctx)") {
			t.Fatal("broker synchronization missing")
		}
	}
	if !strings.Contains(text, "if *proactiveOn && !proactiveStartupBlocked {") {
		t.Fatal("rejected source may construct controller")
	}
}

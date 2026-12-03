package main

import (
	"encoding/json"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/proactive"
	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

func TestProactiveRegistryWriterActualClosePreservesCashAndAPIDiagnostics(t *testing.T) {
	e := proactiveBudgetFixture(t, "")
	parent := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(parent, []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := proactive.DefaultCfg()
	cfg.RegistryPath = filepath.Join(parent, "branches.jsonl")
	e.cfg.Proactive = proactive.New(cfg)
	at := time.Now().In(risk.MSK)
	e.cfg.Proactive.BeginSession(at.Format("2006-01-02"))
	e.cfg.Proactive.SetBudget(.005, 10000)
	store, err := trades.NewStore(filepath.Join(t.TempDir(), "trades"))
	if err != nil {
		t.Fatal(err)
	}
	e.SetTrades(store)
	proactiveBudgetFill(e, true, 10, 100, 1, at)
	e.ledger["SBER"].proactMul = .5
	e.ledger["SBER"].proactExit = proactiveExitActionFixture(t, at).ProactExit
	proactiveBudgetFill(e, false, 10, 110, 1.1, at)
	list, err := store.All()
	if err != nil || len(list) != 1 || math.Abs(list[0].PnL-97.9) > 1e-9 {
		t.Fatal("settled lifecycle lost", list, err)
	}
	if reason := trades.LearningOutcomeExclusion(list[0], at); reason != "" {
		t.Fatal("fixture did not exercise original close", reason)
	}
	s := e.cfg.Proactive.Stats()
	if math.Abs(s.DayPnL-97.9) > 1e-9 || math.Abs(s.ApprovedPL-97.9) > 1e-9 || s.SoftN != 1 || e.ledger["SBER"].qty != 0 {
		t.Fatal("analytics failure changed settlement", s)
	}
	d := &dashboard{eng: e, tuneDataDir: t.TempDir()}
	w := httptest.NewRecorder()
	d.apiProactiveStateHandler(w, httptest.NewRequest("GET", "/api/proactive/state", nil))
	var result proactiveStateResp
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Registry != nil || result.RegistryEvidence.Status != "REVIEW_REQUIRED" || result.RegistryEvidence.Writer == nil || result.RegistryEvidence.Writer.Status != "REVIEW_REQUIRED" || result.RegistryEvidence.PnL != nil {
		t.Fatal("write failure hidden by API", w.Body.String())
	}
	if result.Live.Budget == nil || math.Abs(result.Live.Budget.PnL-97.9) > 1e-9 {
		t.Fatal("API lost separate settled cash", w.Body.String())
	}
}

func TestMigrationProactivePendingAppendRemainsReviewRequired(t *testing.T) {
	source, path, _ := migrationAccount(t)
	if err := SaveEngineState(path, engineStateJSON{}); err != nil {
		t.Fatal(err)
	}
	registry := filepath.Join(source, "proactive/branches.jsonl")
	if err := os.MkdirAll(filepath.Dir(registry), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(registry, historyFixtureLine("10"), 0600); err != nil {
		t.Fatal(err)
	}
	const pending = "proactive-registry-append-pending-v1\n"
	if err := os.WriteFile(registry+".pending", []byte(pending), 0600); err != nil {
		t.Fatal(err)
	}
	account, _ := migrationBundle(t, source)
	moved := filepath.Join(account, "proactive/branches.jsonl")
	raw, err := os.ReadFile(moved + ".pending")
	if err != nil || string(raw) != pending {
		t.Fatal("migration lost interrupted append", err)
	}
	h, err := proactive.New(proactive.Cfg{RegistryPath: moved}).RegistryHistory()
	if err == nil || h.Status != "REVIEW_REQUIRED" || h.Rows != nil || h.PnL != nil || h.TrainingEligible || h.ExecutionAuthorized {
		t.Fatal("migration converted interrupted write into valid history", h, err)
	}
}

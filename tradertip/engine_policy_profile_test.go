package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/strategy"
	"tradertip/internal/tune"
)

func profileProvider(t *testing.T, pin bool, tickerBan bool) *tune.LiveProvider {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "tune"), 0700); err != nil {
		t.Fatal(err)
	}
	flags := tune.Bases{MinScore: .6}
	if pin {
		data, err := json.Marshal(struct {
			Pinned tune.Bases `json:"pinned"`
			Flags  tune.Bases `json:"flags"`
		}{tune.Bases{MinScore: .9}, flags})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "tune", "tune-bases.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if tickerBan {
		data, err := json.Marshal(tune.LiveTable{Cells: map[string]*tune.CellState{}, Axes: map[string]*tune.CellState{"тикер SBER": {Forbidden: true}}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "tune", "tune-live.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	p, err := tune.NewLiveProvider(dir, tune.ModeObserve, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SetBases(flags); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func profileAction(t *testing.T, e *Engine, p *tune.LiveProvider) Action {
	t.Helper()
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Score, q.Regime, q.Volatility, q.RVOL, q.TurnoverPM = .95, "тренд", 1.2, 1.5, 500000
	now := time.Now()
	e.rememberPolicyContexts([]Quote{q}, now)
	view, err := p.SnapshotExecution(engineFlagBases(e.cfg))
	if err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	c := e.policyContexts["SBER"].Context
	e.mu.Unlock()
	return Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, PolicyID: view.Info().ID, PolicyContextID: policyContextID(c)}
}

func TestPolicyProfileChangedModeRejectsOldActionBeforeBroker(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), b, nil)
	p := profileProvider(t, true, false)
	e.SetParamProvider(p)
	a := profileAction(t, e, p)
	if err := e.checkSubmissionRisk(a, nil, time.Now()); err != nil {
		t.Fatal("invalid positive control", err)
	}
	if err := p.SetMode(tune.ModeOff); err != nil {
		t.Fatal(err)
	}
	if err := e.place(context.Background(), a, nil); err == nil || !strings.Contains(err.Error(), "policy changed") || b.buys != 0 {
		t.Fatalf("changed profile reached broker: %v %d", err, b.buys)
	}
}

func TestPolicyProfileChangedContextRejectsOldAction(t *testing.T) {
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), &fakeBroker{}, nil)
	p := profileProvider(t, true, false)
	e.SetParamProvider(p)
	a := profileAction(t, e, p)
	e.mu.Lock()
	v := e.policyContexts["SBER"]
	v.Context.Score = .99
	e.policyContexts["SBER"] = v
	e.mu.Unlock()
	if err := e.checkSubmissionRisk(a, nil, time.Now()); err == nil || !strings.Contains(err.Error(), "context changed") {
		t.Fatalf("changed context accepted: %v", err)
	}
}

func TestPolicyProfileDetachingHealthyProviderDoesNotAuthorizeEntry(t *testing.T) {
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), &fakeBroker{}, nil)
	p := profileProvider(t, false, false)
	e.SetParamProvider(p)
	a := profileAction(t, e, p)
	e.SetParamProvider(nil)
	if err := e.checkSubmissionRisk(a, nil, time.Now()); err == nil {
		t.Fatal("provider detachment authorized an old action")
	}
}

func TestPolicyProfileMissingContextBlocksEntriesButAllowsReduction(t *testing.T) {
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), &fakeBroker{}, nil)
	e.SetParamProvider(profileProvider(t, true, false))
	if err := e.checkSubmissionRisk(Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100}, nil, time.Now()); err == nil {
		t.Fatal("missing context allowed pinned entry")
	}
	e.ledger["SBER"] = &ledgerPos{qty: 20, avg: 100}
	if err := e.checkSubmissionRisk(Action{Ticker: "SBER", Shares: 10, Price: 100}, nil, time.Now()); err != nil {
		t.Fatal("profile gate blocked a reduction", err)
	}
}

func TestPolicyProfileLegacyProposalRequiresNewDecision(t *testing.T) {
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), &fakeBroker{}, nil)
	p := profileProvider(t, false, false)
	e.SetParamProvider(p)
	_ = profileAction(t, e, p)
	ref := &PendingOrder{Status: statusProposed, Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100}
	if err := e.checkSubmissionRisk(Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100}, ref, time.Now()); err == nil || !strings.Contains(err.Error(), "legacy proposal") {
		t.Fatalf("legacy proposal silently gained authority: %v", err)
	}
}

func TestPolicyProfilePinnedBasesAreCapturedAndReplayed(t *testing.T) {
	p := profileProvider(t, true, false)
	a := decisionTestArguments()
	a.Config.MinEntryScore = .6
	a.Quotes[0].Score = .8
	envelope := decisionTestCapture(t, a, decisionDependencies{}, p)
	var score float64
	if err := json.Unmarshal(envelope.Input.Config["MinEntryScore"], &score); err != nil {
		t.Fatal(err)
	}
	if score != .9 || len(envelope.Output.Actions) != 0 {
		t.Fatal("witness omitted the effective pin")
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := replayDecisionEnvelope(raw, decisionTestCode); err != nil {
		t.Fatal(err)
	}
}

func TestPolicyProfilePendingIdentitySurvivesCheckpoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.pending = []*PendingOrder{{ID: "profile-order", Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Status: statusProposed, PolicyID: strings.Repeat("a", 64), PolicyContextID: strings.Repeat("b", 64)}}
	e.saveState()
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	if len(r.pending) != 1 || r.pending[0].PolicyID != strings.Repeat("a", 64) || r.pending[0].PolicyContextID != strings.Repeat("b", 64) {
		t.Fatal("checkpoint erased proposal identity")
	}
}

func TestPolicyProfileObservationWitnessUsesEffectiveBases(t *testing.T) {
	p := profileProvider(t, true, false)
	a := decisionTestArguments()
	a.Config.MinEntryScore = .6
	a.Quotes[0].Score = .8
	acts, envelope, err := observeDecision(a, decisionTestCode, func(string) int { return 10 }, decisionDependencies{}, p, nil)
	if err != nil || envelope == nil || len(acts) != 0 {
		t.Fatalf("observation ignored effective bases: %v", err)
	}
	var score float64
	if err := json.Unmarshal(envelope.Input.Config["MinEntryScore"], &score); err != nil || score != .9 {
		t.Fatal("observation did not record pin .9")
	}
}

func TestPolicyProfileAmbiguousContextIsNotUsed(t *testing.T) {
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), &fakeBroker{}, nil)
	p := profileProvider(t, false, false)
	e.SetParamProvider(p)
	a := profileAction(t, e, p)
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Score, q.Regime, q.Volatility, q.RVOL, q.TurnoverPM = .95, "тренд", 1.2, 1.5, 500000
	e.rememberPolicyContexts([]Quote{q, q}, time.Now())
	if err := e.checkSubmissionRisk(a, nil, time.Now()); err == nil {
		t.Fatal("duplicate ticker contexts accepted")
	}
}

func TestPolicyProfileAPIShowsEffectivePinAndIdentity(t *testing.T) {
	d, _ := tuneTestDashboard(t)
	p := profileProvider(t, true, false)
	d.SetTune(p, t.TempDir(), tune.Bases{MinScore: .6})
	r := httptest.NewRecorder()
	d.apiTuneStateHandler(r, httptest.NewRequest(http.MethodGet, "/api/tune/state", nil))
	var st tuneStateResp
	if err := json.Unmarshal(r.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if r.Code != 200 || st.ExecutionProfile == nil || len(st.ExecutionProfile.ID) != 64 || st.ExecutionProfile.Bases.MinScore != .9 || !st.ExecutionProfile.Pinned {
		t.Fatalf("effective profile absent from API: %s", r.Body.String())
	}
}

func TestPolicyProfilePinnedBaseActuallyFiltersDecision(t *testing.T) {
	p := profileProvider(t, true, false)
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Score = .8
	cfg := EngineConfig{MaxShare: .2, MinEntryScore: .6}
	if got := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(got) != 1 {
		t.Fatal("invalid positive control")
	}
	if got := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, p); len(got) != 0 {
		t.Fatalf("execution ignored pin .9 shown by provider: %+v", got)
	}
}

func TestPolicyProfileFinalBoundaryRejectsTickerBan(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), b, nil)
	p := profileProvider(t, false, true)
	e.SetParamProvider(p)
	a := profileAction(t, e, p)
	if err := e.place(context.Background(), a, nil); err == nil || !strings.Contains(err.Error(), "forbids this entry") || b.buys != 0 {
		t.Fatalf("ticker ban bypassed final boundary: %v buys=%d", err, b.buys)
	}
}

func TestPolicyProfileHealthyContextReachesFakeBroker(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), b, nil)
	p := profileProvider(t, true, false)
	e.SetParamProvider(p)
	a := profileAction(t, e, p)
	if err := e.place(context.Background(), a, nil); err != nil || b.buys != 1 {
		t.Fatalf("healthy profile did not reach fake broker: %v buys=%d", err, b.buys)
	}
}

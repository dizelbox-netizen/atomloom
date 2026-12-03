package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

type cycleCheckpointBroker struct {
	*workflowTestBroker
	account string
	live    bool
}

func (b *cycleCheckpointBroker) Live() bool                { return b.live }
func (b *cycleCheckpointBroker) SelectedAccountID() string { return b.account }

type cycleCheckpointRoundTripBroker struct{ *runtimeRoundTripBroker }

func (*cycleCheckpointRoundTripBroker) SelectedAccountID() string { return "fixture" }

func TestCompletedCycleDecisionMatchesAutomaticFillAfterRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	store, err := trades.NewStore(filepath.Join(filepath.Dir(path), "trades"))
	if err != nil {
		t.Fatal(err)
	}
	b := &cycleCheckpointRoundTripBroker{&runtimeRoundTripBroker{executionOriginBroker: &executionOriginBroker{
		workflowTestBroker: &workflowTestBroker{cash: 10000}, t: t, path: path,
	}}}
	open := func() *Engine {
		e := recoveryEngine(t, path, b, store)
		e.cfg.MaxShare = .1
		e.RestoreState()
		return e
	}
	e := open()
	set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{"объёмы": true}})
	e.Cycle(context.Background(), runtimeRoundTripSource{}, set, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	reopened := open()
	w := httptest.NewRecorder()
	(&dashboard{eng: reopened, br: b}).apiOrdersHandler(w, httptest.NewRequest(http.MethodGet, "/api/orders", nil))
	var response ordersResp
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || w.Code != http.StatusOK ||
		response.Decision == nil || !response.Decision.Restored || len(response.Decision.Symbols) != 1 ||
		response.RecordedHistory == nil || len(response.RecordedHistory.Rows) != 1 || len(b.requests) != 1 {
		t.Fatalf("automatic cycle and fill were not restored together: %s (%v)", w.Body, err)
	}
	symbol, fill := response.Decision.Symbols[0], response.RecordedHistory.Rows[0]
	if fill.EntryDecisionID == "" || fill.EntryStrategy != "объёмы" || fill.FilledShares != 5 ||
		len(symbol.StrategyActions) != 1 || len(symbol.Execution) != 1 ||
		symbol.StrategyActions[0].EntryDecisionID != fill.EntryDecisionID ||
		symbol.Execution[0].EntryDecisionID != fill.EntryDecisionID {
		t.Fatalf("reports do not identify the same decision: %+v, %+v", symbol, fill)
	}
	reopened.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Sell},
		[]Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	afterClose := open()
	closed, err := store.All()
	history := afterClose.recordedOrderHistory(context.Background())
	if err != nil || len(closed) != 1 || len(history.Rows) != 2 || len(b.requests) != 2 {
		t.Fatalf("automatic close did not survive restart: trades=%+v rows=%+v err=%v", closed, history.Rows, err)
	}
	exitFill, trade := history.Rows[0], closed[0]
	account, err := b.AccountSnapshot()
	if err != nil || len(account.Positions) != 0 || account.Cash != 9998.75 ||
		trades.ValidateRecordedDecision(trade) != nil || entryDecisionID(trade.EntryDecision) != fill.EntryDecisionID ||
		trade.PnL != -1.25 || exitFill.IsBuy || exitFill.LastFillReason == "" || exitFill.LastFillReason != trade.Reason {
		t.Fatalf("closed trade or broker cash does not reconcile: trade=%+v exit=%+v account=%+v err=%v", trade, exitFill, account, err)
	}
}

func TestCompletedCycleDisplaySurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &cycleCheckpointBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}, account: "fixture"}
	open := func() *Engine {
		e := newExecutionTestEngine(EngineConfig{MinEntryScore: 1.01, MaxShare: .1}, b,
			broker.NewJournal(""), nil, execution.CostModel{}, false)
		e.SetStatePath(path)
		return e
	}
	stocks := []Stock{{Ticker: "FESH"}}
	e := open()
	e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Buy}, stocks, 1, 2, 0, 0)
	first, report := e.cycleStatusSnapshot()
	if first.State != "completed" || report == nil || report.Restored || len(report.Symbols) != 1 ||
		len(report.Symbols[0].Rejections) == 0 || b.requests != 0 {
		t.Fatalf("missing initial refusal: %+v, %+v", first, report)
	}
	file, _ := e.cycleDecisionCheckpoint()
	saved, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	next := open()
	next.RestoreState()
	observe := func() ordersResp {
		t.Helper()
		w := httptest.NewRecorder()
		(&dashboard{eng: next, br: b}).apiOrdersHandler(w, httptest.NewRequest(http.MethodGet, "/api/orders", nil))
		var got ordersResp
		if err := json.Unmarshal(w.Body.Bytes(), &got); w.Code != http.StatusOK || err != nil {
			t.Fatalf("orders API returned %d: %v", w.Code, err)
		}
		return got
	}
	got := observe()
	if got.Cycle.State != "not_started" || got.Decision == nil || !got.Decision.Restored ||
		!got.Decision.CompletedAt.Equal(first.FinishedAt) || got.Decision.Symbols[0].Ticker != "FESH" ||
		got.Decision.Symbols[0].Rejections[0] != report.Symbols[0].Rejections[0] {
		t.Fatalf("startup confused current and saved decisions: %+v, %+v", got.Cycle, got.Decision)
	}
	b.unavailable = true
	next.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Hold}, stocks, 1, 2, 0, 0)
	got = observe()
	if got.Cycle.State != "blocked" || got.Decision == nil || !got.Decision.Restored {
		t.Fatalf("failed cycle replaced the saved report: %+v, %+v", got.Cycle, got.Decision)
	}
	unchanged, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(saved, unchanged) {
		t.Fatal("failed cycle changed the checkpoint", err)
	}
	b.unavailable = false
	next.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Hold}, stocks, 1, 2, 0, 0)
	got = observe()
	if got.Cycle.State != "completed" || got.Decision == nil || got.Decision.Restored ||
		!got.Decision.CompletedAt.After(first.FinishedAt) || got.Decision.Symbols[0].Signal != strategy.Hold ||
		len(got.Decision.Symbols[0].Rejections) != 0 || b.requests != 0 {
		t.Fatalf("new cycle failed to replace the saved report: %+v, %+v", got.Cycle, got.Decision)
	}
	reopened := open()
	reopened.RestoreState()
	if status, latest := reopened.cycleStatusSnapshot(); status.State != "not_started" || latest == nil ||
		!latest.Restored || !latest.CompletedAt.Equal(got.Decision.CompletedAt) {
		t.Fatalf("replacement did not survive a second restart: %+v, %+v", status, latest)
	}
}

func TestCompletedCycleRetainsTheOriginalEntryCutoff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &cycleCheckpointBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}, account: "fixture"}
	open := func(cutoff int) *Engine {
		e := newExecutionTestEngine(EngineConfig{MaxShare: .1, LastEntryMinute: cutoff}, b,
			broker.NewJournal(""), nil, execution.CostModel{}, false)
		e.SetStatePath(path)
		return e
	}
	e := open(22*60 + 25)
	at := time.Date(2026, 11, 30, 19, 25, 0, 0, time.UTC)
	quote := Quote{Ticker: "FESH", Price: 100, Raw: strategy.Buy}
	observer := e.beginCycleObservation()
	observer.decisions = newCycleDecisionBuilder([]Quote{quote}, at)
	observer.decisions.configuredEntryCutoff = configuredEntryDeadline(e.cfg.LastEntryMinute, at)
	observer.decisions.candidate(&quote, "long", "дедлайн")
	observer.finish("completed", "finished")
	_, first := e.cycleStatusSnapshot()
	want := cycleGateRefusal{Direction: "лонг", Gate: "дедлайн",
		Reason: "Окно новых входов закрылось в 22:25 МСК"}
	if first == nil || len(first.Symbols) != 1 || len(first.Symbols[0].Rejections) != 1 ||
		first.Symbols[0].Rejections[0] != want || b.requests != 0 {
		t.Fatalf("configured cutoff did not explain the refusal: %+v", first)
	}
	reopened := open(17 * 60)
	reopened.RestoreState()
	w := httptest.NewRecorder()
	(&dashboard{eng: reopened, br: b}).apiOrdersHandler(w, httptest.NewRequest(http.MethodGet, "/api/orders", nil))
	var got ordersResp
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK ||
		got.Decision == nil || !got.Decision.Restored || len(got.Decision.Symbols) != 1 ||
		len(got.Decision.Symbols[0].Rejections) != 1 || got.Decision.Symbols[0].Rejections[0] != want {
		t.Fatalf("restart with a new cutoff changed the past refusal: %s (%v)", w.Body, err)
	}
}

func TestCompletedCycleCheckpointScopeAndHistory(t *testing.T) {
	b := &cycleCheckpointBroker{workflowTestBroker: &workflowTestBroker{}, account: "fixture"}
	e := &Engine{statePath: filepath.Join(t.TempDir(), "engine.json"), br: b}
	ended := time.Now().In(risk.MSK).AddDate(0, 0, -1)
	start := ended.Add(-time.Second)
	report := newCycleDecisionBuilder([]Quote{
		{Ticker: "FESH", Raw: strategy.Hold, Price: 100}, {Ticker: "ROSN", Raw: strategy.Hold, Price: 200},
	}, start).complete(ended)
	report.Observation = &cycleObservation{State: "completed", StartedAt: start, FinishedAt: ended}
	plan := []cyclePlanCheck{
		{Ticker: "FESH", Direction: 1, Allowed: true, Multiplier: .75},
		{Ticker: "ROSN", Direction: -1, Reason: "окно запрещено"},
	}
	report.PlanChecks = &plan
	e.saveCycleDecision(report)
	path, _ := e.cycleDecisionCheckpoint()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e.restoreCycleDecision(time.Now())
	day := start.Format(time.DateOnly)
	view := (&dashboard{eng: e}).aiTickerConsensus("FESH", day)
	if view.Cycle != nil || view.Decision == nil || !view.Decision.Restored ||
		len(view.Decision.Symbols) != 1 || view.Decision.Symbols[0].Ticker != "FESH" ||
		view.Decision.PlanChecks == nil || len(*view.Decision.PlanChecks) != 1 || (*view.Decision.PlanChecks)[0] != plan[0] {
		t.Fatalf("historical report contains the wrong date, ticker or current status: %+v", view)
	}
	for _, tc := range []struct {
		name    string
		account string
		live    bool
		at      time.Time
		raw     []byte
	}{
		{"another account", "other", false, time.Now(), raw},
		{"another environment", "fixture", true, time.Now(), raw},
		{"future", "fixture", false, start.Add(-time.Second), raw},
		{"checksum mismatch", "fixture", false, time.Now(), bytes.Replace(raw, []byte("FESH"), []byte("AFKS"), 1)},
		{"truncated", "fixture", false, time.Now(), raw[:len(raw)/2]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, tc.raw, 0600); err != nil {
				t.Fatal(err)
			}
			reopened := &Engine{statePath: e.statePath, br: &cycleCheckpointBroker{
				workflowTestBroker: &workflowTestBroker{}, account: tc.account, live: tc.live,
			}}
			reopened.restoreCycleDecision(tc.at)
			if status, restored := reopened.cycleStatusSnapshot(); restored != nil || status.State != "not_started" {
				t.Fatalf("unverified snapshot entered the dashboard: %+v, %+v", status, restored)
			}
		})
	}
}

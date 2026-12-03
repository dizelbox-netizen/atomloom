package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/model"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func TestExperienceModelBrokerEntriesHoldBeforeSubmission(t *testing.T) {
	b := validSnapshotBroker()
	e := recoveryEngine(t, "", b, nil)
	an, _ := model.NewAnalyzer("")
	e.SetModel(an)
	a := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, time.Now())
	if err := e.place(context.Background(), a, nil); err == nil || !strings.Contains(err.Error(), "research experience model") || b.buys+b.sells != 0 {
		t.Fatal("unreleased experience model reached broker entry", err)
	}
	state := e.modelState()
	if state.Mode != "RESEARCH_ONLY" || !state.EntriesBlocked || state.ExecutionEligible || state.LiveAuthorized {
		t.Fatal("state overstates release authority", state)
	}
}

func TestExperienceModelBrokerCannotAlterDecision(t *testing.T) {
	e := recoveryEngine(t, "", validSnapshotBroker(), nil)
	an, _ := model.NewAnalyzer("")
	an.Rebuild(experienceIsolationTrades(t, true))
	e.SetModel(an)
	quotes := []Quote{experienceIsolationQuote()}
	want := []Quote{experienceIsolationQuote()}
	e.applyModelToQuotes(quotes, time.Now())
	if !reflect.DeepEqual(quotes, want) {
		t.Fatal("research model silently transformed a broker decision")
	}
}

func TestExperienceModelPreservesProtectiveReductions(t *testing.T) {
	for _, held := range []int{10, -10} {
		e, b, _ := exitPreflightFixture(t)
		an, _ := model.NewAnalyzer("")
		e.SetModel(an)
		e.ledger["A"].qty, b.positions[0].Qty = held, held
		a := Action{Ticker: "A", Shares: 5, Price: 100}
		if held < 0 {
			a.IsBuy, a.Cover = true, true
		}
		if err := e.place(context.Background(), a, nil); err != nil || b.buys+b.sells != 1 {
			t.Fatal("model release hold blocked a bounded reduction", held, err)
		}
	}
}

func TestExperienceModelDecisionRetainsIdentityAndCannotBypassRelease(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	an, _ := model.NewAnalyzer("")
	an.Rebuild(experienceIsolationTrades(t, true))
	e.SetModel(an)
	now := time.Now()
	q := clientFreshnessQuote(now)
	q.Indicators, q.Strats = fillVec(.5), make([]float64, strategy.NStrategies)
	quotes := []Quote{q}
	e.applyModelToQuotes(quotes, now)
	inputs := e.entryDecisionInputs(quotes, now, nil)
	acts := []Action{{Ticker: q.Ticker, IsBuy: true, Shares: 1, Price: q.Price}}
	attachEntryDecisions(acts, map[string]int{}, inputs)
	d := acts[0].EntryDecision
	if d == nil || d.Validate() != nil || d.ExperienceModelID != e.modelState().Snapshot.ID || d.ExperienceModelID == "" {
		t.Fatal("decision lost frozen-model provenance", d)
	}
	brokerEngine := recoveryEngine(t, "", validSnapshotBroker(), nil)
	if err := brokerEngine.checkEntryRelease(time.Now(), acts[0]); err == nil {
		t.Fatal("persisted model attribution bypassed broker hold after researcher was removed")
	}
	d.ExperienceModelID = strings.Repeat("b", 64)
	if d.Validate() == nil {
		t.Fatal("model identity is not covered by decision integrity")
	}
}

func TestExperienceModelPreparationReportsSameEntryHold(t *testing.T) {
	e := recoveryEngine(t, "", validSnapshotBroker(), nil)
	an, _ := model.NewAnalyzer("")
	e.SetModel(an)
	q := clientFreshnessQuote(time.Now())
	out := prepList([]Quote{q}, 10000, e, time.Now())
	if len(out) != 1 || out[0].Ready || out[0].EnterOK || out[0].BuyBudget != 0 || out[0].ModelOn || len(out[0].Gates) != 1 || out[0].Gates[0].Name != "independent_release" {
		t.Fatal("preparation advertises unreleased experience model as executable", out)
	}
}

func TestExperienceModelUIRebuildDoesNotPublishInference(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	an, _ := model.NewAnalyzer("")
	an.Rebuild(experienceIsolationTrades(t, true))
	e.SetModel(an)
	before := e.modelState().Snapshot.ID
	store, err := trades.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range experienceIsolationTrades(t, false) {
		if err := store.Add(tr); err != nil {
			t.Fatal(err)
		}
	}
	d := &dashboard{eng: e, tr: store}
	w := httptest.NewRecorder()
	d.apiModelLearnHandler(w, httptest.NewRequest(http.MethodPost, "/api/model/learn", nil))
	if w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	if e.modelState().Snapshot.ID != before || an.Info(nil).Global.EV >= 0 {
		t.Fatal("UI training was not isolated from the frozen execution version")
	}
	w = httptest.NewRecorder()
	d.apiModelHandler(w, httptest.NewRequest(http.MethodGet, "/api/model", nil))
	var response modelResp
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil {
		t.Fatal(w.Body.String())
	}
	if response.ResearchSnapshot.ID == before || response.Execution.Snapshot.ID != before || response.Execution.ExecutionEligible || response.Execution.LiveAuthorized {
		t.Fatal("HTTP response confused current research with installed snapshot", response)
	}
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(w.Body.Bytes(), &raw)
	if raw["artifact"] != nil || raw["net"] != nil || raw["history"] != nil {
		t.Fatal("HTTP leaked internal artifact")
	}
}

func TestExperienceModelConcurrentSetAndRead(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	an, _ := model.NewAnalyzer("")
	an.Rebuild(experienceIsolationTrades(t, true))
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			e.SetModel(an)
			e.SetModel(nil)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			e.Model()
			e.modelState()
			e.applyModelToQuotes([]Quote{experienceIsolationQuote()}, time.Now())
		}
	}()
	wg.Wait()
}

func TestResearchWorkerUsesPersistedAccountHistoryAndStops(t *testing.T) {
	store, err := trades.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wins, losses := experienceIsolationTrades(t, true), experienceIsolationTrades(t, false)
	if err := store.Add(wins[0]); err != nil {
		t.Fatal(err)
	}
	an, _ := model.NewAnalyzer("")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); learnLoop(ctx, store, an) }()
	t.Cleanup(func() { cancel(); <-done })
	awaitTrades := func(n int) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if an.Info(nil).Trades == n {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("research worker did not reach persisted journal count", n)
	}
	awaitTrades(1)
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.SetModel(an)
	before := e.modelState().Snapshot.ID
	if err := store.Add(losses[0]); err != nil {
		t.Fatal(err)
	}
	an.RequestRebuild()
	awaitTrades(2)
	if e.modelState().Snapshot.ID != before {
		t.Fatal("background research published a new execution version")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("research worker ignored cancellation")
	}
}

func TestExperienceModelInferenceUsesSameMoscowWeekdayAsTraining(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	an, _ := model.NewAnalyzer("")
	an.Rebuild(experienceIsolationTrades(t, true))
	e.SetModel(an)
	at := time.Date(2026, 9, 6, 22, 30, 0, 0, time.UTC) // Sunday UTC, Monday MSK.
	q := experienceIsolationQuote()
	expected := e.inferenceModel().Evaluate(model.Features{Ticker: q.Ticker, Ind: q.Indicators,
		Regime: q.Regime, Strats: q.Strats, Weekday: at.In(risk.MSK).Weekday()}, at)
	wrong := e.inferenceModel().Evaluate(model.Features{Ticker: q.Ticker, Ind: q.Indicators,
		Regime: q.Regime, Strats: q.Strats, Weekday: at.Weekday()}, at)
	if expected.NetEdge == wrong.NetEdge {
		t.Fatal("fixture cannot distinguish the weekday feature")
	}
	quotes := []Quote{q}
	e.applyModelToQuotes(quotes, at)
	if quotes[0].traceEdge != expected.NetEdge {
		t.Fatal("inference and saved training snapshot use different time zones")
	}
}

func TestExperienceModelInvalidReplacementDropsPreviousSnapshot(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	an, _ := model.NewAnalyzer("")
	e.SetModel(an)
	if e.inferenceModel() == nil {
		t.Fatal("missing initial snapshot")
	}
	e.SetModel(&model.Analyzer{})
	if e.inferenceModel() != nil || e.modelState().Mode != "UNAVAILABLE" || e.modelState().SnapshotIssue != "snapshot_invalid" {
		t.Fatal("invalid researcher silently kept a previous inference version")
	}
}

func TestExperienceModelPreparationRejectsTraceFromDifferentSnapshot(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	an, _ := model.NewAnalyzer("")
	e.SetModel(an)
	q := clientFreshnessQuote(time.Now())
	q.ExperienceModelID, q.traceModel, q.traceEdge = strings.Repeat("f", 64), .5, .5
	out := prepList([]Quote{q}, 10000, e, time.Now())
	if len(out) != 1 || out[0].ModelOn || out[0].ModelBias != 0 || out[0].ModelEdge != 0 {
		t.Fatal("preparation reused trace values from another model version", out)
	}
}

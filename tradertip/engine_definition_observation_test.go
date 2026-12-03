package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/executionprofile"
	"tradertip/internal/model"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

func definitionPipeline() executionprofile.Pipeline {
	return executionprofile.Pipeline{IntervalMinutes: 5, HistoryDays: 5, BuyBuffer: .001, SellBuffer: .001, Universe: []string{"SBER", "LKOH"}}
}
func captureDefinitionForTest(t *testing.T, e *Engine, ind *strategy.Set, p executionprofile.Pipeline, at time.Time) (*executionprofile.Snapshot, *executionprofile.Definition, *executionprofile.Observation) {
	t.Helper()
	s, d, o, err := e.captureExecutionObservation(ind, p, at)
	if err != nil {
		t.Fatal(err)
	}
	return s, d, o
}

func TestDefinitionActualEngineSeparatesAcceptedHistoryAndVersion(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, "", b, nil)
	a := adaptiveLosses(1)
	e.SetAdaptive(a)
	ind := strategy.NewSet(strategy.SetConfig{})
	p := definitionPipeline()
	at := time.Now()
	s, d, o := captureDefinitionForTest(t, e, ind, p, at)
	a.account(admittedLearningTrade("definition-next", -5, at.Add(-time.Second)))
	s2, d2, o2 := captureDefinitionForTest(t, e, ind, p, at)
	if s.Info().ID == s2.Info().ID || d.Info().ID != d2.Info().ID || o.Info().ID == o2.Info().ID {
		t.Fatal("accepted outcome changed rule version or was omitted from observation")
	}
	parsed, observed, err := executionprofile.ParseObservation(o2.Artifact())
	if err != nil || parsed.Info().ID != d2.Info().ID || observed.Info().SourceProfileID != s2.Info().ID {
		t.Fatal("real observation cannot be independently read", err)
	}
	if b.buys+b.sells+b.cancels != 0 || d2.Info().ExecutionAuthorized || o2.Info().CompleteDecision {
		t.Fatal("capture touched execution or overstated scope")
	}
}

func TestDefinitionActualEngineTracksRulesRiskModelsAndUniverse(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	comp := strategy.NewComposite()
	ind := strategy.NewSet(strategy.SetConfig{Composite: comp})
	p := definitionPipeline()
	at := time.Now()
	_, d, _ := captureDefinitionForTest(t, e, ind, p, at)
	comp.BuyThr += .1
	_, other, _ := captureDefinitionForTest(t, e, ind, p, at)
	if other.Info().ID == d.Info().ID {
		t.Fatal("strategy parameter omitted")
	}
	d = other
	rc := e.rk.Config()
	rc.MaxDailyLoss /= 2
	e.rk = risk.New(rc)
	_, other, _ = captureDefinitionForTest(t, e, ind, p, at)
	if other.Info().ID == d.Info().ID {
		t.Fatal("owner risk omitted")
	}
	d = other
	p.Universe = []string{"LKOH", "SBER"}
	_, other, _ = captureDefinitionForTest(t, e, ind, p, at)
	if other.Info().ID == d.Info().ID {
		t.Fatal("universe ordering omitted")
	}
	an, _ := model.NewAnalyzer("")
	an.Rebuild(experienceIsolationTrades(t, true))
	e.SetModel(an)
	at = time.Now()
	_, d, _ = captureDefinitionForTest(t, e, ind, p, at)
	_, rejectedDefinition, rejectedObservation, err := e.captureExecutionObservation(ind, p, time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC))
	if err == nil || rejectedDefinition != nil || rejectedObservation != nil {
		t.Fatal("frozen model used outcomes that were unavailable at observation time")
	}
	an.Rebuild(experienceIsolationTrades(t, false))
	_, other, _ = captureDefinitionForTest(t, e, ind, p, time.Now())
	if other.Info().ID != d.Info().ID {
		t.Fatal("mutable researcher hot-replaced frozen version")
	}
	e.SetModel(an)
	_, other, _ = captureDefinitionForTest(t, e, ind, p, time.Now())
	if other.Info().ID == d.Info().ID {
		t.Fatal("new frozen weights omitted")
	}
}

func TestDefinitionActualEngineBusyUnsupportedAndFutureStateFailClosed(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	a := adaptiveLosses(1)
	e.SetAdaptive(a)
	ind := strategy.NewSet(strategy.SetConfig{})
	p := definitionPipeline()
	_, healthy, _ := captureDefinitionForTest(t, e, ind, p, time.Now())
	if healthy == nil {
		t.Fatal("fixture")
	}
	a.mu.Lock()
	s, d, o, err := e.captureExecutionObservation(ind, p, time.Now())
	a.mu.Unlock()
	if err == nil || s == nil || d != nil || o != nil || candidatePart(t, s, "adaptive").Issue != "snapshot_busy" {
		t.Fatal("busy state reused old definition", err)
	}
	s, d, o, err = e.captureExecutionObservation(ind, p, time.Now().Add(-time.Hour))
	if err == nil || s == nil || d != nil || o != nil {
		t.Fatal("future history accepted")
	}
	e.SetAI2Store(&AI2{})
	s, d, o, err = e.captureExecutionObservation(ind, p, time.Now())
	if err != nil || s == nil || d == nil || o == nil || candidatePart(t, s, "ai2").State != "CAPTURED" || o.Info().CompleteDecision || o.Info().ExecutionAuthorized || d.Info().FullProfileReady {
		t.Fatal("AI2 capture lost state or gained execution authority", err)
	}
}

func TestDefinitionObservationMetadataKeepsLegacyContractAndClearsUnavailable(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, "", b, nil)
	d := &dashboard{eng: e, ind: strategy.NewSet(strategy.SetConfig{}), interval: 5, history: 5, stocks: []Stock{{Ticker: "SBER"}, {Ticker: "LKOH"}}}
	read := func() candidateProfileResponse {
		t.Helper()
		w := httptest.NewRecorder()
		d.apiCandidateProfileHandler(w, httptest.NewRequest(http.MethodGet, "/api/execution/profile", nil))
		var r candidateProfileResponse
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &r) != nil || !r.Available || r.ValidUntil.Sub(r.ObservedAt) != candidateProfileTTL {
			t.Fatal("legacy API contract changed", w.Body.String())
		}
		if strings.Contains(w.Body.String(), `"artifact":`) || strings.Contains(w.Body.String(), `"sourceArtifact":`) {
			t.Fatal("raw snapshot leaked")
		}
		return r
	}
	r := read()
	if !r.Definition.Available || !r.Observation.Available || r.Observation.DefinitionID != r.Definition.ID || r.Observation.SourceProfileID != r.ID || !r.Observation.ObservedAt.Equal(r.ObservedAt) || r.DefinitionIssue != "" {
		t.Fatal("incoherent metadata", r)
	}
	e.SetParamProvider(&busyCandidatePolicy{})
	r = read()
	if r.Definition.Available || r.Observation.Available || r.Definition.ID != "" || r.Observation.ID != "" || r.DefinitionIssue == "" {
		t.Fatal("stale definition survived failure")
	}
	d.mu.Lock()
	w := httptest.NewRecorder()
	d.apiCandidateProfileHandler(w, httptest.NewRequest(http.MethodGet, "/api/execution/profile", nil))
	d.mu.Unlock()
	if w.Code != 503 || b.buys+b.sells+b.cancels != 0 {
		t.Fatal("busy diagnostic waited or touched broker")
	}
}

// Export only generated keyless fixtures in the explicitly isolated test run.
// These are engineering evidence, never market history or financial returns.
func TestDefinitionObservationExportActualEngineArtifacts(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	a := adaptiveLosses(1)
	e.SetAdaptive(a)
	ind := strategy.NewSet(strategy.SetConfig{})
	pipeline := definitionPipeline()
	at := time.Now().UTC()
	s, d, o := captureDefinitionForTest(t, e, ind, pipeline, at)
	parameters, err := ind.SnapshotDefinition()
	if err != nil {
		t.Fatal(err)
	}
	pr, err := json.Marshal(pipeline)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"source.json": s.Artifact(), "strategy.json": parameters.Artifact(), "pipeline.json": pr, "definition.json": d.Artifact(), "observation.json": o.Artifact()}
	a.account(admittedLearningTrade("export-next", -5, at.Add(-time.Second)))
	s2, d2, o2 := captureDefinitionForTest(t, e, ind, pipeline, at)
	if d2.Info().ID != d.Info().ID || s2.Info().ID == s.Info().ID {
		t.Fatal("export history fixture")
	}
	files["source-next.json"], files["observation-next.json"] = s2.Artifact(), o2.Artifact()
	dir := os.Getenv("TRADERTIP_DEFINITION_EXPORT")
	if dir == "" {
		dir = t.TempDir()
	} else if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, raw := range files {
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

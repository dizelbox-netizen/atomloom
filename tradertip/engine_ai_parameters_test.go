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

	"tradertip/internal/aistrat"
	"tradertip/internal/executionprofile"
	"tradertip/internal/strategy"
)

func engineAIParametersFixture(t *testing.T) (*Engine, *aistrat.AIStrategy, *fakeBroker) {
	t.Helper()
	b := &fakeBroker{}
	e := recoveryEngine(t, "", b, nil)
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	ai := aistrat.NewAIStrategy(cfg, nil)
	e.SetAI(ai)
	return e, ai, b
}

func TestAIParametersActualEngineBindsModelsConfigurationAndObservation(t *testing.T) {
	e, ai, b := engineAIParametersFixture(t)
	ind := strategy.NewSet(strategy.SetConfig{})
	at := time.Now().UTC()
	s, d, o := captureDefinitionForTest(t, e, ind, definitionPipeline(), at)
	view, err := ai.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	if part := candidatePart(t, s, "ai"); part.State != "CAPTURED" || part.ID != view.Info().ID {
		t.Fatal("actual engine omitted AI parameters", part)
	}
	parsed, observed, err := executionprofile.ParseObservation(o.Artifact())
	if err != nil || parsed.Info().ID != d.Info().ID || observed.Info().SourceProfileID != s.Info().ID {
		t.Fatal("actual AI observation failed independent reading", err)
	}
	if !strings.Contains(strings.Join(observed.Info().Holds, ","), "ai_input_provenance_unverified") || parsed.Info().FullProfileReady || parsed.Info().ExecutionAuthorized {
		t.Fatal("unknown AI lineage became approval")
	}
	if b.buys+b.sells+b.cancels != 0 {
		t.Fatal("AI parameter inspection touched broker mutations")
	}
}

func TestAIParametersActualEngineRejectsMixedConfigurationAndUnboundCallback(t *testing.T) {
	e, ai, _ := engineAIParametersFixture(t)
	view, err := ai.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	config := mustConfiguration(t, e)
	var cfg map[string]any
	json.Unmarshal(config.Artifact(), &cfg)
	cfg["aiResearchConfig"].(map[string]any)["AnalysisIntervalMin"] = 15
	raw, _ := json.Marshal(cfg)
	if _, err := executionprofile.Build(executionprofile.Input{Artifacts: map[string][]byte{"configuration": raw, "ai": view.Artifact()}}); err == nil {
		t.Fatal("AI model and a different declared configuration were bound together")
	}
	ind := strategy.NewSet(strategy.SetConfig{AISignal: func(string) strategy.Result { panic("capture must not evaluate external providers") }})
	s, d, o, err := e.captureExecutionObservation(ind, definitionPipeline(), time.Now())
	if err == nil || s == nil || d != nil || o != nil {
		t.Fatal("an arbitrary callback was attributed to a model snapshot")
	}
}

func TestAIParametersActualMetadataRemainsReadOnlyAndDoesNotReuseFailure(t *testing.T) {
	e, _, b := engineAIParametersFixture(t)
	d := &dashboard{eng: e, ind: strategy.NewSet(strategy.SetConfig{}), interval: 5, history: 5, stocks: []Stock{{Ticker: "SBER"}}}
	read := func() candidateProfileResponse {
		w := httptest.NewRecorder()
		d.apiCandidateProfileHandler(w, httptest.NewRequest(http.MethodGet, "/api/execution/profile", nil))
		var state candidateProfileResponse
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &state) != nil || strings.Contains(w.Body.String(), `"artifact":`) {
			t.Fatal("invalid or leaking metadata API", w.Code)
		}
		return state
	}
	state := read()
	if !state.Definition.Available || !state.Observation.Available {
		t.Fatal("AI parameter metadata unavailable")
	}
	e.SetAI(&aistrat.AIStrategy{})
	state = read()
	if state.Definition.Available || state.Observation.Available || state.Definition.ID != "" || state.Observation.ID != "" {
		t.Fatal("failed AI capture retained old identities")
	}
	if b.buys+b.sells+b.cancels != 0 {
		t.Fatal("metadata inspection placed orders")
	}
}

func TestAIParametersExportActualEngineFixture(t *testing.T) {
	e, ai, _ := engineAIParametersFixture(t)
	ind := strategy.NewSet(strategy.SetConfig{})
	pipeline := definitionPipeline()
	at := time.Now().UTC()
	s, d, o := captureDefinitionForTest(t, e, ind, pipeline, at)
	view, err := ai.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	parameters, err := ind.SnapshotDefinition()
	if err != nil {
		t.Fatal(err)
	}
	market, err := json.Marshal(pipeline)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"ai.json": view.Artifact(), "configuration.json": mustConfiguration(t, e).Artifact(), "profile.json": s.Artifact(), "definition.json": d.Artifact(), "observation.json": o.Artifact(), "strategy.json": parameters.Artifact(), "pipeline.json": market}
	legacy, err := executionprofile.Build(executionprofile.Input{Artifacts: map[string][]byte{"configuration": files["configuration.json"]}})
	if err != nil {
		t.Fatal(err)
	}
	if candidatePart(t, legacy, "ai").State != "UNSUPPORTED" {
		t.Fatal("legacy artifact contract changed")
	}
	files["legacy-profile.json"] = legacy.Artifact()
	dir := os.Getenv("TRADERTIP_AI_PARAMETERS_EXPORT")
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

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/strategy"
)

func aiRecommendationCycleFixture(t *testing.T, beforeBind ...func(*aistrat.AIStrategy)) (*Engine, *aistrat.AIStrategy, *strategy.Set, string) {
	t.Helper()
	// Stay away from a real interval boundary so a disk/CI scheduling pause does
	// not turn a freshness test into a random failure. Wait at most five seconds.
	if remaining := time.Until(time.Now().Truncate(5 * time.Minute).Add(5 * time.Minute)); remaining < 5*time.Second {
		time.Sleep(remaining + time.Millisecond)
	}
	where := t.TempDir()
	br := &decisionSandboxBroker{fakeBroker: fakeBroker{balance: 10000}}
	e := recoveryEngine(t, filepath.Join(where, "state.json"), br, nil)
	e.SetManual(true)
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = filepath.Join(where, "ai")
	ai := aistrat.NewAIStrategy(cfg, nil)
	ai.SetRecommendationAudit(true)
	for _, setup := range beforeBind {
		setup(ai)
	}
	bindAISandboxForTest(t, ai, "SBER", "LKOH")
	end := time.Now().Truncate(5 * time.Minute)
	var bars []aistrat.Bar
	for i := 0; i < 400; i++ {
		bars = append(bars, aistrat.Bar{Time: end.Add(time.Duration(i-400) * time.Minute), DurationMinutes: 1, Open: 100, High: 101, Low: 99, Close: 100, Volume: 1000})
	}
	if r := ai.ProcessCandlesAt("SBER", bars, 1, time.Now()); r == nil {
		t.Fatal("missing synthetic recommendation")
	}
	if _, o, err := ai.RecommendationByTickerObserved("SBER"); err != nil || o == nil {
		t.Fatal("original receipt absent", err)
	}
	ai.ProcessCandlesAt("LKOH", bars, 1, time.Now())
	e.SetAI(ai)
	set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{strategy.AIStrategyName: true}})
	set.SetNativeAISignal(aiStrategySignal(ai, true))
	audit := filepath.Join(where, "audit")
	if err := configureDecisionAudit(e, audit, decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	return e, ai, set, audit
}

func TestAIRecommendationConsumedActualCycleBindsOriginalClassifierAndDefinition(t *testing.T) {
	e, ai, set, audit := aiRecommendationCycleFixture(t)
	pipeline := definitionPipeline()
	pipeline.IntervalMinutes = 1
	_, definition, _ := captureDefinitionForTest(t, e, set, pipeline, time.Now())
	e.Cycle(context.Background(), workflowTestSource{}, set, []Stock{{Ticker: "SBER"}, {Ticker: "LKOH"}}, 1, 5, .001, .001)
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	events, err := os.ReadFile(filepath.Join(audit, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := os.ReadFile(filepath.Join(audit, "parameter-profiles.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	result, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), 8<<20, definition)
	if err != nil || len(result.Bindings) != 1 || len(result.Bindings[0].Binding.ConsumedAI) != 2 || result.AIDefinitionID != definition.Info().ID {
		t.Fatal("native Cycle lost original AI lineage", err)
	}
	if result.ExecutionAuthorized || result.LiveApproved || result.FullProfileReady {
		t.Fatal("observation gained authority")
	}
	var row decisionParameterAuditRecord
	if json.Unmarshal(bytes.TrimSpace(profiles), &row) != nil || row.Schema != aiTradeAuditSchema || len(row.AIModels) != 1 || len(row.AIObservations) != 2 || row.CycleObservation == "" {
		t.Fatal("v4 sidecar incomplete")
	}
	// Remove the current provider/research source. Offline checking still uses
	// exactly what the original call consumed, not a new read from AI storage.
	ai.SetRecommendationAudit(false)
	e.SetAI(nil)
	if _, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), 8<<20, definition); err != nil {
		t.Fatal("offline verification reread a current source", err)
	}
	if e.br.(*decisionSandboxBroker).buys+e.br.(*decisionSandboxBroker).sells != 0 {
		t.Fatal("keyless Cycle touched broker mutations")
	}
	if path := os.Getenv("TRADERTIP_AI_CONSUMED_EXPORT"); path != "" {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		results, _ := json.Marshal(result)
		for name, raw := range map[string][]byte{"events.jsonl": events, "parameter-profiles.jsonl": profiles, "definition.json": definition.Artifact(), "result.json": append(results, '\n')} {
			if err := os.WriteFile(filepath.Join(path, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestAIRecommendationConsumedRejectsMissingModelsAndAlteredOriginalRead(t *testing.T) {
	e, _, set, audit := aiRecommendationCycleFixture(t)
	e.Cycle(context.Background(), workflowTestSource{}, set, []Stock{{Ticker: "SBER"}}, 1, 5, .001, .001)
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	events, _ := os.ReadFile(filepath.Join(audit, "events.jsonl"))
	profiles, _ := os.ReadFile(filepath.Join(audit, "parameter-profiles.jsonl"))
	var original decisionParameterAuditRecord
	if json.Unmarshal(bytes.TrimSpace(profiles), &original) != nil {
		t.Fatal("decode")
	}
	if len(original.AIObservations) != 1 || len(original.AIModels) != 1 {
		t.Fatal("missing original evidence in fixture")
	}
	if _, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*decisionParameterAuditRecord){
		func(r *decisionParameterAuditRecord) { r.AIModels = nil },
		func(r *decisionParameterAuditRecord) { r.AIModels = append(r.AIModels, r.AIModels[0]) },
		func(r *decisionParameterAuditRecord) { r.AIObservations = nil },
		func(r *decisionParameterAuditRecord) {
			r.AIObservations[0] = strings.Replace(r.AIObservations[0], `"ticker":"SBER"`, `"ticker":"LKOH"`, 1)
		},
		func(r *decisionParameterAuditRecord) { r.Schema = cycleInputsAuditSchema },
	} {
		var row decisionParameterAuditRecord
		json.Unmarshal(bytes.TrimSpace(profiles), &row)
		mutate(&row)
		row.Digest, _ = parameterAuditDigest(row)
		raw, _ := json.Marshal(row)
		if _, err := verifyDecisionParameterAudit(events, append(raw, '\n'), decisionParametersCode(), 8<<20); err == nil {
			t.Fatal("forged original-read evidence accepted")
		}
	}
}

func TestAIRecommendationConsumedIsPrivateAndClearedWithRejectedQuote(t *testing.T) {
	e, ai, set, _ := aiRecommendationCycleFixture(t)
	defer e.closeDecisionAudit()
	r := aiObservedRecommendation(ai, "SBER", time.Now())
	receipt, model := set.AIRecommendationObservationFrom([]strategy.Result{r})
	if receipt == "" || model == "" {
		t.Fatal("receipt absent")
	}
	public, _ := json.Marshal(r)
	if bytes.Contains(public, []byte("ai-recommendation-consumed")) || bytes.Contains(public, []byte("classifier_core_only")) {
		t.Fatal("private evidence leaked into public signal")
	}
	q := Quote{Ticker: "SBER", EntryDataIssue: "test_expired", aiObservation: receipt, aiObservationID: ai2ObservationHash(receipt), aiClassifierModel: model}
	stripUnusableSignal(&q)
	if q.aiObservation != "" || q.aiObservationID != "" || q.aiClassifierModel != "" {
		t.Fatal("rejected quote retained a prior AI receipt")
	}
}

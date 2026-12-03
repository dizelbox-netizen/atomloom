package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/executionprofile"
	"tradertip/internal/strategy"
)

func aiTradeCycleFixture(t *testing.T, mode string) ([]byte, []byte, *executionprofile.Definition) {
	t.Helper()
	setup := func(ai *aistrat.AIStrategy) {
		ai.ApplyTickerAccuracy(&aistrat.EvalResult{N: 20, PerTicker: map[string]aistrat.TickerAccStat{"SBER": {Hits: 0, Total: 20}}})
	}
	e, ai, _, audit := aiRecommendationCycleFixture(t, setup)
	if mode == "absent" {
		cfg := aistrat.DefaultConfig()
		cfg.Storage.Path = t.TempDir()
		ai = aistrat.NewAIStrategy(cfg, nil)
		ai.SetRecommendationAudit(true)
		setup(ai)
		bindAISandboxForTest(t, ai, "SBER", "LKOH")
		e.SetAI(ai)
	}
	set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{"композит": true}})
	if mode == "provider" {
		set = strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{strategy.AIStrategyName: true}})
		set.SetNativeAISignal(aiStrategySignal(ai, true))
	}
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
	if e.br.(*decisionSandboxBroker).buys+e.br.(*decisionSandboxBroker).sells != 0 {
		t.Fatal("test mutated broker")
	}
	return events, profiles, definition
}

func TestAITradeInputsActualCycleCoversProviderAuxiliaryAndAbsence(t *testing.T) {
	for _, mode := range []string{"provider", "auxiliary", "absent"} {
		t.Run(mode, func(t *testing.T) {
			events, profiles, definition := aiTradeCycleFixture(t, mode)
			result, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), 8<<20, definition)
			if err != nil || len(result.Bindings) != 1 || len(result.Bindings[0].Binding.ConsumedAI) != 2 {
				t.Fatal("actual auxiliary Cycle failed", mode, err)
			}
			var row decisionParameterAuditRecord
			json.Unmarshal(bytes.TrimSpace(profiles), &row)
			if row.Schema != aiTradeAuditSchema {
				t.Fatal("auxiliary sidecar schema absent")
			}
			wantModels := 1
			if mode == "absent" {
				wantModels = 0
			}
			if len(row.AIModels) != wantModels {
				t.Fatal("absence or shared classifier identity lost")
			}
			for _, b := range result.Bindings[0].Binding.ConsumedAI {
				if b.Auxiliary == nil || b.Auxiliary.RecommendationPresent != (mode != "absent") || b.DefinitionID != definition.Info().ID {
					t.Fatal("auxiliary input or definition missing")
				}
				if b.Ticker == "SBER" && (!b.Auxiliary.AccuracyPresent || b.Auxiliary.Accuracy.Hits != 0 || b.Auxiliary.Accuracy.Total != 20) {
					t.Fatal("known zero-hit sample lost")
				}
			}
			if result.FullProfileReady || result.ExecutionAuthorized || result.LiveApproved {
				t.Fatal("observation acquired authority")
			}
			if root := os.Getenv("TRADERTIP_AI_TRADE_EXPORT"); root != "" {
				folder := filepath.Join(root, mode)
				if err := os.MkdirAll(folder, 0700); err != nil {
					t.Fatal(err)
				}
				raw, _ := json.Marshal(result)
				for name, data := range map[string][]byte{"events.jsonl": events, "parameter-profiles.jsonl": profiles, "definition.json": definition.Artifact(), "result.json": append(raw, '\n')} {
					if err := os.WriteFile(filepath.Join(folder, name), data, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
}

func TestAITradeInputsVerifierRejectsReboundReadAndQuoteChanges(t *testing.T) {
	events, profiles, definition := aiTradeCycleFixture(t, "provider")
	var row decisionParameterAuditRecord
	json.Unmarshal(bytes.TrimSpace(profiles), &row)
	var envelope *decisionEnvelope
	for _, raw := range bytes.Split(bytes.TrimSpace(events), []byte{'\n'}) {
		var record decisionAuditRecord
		json.Unmarshal(raw, &record)
		if record.Stage == "decision" {
			envelope = record.Envelope
		}
	}
	if envelope == nil {
		t.Fatal("decision absent")
	}
	// Use the binding's verified clock, not a separately invented timestamp.
	accepted, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), 8<<20, definition)
	if err != nil {
		t.Fatal(err)
	}
	usedAt := accepted.Bindings[0].Binding.CycleInputs.InputsCapturedAt
	for name, mutate := range map[string]func(*aiRecommendationConsumed){
		"counter":           func(d *aiRecommendationConsumed) { d.Auxiliary.Accuracy.Hits = 10 },
		"invalid_counter":   func(d *aiRecommendationConsumed) { d.Auxiliary.Accuracy.Hits = 21 },
		"clock":             func(d *aiRecommendationConsumed) { d.Auxiliary.ReceivedAt = usedAt.Add(time.Second) },
		"usage":             func(d *aiRecommendationConsumed) { d.Usage = "auxiliary_only" },
		"missing_auxiliary": func(d *aiRecommendationConsumed) { d.Auxiliary = nil },
		"absence":           func(d *aiRecommendationConsumed) { d.Auxiliary.RecommendationPresent = false },
	} {
		t.Run(name, func(t *testing.T) {
			var doc aiRecommendationConsumed
			json.Unmarshal([]byte(row.AIObservations[0]), &doc)
			mutate(&doc)
			raw, _ := json.Marshal(doc)
			copy := *envelope
			copy.Input.Quotes = append([]decisionQuote(nil), envelope.Input.Quotes...)
			old := ai2ObservationHash(row.AIObservations[0])
			newID := ai2ObservationHash(string(raw))
			for i := range copy.Input.Quotes {
				if copy.Input.Quotes[i].Trace.AIObservationID == old {
					copy.Input.Quotes[i].Trace.AIObservationID = newID
				}
			}
			rows := append([]string(nil), row.AIObservations...)
			rows[0] = string(raw)
			if _, err := verifyConsumedAIRecommendations([]byte(row.Profile), &copy, rows, row.AIModels, definition, usedAt); err == nil {
				t.Fatal("rebound modified auxiliary read accepted")
			}
		})
	}
	for _, field := range []string{"AITarget", "AIStrongBuy", "AIDriven", "AIAccN"} {
		t.Run(field, func(t *testing.T) {
			raw, _ := json.Marshal(envelope)
			var changed decisionEnvelope
			json.Unmarshal(raw, &changed)
			if field == "AITarget" {
				changed.Input.Quotes[0].Fields[field] = json.RawMessage("999")
			}
			if field == "AIAccN" {
				changed.Input.Quotes[0].Fields[field] = json.RawMessage("999")
			}
			if field == "AIStrongBuy" || field == "AIDriven" {
				changed.Input.Quotes[0].Fields[field] = json.RawMessage("true")
			}
			if _, err := verifyConsumedAIRecommendations([]byte(row.Profile), &changed, row.AIObservations, row.AIModels, definition, usedAt); err == nil {
				t.Fatal("consumed quote input substitution accepted")
			}
		})
	}
}

func TestAITradeInputsFreshnessAndInvalidQuoteClearBypassFields(t *testing.T) {
	at := time.Date(2026, 11, 11, 12, 1, 0, 0, mskZone)
	begin := at.Truncate(5 * time.Minute).Add(-5 * time.Minute)
	r := &aistrat.Recommendation{Ticker: "SBER", Time: at.Add(-time.Second), BarBegin: begin, DataAvailableAt: begin.Add(5 * time.Minute), Action: "BUY", Confidence: .99, Price: 100, TargetPrice: 103, StopLoss: 99, Trained: true}
	input := aistrat.TradeInputs{Config: aistrat.DefaultConfig(), Recommendation: r, AccuracyPresent: true, Accuracy: aistrat.TickerAccStat{Hits: 0, Total: 20}}
	q := Quote{Ticker: "SBER"}
	applyAITradeInputs(&q, input, at)
	if !q.AIStrongBuy || !q.AIDriven || q.AITarget != 103 || q.AIAccN != 20 || q.AIAcc != 0 {
		t.Fatal("fresh coherent projection lost")
	}
	applyAITradeInputs(&q, input, begin.Add(10*time.Minute))
	if q.AIStrongBuy || q.AIDriven || q.AITarget != 0 {
		t.Fatal("expired recommendation kept a bypass")
	}
	q.EntryDataIssue = "unusable"
	stripUnusableSignal(&q)
	if q.AIAccN != 0 {
		t.Fatal("unusable quote retained an accuracy sample")
	}
}

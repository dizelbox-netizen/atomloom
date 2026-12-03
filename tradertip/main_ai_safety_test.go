package main

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/strategy"
)

func TestAIProviderSafetyFreshBuyActualCycleStillBinds(t *testing.T) {
	e, _, _, audit := aiRecommendationCycleFixture(t)
	ai := staleAIProviderFixture(t)
	at := time.Now()
	end := at.Truncate(5 * time.Minute)
	var bars []aistrat.Bar
	for i := 0; i < 400; i++ {
		bars = append(bars, aistrat.Bar{Time: end.Add(time.Duration(i-400) * time.Minute), DurationMinutes: 1, Open: 100, High: 100.1, Low: 99.9, Close: 100, Volume: 1000})
	}
	ai.ApplyTickerAccuracy(&aistrat.EvalResult{N: 20, PerTicker: map[string]aistrat.TickerAccStat{"SBER": {Hits: 16, Total: 20}}})
	bindAISandboxForTest(t, ai, "SBER")
	at = time.Now()
	if r := ai.ProcessCandlesAt("SBER", bars, 1, at); r == nil || !r.Trained || r.Action != "BUY" || r.Confidence < .9 {
		t.Fatal("fresh BUY control absent", r)
	}
	r := aiStrategySignal(ai)("SBER")
	if !r.Fired || r.Signal != strategy.Buy || r.Score < .9 {
		t.Fatal("healthy fresh BUY was disabled")
	}
	e.SetAI(ai)
	set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{strategy.AIStrategyName: true}})
	set.SetNativeAISignal(aiStrategySignal(ai, true))
	pipeline := definitionPipeline()
	pipeline.IntervalMinutes = 1
	_, definition, _ := captureDefinitionForTest(t, e, set, pipeline, time.Now())
	e.Cycle(context.Background(), workflowTestSource{}, set, []Stock{{Ticker: "SBER"}}, 1, 5, .001, .001)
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
	if err != nil || len(result.Bindings) != 1 || len(result.Bindings[0].Binding.ConsumedAI) != 1 {
		t.Fatal("fresh actual Cycle audit failed", err)
	}
	var row decisionParameterAuditRecord
	json.Unmarshal(bytes.TrimSpace(profiles), &row)
	var receipt aiRecommendationConsumed
	json.Unmarshal([]byte(row.AIObservations[0]), &receipt)
	if !receipt.Result.Fired || receipt.Result.Signal != strategy.Buy || receipt.Result.Score < .9 || receipt.Auxiliary.Accuracy != (aistrat.TickerAccStat{Hits: 16, Total: 20}) {
		t.Fatal("positive provider/counter evidence lost")
	}
	var observed bool
	for _, raw := range bytes.Split(bytes.TrimSpace(events), []byte{'\n'}) {
		var record decisionAuditRecord
		json.Unmarshal(raw, &record)
		if record.Stage != "decision" || record.Envelope == nil {
			continue
		}
		q, err := record.Envelope.Input.Quotes[0].restore()
		if err != nil {
			t.Fatal(err)
		}
		observed = true
		if !q.AIStrongBuy || !q.AIDriven || math.Abs(q.AITarget-100.5) > 1e-9 || q.AIAcc != .8 || q.AIAccN != 20 {
			t.Fatalf("fresh auxiliary inputs differ: strong=%v driven=%v target=%.17g acc=%.17g n=%d inputIssue=%s", q.AIStrongBuy, q.AIDriven, q.AITarget, q.AIAcc, q.AIAccN, q.EntryDataIssue)
		}
	}
	if !observed || result.FullProfileReady || result.ExecutionAuthorized || result.LiveApproved {
		t.Fatal("missing decision or authority escalation")
	}
	if e.br.(*decisionSandboxBroker).buys+e.br.(*decisionSandboxBroker).sells != 0 {
		t.Fatal("synthetic positive control sent orders")
	}
	if folder := os.Getenv("TRADERTIP_AI_SAFETY_EXPORT"); folder != "" {
		if err := os.Mkdir(folder, 0700); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(result)
		for name, data := range map[string][]byte{"events.jsonl": events, "parameter-profiles.jsonl": profiles, "definition.json": definition.Artifact(), "result.json": append(raw, '\n')} {
			if err := os.WriteFile(filepath.Join(folder, name), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func accuracyFaultAI(t *testing.T) *aistrat.AIStrategy {
	t.Helper()
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	dir, err := cfg.Dir("models")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "ticker_accuracy.json"), []byte("null"), 0600); err != nil {
		t.Fatal(err)
	}
	return aistrat.NewAIStrategy(cfg, nil)
}

func TestAIProviderSafetyFaultRefusesSourceAndPreservesReductions(t *testing.T) {
	ai := accuracyFaultAI(t)
	r := aiStrategySignal(ai)("SBER")
	if r.Fired || r.Score != 0 || r.Signal != strategy.Hold || len((&strategy.Set{}).ProviderIssuesFrom([]strategy.Result{r})) != 1 {
		t.Fatal("invalid accuracy reached the native source")
	}
	e, b, _ := exitPreflightFixture(t)
	e.SetAI(ai)
	e.ledger["A"].qty = 10
	b.positions[0].Qty = 10
	if err := e.place(context.Background(), Action{Ticker: "A", Shares: 5, Price: 100}, nil); err != nil || b.sells != 1 {
		t.Fatal("AI integrity failure disabled a bounded protective reduction", err)
	}
}

func TestAIProviderSafetyActualFaultHTTPAndBrowser(t *testing.T) {
	ai := accuracyFaultAI(t)
	d := &dashboard{ai: ai, ctx: context.Background(), stocks: []Stock{{Ticker: "SBER", Name: "Synthetic SBER"}}}
	handler := d.handler()
	r := httptest.NewRecorder()
	handler.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/api/ai-strategy?view=status", nil))
	var body struct {
		Enabled bool
		Info    aistrat.ModelInfo
	}
	if r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &body) != nil || !body.Enabled || body.Info.AccuracyStorageError == "" {
		t.Fatal("actual HTTP hid integrity failure")
	}
	node, script, output := os.Getenv("AS1_BROWSER_NODE"), os.Getenv("AS1_BROWSER_SCRIPT"), os.Getenv("AS1_BROWSER_OUTPUT")
	if node == "" || script == "" || output == "" {
		return
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "read only", http.StatusMethodNotAllowed)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, script, server.URL, output)
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("actual accuracy fault browser failed: %v\n%s", err, raw)
	}
}

package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/strategy"
)

// Explicit synthetic constant classifier, not a fitted or economically
// validated strategy. Use the public persisted-model/observation path.
func staleAIProviderFixture(t *testing.T) *aistrat.AIStrategy {
	t.Helper()
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	cfg.MinGate.Enabled = false
	m := aistrat.NewTradingModel(cfg.Model, aistrat.FeatureDim(cfg))
	m.SetStrategyNames(cfg.StrategyNames)
	dir, err := cfg.Dir("models")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "model.json")
	if err = m.SaveModel(path); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil {
		t.Fatal("model decode")
	}
	doc["trained"], doc["buyBase"], doc["sellBase"], doc["calibT"] = true, math.Log(99), float64(0), float64(1)
	raw, err = json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	ai := aistrat.NewAIStrategy(cfg, nil)
	ai.SetRecommendationAudit(true)
	ai.Open()
	at := time.Now().Add(-time.Hour)
	end := at.Truncate(5 * time.Minute)
	var bars []aistrat.Bar
	for i := 0; i < 400; i++ {
		bars = append(bars, aistrat.Bar{Time: end.Add(time.Duration(i-400) * time.Minute), DurationMinutes: 1, Open: 100, High: 100.1, Low: 99.9, Close: 100, Volume: 1000})
	}
	r := ai.ProcessCandlesAt("SBER", bars, 1, at)
	if r == nil || !r.Trained || r.Action != "BUY" || r.Confidence < .9 {
		t.Fatalf("synthetic positive control absent: %+v", r)
	}
	return ai
}

func TestAIProviderSafetyExpiredRecommendationCannotFire(t *testing.T) {
	ai := staleAIProviderFixture(t)
	r := aiStrategySignal(ai)("SBER")
	issues := (&strategy.Set{}).ProviderIssuesFrom([]strategy.Result{r})
	if r.Fired || r.Signal != strategy.Hold || r.Score != 0 || len(issues) != 1 {
		t.Fatal("expired cached BUY remained an actionable native provider result")
	}
}

func TestAIProviderSafetyExpiredAuditRecommendationCannotFire(t *testing.T) {
	ai := staleAIProviderFixture(t)
	r := aiObservedRecommendation(ai, "SBER", time.Now())
	if r.Fired || r.Signal != strategy.Hold || r.Score != 0 {
		t.Fatal("audit capture retained an expired actionable BUY")
	}
}

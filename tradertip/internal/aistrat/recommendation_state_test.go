package aistrat

import (
	"os"
	"testing"
	"time"
)

func statusTestModel(t *testing.T) *AIStrategy {
	t.Helper()
	cfg := trainingTestConfig(t)
	s := NewAIStrategy(cfg, nil)
	if err := s.mdl.train([]LabeledBar{trainingTestRow(0), trainingTestRow(1)}, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveModel(); err != nil {
		t.Fatal(err)
	}
	s.recs["SBER"] = Recommendation{Ticker: "SBER", Time: time.Now(), Action: "BUY", Confidence: .9, Price: 100, TargetPrice: 110, StopLoss: 99, Trained: true, Probs: Prob{Buy: .9, Hold: .1}}
	return s
}

func TestAIStatusStorageFaultClearsOldRecommendations(t *testing.T) {
	s := statusTestModel(t)
	path, err := s.ModelArtifactPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("corrupt model"), 0600); err != nil {
		t.Fatal(err)
	}
	s.Open()
	if s.Info().StorageError == "" || s.Trained() {
		t.Fatal("storage failure was not detected")
	}
	if r := s.RecommendationByTicker("SBER"); r != nil {
		t.Fatal("old recommendation survived the integrity failure", r)
	}
	if list := s.Recommendations(); len(list) != 0 {
		t.Fatal("old recommendations remained visible", list)
	}
}

func TestAIStatusPublicationClearsOldRecommendations(t *testing.T) {
	s := statusTestModel(t)
	previous, generation, names := s.modelBaseline()
	candidate := NewTradingModel(s.cfg.Model, FeatureDim(s.cfg))
	candidate.SetStrategyNames(names)
	rows := []LabeledBar{trainingTestRow(2), trainingTestRow(3)}
	for i := range rows {
		rows[i].Target = TargetSell
	}
	if err := candidate.train(rows, true); err != nil {
		t.Fatal(err)
	}
	if err := s.publishModel(previous, generation, candidate, nil); err != nil {
		t.Fatal(err)
	}
	if r := s.RecommendationByTicker("SBER"); r != nil {
		t.Fatal("the previous model's recommendation was attributed to its replacement", r)
	}
}

func TestAIStatusLatePreviewCannotRestoreAnOldModelCache(t *testing.T) {
	s := statusTestModel(t)
	day := time.Date(2026, 10, 1, 0, 0, 0, 0, mskZone)
	oldKey := fcKey{epoch: s.forecastEpoch.Load(), day: day.Format("2006-01-02"), ticker: "SBER", at: "0"}
	previous, generation, names := s.modelBaseline()
	candidate := NewTradingModel(s.cfg.Model, FeatureDim(s.cfg))
	candidate.SetStrategyNames(names)
	if err := candidate.train([]LabeledBar{trainingTestRow(2), trainingTestRow(3)}, true); err != nil {
		t.Fatal(err)
	}
	if err := s.publishModel(previous, generation, candidate, nil); err != nil {
		t.Fatal(err)
	}
	// Simulate an older calculation finishing after the invalidation boundary.
	s.forecastCachePut(oldKey, []ForecastPoint{{Time: day.Format(time.RFC3339), Price: 999}})
	if got := s.Forecast(day, "SBER"); len(got) != 0 {
		t.Fatal("an old-model preview was reused by the new model", got)
	}
}

package aistrat

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestResearchClassifierComparesCurrentClosedCandle(t *testing.T) {
	candidate, err := LoadResearchClassifier()
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	s := NewAIStrategy(cfg, nil)
	ticker := "ROSN"
	bars := replayRegressionBars()
	from := time.Date(2026, time.November, 11, 10, 0, 0, 0, mskZone)
	shift := from.Sub(bars[0].Time)
	for i := range bars {
		bars[i].Time = bars[i].Time.Add(shift)
	}
	at := bars[len(bars)-1].Time.Add(time.Minute)
	if _, view := s.CompareResearchClassifier(candidate, ticker, at); view.Status != "waiting_for_candle" || view.Signal != nil {
		t.Fatal("candidate supplied an unobserved recommendation", view)
	}
	baseline := s.ProcessCandlesAt(ticker, bars, 1, at)
	if baseline == nil || !RecommendationFreshAt(baseline, cfg, at) {
		t.Fatal("test window did not publish a closed observation", baseline)
	}
	current, view := s.CompareResearchClassifier(candidate, ticker, at)
	if current == nil || *current != *baseline || view.Status != "observed" || view.Signal == nil ||
		view.Training.Examples != 12000 || view.Training.Tickers != 110 || view.Training.From != "2016-11-21" ||
		!view.Signal.BarClosedAt.Equal(baseline.DataAvailableAt) {
		t.Fatal("candidate did not use the published feature record", current, view)
	}
	record := s.last[ticker]
	pred, issue := candidate.model.PredictObservation(cfg, *record)
	if issue != "" {
		t.Fatal(issue)
	}
	pred, veto := s.applyMinGate(*record, pred)
	if view.Signal.Action != pred.Action || view.Signal.Score != pred.ActionProb || view.Signal.VetoReason != veto ||
		s.RecommendationByTicker(ticker) == nil || *s.RecommendationByTicker(ticker) != *baseline {
		t.Fatal("comparison changes the published model result", view)
	}
	if _, view := s.CompareResearchClassifier(candidate, ticker, baseline.DataAvailableAt.Add(5*time.Minute)); view.Status != "waiting_for_candle" || view.Signal != nil {
		t.Fatal("candidate retained an expired signal", view)
	}
	s.InvalidateObservation(ticker, at.Add(time.Second))
	if _, view := s.CompareResearchClassifier(candidate, ticker, at.Add(time.Second)); view.Signal != nil {
		t.Fatal("candidate retained a signal after source failure", view)
	}
	if _, ok := s.ResearchClassifierObservation(candidate, ticker, at); ok {
		t.Fatal("an untrained reference could enter the comparison journal")
	}
	s.mdl = candidate.model.detached()
	s.modelStorageID = strings.Repeat("a", 64)
	baseline = s.ProcessCandlesAt(ticker, bars, 1, at)
	obs, ok := s.ResearchClassifierObservation(candidate, ticker, at)
	if !ok || obs.ReferenceSHA256 != s.modelStorageID || obs.CandidateSHA256 != decadeClassifierSHA256 ||
		!trainingDigest(obs.FeatureSHA256) || obs.Reference.Action != baseline.Action || obs.Reference.Score != baseline.Confidence ||
		!obs.Bar.Time.Equal(baseline.BarBegin) || obs.Bar.Close != baseline.Price {
		t.Fatal("journal trace does not bind the original candle and recommendation", obs)
	}
}

func TestResearchClassifierRejectsCorruptedWeights(t *testing.T) {
	raw := bytes.Clone(decadeClassifierArtifact)
	raw[len(raw)-1] ^= 1
	if candidate, err := loadResearchClassifier(raw); candidate != nil || err == nil {
		t.Fatal("candidate loaded with a damaged archive", err)
	}
}

package aistrat

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"time"
)

//go:embed classifier_decade.json.gz
var decadeClassifierArtifact []byte

const decadeClassifierSHA256 = "1ee61652a2603a8e27395591f8c0661e06be82a97e718c0ad4f14f3a385919d8"

// ResearchClassifier owns a frozen model for comparison with the current
// recommendation. It has no model publication or order interface.
type ResearchClassifier struct {
	model    *TradingModel
	training ClassifierSampleInfo
}

type ClassifierResearchSignal struct {
	BarClosedAt time.Time `json:"barClosedAt"`
	Action      string    `json:"action"`
	Score       float64   `json:"score"`
	VetoReason  string    `json:"vetoReason,omitempty"`
}

type ClassifierResearchView struct {
	ModelSHA256 string                    `json:"modelSHA256"`
	Training    ClassifierSampleInfo      `json:"training"`
	Status      string                    `json:"status"`
	Signal      *ClassifierResearchSignal `json:"signal,omitempty"`
}

type ClassifierResearchObservation struct {
	ReferenceSHA256, CandidateSHA256, FeatureSHA256 string
	ObservedAt                                      time.Time
	Bar                                             Bar
	Reference, Candidate                            ClassifierResearchSignal
}

func LoadResearchClassifier() (*ResearchClassifier, error) {
	return loadResearchClassifier(decadeClassifierArtifact)
}

func loadResearchClassifier(compressed []byte) (*ResearchClassifier, error) {
	zipped, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, fmt.Errorf("classifier research archive: %w", err)
	}
	defer zipped.Close()
	raw, err := io.ReadAll(io.LimitReader(zipped, maxCoreArtifactBytes+1))
	if err != nil || len(raw) > maxCoreArtifactBytes || trainingHash(raw) != decadeClassifierSHA256 {
		return nil, fmt.Errorf("classifier research model hash mismatch")
	}
	m := NewTradingModel(ModelCfg{}, 0)
	if err := m.loadModelBytes(raw); err != nil {
		return nil, err
	}
	fit, _ := m.classifierDiagnostics()
	if fit == nil || fit.Tickers < 2 {
		return nil, fmt.Errorf("classifier research model has no training coverage")
	}
	return &ResearchClassifier{model: m, training: fit.ClassifierSampleInfo}, nil
}

func (m *ResearchClassifier) View(status string) ClassifierResearchView {
	return ClassifierResearchView{ModelSHA256: decadeClassifierSHA256, Training: m.training, Status: status}
}

// CompareResearchClassifier scores the exact feature record used by the current
// recommendation. A failed or expired observation cannot supply a forecast.
func (s *AIStrategy) CompareResearchClassifier(m *ResearchClassifier, ticker string, at time.Time) (*Recommendation, ClassifierResearchView) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.compareResearchClassifierLocked(m, ticker, at)
}

// ResearchClassifierObservation binds the same closed record and model IDs to
// both signals before they can be scored against later market data.
func (s *AIStrategy) ResearchClassifierObservation(m *ResearchClassifier, ticker string, at time.Time) (ClassifierResearchObservation, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	current, comparison := s.compareResearchClassifierLocked(m, ticker, at)
	if comparison.Signal == nil || current == nil || !current.Trained || !trainingDigest(s.modelStorageID) ||
		s.storageError != "" || current.Probs.Buy+current.Probs.Sell+current.Probs.Hold <= 0 {
		return ClassifierResearchObservation{}, false
	}
	record := s.last[ticker]
	features, err := BuildFeaturesChecked(s.cfg, *record)
	if err != nil {
		return ClassifierResearchObservation{}, false
	}
	raw, err := json.Marshal(features)
	if err != nil {
		return ClassifierResearchObservation{}, false
	}
	return ClassifierResearchObservation{ReferenceSHA256: s.modelStorageID, CandidateSHA256: comparison.ModelSHA256,
		FeatureSHA256: trainingHash(raw), ObservedAt: current.Time, Bar: record.Bar,
		Reference: ClassifierResearchSignal{BarClosedAt: current.DataAvailableAt, Action: current.Action,
			Score: current.Confidence, VetoReason: current.VetoReason}, Candidate: *comparison.Signal}, true
}

func (s *AIStrategy) compareResearchClassifierLocked(m *ResearchClassifier, ticker string, at time.Time) (*Recommendation, ClassifierResearchView) {
	s.forecastMu.RLock()
	current, hasCurrent := s.recs[ticker]
	s.forecastMu.RUnlock()
	record := s.last[ticker]
	view := m.View("waiting_for_candle")
	if !hasCurrent {
		return nil, view
	}
	if !RecommendationFreshAt(&current, s.cfg, at) || record == nil || record.Ticker != ticker ||
		!record.Bar.Time.Equal(current.BarBegin) || record.Bar.Close != current.Price ||
		current.DataAvailableAt.In(mskZone).Format(time.DateOnly) != at.In(mskZone).Format(time.DateOnly) {
		return &current, view
	}
	if _, ready := m.model.featureInputStatus(s.cfg.StrategyNames); !ready || s.cfg.AnalysisIntervalMin != 5 {
		view.Status = "incompatible_input"
		return &current, view
	}
	pred, issue := m.model.predictDetachedObservation(s.cfg, *record)
	if issue != "" {
		view.Status = issue
		return &current, view
	}
	pred, veto := s.applyMinGate(*record, pred)
	view.Status = "observed"
	view.Signal = &ClassifierResearchSignal{BarClosedAt: current.DataAvailableAt, Action: pred.Action, Score: pred.ActionProb, VetoReason: veto}
	return &current, view
}

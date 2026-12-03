package aistrat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStartupContextLegacyConstructorHonorsAccuracyBudget(t *testing.T) {
	cfg := trainingTestConfig(t)
	dir, err := cfg.Dir("models")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ticker_accuracy.json"), []byte(`{"SYNTH":{"hits":9,"total":10}}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg.CatchUpWork.MaxInputBytes = 1
	s := NewAIStrategy(cfg, nil)
	if _, _, ok := s.TickerAccuracy("SYNTH"); ok {
		t.Fatal("constructor loaded accuracy outside configured input budget")
	}
}

func TestStartupContextLegacyOpenHonorsModelBudget(t *testing.T) {
	writer := statusTestModel(t)
	s := NewAIStrategy(writer.cfg, nil)
	if err := s.rec.startRecording(); err != nil {
		t.Fatal(err)
	}
	defer s.rec.endRecording()
	s.cfg.CatchUpWork.MaxInputBytes = 1
	s.Open()
	if s.Trained() {
		t.Fatal("Open loaded model outside configured input budget")
	}
}

func TestStartupContextLegacyLoadedModelLogDoesNotHoldLiveMutex(t *testing.T) {
	writer := statusTestModel(t)
	s := NewAIStrategy(writer.cfg, nil)
	defer s.rec.endRecording()
	called := false
	s.log = func(message string) {
		if strings.Contains(message, "модель загружена") {
			called = true
			if !s.mu.TryLock() {
				t.Error("Open still holds live mutex after slow model/dataset loading")
			} else {
				s.mu.Unlock()
			}
		}
	}
	s.Open()
	if !called {
		t.Fatal("model load boundary not exercised")
	}
}

func TestStartupContextLegacyColdStartRejectsFutureMaturity(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Model.ValDays = 0
	row := trainingTestRow(0)
	row.Bar.Time = time.Now().Add(-time.Hour).Truncate(5 * time.Minute)
	row.LabelKnownAt = time.Now().Add(24 * time.Hour)
	if err := NewDayAnalyzer(cfg, nil, nil).AppendToDataset([]LabeledBar{row}); err != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(cfg, nil)
	defer s.rec.endRecording()
	s.Open()
	if s.Trained() || catchUpView(t, cfg).Model != "" {
		t.Fatal("cold startup trained on a target whose maturity is still in the future")
	}
}

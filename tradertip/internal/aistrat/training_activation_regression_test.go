package aistrat

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTrainingActivationRegressionMissingHeadCannotDowngrade(t *testing.T) {
	cfg := trainingTestConfig(t)
	if err := NewDayAnalyzer(cfg, nil, nil).AppendToDataset([]LabeledBar{trainingTestRow(0)}); err != nil {
		t.Fatal(err)
	}
	current, err := readTrainingSnapshot(cfg)
	if err != nil || current.legacy {
		t.Fatal("fixture did not commit a versioned dataset", err)
	}
	if err := os.Remove(filepath.Join(trainingRoot(cfg), "current.json")); err != nil {
		t.Fatal(err)
	}
	if fallback, err := readTrainingSnapshot(cfg); err == nil {
		t.Fatal("lost committed head silently became legacy", fallback.id)
	}
}

package aistrat

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTrainingActivationRejectsMalformedAndAdoptsOldHeadOnCommit(t *testing.T) {
	cfg := trainingTestConfig(t)
	if err := NewDayAnalyzer(cfg, nil, nil).AppendToDataset([]LabeledBar{trainingTestRow(0)}); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(trainingRoot(cfg), "activated.json")
	if active, err := trainingStoreActivated(cfg); err != nil || !active {
		t.Fatal(active, err)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	v, err := readTrainingSnapshot(cfg)
	if err != nil || v.legacy {
		t.Fatal("old unmarked head stopped being readable", err)
	}
	if _, err := withTrainingUpdate(cfg, func(current *trainingSnapshot) (*trainingSnapshot, error) {
		return commitTraining(current, current.Files, current.Model)
	}); err != nil {
		t.Fatal(err)
	}
	after, err := readTrainingSnapshot(cfg)
	if err != nil || after.id != v.id {
		t.Fatal("activation changed model version", err)
	}
	for _, bad := range []string{"{}", `{"version":2}`, `{"version":1,"other":true}`, `null`} {
		if err := os.WriteFile(marker, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readTrainingSnapshot(cfg); err == nil {
			t.Fatal("invalid activation accepted", bad)
		}
	}
}

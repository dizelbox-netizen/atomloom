package model

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
	"tradertip/internal/trades"
)

func TestOutcomePolicyModelRejectsLegacyFinancialLabels(t *testing.T) {
	tr := mkWin("SBER")
	tr.CashFlow, tr.PnLPctBasis = nil, ""
	a, err := NewAnalyzer("")
	if err != nil {
		t.Fatal(err)
	}
	a.Rebuild([]trades.Trade{tr})
	if a.nTr != 0 {
		t.Fatal("legacy financial labels entered model without source executions", a.nTr)
	}
}

func TestOutcomePolicyLegacyModelCanReplayButCannotResumeTraining(t *testing.T) {
	path := filepath.Join(t.TempDir(), "model.json")
	a, _ := NewAnalyzer(path)
	tr := mkWin("SBER")
	a.Rebuild([]trades.Trade{tr})
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var old persisted
	if err := json.Unmarshal(raw, &old); err != nil {
		t.Fatal(err)
	}
	old.TrainingPolicyVersion = legacyTrainingPolicyVersion
	legacy, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	b, _ := NewAnalyzer(path)
	retained, _ := os.ReadFile(path)
	if !b.needsRebuild || b.nTr != 0 || !bytes.Equal(retained, legacy) {
		t.Fatal("legacy weights resumed or were overwritten")
	}
	view, err := a.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	var artifact snapshotArtifact
	if err := json.Unmarshal(view.Artifact(), &artifact); err != nil {
		t.Fatal(err)
	}
	artifact.TrainingPolicyVersion = legacyTrainingPolicyVersion
	frozen, err := json.Marshal(artifact)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := ParseSnapshotForReplay(frozen)
	if err != nil || replay.Info().TrainingPolicyVersion != legacyTrainingPolicyVersion {
		t.Fatal("historical inference became unreproducible", err)
	}
}

func TestOutcomePolicyModelFutureConflictCannotPoisonPast(t *testing.T) {
	tr := mkWin("SBER")
	future := trades.CopyTrade(tr)
	future.PnL++
	future.ExitTime = time.Now().Add(time.Hour).Format(time.RFC3339Nano)
	a, _ := NewAnalyzer("")
	a.Rebuild([]trades.Trade{tr, future})
	if a.nTr != 1 || a.training.Excluded["outcome_not_available"] != 1 {
		t.Fatal("future conflict affected batch model", a.training)
	}
	b, _ := NewAnalyzer("")
	b.Learn(tr, FeaturesFromTrade(tr))
	before := *b.net
	b.Learn(future, FeaturesFromTrade(future))
	if b.needsRebuild || b.nTr != 1 || *b.net != before {
		t.Fatal("future conflict affected online model")
	}
}

func TestOutcomePolicyModelExecutionReuseRequiresReview(t *testing.T) {
	tr := mkWin("SBER")
	copy := trades.CopyTrade(tr)
	copy.ID = "copy"
	a, _ := NewAnalyzer("")
	a.Rebuild([]trades.Trade{tr, copy})
	if a.nTr != 0 || a.training.Excluded["conflicting_execution_source"] != 2 {
		t.Fatal("batch model counted reused executions", a.training)
	}
	b, _ := NewAnalyzer("")
	b.Learn(tr, FeaturesFromTrade(tr))
	b.Learn(copy, FeaturesFromTrade(copy))
	if !b.needsRebuild || b.nTr != 1 {
		t.Fatal("online model counted reused executions")
	}
}

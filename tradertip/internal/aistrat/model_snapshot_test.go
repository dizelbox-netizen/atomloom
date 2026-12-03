package aistrat

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func coreFixture() *TradingModel {
	m := NewTradingModel(ModelCfg{DecisionThreshold: .5, Trees: 4, Depth: 2, LearnRate: .1, Subsample: .8}, 1)
	m.buyTrees = []*gbNode{{Feat: 0, Thr: .5, Left: &gbNode{Leaf: -3}, Right: &gbNode{Leaf: 3}}}
	m.sellTrees = []*gbNode{{Leaf: -3}}
	m.trained = true
	m.calibT = 3
	return m
}

func TestModelSnapshotMatchesPredictionsAndSurvivesMutation(t *testing.T) {
	m := coreFixture()
	s, err := m.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range [][]float64{{0}, {1}, {0, 99}, {math.NaN()}, nil} {
		if s.Predict(x) != m.Predict(x) {
			t.Fatal("snapshot prediction differs", x)
		}
	}
	before := s.Predict([]float64{1})
	raw := s.Artifact()
	m.Calibrate(makeSyntheticVal(60))
	m.SetStrategyNames([]string{"new"})
	if !bytes.Equal(raw, s.Artifact()) || s.Predict([]float64{1}) != before {
		t.Fatal("calibration mutated frozen snapshot")
	}
	next, err := m.Snapshot()
	if err != nil || next.Info().ID == s.Info().ID {
		t.Fatal("changed model has same identity", err)
	}
	p, err := ParseModelSnapshot(raw)
	if err != nil || p.Info() != s.Info() || p.Predict([]float64{1}) != before {
		t.Fatal("independent replay mismatch", err)
	}
	if p.Info().Scope != "classifier_core_only" || p.Info().FullStrategyReady || p.Info().ExecutionAuthorized {
		t.Fatal("core artifact claimed full strategy")
	}
	raw[0] = '!'
	if s.Artifact()[0] != '{' {
		t.Fatal("mutable artifact escaped")
	}
}

func TestModelSnapshotRejectsUnknownStateMalformedTreesAndNoncanonicalJSON(t *testing.T) {
	s, err := coreFixture().Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range [][]byte{append(s.Artifact(), '\n'), bytes.Replace(s.Artifact(), []byte(`"scope":`), []byte(`"executionAuthorized":true,"scope":`), 1), bytes.Replace(s.Artifact(), []byte(`"scope":"classifier_core_only"`), []byte(`"scope":"classifier_core_only","scope":"classifier_core_only"`), 1)} {
		if bytes.Equal(raw, s.Artifact()) {
			t.Fatal("fixture did not change the artifact")
		}
		if _, err := ParseModelSnapshot(raw); err == nil {
			t.Fatal("ambiguous core artifact accepted")
		}
	}
	for _, alter := range []func(*TradingModel){func(m *TradingModel) { m.buyTrees[0].Right = nil }, func(m *TradingModel) { m.buyTrees[0].Feat = 9 }, func(m *TradingModel) { m.calibT = math.Inf(1) }, func(m *TradingModel) { m.buyBase = math.NaN() }, func(m *TradingModel) { m.names = []string{"same", "same"} }} {
		m := coreFixture()
		alter(m)
		if _, err := m.Snapshot(); err == nil {
			t.Fatal("invalid model captured")
		}
	}
	m := coreFixture()
	m.mu.Lock()
	_, err = m.Snapshot()
	m.mu.Unlock()
	if !errors.Is(err, ErrModelSnapshotBusy) {
		t.Fatal("busy snapshot waited", err)
	}
}

func TestModelEvaluationReturnsOwnedMapsAndDoesNotChangeCoreIdentity(t *testing.T) {
	m := coreFixture()
	s, _ := m.Snapshot()
	res := m.Evaluate(makeSyntheticVal(60))
	if res == nil {
		t.Fatal("missing classification result")
	}
	if res.ModelID != s.Info().ID || res.Scope != "classification_labels_only" {
		t.Fatal("classification metrics are not bound to their frozen core")
	}
	delete(res.PerTicker, "T")
	res.N = 0
	got := m.LastEvaluation()
	if got.N != 60 || got.PerTicker["T"].Total == 0 {
		t.Fatal("caller changed retained metrics")
	}
	delete(got.PerTicker, "T")
	if m.LastEvaluation().PerTicker["T"].Total == 0 {
		t.Fatal("accessor shared metrics")
	}
	next, _ := m.Snapshot()
	if next.Info().ID != s.Info().ID {
		t.Fatal("scoring changed execution model")
	}
}

func TestModelTrainingIsDeterministicAndResetsOldCalibration(t *testing.T) {
	data := makeSyntheticVal(80)
	a, b := coreFixture(), coreFixture()
	if err := a.train(data, true); err != nil {
		t.Fatal(err)
	}
	if err := b.train(data, true); err != nil {
		t.Fatal(err)
	}
	x, err := a.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	y, err := b.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(x.Artifact(), y.Artifact()) || a.temperature() != 1 {
		t.Fatal("fit is nondeterministic or retains calibration from another model")
	}
}

func TestModelConcurrentReadersTrainingCalibrationAndSnapshots(t *testing.T) {
	m := coreFixture()
	data := makeSyntheticVal(60)
	var wg sync.WaitGroup
	for role := 0; role < 4; role++ {
		wg.Add(1)
		go func(role int) {
			defer wg.Done()
			for i := 0; i < 8; i++ {
				switch role {
				case 0:
					m.Predict([]float64{1})
					m.Trained()
					m.LastEvaluation()
				case 1:
					m.Calibrate(data)
					m.Evaluate(data)
				case 2:
					if err := m.train(data, true); err != nil { /* superseded candidates must not publish */
					}
				case 3:
					s, err := m.Snapshot()
					if err == nil {
						if _, err := ParseModelSnapshot(s.Artifact()); err != nil {
							t.Error(err)
						}
					} else if !errors.Is(err, ErrModelSnapshotBusy) {
						t.Error(err)
					}
				}
			}
		}(role)
	}
	wg.Wait()
}

func TestModelLoadingInvalidCoreCannotReplaceExistingWeights(t *testing.T) {
	m := coreFixture()
	s, _ := m.Snapshot()
	path := filepath.Join(t.TempDir(), "model.json")
	bad := savedModel{Cfg: m.cfg, NFeatures: 1, Trained: true, BuyTrees: []*gbNode{{Feat: 1, Left: &gbNode{}, Right: &gbNode{}}}}
	raw, err := json.Marshal(bad)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.LoadModel(path); err == nil {
		t.Fatal("invalid feature split loaded")
	}
	next, _ := m.Snapshot()
	if next.Info().ID != s.Info().ID {
		t.Fatal("failed load changed existing model")
	}
}

func TestAIStrategyModelAndInfoAreOwnedViews(t *testing.T) {
	s := &AIStrategy{mdl: coreFixture()}
	s.mdl.Evaluate(makeSyntheticVal(60))
	view := s.Model()
	view.SetStrategyNames([]string{"caller"})
	view.Calibrate(makeSyntheticVal(60))
	if len(s.mdl.strategyNames()) != 0 || s.mdl.temperature() != 3 {
		t.Fatal("public model view changed active strategy")
	}
	info := s.Info()
	delete(info.LastEval.PerTicker, "T")
	if s.Info().LastEval.PerTicker["T"].Total == 0 {
		t.Fatal("UI metadata mutated model accuracy")
	}
}

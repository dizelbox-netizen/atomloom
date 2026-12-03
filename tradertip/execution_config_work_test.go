package main

import (
	"testing"
	"tradertip/internal/aistrat"
	"tradertip/internal/execution"
)

func TestAIWorkLimitsExcludedFromPredictiveConfiguration(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	e := NewEngine(EngineConfig{}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	a := aistrat.NewAIStrategy(cfg, nil)
	e.SetAI(a)
	before := mustConfiguration(t, e)
	params, err := a.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	cfg.CatchUpWork.MaxRows = 1
	cfg.CatchUpWork.TimeoutSeconds = 1
	cfg.Finalization = aistrat.FinalizationPolicy{Mode: "off", QuietSeconds: 60, SuccessfulPolls: 3}
	b := aistrat.NewAIStrategy(cfg, nil)
	e.SetAI(b)
	after := mustConfiguration(t, e)
	next, err := b.SnapshotParameters()
	if err != nil || before.Info().ID != after.Info().ID || params.Info().ID != next.Info().ID {
		t.Fatal("workload policy contaminated predictor identity", err)
	}
}

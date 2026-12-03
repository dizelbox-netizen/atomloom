package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"tradertip/internal/behavior"
	"tradertip/internal/executionprofile"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

func TestBehaviorParametersCandidateBindsConfiguredPassports(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.cfg.Behavior = map[string]*behavior.StockBehavior{"SBER": {Ticker: "SBER", Days: 120, First: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), Last: time.Date(2024, 12, 30, 0, 0, 0, 0, time.UTC)}}
	captured := mustCandidate(t, e)
	part := candidatePart(t, captured, "behavior")
	if part.State != "CAPTURED" || part.ID == "" {
		t.Fatal("configured behavior has no immutable parameter adapter", part)
	}
}

func TestBehaviorParametersMatchActualEntryEvidenceWithoutCapturingMarket(t *testing.T) {
	at := behNow()
	e, evidence := behaviorReadyEngine(t, at)
	configuration, err := e.captureConfiguration()
	if err != nil {
		t.Fatal(err)
	}
	view, err := executionprofile.CaptureBehaviorParameters(configuration.Artifact())
	if err != nil {
		t.Fatal(err)
	}
	if view.PassportID("SBER") != evidence.PassportID {
		t.Fatal("parameter identity differs from actual entry passport", view.PassportID("SBER"), evidence.PassportID)
	}
	prior, err := view.PriorAt("SBER", behavior.DayCtx{GapPct: evidence.GapPct, Streak: evidence.Streak, DDPct: evidence.DDPct}, at)
	if err != nil || prior.MinScoreAdd != evidence.MinScoreAdd || prior.VetoLong != evidence.VetoLong || prior.VetoShort != evidence.VetoShort || prior.Why != evidence.Why {
		t.Fatal("actual prior mismatch", prior, err)
	}
	source, definition, observation, err := e.captureExecutionObservation(strategy.NewSet(strategy.SetConfig{}), definitionPipeline(), at)
	if err != nil || candidatePart(t, source, "behavior").State != "CAPTURED" {
		t.Fatal(err)
	}
	if folder := os.Getenv("TRADERTIP_BEHAVIOR_PARAMETERS_EXPORT"); folder != "" {
		if err := os.MkdirAll(folder, 0700); err != nil {
			t.Fatal(err)
		}
		for name, raw := range map[string][]byte{"engine-configuration.json": configuration.Artifact(), "engine-parameters.json": view.Artifact(), "engine-source.json": source.Artifact(), "engine-definition.json": definition.Artifact(), "engine-observation.json": observation.Artifact()} {
			if err := os.WriteFile(filepath.Join(folder, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	oldID := source.Info().ID
	e.behaviorUpdate(map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 2, 99)}, at.Add(time.Second), 5)
	later, second, obs, err := e.captureExecutionObservation(strategy.NewSet(strategy.SetConfig{}), definitionPipeline(), at.Add(time.Second))
	if err != nil || later.Info().ID == oldID || second.Info().ID != definition.Info().ID || obs.Info().ID == observation.Info().ID {
		t.Fatal("context witness or immutable parameter identity mismatch", err)
	}
	if len(obs.Info().Holds) != 2 || obs.Info().CompleteDecision || definition.Info().ExecutionAuthorized {
		t.Fatal("context or authority inferred from parameter capture")
	}
}
func TestBehaviorParametersMalformedPassportRemainsRequired(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": nil})
	part := candidatePart(t, mustCandidate(t, e), "behavior")
	if part.State != "UNAVAILABLE" || part.Issue != "snapshot_invalid" || part.ID != "" {
		t.Fatal("invalid configured passport omitted", part)
	}
}

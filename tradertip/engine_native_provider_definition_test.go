package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"tradertip/internal/executionprofile"
	"tradertip/internal/strategy"
)

func nativeProviderEngineFixture(t *testing.T) (*Engine, *strategy.Set, *fakeBroker) {
	t.Helper()
	e, ai, broker := engineAIParametersFixture(t)
	buffer := newForecastBuffer()
	ai2 := &AI2{maxUnc: .1}
	e.SetForecastBuffer(buffer)
	e.SetAI2Store(ai2)
	s := strategy.NewSet(strategy.SetConfig{})
	s.SetNativeAISignal(aiStrategySignal(ai))
	s.SetNativeAIProgSignal(aiProgSignal(ai, buffer), true)
	s.SetNativeAI2Signals(ai2Signals(ai2))
	return e, s, broker
}

func TestNativeProviderDefinitionActualEngineCapturesConfiguredAIWithoutAuthority(t *testing.T) {
	e, s, broker := nativeProviderEngineFixture(t)
	at := time.Now().UTC()
	source, definition, observation, err := e.captureExecutionObservation(s, definitionPipeline(), at)
	if err != nil || source == nil || definition == nil || observation == nil {
		t.Fatal("native production adapters cannot compose a definition", err)
	}
	for _, name := range []string{"ai", "ai2", "forecastBuffer"} {
		if part := candidatePart(t, source, name); part.State != "CAPTURED" || part.ID == "" {
			t.Fatal("native dependency was omitted", name, part)
		}
	}
	parsed, observed, err := executionprofile.ParseObservation(observation.Artifact())
	if err != nil || parsed.Info().ID != definition.Info().ID || observed.Info().ID != observation.Info().ID || len(observed.Info().Holds) == 0 {
		t.Fatal("independent reader lost definition or pre-existing holds", err)
	}
	if parsed.Info().FullProfileReady || parsed.Info().ExecutionAuthorized || observed.Info().CompleteDecision || observed.Info().ExecutionAuthorized || observed.Info().LiveAuthorized || broker.buys+broker.sells+broker.cancels != 0 {
		t.Fatal("native declaration became authority or changed broker state")
	}
	if !reflect.DeepEqual(parsed.Info().ProviderComponents, []string{"ai", "ai2", "forecastBuffer"}) || !slices.Contains(parsed.Info().MissingBindings, "consumed_provider_observations") {
		t.Fatal("declaration concealed unverified provider outputs")
	}
	info := parsed.Info()
	info.ProviderComponents[0] = "edited"
	if parsed.Info().ProviderComponents[0] != "ai" {
		t.Fatal("metadata leaked mutable provider dependencies")
	}
	if path := os.Getenv("TRADERTIP_NATIVE_DEFINITION_EXPORT"); path != "" {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		parameters, _ := s.SnapshotDefinition()
		pipeline, _ := json.Marshal(definitionPipeline())
		for name, raw := range map[string][]byte{"source.json": source.Artifact(), "definition.json": definition.Artifact(), "observation.json": observation.Artifact(), "strategy.json": parameters.Artifact(), "pipeline.json": pipeline} {
			if err := os.WriteFile(filepath.Join(path, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestNativeProviderDefinitionActualEngineRequiresEveryDeclaredDependency(t *testing.T) {
	for _, detach := range []func(*Engine){
		func(e *Engine) { e.SetAI(nil) },
		func(e *Engine) { e.SetAI2Store(nil) },
		func(e *Engine) { e.SetForecastBuffer(nil) },
	} {
		e, s, _ := nativeProviderEngineFixture(t)
		detach(e)
		source, definition, observation, err := e.captureExecutionObservation(s, definitionPipeline(), time.Now())
		if err == nil || source == nil || definition != nil || observation != nil {
			t.Fatal("provider accepted without its captured dependency")
		}
	}
	e, s, _ := nativeProviderEngineFixture(t)
	s.SetAISignal(func(string) strategy.Result { panic("capture must never call an arbitrary callback") })
	if _, d, o, err := e.captureExecutionObservation(s, definitionPipeline(), time.Now()); err == nil || d != nil || o != nil {
		t.Fatal("ordinary replacement inherited the old native binding")
	}
}

func TestNativeProviderDefinitionActualEngineDistinguishesForecastAdapters(t *testing.T) {
	e, s, _ := nativeProviderEngineFixture(t)
	_, buffered, _ := captureDefinitionForTest(t, e, s, definitionPipeline(), time.Now())
	s.SetNativeAIProgSignal(aiProgSignal(e.ai, nil), false)
	_, direct, _ := captureDefinitionForTest(t, e, s, definitionPipeline(), time.Now())
	if buffered.Info().ID == direct.Info().ID {
		t.Fatal("direct forecast and buffer forecast share a definition")
	}
}

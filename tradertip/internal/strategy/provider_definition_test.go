package strategy

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"testing"
)

func TestNativeProviderDefinitionCapturesDependenciesWithoutCallingSources(t *testing.T) {
	s := NewSet(SetConfig{})
	old := mustStrategyDefinition(t, s)
	reads, pairs := 0, 0
	ai := func(string) Result { reads++; return Result{Name: AIStrategyName, Signal: Buy, Score: .6, Fired: true} }
	forecast := func(string) Result { reads++; return Result{Name: AIProgName, Signal: Hold} }
	pair := func(string) (Result, Result) {
		pairs++
		return Result{Name: AI2StrategyName, Signal: Hold}, Result{Name: AI2ProgName, Signal: Hold}
	}
	s.SetNativeAISignal(ai)
	s.SetNativeAIProgSignal(forecast, true)
	s.SetNativeAI2Signals(pair)
	d := mustStrategyDefinition(t, s)
	parsed, err := ParseDefinition(d.Artifact())
	if err != nil || !bytes.Equal(parsed.Artifact(), d.Artifact()) || !d.Info().ExternalBindingsRequired || d.Info().ID == old.Info().ID || reads != 0 || pairs != 0 {
		t.Fatal("native declarations invoked a source, disappeared or did not parse", err)
	}
	required, err := parsed.RequiredProviderComponents()
	if err != nil || !reflect.DeepEqual(required, []string{"ai", "ai2", "forecastBuffer"}) {
		t.Fatal("native component graph incomplete", required, err)
	}
	required[0] = "edited"
	again, _ := parsed.RequiredProviderComponents()
	if again[0] != "ai" {
		t.Fatal("dependency collection leaked mutable storage")
	}
	legacy := NewSet(SetConfig{})
	legacy.SetAISignal(ai)
	legacy.SetAIProgSignal(forecast)
	legacy.SetAI2Signals(pair)
	actual, expected := s.EvaluateAllForTicker(nil, "SBER"), legacy.EvaluateAllForTicker(nil, "SBER")
	if !reflect.DeepEqual(actual, expected) || reads != 4 || pairs != 2 {
		t.Fatal("declarations changed evaluation or paired read count", reads, pairs)
	}
	s.SetNativeAISignal(nil)
	s.SetNativeAIProgSignal(nil, false)
	s.SetNativeAI2Signals(nil)
	if !bytes.Equal(mustStrategyDefinition(t, s).Artifact(), old.Artifact()) {
		t.Fatal("provider-free v1 bytes changed")
	}
}

func TestNativeProviderDefinitionRejectsReplacementAndPreservesSelection(t *testing.T) {
	for _, replace := range []func(*Set){
		func(s *Set) { s.SetAISignal(func(string) Result { panic("must not call") }) },
		func(s *Set) { s.SetAIProgSignal(func(string) Result { panic("must not call") }) },
		func(s *Set) { s.SetAI2Signal(func(string) Result { panic("must not call") }) },
		func(s *Set) { s.SetAI2ProgSignal(func(string) Result { panic("must not call") }) },
		func(s *Set) { s.SetAI2Signals(func(string) (Result, Result) { panic("must not call") }) },
	} {
		s := NewSet(SetConfig{})
		s.SetNativeAISignal(func(string) Result { panic("must not call") })
		s.SetNativeAIProgSignal(func(string) Result { panic("must not call") }, true)
		s.SetNativeAI2Signals(func(string) (Result, Result) { panic("must not call") })
		before := mustStrategyDefinition(t, s)
		replace(s)
		after := mustStrategyDefinition(t, s)
		if after.Info().ID == before.Info().ID {
			t.Fatal("source replacement retained native identity")
		}
		if required, err := after.RequiredProviderComponents(); err == nil || required != nil {
			t.Fatal("ordinary callback inherited native declaration")
		}
	}
	s := NewSet(SetConfig{Enabled: map[string]bool{"композит": true}})
	s.SetNativeAISignal(func(string) Result { panic("disabled source must not run") })
	s.SetAIProgSignal(func(string) Result { panic("disabled source must not run") })
	d := mustStrategyDefinition(t, s)
	if components, err := d.RequiredProviderComponents(); err != nil || len(components) != 0 || d.Info().ExternalBindingsRequired {
		t.Fatal("deselected source required a model", components, err)
	}
}

func TestNativeProviderDefinitionRejectsUnknownAndContradictoryDeclarations(t *testing.T) {
	s := NewSet(SetConfig{})
	s.SetNativeAISignal(func(string) Result { panic("must not call") })
	s.SetNativeAI2Signals(func(string) (Result, Result) { panic("must not call") })
	base := mustStrategyDefinition(t, s)
	for _, change := range []func(*strategyDefinitionDocument){
		func(d *strategyDefinitionDocument) { d.Schema = DefinitionSchema },
		func(d *strategyDefinitionDocument) { d.ProviderAdapters = nil },
		func(d *strategyDefinitionDocument) { d.ProviderAdapters[AIStrategyName] = "unknown" },
		func(d *strategyDefinitionDocument) { d.ProviderAdapters[AIProgName] = aiRecommendationAdapter },
		func(d *strategyDefinitionDocument) { delete(d.ProviderAdapters, AI2ProgName) },
		func(d *strategyDefinitionDocument) { d.ExternalSources[AI2StrategyName] = false },
	} {
		var doc strategyDefinitionDocument
		if json.Unmarshal(base.Artifact(), &doc) != nil {
			t.Fatal("fixture decode")
		}
		change(&doc)
		raw, _ := json.Marshal(doc)
		if parsed, err := ParseDefinition(raw); err == nil || parsed != nil {
			t.Fatal("contradictory native declaration accepted")
		}
	}
}

func TestNativeProviderDefinitionConcurrentReplacementIsAtomic(t *testing.T) {
	s := NewSet(SetConfig{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			s.SetNativeAI2Signals(func(string) (Result, Result) { panic("capture called source") })
			s.SetNativeAI2Signals(nil)
		}
	}()
	for i := 0; i < 200; i++ {
		d, err := s.SnapshotDefinition()
		if errors.Is(err, ErrDefinitionBusy) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.RequiredProviderComponents(); err != nil {
			t.Fatal("capture mixed two provider registrations", err)
		}
		if _, err := ParseDefinition(d.Artifact()); err != nil {
			t.Fatal(err)
		}
	}
	wg.Wait()
}

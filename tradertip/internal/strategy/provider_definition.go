package strategy

import (
	"fmt"
	"sort"
)

const NativeDefinitionSchema = "strategy-parameters-v2-native-providers"

const (
	aiRecommendationAdapter = "native-ai-recommendation-v1"
	aiForecastAdapter       = "native-ai-forecast-v1"
	aiBufferedAdapter       = "native-ai-buffered-forecast-v1"
	ai2PairAdapter          = "native-ai2-paired-record-v1"
)

// Native declarations identify adapters in the separately verified application
// code. They are not signatures, proof of callback outputs, model provenance or
// release grants. Existing setters deliberately erase them on replacement.
func (s *Set) declareProviderLocked(name, adapter string, present bool) {
	if !present {
		delete(s.providerAdapters, name)
		return
	}
	if s.providerAdapters == nil {
		s.providerAdapters = map[string]string{}
	}
	s.providerAdapters[name] = adapter
}

// These setters preserve the ordinary evaluation contract. Registration and
// declaration change under one lock; captures never invoke the callbacks.
func (s *Set) SetNativeAISignal(call func(string) Result) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ai = call
	s.declareProviderLocked(AIStrategyName, aiRecommendationAdapter, call != nil)
}

func (s *Set) SetNativeAIProgSignal(call func(string) Result, buffered bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.aiProg = call
	adapter := aiForecastAdapter
	if buffered {
		adapter = aiBufferedAdapter
	}
	s.declareProviderLocked(AIProgName, adapter, call != nil)
}

func (s *Set) SetNativeAI2Signals(call func(string) (Result, Result)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ai2Pair, s.ai2, s.ai2Prog = call, nil, nil
	s.declareProviderLocked(AI2StrategyName, ai2PairAdapter, call != nil)
	s.declareProviderLocked(AI2ProgName, ai2PairAdapter, call != nil)
}

func providerComponents(name, adapter string) ([]string, error) {
	switch {
	case name == AIStrategyName && adapter == aiRecommendationAdapter,
		name == AIProgName && adapter == aiForecastAdapter:
		return []string{"ai"}, nil
	case name == AIProgName && adapter == aiBufferedAdapter:
		return []string{"ai", "forecastBuffer"}, nil
	case (name == AI2StrategyName || name == AI2ProgName) && adapter == ai2PairAdapter:
		return []string{"ai2"}, nil
	default:
		return nil, fmt.Errorf("external provider adapter is undeclared or unsupported: %s", name)
	}
}

func checkProviderDeclarations(doc strategyDefinitionDocument) error {
	if doc.Schema == DefinitionSchema {
		if len(doc.ProviderAdapters) != 0 {
			return fmt.Errorf("native provider declarations require their own schema")
		}
		return nil
	}
	if doc.Schema != NativeDefinitionSchema || len(doc.ProviderAdapters) == 0 || len(doc.ProviderAdapters) > 4 {
		return fmt.Errorf("invalid native provider definition schema")
	}
	for name, adapter := range doc.ProviderAdapters {
		if !doc.ExternalSources[name] {
			return fmt.Errorf("provider declaration has no registered source")
		}
		if _, err := providerComponents(name, adapter); err != nil {
			return err
		}
	}
	// The paired adapter's single-read semantics cannot survive a single-source
	// override, even when that source is currently deselected.
	if doc.ProviderAdapters[AI2StrategyName] != doc.ProviderAdapters[AI2ProgName] {
		return fmt.Errorf("incomplete paired provider declaration")
	}
	return nil
}

// RequiredProviderComponents resolves declarations only for selected sources.
// Each returned component must be captured and bound by executionprofile.
// An ordinary callback remains unsupported, including in a partially declared
// set. The result owns its storage and has no readiness or authority flags.
func (s *DefinitionSnapshot) RequiredProviderComponents() ([]string, error) {
	if s == nil {
		return nil, fmt.Errorf("strategy definition absent")
	}
	components := map[string]bool{}
	for _, name := range []string{AIStrategyName, AIProgName, AI2StrategyName, AI2ProgName} {
		if !s.document.ExternalSources[name] || len(s.document.Enabled) != 0 && !s.document.Enabled[name] {
			continue
		}
		required, err := providerComponents(name, s.document.ProviderAdapters[name])
		if err != nil {
			return nil, err
		}
		for _, component := range required {
			components[component] = true
		}
	}
	result := make([]string, 0, len(components))
	for name := range components {
		result = append(result, name)
	}
	sort.Strings(result)
	return result, nil
}

func (s *DefinitionSnapshot) DeclaresAIRecommendation() bool {
	return s != nil && s.document.ExternalSources[AIStrategyName] &&
		(len(s.document.Enabled) == 0 || s.document.Enabled[AIStrategyName]) &&
		s.document.ProviderAdapters[AIStrategyName] == aiRecommendationAdapter
}

func (s *DefinitionSnapshot) DeclaresAIForecast() bool {
	return s != nil && s.document.ExternalSources[AIProgName] &&
		(len(s.document.Enabled) == 0 || s.document.Enabled[AIProgName]) &&
		(s.document.ProviderAdapters[AIProgName] == aiForecastAdapter || s.document.ProviderAdapters[AIProgName] == aiBufferedAdapter)
}

func (s *DefinitionSnapshot) DeclaresAI2(name string) bool {
	return s != nil && (name == AI2StrategyName || name == AI2ProgName) && s.document.ExternalSources[name] &&
		(len(s.document.Enabled) == 0 || s.document.Enabled[name]) && s.document.ProviderAdapters[name] == ai2PairAdapter
}

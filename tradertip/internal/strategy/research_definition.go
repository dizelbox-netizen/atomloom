package strategy

import (
	"encoding/json"
	"fmt"
)

// ResearchDefinition describes the built-in OHLCV EvaluateAll path. It is a
// parameter identity, not a source-code attestation or a snapshot of external
// AI providers. The caller must not mutate strategy parameters concurrently.
func (s *Set) ResearchDefinition() ([]byte, error) {
	if s == nil {
		return nil, fmt.Errorf("strategy set unavailable")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.researchDefinitionLocked()
}

func (s *Set) researchDefinitionLocked() ([]byte, error) {
	type component struct {
		Name       string
		Adapter    string
		Parameters json.RawMessage
	}
	doc := struct {
		Schema     string
		Evaluation string
		Components []component
	}{Schema: "strategy-set-ohlcv-definition-v1", Evaluation: "EvaluateAll;breakout-window-msk-first-30min-v1", Components: []component{}}
	for _, item := range s.list {
		var parameters interface{}
		switch value := item.(type) {
		case openingRangeNamed:
			raw, err := value.rule.ResearchDefinition()
			if err != nil {
				return nil, err
			}
			parameters = json.RawMessage(raw)
		case compositeNamed:
			if value.c == nil {
				return nil, fmt.Errorf("composite definition unavailable")
			}
			parameters = *value.c
		case *breakout:
			if value == nil {
				return nil, fmt.Errorf("breakout definition unavailable")
			}
			// Disabled is set for every observed bar by the bound window
			// policy. It is not a static parameter of the research strategy.
			parameters = struct {
				Period  int
				RVOLThr float64
			}{value.Period, value.RVOLThr}
		case bounce, falseBreak, channel, patterns, volume, fibonacci, pivot, trendBounce, momentum:
			parameters = value
		default:
			return nil, fmt.Errorf("unsupported research strategy adapter")
		}
		raw, err := json.Marshal(parameters)
		if err != nil {
			return nil, fmt.Errorf("invalid research strategy parameters")
		}
		doc.Components = append(doc.Components, component{Name: item.Name(), Adapter: fmt.Sprintf("%T", item), Parameters: raw})
	}
	return json.Marshal(doc)
}

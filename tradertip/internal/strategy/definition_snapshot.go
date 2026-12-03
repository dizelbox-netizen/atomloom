package strategy

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"tradertip/internal/strictjson"
)

const DefinitionSchema = "strategy-parameters-v1"

var ErrDefinitionBusy = errors.New("strategy parameter snapshot busy")

type candleDefinitionComponent struct {
	Name, Adapter string
	Parameters    json.RawMessage
}
type candleDefinitionDocument struct {
	Schema, Evaluation string
	Components         []candleDefinitionComponent
}
type strategyDefinitionDocument struct {
	Schema           string                   `json:"schema"`
	Scope            string                   `json:"scope"`
	Candles          candleDefinitionDocument `json:"candles"`
	Enabled          map[string]bool          `json:"enabled"`
	ExternalSources  map[string]bool          `json:"externalSources"`
	ProviderAdapters map[string]string        `json:"providerAdapters,omitempty"`
}

type DefinitionSnapshot struct {
	id, raw  string
	document strategyDefinitionDocument
}
type DefinitionInfo struct {
	ID                       string   `json:"id"`
	Scope                    string   `json:"scope"`
	Names                    []string `json:"names"`
	ExternalBindingsRequired bool     `json:"externalBindingsRequired"`
}

var strategyParameterFields = map[reflect.Type]string{
	reflect.TypeOf(Set{}):       "mu providerAdapters list enabled composite breakout ai aiProg ai2 ai2Prog ai2Pair",
	reflect.TypeOf(Composite{}): "Fast Slow RSI MACDFast MACDSlow MACDSignal Momentum RangePeriod BollPeriod BollMult BuyThr SellThr MinAgree AgreeThr Veto OscVeto OscVetoThr",
	reflect.TypeOf(breakout{}):  "Period RVOLThr Disabled",
	reflect.TypeOf(bounce{}):    "Period ATRMult", reflect.TypeOf(falseBreak{}): "Period ATRMult",
	reflect.TypeOf(channel{}): "Period RangePct", reflect.TypeOf(patterns{}): "",
	reflect.TypeOf(volume{}): "RVOLThr Window", reflect.TypeOf(fibonacci{}): "Window",
	reflect.TypeOf(pivot{}): "AVOLThr", reflect.TypeOf(trendBounce{}): "Fast Slow ATRMult",
	reflect.TypeOf(momentum{}):       "Slow Fast MomWindow MomMin RVOL MaxStretch PullBars",
	reflect.TypeOf(compositeNamed{}): "c",
}

func checkStrategyDefinitionFields() error {
	for typ, names := range strategyParameterFields {
		fields := strings.Fields(names)
		if len(fields) != typ.NumField() {
			return fmt.Errorf("strategy definition field contract incomplete: %s", typ.Name())
		}
		seen := map[string]bool{}
		for _, name := range fields {
			seen[name] = true
		}
		for i := 0; i < typ.NumField(); i++ {
			if !seen[typ.Field(i).Name] {
				return fmt.Errorf("unclassified strategy field")
			}
		}
	}
	return nil
}

// SnapshotDefinition never evaluates a strategy or calls an external provider.
// As with ResearchDefinition, callers must serialize direct parameter writes.
// Set's own synchronized runtime window/provider changes are safe concurrently.
func (s *Set) SnapshotDefinition() (*DefinitionSnapshot, error) {
	if s == nil {
		return nil, fmt.Errorf("strategy set absent")
	}
	if err := checkStrategyDefinitionFields(); err != nil {
		return nil, err
	}
	if !s.mu.TryRLock() {
		return nil, ErrDefinitionBusy
	}
	raw, err := s.researchDefinitionLocked()
	if err != nil {
		s.mu.RUnlock()
		return nil, err
	}
	doc := strategyDefinitionDocument{Schema: DefinitionSchema, Scope: "strategy_parameters", ExternalSources: map[string]bool{
		AIStrategyName: s.ai != nil, AIProgName: s.aiProg != nil, AI2StrategyName: s.ai2 != nil || s.ai2Pair != nil, AI2ProgName: s.ai2Prog != nil || s.ai2Pair != nil}}
	if len(s.enabled) > 0 {
		doc.Enabled = map[string]bool{}
		for name, value := range s.enabled {
			doc.Enabled[name] = value
		}
	}
	if len(s.providerAdapters) > 0 {
		doc.Schema = NativeDefinitionSchema
		doc.ProviderAdapters = map[string]string{}
		for name, adapter := range s.providerAdapters {
			doc.ProviderAdapters[name] = adapter
		}
	}
	s.mu.RUnlock()
	if json.Unmarshal(raw, &doc.Candles) != nil {
		return nil, fmt.Errorf("strategy parameters unavailable")
	}
	return encodeStrategyDefinition(doc)
}

func encodeStrategyDefinition(doc strategyDefinitionDocument) (*DefinitionSnapshot, error) {
	if err := checkStrategyDefinitionFields(); err != nil {
		return nil, err
	}
	if (doc.Schema != DefinitionSchema && doc.Schema != NativeDefinitionSchema) || doc.Scope != "strategy_parameters" || doc.Candles.Schema != "strategy-set-ohlcv-definition-v1" || doc.Candles.Evaluation != "EvaluateAll;breakout-window-msk-first-30min-v1" || len(doc.ExternalSources) != 4 {
		return nil, fmt.Errorf("unsupported strategy definition")
	}
	if err := checkProviderDeclarations(doc); err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, name := range AvailableNames() {
		known[name] = true
	}
	for name := range doc.Enabled {
		if !known[name] {
			return nil, fmt.Errorf("unknown enabled strategy")
		}
	}
	for _, name := range []string{AIStrategyName, AIProgName, AI2StrategyName, AI2ProgName} {
		if _, ok := doc.ExternalSources[name]; !ok {
			return nil, fmt.Errorf("missing provider declaration")
		}
	}
	base := NewSet(SetConfig{Enabled: doc.Enabled})
	if _, err := OpeningRangeSelection(base.Names()); err != nil {
		return nil, err
	}
	if len(doc.Candles.Components) != len(base.list) {
		return nil, fmt.Errorf("strategy selection mismatch")
	}
	for i, part := range doc.Candles.Components {
		item := base.list[i]
		if part.Name != item.Name() || part.Adapter != fmt.Sprintf("%T", item) {
			return nil, fmt.Errorf("strategy adapter or order mismatch")
		}
		var parameters any
		switch value := item.(type) {
		case openingRangeNamed:
			expected, err := value.rule.ResearchDefinition()
			if err != nil || !bytes.Equal(expected, part.Parameters) {
				return nil, fmt.Errorf("opening range definition does not match the registered rules")
			}
			continue
		case compositeNamed:
			parameters = &Composite{}
		case *breakout:
			parameters = &struct {
				Period  int
				RVOLThr float64
			}{}
		default:
			parameters = reflect.New(reflect.TypeOf(value)).Interface()
		}
		d := json.NewDecoder(bytes.NewReader(part.Parameters))
		d.DisallowUnknownFields()
		if strictjson.Check(part.Parameters) != nil || d.Decode(parameters) != nil {
			return nil, fmt.Errorf("invalid strategy parameters")
		}
		canonical, err := json.Marshal(parameters)
		if err != nil || !bytes.Equal(canonical, part.Parameters) {
			return nil, fmt.Errorf("incomplete or noncanonical strategy parameters")
		}
	}
	raw, err := json.Marshal(doc)
	if err != nil || len(raw) > 1<<20 {
		return nil, fmt.Errorf("strategy definition over budget")
	}
	var owned strategyDefinitionDocument
	if json.Unmarshal(raw, &owned) != nil {
		return nil, fmt.Errorf("cannot own strategy definition")
	}
	h := sha256.Sum256(raw)
	return &DefinitionSnapshot{id: hex.EncodeToString(h[:]), raw: string(raw), document: owned}, nil
}

func ParseDefinition(raw []byte) (*DefinitionSnapshot, error) {
	if len(raw) == 0 || len(raw) > 1<<20 || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("invalid strategy artifact")
	}
	var doc strategyDefinitionDocument
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&doc) != nil {
		return nil, fmt.Errorf("invalid strategy definition schema")
	}
	// Null cannot silently disable an external dependency or selection entry.
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return nil, fmt.Errorf("strategy definition object required")
	}
	for _, name := range []string{"externalSources", "enabled"} {
		if name == "enabled" && bytes.Equal(fields[name], []byte("null")) {
			continue
		}
		var declarations map[string]*bool
		if json.Unmarshal(fields[name], &declarations) != nil || declarations == nil {
			return nil, fmt.Errorf("explicit strategy declarations required")
		}
		for _, v := range declarations {
			if v == nil {
				return nil, fmt.Errorf("unknown strategy declaration")
			}
		}
	}
	s, err := encodeStrategyDefinition(doc)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(s.Artifact(), raw) {
		return nil, fmt.Errorf("noncanonical strategy definition")
	}
	return s, nil
}

func (s *DefinitionSnapshot) Artifact() []byte {
	if s == nil {
		return nil
	}
	return []byte(s.raw)
}
func (s *DefinitionSnapshot) Info() DefinitionInfo {
	info := DefinitionInfo{Scope: "strategy_parameters", Names: []string{}}
	if s == nil {
		return info
	}
	info.ID = s.id
	for _, part := range s.document.Candles.Components {
		info.Names = append(info.Names, part.Name)
	}
	for _, name := range []string{AIStrategyName, AIProgName, AI2StrategyName, AI2ProgName} {
		if s.document.ExternalSources[name] && (len(s.document.Enabled) == 0 || s.document.Enabled[name]) {
			info.ExternalBindingsRequired = true
		}
	}
	return info
}

package adaptation

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"tradertip/internal/strictjson"
)

type ruleArtifact struct {
	Schema string `json:"schema"`
	Scope  string `json:"scope"`
	Config Config `json:"config"`
}
type RuleDefinition struct{ raw, id string }

func encodeRule(config Config, version ...int) (*RuleDefinition, error) {
	typ := reflect.TypeOf(config)
	fields := map[string]bool{"Streak": true, "Scale": true, "BlockWR": true, "MinTrades": true}
	if typ.NumField() != len(fields) {
		return nil, fmt.Errorf("adaptive parameter contract incomplete")
	}
	for i := 0; i < typ.NumField(); i++ {
		if !fields[typ.Field(i).Name] {
			return nil, fmt.Errorf("unclassified adaptive parameter")
		}
	}
	if !finite(config.Scale) || !finite(config.BlockWR) || config.Scale <= 0 || config.Scale > 1 || config.BlockWR > 1 || config.MinTrades <= 0 {
		return nil, fmt.Errorf("invalid adaptive parameters")
	}
	schema := "adaptive-rule-v1"
	if len(version) > 1 || len(version) == 1 && version[0] != 1 && version[0] != FeedbackPolicyVersion {
		return nil, fmt.Errorf("unknown feedback rule policy")
	}
	if len(version) == 1 && version[0] == FeedbackPolicyVersion {
		schema = "adaptive-rule-v2-chronological"
	}
	raw, err := json.Marshal(ruleArtifact{Schema: schema, Scope: "adaptive_parameters", Config: config})
	if err != nil {
		return nil, err
	}
	return &RuleDefinition{raw: string(raw), id: hash(raw)}, nil
}
func (s *Snapshot) RuleDefinition() (*RuleDefinition, error) {
	if s == nil {
		return nil, fmt.Errorf("adaptive snapshot absent")
	}
	return encodeRule(s.state.Config, s.state.Version)
}
func ParseRuleDefinition(raw []byte) (*RuleDefinition, error) {
	if len(raw) == 0 || len(raw) > 64<<10 || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("invalid adaptive rule")
	}
	var a ruleArtifact
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&a) != nil || a.Schema != "adaptive-rule-v1" && a.Schema != "adaptive-rule-v2-chronological" || a.Scope != "adaptive_parameters" {
		return nil, fmt.Errorf("unknown adaptive rule schema")
	}
	version := 1
	if a.Schema == "adaptive-rule-v2-chronological" {
		version = FeedbackPolicyVersion
	}
	r, err := encodeRule(a.Config, version)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(r.Artifact(), raw) {
		return nil, fmt.Errorf("noncanonical or incomplete adaptive rule")
	}
	return r, nil
}
func (r *RuleDefinition) Artifact() []byte {
	if r == nil {
		return nil
	}
	return []byte(r.raw)
}
func (r *RuleDefinition) ID() string {
	if r == nil {
		return ""
	}
	return r.id
}

// AvailableAt checks the complete temporal state, including manual reset times.
// It says nothing about authenticity or statistical merit of admitted outcomes.
func (s *Snapshot) AvailableAt(at time.Time) bool {
	if s == nil || at.IsZero() || s.state.State.Day.After(at) || s.state.State.LatestOutcomeAt.After(at) {
		return false
	}
	for _, reset := range s.state.State.TickerResets {
		if reset.After(at) {
			return false
		}
	}
	return true
}

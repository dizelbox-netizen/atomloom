// Package executionprofile binds exact captured component bytes for independent
// research. It has no publisher, broker, risk overrides or trading authority.
package executionprofile

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"tradertip/internal/adaptation"
	"tradertip/internal/ai2runtime"
	"tradertip/internal/aistrat"
	"tradertip/internal/behavior"
	"tradertip/internal/forecastbuffer"
	"tradertip/internal/model"
	"tradertip/internal/proactive"
	"tradertip/internal/strictjson"
	"tradertip/internal/tune"
)

const Schema = "execution-candidate-profile-v1"
const Scope = "captured_components"
const MaxBytes = 96 << 20

type Input struct {
	Artifacts       map[string][]byte
	Issues          map[string]string
	BehaviorRuntime *behavior.RuntimeSnapshot // An in-process capture. Wire imports use Artifacts.
}

type Component struct {
	Name  string `json:"name"`
	State string `json:"state"`
	ID    string `json:"id,omitempty"`
	Bytes int    `json:"bytes,omitempty"`
	Issue string `json:"issue,omitempty"`
}

type capturedComponent struct {
	Component
	Artifact string `json:"artifact,omitempty"`
}

type document struct {
	Schema          string              `json:"schema"`
	Scope           string              `json:"scope"`
	Components      []capturedComponent `json:"components"`
	MissingBindings []string            `json:"missingBindings"`
}

type Snapshot struct {
	id, artifact       string
	components         []capturedComponent
	missing            []string
	behaviorParameters *behavior.ParametersSnapshot
	behaviorRuntime    *behavior.RuntimeSnapshot
}

type Info struct {
	Available           bool        `json:"available"`
	ID                  string      `json:"id,omitempty"`
	Schema              string      `json:"schema"`
	Scope               string      `json:"scope"`
	Components          []Component `json:"components"`
	MissingBindings     []string    `json:"missingBindings"`
	FullProfileReady    bool        `json:"fullProfileReady"`
	ExecutionAuthorized bool        `json:"executionAuthorized"`
	LiveAuthorized      bool        `json:"liveAuthorized"`
	Issue               string      `json:"issue,omitempty"`
}

func hash(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

func (s *Snapshot) Artifact() []byte {
	if s == nil {
		return nil
	}
	return []byte(s.artifact)
}
func (s *Snapshot) Info() Info {
	i := Info{Schema: Schema, Scope: Scope, Components: []Component{}, MissingBindings: []string{}}
	if s == nil {
		i.Issue = "profile_unavailable"
		return i
	}
	i.Available = true
	i.ID = s.id
	for _, part := range s.components {
		i.Components = append(i.Components, part.Component)
	}
	i.MissingBindings = append(i.MissingBindings, s.missing...)
	return i
}

var orderedComponents = []string{"configuration", "experienceModel", "tuning", "adaptive", "ai", "ai2", "forecastBuffer", "proactive", "behavior"}

// JSON null is not a declaration that a dependency or safety latch is off.
// Unmarshalling directly into bool would silently turn null into false.
func booleanDeclarations(raw []byte) (map[string]bool, error) {
	var declarations map[string]*bool
	if json.Unmarshal(raw, &declarations) != nil || declarations == nil {
		return nil, fmt.Errorf("explicit boolean declarations required")
	}
	values := make(map[string]bool, len(declarations))
	for name, value := range declarations {
		if value == nil {
			return nil, fmt.Errorf("null boolean declaration is unknown")
		}
		values[name] = *value
	}
	return values, nil
}

func configuration(raw []byte) (map[string]bool, error) {
	if len(raw) == 0 || len(raw) > 8<<20 || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("invalid profile configuration")
	}
	var doc map[string]json.RawMessage
	if json.Unmarshal(raw, &doc) != nil {
		return nil, fmt.Errorf("configuration object required")
	}
	var schema string
	if json.Unmarshal(doc["schema"], &schema) != nil || schema != "execution-configuration-v1" {
		return nil, fmt.Errorf("unsupported configuration schema")
	}
	flags, flagsErr := booleanDeclarations(doc["configuredComponents"])
	latches, latchesErr := booleanDeclarations(doc["safetyLatches"])
	if flagsErr != nil || latchesErr != nil || len(flags) != 6 || len(latches) < 2 || len(latches) > 3 {
		return nil, fmt.Errorf("configuration component/latch contract incomplete")
	}
	for _, name := range []string{"adaptive", "tuning", "ai", "ai2", "forecastBuffer", "experienceModel"} {
		if _, ok := flags[name]; !ok {
			return nil, fmt.Errorf("unknown or missing component")
		}
	}
	_, a := latches["experienceRequired"]
	_, b := latches["tuningRequired"]
	for name := range latches {
		if name != "experienceRequired" && name != "tuningRequired" && name != "adaptiveRequired" {
			return nil, fmt.Errorf("unknown safety latch")
		}
	}
	if !a || !b || latches["experienceRequired"] != flags["experienceModel"] || latches["tuningRequired"] && !flags["tuning"] || latches["adaptiveRequired"] && !flags["adaptive"] {
		return nil, fmt.Errorf("configuration drops a retained safety latch")
	}
	var passports map[string]json.RawMessage
	if json.Unmarshal(doc["behaviorPassports"], &passports) != nil {
		return nil, fmt.Errorf("behavior configuration unavailable")
	}
	proactive, ok := doc["activeProactiveConfig"]
	if !ok || len(proactive) == 0 {
		return nil, fmt.Errorf("proactive configuration unavailable")
	}
	flags["proactive"] = !bytes.Equal(proactive, []byte("null"))
	flags["behavior"] = len(passports) > 0
	return flags, nil
}

// Build derives component states and blockers; callers cannot supply readiness
// flags. Missing optional adapters remain explicit unsupported dependencies.
func Build(in Input) (*Snapshot, error) {
	if in.BehaviorRuntime != nil && (len(in.Artifacts["behavior"]) != 0 || in.BehaviorRuntime.Parameters() == nil) {
		return nil, fmt.Errorf("invalid or conflicting behavior runtime capture")
	}
	for name := range in.Artifacts {
		if name != "configuration" && name != "experienceModel" && name != "tuning" && name != "adaptive" && name != "ai" && name != "behavior" && name != "forecastBuffer" && name != "ai2" && name != "proactive" {
			return nil, fmt.Errorf("unsupported profile artifact adapter")
		}
	}
	for name, issue := range in.Issues {
		if name != "experienceModel" && name != "tuning" && name != "adaptive" && name != "ai" && name != "behavior" && name != "forecastBuffer" && name != "ai2" && name != "proactive" || issue == "" || len(issue) > 64 || strings.IndexFunc(issue, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') }) >= 0 {
			return nil, fmt.Errorf("invalid profile issue")
		}
	}
	flags, err := configuration(in.Artifacts["configuration"])
	if err != nil {
		return nil, err
	}
	doc := document{Schema: Schema, Scope: Scope, Components: []capturedComponent{}}
	var behaviorParameters *behavior.ParametersSnapshot
	var behaviorRuntime *behavior.RuntimeSnapshot
	missing := map[string]bool{}
	for _, key := range []string{"verified_code_identity", "strategy_definition", "data_provenance", "independent_evaluation", "full_profile_publisher"} {
		missing[key] = true
	}
	for _, name := range orderedComponents {
		part := capturedComponent{Component: Component{Name: name, State: "DISABLED"}}
		raw := in.Artifacts[name]
		if name == "behavior" && in.BehaviorRuntime != nil {
			raw = in.BehaviorRuntime.Artifact()
		}
		if name != "configuration" && !flags[name] {
			if len(raw) > 0 || in.Issues[name] != "" {
				return nil, fmt.Errorf("artifact supplied for disabled component")
			}
			doc.Components = append(doc.Components, part)
			continue
		}
		// Old profiles explicitly recorded AI as UNSUPPORTED. Keep those exact
		// artifacts readable; a new actual adapter supplies either bytes or issue.
		aiCapture := (name == "ai" || name == "behavior" || name == "forecastBuffer" || name == "ai2" || name == "proactive") && (len(raw) > 0 || in.Issues[name] != "")
		if name != "configuration" && name != "experienceModel" && name != "tuning" && name != "adaptive" && !aiCapture {
			part.State = "UNSUPPORTED"
			part.Issue = name + "_artifact_adapter_missing"
			missing[part.Issue] = true
			doc.Components = append(doc.Components, part)
			continue
		}
		if len(raw) == 0 {
			part.State = "UNAVAILABLE"
			part.Issue = in.Issues[name]
			if part.Issue == "" {
				part.Issue = "snapshot_missing"
			}
			missing[name+"_snapshot_unavailable"] = true
			doc.Components = append(doc.Components, part)
			continue
		}
		budget := 8 << 20
		if name == "proactive" {
			budget = proactive.RuntimeMaxBytes
		}
		if name == "ai2" {
			budget = ai2runtime.MaxBytes
		}
		if name == "ai" {
			budget = aistrat.ParametersMaxBytes
		}
		if name == "behavior" {
			budget = behavior.RuntimeMaxBytes
		}
		if len(raw) > budget || in.Issues[name] != "" {
			return nil, fmt.Errorf("conflicting or oversized component artifact")
		}
		switch name {
		case "proactive":
			if _, err := boundProactiveRuntime(in.Artifacts["configuration"], raw); err != nil {
				return nil, err
			}
			missing["proactive_input_and_session_attestation_missing"] = true
			missing["proactive_runtime_state_observation_unattested"] = true
			missing["proactive_full_profile_release_binding"] = true
		case "ai2":
			if _, err := ai2runtime.Parse(raw); err != nil {
				return nil, err
			}
			missing["ai2_training_and_forecast_provenance_unverified"] = true
			missing["ai2_runtime_state_observation_unattested"] = true
			missing["ai2_full_profile_release_binding"] = true
		case "forecastBuffer":
			if _, err := forecastbuffer.Parse(raw); err != nil {
				return nil, err
			}
			missing["forecast_buffer_upstream_forecast_binding_missing"] = true
			missing["forecast_buffer_state_observation_unattested"] = true
			missing["forecast_buffer_release_binding"] = true
		case "behavior":
			var err error
			if behaviorRuntime = in.BehaviorRuntime; behaviorRuntime != nil {
				behaviorParameters = behaviorRuntime.Parameters()
				err = checkBehaviorBinding(in.Artifacts["configuration"], behaviorParameters)
			} else {
				behaviorParameters, behaviorRuntime, err = boundBehaviorComponent(in.Artifacts["configuration"], raw)
			}
			if err != nil {
				return nil, err
			}
			if behaviorRuntime == nil {
				missing["behavior_market_context_unbound"] = true
			} else {
				missing["behavior_source_and_session_attestation_missing"] = true
			}
			missing["behavior_passport_input_provenance_unverified"] = true
			missing["behavior_release_binding"] = true
		case "ai":
			view, err := boundAIParameters(in.Artifacts["configuration"], raw)
			if err != nil {
				return nil, err
			}
			missing["ai_model_release_binding"] = true
			if !view.Info().ClassifierTrained {
				missing["ai_classifier_untrained"] = true
			}
			missing["ai_input_provenance_unverified"] = true
		case "experienceModel":
			info, err := model.InspectSnapshot(raw)
			if err != nil {
				return nil, err
			}
			missing["experience_model_release_binding"] = true
			if !info.Usable {
				missing["experience_model_unusable"] = true
			}
		case "tuning":
			view, err := tune.ParseExecutionSnapshot(raw)
			if err != nil {
				return nil, err
			}
			if view.Info().EntryBlocked {
				missing["tuning_entries_blocked"] = true
			}
		case "adaptive":
			view, err := adaptation.Parse(raw)
			if err != nil {
				return nil, err
			}
			missing["adaptive_release_binding"] = true
			if view.Info().EntryBlocked {
				missing["adaptive_entries_blocked"] = true
			}
		}
		part.State = "CAPTURED"
		part.ID = hash(raw)
		part.Bytes = len(raw)
		part.Artifact = string(raw)
		doc.Components = append(doc.Components, part)
	}
	for key := range missing {
		doc.MissingBindings = append(doc.MissingBindings, key)
	}
	sort.Strings(doc.MissingBindings)
	raw, err := json.Marshal(doc)
	if err != nil || len(raw) > MaxBytes {
		return nil, fmt.Errorf("candidate profile over budget")
	}
	return &Snapshot{id: hash(raw), artifact: string(raw), components: doc.Components, missing: doc.MissingBindings,
		behaviorParameters: behaviorParameters, behaviorRuntime: behaviorRuntime}, nil
}

// Parse rebuilds from exact embedded component bytes, refusing forged IDs,
// missing dependencies, authority flags, alternate states or removed blockers.
func Parse(raw []byte) (*Snapshot, error) {
	if len(raw) == 0 || len(raw) > MaxBytes || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("invalid candidate profile")
	}
	var doc document
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&doc) != nil || doc.Schema != Schema || doc.Scope != Scope || len(doc.Components) != len(orderedComponents) {
		return nil, fmt.Errorf("invalid candidate profile schema")
	}
	in := Input{Artifacts: map[string][]byte{}, Issues: map[string]string{}}
	for _, part := range doc.Components {
		if part.Artifact != "" {
			if in.Artifacts[part.Name] != nil {
				return nil, fmt.Errorf("duplicate component")
			}
			in.Artifacts[part.Name] = []byte(part.Artifact)
		}
		if (part.Name == "experienceModel" || part.Name == "tuning" || part.Name == "adaptive" || part.Name == "ai" || part.Name == "behavior" || part.Name == "forecastBuffer" || part.Name == "ai2" || part.Name == "proactive") && part.State == "UNAVAILABLE" {
			in.Issues[part.Name] = part.Issue
		}
	}
	s, err := Build(in)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(s.Artifact(), raw) {
		return nil, fmt.Errorf("candidate profile differs from derived content")
	}
	return s, nil
}

func boundAIParameters(configuration, raw []byte) (*aistrat.ParametersSnapshot, error) {
	view, err := aistrat.ParseParameters(raw)
	if err != nil {
		return nil, err
	}
	var cfg map[string]json.RawMessage
	if json.Unmarshal(configuration, &cfg) != nil || !bytes.Equal(view.ConfigurationArtifact(), cfg["aiResearchConfig"]) {
		return nil, fmt.Errorf("AI parameters differ from declared configuration")
	}
	return view, nil
}

// CaptureBehaviorParameters uses the same frozen configuration bytes. It does
// not reread Engine, passport files, mutable prior maps, or the market.
func CaptureBehaviorParameters(raw []byte) (*behavior.ParametersSnapshot, error) {
	flags, e := configuration(raw)
	if e != nil {
		return nil, e
	}
	if !flags["behavior"] {
		return nil, nil
	}
	var doc map[string]json.RawMessage
	if json.Unmarshal(raw, &doc) != nil {
		return nil, fmt.Errorf("behavior configuration invalid")
	}
	return behavior.CaptureParameters(doc["behaviorPassports"], doc["behaviorPolicy"])
}
func boundBehaviorParameters(configuration, raw []byte) (*behavior.ParametersSnapshot, error) {
	view, e := behavior.ParseParameters(raw)
	if e != nil {
		return nil, e
	}
	if e := checkBehaviorBinding(configuration, view); e != nil {
		return nil, e
	}
	return view, nil
}

func checkBehaviorBinding(configuration []byte, view *behavior.ParametersSnapshot) error {
	var cfg map[string]json.RawMessage
	if json.Unmarshal(configuration, &cfg) != nil {
		return fmt.Errorf("behavior configuration invalid")
	}
	passports, policy := view.ConfigurationArtifacts()
	if !bytes.Equal(passports, cfg["behaviorPassports"]) || !bytes.Equal(policy, cfg["behaviorPolicy"]) {
		return fmt.Errorf("behavior parameters differ from configuration")
	}
	return nil
}

func boundBehaviorComponent(configuration, raw []byte) (*behavior.ParametersSnapshot, *behavior.RuntimeSnapshot, error) {
	var header struct {
		Schema string `json:"schema"`
	}
	if json.Unmarshal(raw, &header) != nil {
		return nil, nil, fmt.Errorf("behavior component invalid")
	}
	if header.Schema == behavior.RuntimeSchema {
		state, e := behavior.ParseRuntime(raw)
		if e != nil {
			return nil, nil, e
		}
		parameters := state.Parameters()
		if e = checkBehaviorBinding(configuration, parameters); e != nil {
			return nil, nil, e
		}
		return parameters, state, nil
	}
	parameters, e := boundBehaviorParameters(configuration, raw)
	return parameters, nil, e
}

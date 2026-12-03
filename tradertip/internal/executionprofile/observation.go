package executionprofile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"

	"tradertip/internal/adaptation"
	"tradertip/internal/ai2runtime"
	"tradertip/internal/aistrat"
	"tradertip/internal/forecastbuffer"
	"tradertip/internal/model"
	"tradertip/internal/proactive"
	"tradertip/internal/strategy"
	"tradertip/internal/strictjson"
	"tradertip/internal/tune"
)

const ObservationSchema = "component-observation-v1"
const ObservationMaxBytes = 160 << 20

type observationDocument struct {
	Schema          string    `json:"schema"`
	Scope           string    `json:"scope"`
	DefinitionID    string    `json:"definitionID"`
	SourceProfileID string    `json:"sourceProfileID"`
	At              time.Time `json:"observedAt"`
	Strategy        string    `json:"strategy"`
	Pipeline        Pipeline  `json:"pipeline"`
	SourceArtifact  string    `json:"sourceArtifact"`
}
type Observation struct {
	raw, id                string
	definitionID, sourceID string
	at                     time.Time
	holds                  []string
}
type ObservationInfo struct {
	Available           bool      `json:"available"`
	ID                  string    `json:"id,omitempty"`
	Schema              string    `json:"schema"`
	Scope               string    `json:"scope"`
	DefinitionID        string    `json:"definitionID,omitempty"`
	SourceProfileID     string    `json:"sourceProfileID,omitempty"`
	ObservedAt          time.Time `json:"observedAt"`
	Holds               []string  `json:"holds"`
	MissingBindings     []string  `json:"missingBindings"`
	CompleteDecision    bool      `json:"completeDecision"`
	ExecutionAuthorized bool      `json:"executionAuthorized"`
	LiveAuthorized      bool      `json:"liveAuthorized"`
}

func CaptureObservation(source *Snapshot, indicators *strategy.DefinitionSnapshot, pipeline Pipeline, at time.Time) (*Definition, *Observation, error) {
	if at.IsZero() {
		return nil, nil, fmt.Errorf("explicit observation time required")
	}
	definition, err := CaptureDefinition(source, indicators, pipeline)
	if err != nil {
		return nil, nil, err
	}
	holds := []string{}
	for _, part := range source.components {
		if part.State != "CAPTURED" {
			continue
		}
		switch part.Name {
		case "proactive":
			state, err := proactive.ParseRuntime([]byte(part.Artifact))
			if err != nil {
				return nil, nil, err
			}
			reasons, err := state.HoldsAt(at)
			if err != nil {
				return nil, nil, err
			}
			holds = append(holds, reasons...)
		case "ai2":
			state, err := ai2runtime.Parse([]byte(part.Artifact))
			if err != nil {
				return nil, nil, err
			}
			reasons, err := state.HoldsAt(at)
			if err != nil {
				return nil, nil, err
			}
			holds = append(holds, reasons...)
		case "forecastBuffer":
			view, err := forecastbuffer.Parse([]byte(part.Artifact))
			if err != nil {
				return nil, nil, err
			}
			reasons, err := view.HoldsAt(at)
			if err != nil {
				return nil, nil, err
			}
			holds = append(holds, reasons...)
		case "behavior":
			view, runtime := source.behaviorParameters, source.behaviorRuntime
			if err := view.CheckAvailableAt(at); err != nil {
				return nil, nil, err
			}
			if runtime == nil {
				holds = append(holds, "behavior_market_context_unbound", "behavior_passport_input_provenance_unverified")
			} else {
				reasons, err := runtime.HoldsAt(at)
				if err != nil {
					return nil, nil, err
				}
				holds = append(holds, reasons...)
			}
		case "ai":
			view, err := aistrat.ParseParameters([]byte(part.Artifact))
			if err != nil {
				return nil, nil, err
			}
			if err := view.CheckDeclaredAvailability(at); err != nil {
				return nil, nil, err
			}
			holds = append(holds, "ai_input_provenance_unverified")
		case "experienceModel":
			info, err := model.InspectSnapshot([]byte(part.Artifact))
			if err != nil {
				return nil, nil, err
			}
			if info.LatestOutcomeAt.After(at) {
				return nil, nil, fmt.Errorf("model outcome not yet available")
			}
			if !info.Usable {
				holds = append(holds, "experience_model_unusable")
			}
		case "adaptive":
			view, err := adaptation.Parse([]byte(part.Artifact))
			if err != nil {
				return nil, nil, err
			}
			if !view.AvailableAt(at) {
				return nil, nil, fmt.Errorf("adaptive history not yet available")
			}
			if view.Info().EntryBlocked {
				holds = append(holds, "adaptive_entries_blocked")
			}
		case "tuning":
			view, err := tune.ParseExecutionSnapshot([]byte(part.Artifact))
			if err != nil {
				return nil, nil, err
			}
			if view.Info().EntryBlocked {
				holds = append(holds, "tuning_entries_blocked")
			}
		}
	}
	doc := observationDocument{Schema: ObservationSchema, Scope: "component_state_only", DefinitionID: definition.id, SourceProfileID: source.id, At: at.UTC().Round(0), Strategy: string(indicators.Artifact()), Pipeline: pipeline, SourceArtifact: source.artifact}
	raw, err := json.Marshal(doc)
	if err != nil || len(raw) > ObservationMaxBytes {
		return nil, nil, fmt.Errorf("component observation over budget")
	}
	return definition, &Observation{raw: string(raw), id: hash(raw), definitionID: doc.DefinitionID, sourceID: doc.SourceProfileID, at: doc.At, holds: holds}, nil
}
func ParseObservation(raw []byte) (*Definition, *Observation, error) {
	if len(raw) == 0 || len(raw) > ObservationMaxBytes || strictjson.Check(raw) != nil {
		return nil, nil, fmt.Errorf("invalid component observation")
	}
	var doc observationDocument
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&doc) != nil || doc.Schema != ObservationSchema || doc.Scope != "component_state_only" {
		return nil, nil, fmt.Errorf("invalid observation schema")
	}
	source, err := Parse([]byte(doc.SourceArtifact))
	if err != nil {
		return nil, nil, err
	}
	indicators, err := strategy.ParseDefinition([]byte(doc.Strategy))
	if err != nil {
		return nil, nil, err
	}
	definition, observation, err := CaptureObservation(source, indicators, doc.Pipeline, doc.At)
	if err != nil {
		return nil, nil, err
	}
	if !bytes.Equal(observation.Artifact(), raw) {
		return nil, nil, fmt.Errorf("component observation binding or canonical content mismatch")
	}
	return definition, observation, nil
}
func (o *Observation) Artifact() []byte {
	if o == nil {
		return nil
	}
	return []byte(o.raw)
}
func (o *Observation) Info() ObservationInfo {
	i := ObservationInfo{Schema: ObservationSchema, Scope: "component_state_only", Holds: []string{}, MissingBindings: []string{"market_observation", "broker_observation", "decision_witness"}}
	if o == nil {
		return i
	}
	i.Available, i.ID, i.DefinitionID, i.SourceProfileID, i.ObservedAt = true, o.id, o.definitionID, o.sourceID, o.at
	i.Holds = append(i.Holds, o.holds...)
	return i
}

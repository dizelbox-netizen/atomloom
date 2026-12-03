package main

// Offline verification of the parameters actually consumed by decide. This
// joins a replayable witness to a captured configuration; it never releases a
// strategy, changes risk limits or attaches to an engine/broker.
import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"reflect"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/executionprofile"
	"tradertip/internal/researchstore"
	"tradertip/internal/tune"
)

type decisionProactiveBeforeBinding struct {
	SnapshotID    string `json:"snapshotID"`
	CallsVerified int    `json:"callsVerified"`
}

type decisionParametersBinding struct {
	ConsumedAdaptive    *adaptiveConsumedBinding        `json:"consumedAdaptive,omitempty"`
	ConsumedExperience  *experienceConsumedBinding      `json:"consumedExperience,omitempty"`
	CycleInputs         *cycleInputsBinding             `json:"cycleInputs,omitempty"`
	ConsumedAI2         []ai2ConsumedBinding            `json:"consumedAI2,omitempty"`
	ConsumedAI          []aiRecommendationBinding       `json:"consumedAI,omitempty"`
	ConsumedForecasts   []forecastConsumedBinding       `json:"consumedForecasts,omitempty"`
	ProactiveBefore     *decisionProactiveBeforeBinding `json:"proactiveBefore,omitempty"`
	ProactiveIssue      string                          `json:"proactiveIssue,omitempty"`
	Status              string                          `json:"status"`
	ReadOnly            bool                            `json:"readOnly"`
	Scope               string                          `json:"scope"`
	SourceProfileID     string                          `json:"sourceProfileID"`
	ConfigurationID     string                          `json:"configurationID"`
	DecisionSHA256      string                          `json:"decisionSHA256"`
	DecisionDigest      string                          `json:"decisionDigest"`
	CodeID              string                          `json:"codeID"`
	At                  time.Time                       `json:"at"`
	ParametersVerified  int                             `json:"parametersVerified"`
	PolicyID            string                          `json:"policyID,omitempty"`
	OwnerShort          bool                            `json:"ownerShort"`
	ExitHurdle          float64                         `json:"exitHurdle"`
	MissingBindings     []string                        `json:"missingBindings"`
	FullProfileReady    bool                            `json:"fullProfileReady"`
	ValidatedOOS        bool                            `json:"validatedOOS"`
	ExecutionAuthorized bool                            `json:"executionAuthorized"`
	LiveApproved        bool                            `json:"liveApproved"`
}

func decisionParameterConfiguration(raw []byte) (EngineConfig, bool, execution.CostModel, int, error) {
	var zero EngineConfig
	var doc struct {
		Schema        string
		Engine        map[string]json.RawMessage
		FieldRoles    map[string]configFieldRole
		OwnerControls map[string]*bool
		Costs         map[string]json.RawMessage
	}
	// The complete profile parser validates the surrounding configuration.
	// Here enforce the field contract of THIS code, never producer-supplied
	// classifications which could turn a parameter into an ignored runtime field.
	if json.Unmarshal(raw, &doc) != nil || doc.Schema != configurationSchema {
		return zero, false, execution.CostModel{}, 0, fmt.Errorf("configuration unavailable")
	}
	roles := configurationContracts[reflect.TypeOf(zero)]
	if checkConfigContract(reflect.TypeOf(zero), roles) != nil || !reflect.DeepEqual(doc.FieldRoles, roles) {
		return zero, false, execution.CostModel{}, 0, fmt.Errorf("configuration field roles differ from replay code")
	}
	cfg := EngineConfig{}
	value := reflect.ValueOf(&cfg).Elem()
	count := 0
	for name, role := range roles {
		if role != configParameter {
			continue
		}
		count++
		field := doc.Engine[name]
		if len(field) == 0 || bytes.Equal(bytes.TrimSpace(field), []byte("null")) || decisionStrictJSON(field, value.FieldByName(name).Addr().Interface()) != nil {
			return zero, false, execution.CostModel{}, 0, fmt.Errorf("missing or invalid engine parameter %s", name)
		}
	}
	if count != len(doc.Engine) || len(doc.OwnerControls) != 2 || doc.OwnerControls["short"] == nil || doc.OwnerControls["manual"] == nil {
		return zero, false, execution.CostModel{}, 0, fmt.Errorf("engine or owner parameter contract incomplete")
	}
	var costs execution.CostModel
	costValue := reflect.ValueOf(&costs).Elem()
	if len(doc.Costs) != costValue.NumField() {
		return zero, false, costs, 0, fmt.Errorf("complete cost configuration required")
	}
	for i := 0; i < costValue.NumField(); i++ {
		field := doc.Costs[costValue.Type().Field(i).Name]
		if len(field) == 0 || bytes.Equal(bytes.TrimSpace(field), []byte("null")) || decisionStrictJSON(field, costValue.Field(i).Addr().Interface()) != nil {
			return zero, false, costs, 0, fmt.Errorf("invalid cost parameter")
		}
		v := costValue.Field(i).Float()
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return zero, false, costs, 0, fmt.Errorf("invalid cost parameter")
		}
	}
	return cfg, *doc.OwnerControls["short"], costs, count, nil
}

func verifyDecisionParametersBinding(profile, decision []byte, expectedCode string) (decisionParametersBinding, error) {
	var result decisionParametersBinding
	source, err := executionprofile.Parse(profile)
	if err != nil {
		return result, err
	}
	if _, err = replayDecisionEnvelope(decision, expectedCode); err != nil {
		return result, err
	}
	var envelope decisionEnvelope
	if err = decisionStrictJSON(decision, &envelope); err != nil {
		return result, err
	}
	var doc struct {
		Components []struct{ Name, State, Artifact string }
	}
	if json.Unmarshal(source.Artifact(), &doc) != nil {
		return result, fmt.Errorf("profile components unavailable")
	}
	parts := map[string]struct{ State, Artifact string }{}
	for _, part := range doc.Components {
		parts[part.Name] = struct{ State, Artifact string }{part.State, part.Artifact}
	}
	configuration := []byte(parts["configuration"].Artifact)
	cfg, short, costs, count, err := decisionParameterConfiguration(configuration)
	if err != nil {
		return result, err
	}
	// Mirror the two actual static-parameter transformations in Cycle: the
	// owner's side control and maxima from the exact captured tuning snapshot.
	cfg.Short = short
	var policy *tune.ExecutionSnapshot
	part := parts["tuning"]
	switch part.State {
	case "DISABLED":
		if envelope.Services.Tune {
			return result, fmt.Errorf("decision consumed an unbound tuning provider")
		}
	case "CAPTURED":
		policy, err = tune.ParseExecutionSnapshot([]byte(part.Artifact))
		if err != nil || !envelope.Services.Tune {
			return result, fmt.Errorf("decision tuning provider differs from profile")
		}
		cfg, _, _, err = prepareDecisionProfile(cfg, policy)
		if err != nil {
			return result, err
		}
	default:
		return result, fmt.Errorf("captured tuning parameters unavailable")
	}
	var consumed EngineConfig
	if err = decisionDecodeFields(envelope.Input.Config, &consumed, decisionExternalFields, nil); err != nil {
		return result, err
	}
	expected, err := configurationValue(reflect.ValueOf(cfg), 0)
	if err != nil {
		return result, err
	}
	actual, err := configurationValue(reflect.ValueOf(consumed), 0)
	if err != nil {
		return result, err
	}
	if !reflect.DeepEqual(actual, expected) {
		return result, fmt.Errorf("decision parameters differ from captured configuration")
	}
	hurdle := math.Max(1.001, 1+2*(costs.CommissionPct+costs.SpreadPct+costs.SlippagePct))
	if math.IsInf(hurdle, 0) || envelope.Input.Hurdle != hurdle {
		return result, fmt.Errorf("decision exit hurdle differs from captured round-trip costs")
	}
	result = decisionParametersBinding{Status: "VERIFIED_DECISION_PARAMETERS_BINDING", ReadOnly: true, Scope: "decision_parameters_only", SourceProfileID: source.Info().ID, ConfigurationID: researchstore.Hash(configuration), DecisionSHA256: researchstore.Hash(decision), DecisionDigest: envelope.Digest, CodeID: envelope.CodeID, At: envelope.Input.At, ParametersVerified: count, OwnerShort: short, ExitHurdle: hurdle,
		MissingBindings: []string{"consumed_runtime_inputs", "consumed_provider_results", "market_and_broker_observation", "independent_risk_and_execution", "independent_evaluation_and_release"}}
	if policy != nil {
		result.PolicyID = policy.Info().ID
	}
	return result, nil
}

func runDecisionParametersCheck(args []string, out, stderr io.Writer) error {
	f := flag.NewFlagSet("decision-parameters-check", flag.ContinueOnError)
	f.SetOutput(stderr)
	profile := f.String("profile", "", "exact captured component profile")
	profileID := f.String("expected-profile-sha256", "", "independently expected profile SHA256")
	decision := f.String("decision", "", "exact consumed decision witness")
	decisionID := f.String("expected-decision-sha256", "", "independently expected decision SHA256")
	code := f.String("code-sha256", "", "independently expected replay code identity")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || *profile == "" || *decision == "" || !decisionValidHash(*profileID) || !decisionValidHash(*decisionID) || !decisionValidHash(*code) {
		return fmt.Errorf("pinned profile, decision and code identities required")
	}
	p, err := researchstore.ReadFile(*profile, executionprofile.MaxBytes)
	if err != nil {
		return fmt.Errorf("profile file unavailable")
	}
	d, err := researchstore.ReadFile(*decision, decisionEnvelopeMaxBytes)
	if err != nil {
		return fmt.Errorf("decision file unavailable")
	}
	if researchstore.Hash(p) != *profileID || researchstore.Hash(d) != *decisionID {
		return fmt.Errorf("decision parameter input identity differs")
	}
	result, err := verifyDecisionParametersBinding(p, d, *code)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(result)
}

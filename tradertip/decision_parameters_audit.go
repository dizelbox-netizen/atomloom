package main

// Opt-in sandbox research evidence only. The sidecar preserves the existing
// event format and shares its disk budget. No live account can enable it.
import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"syscall"
	"time"

	"tradertip/internal/executionprofile"
	"tradertip/internal/researchstore"
	"tradertip/internal/tune"
)

const decisionParameterAuditSchema = "decision-parameter-audit-v1"

func validParameterEvidenceSchema(row decisionParameterAuditRecord) bool {
	if row.AdaptiveObservation != "" {
		if !strings.HasSuffix(row.Schema, adaptiveAuditSuffix) {
			return false
		}
		row.Schema = strings.TrimSuffix(row.Schema, adaptiveAuditSuffix)
	} else if strings.HasSuffix(row.Schema, adaptiveAuditSuffix) {
		return false
	}
	if row.ExperienceObservation != "" {
		if !strings.HasSuffix(row.Schema, experienceAuditSuffix) {
			return false
		}
		row.Schema = strings.TrimSuffix(row.Schema, experienceAuditSuffix)
	} else if strings.HasSuffix(row.Schema, experienceAuditSuffix) {
		return false
	}
	if strings.HasSuffix(row.Schema, ai2SnapshotAuditSuffix) {
		if len(row.AI2Snapshots) == 0 || len(row.AI2Observations) == 0 {
			return false
		}
		row.Schema = strings.TrimSuffix(row.Schema, ai2SnapshotAuditSuffix)
	} else if len(row.AI2Snapshots) != 0 {
		return false
	}
	ai := len(row.AIObservations) > 0
	models := len(row.AIModels) > 0
	forecast := len(row.ForecastObservations) > 0
	forecastParameters := len(row.ForecastParameters) > 0
	aux := aiRowsHaveTradeInputs(row.AIObservations)
	if forecast != forecastParameters || !ai && models {
		return false
	}
	if row.Schema == aiTradeAuditSchema {
		return ai && aux
	}
	if aux {
		return false
	}
	if row.Schema == forecastConsumedAuditSchema {
		return forecast && ai == models
	}
	if forecast {
		return false
	}
	if row.Schema == aiRecommendationAuditSchema {
		return ai && models
	}
	if ai || models {
		return false
	}
	switch row.Schema {
	case cycleInputsAuditSchema:
		return row.CycleObservation != ""
	case decisionConsumedAuditSchema:
		return row.CycleObservation == "" && len(row.AI2Observations) > 0
	case decisionParameterAuditSchema:
		return row.CycleObservation == "" && len(row.AI2Observations) == 0
	default:
		return false
	}
}

type decisionParameterAuditRecord struct {
	ProactiveBeforeGzip   string    `json:"proactiveBeforeGzip,omitempty"`
	ProactiveCaptureIssue string    `json:"proactiveCaptureIssue,omitempty"`
	AdaptiveObservation   string    `json:"adaptiveObservation,omitempty"`
	ExperienceObservation string    `json:"experienceObservation,omitempty"`
	CycleObservation      string    `json:"cycleObservation,omitempty"`
	AI2Observations       []string  `json:"ai2Observations,omitempty"`
	AI2Snapshots          []string  `json:"ai2Snapshots,omitempty"`
	AIObservations        []string  `json:"aiObservations,omitempty"`
	AIModels              []string  `json:"aiModels,omitempty"`
	ForecastObservations  []string  `json:"forecastObservations,omitempty"`
	ForecastParameters    []string  `json:"forecastParameters,omitempty"`
	Schema                string    `json:"schema"`
	Session               string    `json:"session"`
	Cycle                 string    `json:"cycle"`
	CodeID                string    `json:"codeID"`
	At                    time.Time `json:"at"`
	Sequence              uint64    `json:"sequence"`
	Previous              string    `json:"previous"`
	Digest                string    `json:"digest"`
	DecisionDigest        string    `json:"decisionDigest"`
	ProfileID             string    `json:"profileID"`
	Profile               string    `json:"profile"`
	Issue                 string    `json:"issue,omitempty"`
}

// Called only by the existing audit observer at the Cycle decision boundary.
// Other components are explicitly unavailable here: no extra model copies or
// mutable-provider reads are substituted for what the decision consumed.
func (e *Engine) captureDecisionParameterProfile(p tune.ParamProvider) (*executionprofile.Snapshot, error) {
	configuration, err := e.captureConfiguration()
	if err != nil {
		return nil, err
	}
	var cfg struct {
		ConfiguredComponents  map[string]bool
		ActiveProactiveConfig json.RawMessage
		BehaviorPassports     map[string]json.RawMessage
	}
	if json.Unmarshal(configuration.Artifact(), &cfg) != nil {
		return nil, fmt.Errorf("parameter configuration unavailable")
	}
	input := executionprofile.Input{Artifacts: map[string][]byte{"configuration": configuration.Artifact()}, Issues: map[string]string{}}
	for name, enabled := range cfg.ConfiguredComponents {
		if enabled {
			input.Issues[name] = "not_observed_in_parameter_audit"
		}
	}
	if !bytes.Equal(cfg.ActiveProactiveConfig, []byte("null")) {
		input.Issues["proactive"] = "not_observed_in_parameter_audit"
	}
	if len(cfg.BehaviorPassports) != 0 {
		input.Issues["behavior"] = "not_observed_in_parameter_audit"
	}
	if decisionNonNil(p) {
		view, ok := p.(*tune.ExecutionSnapshot)
		if !ok {
			return nil, fmt.Errorf("consumed parameter snapshot unavailable")
		}
		delete(input.Issues, "tuning")
		input.Artifacts["tuning"] = view.Artifact()
	}
	return executionprofile.Build(input)
}

func parameterAuditDigest(row decisionParameterAuditRecord) (string, error) {
	row.Digest = ""
	raw, err := json.Marshal(row)
	return researchstore.Hash(raw), err
}

func (j *decisionAuditJournal) writeParameterProfile(cycle string, at time.Time, profile *executionprofile.Snapshot, envelope *decisionEnvelope, quotes ...Quote) error {
	return j.writeParameterProfileContext(cycle, at, profile, envelope, "", quotes...)
}

func (j *decisionAuditJournal) writeParameterProfileContext(cycle string, at time.Time, profile *executionprofile.Snapshot, envelope *decisionEnvelope, cycleObservation string, quotes ...Quote) error {
	_, err := j.writeParameterProfileObservedContext(cycle, at, profile, envelope, cycleObservation, "", "", "", "", quotes...)
	return err
}

func (j *decisionAuditJournal) writeParameterProfileObservedContext(cycle string, at time.Time, profile *executionprofile.Snapshot, envelope *decisionEnvelope, cycleObservation, experienceObservation, adaptiveObservation, proactiveBefore, proactiveIssue string, quotes ...Quote) (rejectedProactiveEvidence, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.err != nil && (j.pendingDiskGap.Cycles == 0 || j.closed || j.lastMissedCycle == cycle) {
		return rejectedProactiveEvidence{}, j.err
	}
	if j.closed || j.parameterFile == nil {
		j.err = fmt.Errorf("decision parameter audit unavailable")
		return rejectedProactiveEvidence{}, j.err
	}
	r := decisionParameterAuditRecord{Schema: decisionParameterAuditSchema, Session: j.session, Cycle: cycle, CodeID: j.codeID, At: at, Sequence: j.parameterSequence + 1, Previous: j.parameterPrevious}
	observations, snapshots, observationErr := collectConsumedAI2(quotes)
	if observationErr != nil {
		r.Issue = "ai2_capture_unavailable"
	}
	if len(observations) > 0 {
		r.Schema = decisionConsumedAuditSchema
		r.AI2Observations = observations
	}
	if cycleObservation != "" {
		r.Schema = cycleInputsAuditSchema
		r.CycleObservation = cycleObservation
	}
	aiRows, aiModels, aiErr := collectConsumedAIRecommendations(quotes)
	if aiErr != nil || len(aiRows) > 0 {
		r.Schema = aiRecommendationAuditSchema
		if aiRowsHaveTradeInputs(aiRows) {
			r.Schema = aiTradeAuditSchema
		}
		r.AIObservations, r.AIModels = aiRows, aiModels
		if aiErr != nil {
			r.Issue = "ai_recommendation_capture_unavailable"
		}
	}
	forecastRows, forecastParameters, forecastErr := collectConsumedForecasts(quotes)
	if forecastErr != nil || len(forecastRows) > 0 {
		if r.Schema != aiTradeAuditSchema {
			r.Schema = forecastConsumedAuditSchema
		}
		r.ForecastObservations, r.ForecastParameters = forecastRows, forecastParameters
		if forecastErr != nil {
			r.Issue = "forecast_capture_unavailable"
		}
	}
	if envelope != nil {
		r.DecisionDigest = envelope.Digest
	} else {
		r.Issue = "decision_capture_unavailable"
	}
	if len(snapshots) > 0 {
		r.Schema += ai2SnapshotAuditSuffix
		r.AI2Snapshots = snapshots
	}
	if experienceObservation != "" {
		r.Schema += experienceAuditSuffix
		r.ExperienceObservation = experienceObservation
	}
	if adaptiveObservation != "" {
		r.Schema += adaptiveAuditSuffix
		r.AdaptiveObservation = adaptiveObservation
	}
	if profile != nil {
		r.Profile, r.ProfileID = string(profile.Artifact()), profile.Info().ID
	} else {
		r.Issue = "parameter_capture_unavailable"
	}
	encode := func() ([]byte, error) {
		digest, err := parameterAuditDigest(r)
		if err != nil {
			return nil, err
		}
		r.Digest = digest
		return json.Marshal(r)
	}
	if envelope != nil && envelope.Services.Proactive {
		r.ProactiveBeforeGzip, r.ProactiveCaptureIssue = proactiveBefore, proactiveIssue
	}
	raw, err := encode()
	if r.ProactiveBeforeGzip != "" && (err != nil || len(raw)+1 > decisionAuditMaxRecord || j.used+int64(len(raw)+1) > j.limit) {
		r.ProactiveBeforeGzip = ""
		r.ProactiveCaptureIssue = "snapshot_over_budget"
		raw, err = encode()
	}
	if err != nil || len(raw)+1 > decisionAuditMaxRecord || j.used+int64(len(raw)+1) > j.limit {
		j.pendingDiskGap = decisionAuditGap{}
		j.err = fmt.Errorf("decision parameter audit record/disk budget exceeded")
		return rejectedProactiveEvidence{}, j.err
	}
	n, err := j.parameterFile.Write(append(raw, '\n'))
	// This file is opened exclusively. ENOSPC before any byte reaches it
	// leaves both journal cursors intact. An interrupted append or sync has
	// an unknown tail and must keep the journal stopped.
	if n == 0 && errors.Is(err, syscall.ENOSPC) && len(j.openCycles) == 0 {
		if j.pendingDiskGap.Cycles == 0 {
			j.pendingDiskGap.FirstAt = at
		}
		j.pendingDiskGap.LastAt = at
		j.pendingDiskGap.Cycles++
		j.lastMissedCycle = cycle
		j.missedCycles++
		j.err = fmt.Errorf("decision parameter audit storage full")
		return rejectedProactiveEvidence{}, j.err
	}
	if err == nil && n != len(raw)+1 {
		err = io.ErrShortWrite
	}
	if err == nil {
		if syncer, ok := j.parameterFile.(interface{ Sync() error }); ok {
			err = syncer.Sync()
		}
	}
	if err != nil {
		j.pendingDiskGap = decisionAuditGap{}
		j.err = fmt.Errorf("decision parameter audit write failed")
		return rejectedProactiveEvidence{}, j.err
	}
	j.used += int64(n)
	j.parameterSequence, j.parameterPrevious = r.Sequence, r.Digest
	if j.pendingDiskGap.Cycles != 0 {
		gap := j.pendingDiskGap
		j.pendingDiskGap = decisionAuditGap{}
		j.err = nil
		if err := j.writeLocked(decisionAuditRecord{At: at, Stage: "recording_gap", ActionIndex: -1,
			Outcome: "parameter_storage_full", RecordingGap: &gap}); err != nil {
			return rejectedProactiveEvidence{}, err
		}
	}
	if r.ProactiveBeforeGzip != "" && r.ProactiveCaptureIssue == "" && r.Issue == "" {
		return rejectedProactiveEvidence{snapshot: r.ProactiveBeforeGzip, parameterDigest: r.Digest}, nil
	}
	return rejectedProactiveEvidence{}, nil
}

type decisionParameterAuditBinding struct {
	Cycle   string                    `json:"cycle"`
	Binding decisionParametersBinding `json:"binding"`
}
type decisionParameterAuditResult struct {
	AIDefinitionID      string                          `json:"aiDefinitionID,omitempty"`
	Status              string                          `json:"status"`
	ReadOnly            bool                            `json:"readOnly"`
	Scope               string                          `json:"scope"`
	AuditID             string                          `json:"auditID"`
	ProfilesID          string                          `json:"profilesID"`
	CodeID              string                          `json:"codeID"`
	Bindings            []decisionParameterAuditBinding `json:"bindings"`
	FullProfileReady    bool                            `json:"fullProfileReady"`
	ExecutionAuthorized bool                            `json:"executionAuthorized"`
	LiveApproved        bool                            `json:"liveApproved"`
}

func verifyDecisionParameterAudit(events, profiles []byte, code string, maxBytes int64, definitions ...*executionprofile.Definition) (decisionParameterAuditResult, error) {
	var result decisionParameterAuditResult
	if len(definitions) > 1 || len(definitions) == 1 && definitions[0] == nil {
		return result, fmt.Errorf("one explicit AI definition required")
	}
	var definition *executionprofile.Definition
	if len(definitions) == 1 {
		definition = definitions[0]
	}
	aiBound := 0
	if !decisionValidHash(code) || maxBytes <= 0 || maxBytes > 1<<30 || int64(len(events))+int64(len(profiles)) > maxBytes || len(profiles) == 0 || profiles[len(profiles)-1] != '\n' {
		return result, fmt.Errorf("bounded complete parameter evidence required")
	}
	records, err := readDecisionAudit(bytes.NewReader(events), maxBytes)
	if err != nil {
		return result, err
	}
	decisions := map[string]decisionAuditRecord{}
	for _, r := range records {
		if r.CodeID != code {
			return result, fmt.Errorf("audit code differs")
		}
		if r.Stage == "decision" || r.Stage == "capture_error" {
			decisions[r.Cycle] = r
		}
	}
	scanner := bufio.NewScanner(bytes.NewReader(profiles))
	scanner.Buffer(make([]byte, 4096), decisionAuditMaxRecord+2)
	previous := ""
	var sequence uint64
	bindings := []decisionParameterAuditBinding{}
	for scanner.Scan() {
		var row decisionParameterAuditRecord
		if decisionStrictJSON(scanner.Bytes(), &row) != nil {
			return result, fmt.Errorf("invalid parameter audit record")
		}
		digest, err := parameterAuditDigest(row)
		decision, ok := decisions[row.Cycle]
		if err != nil || !validParameterEvidenceSchema(row) || row.Session != records[0].Session || row.CodeID != code || row.Sequence != sequence+1 || row.Previous != previous || row.Digest != digest || !ok || decision.Stage != "decision" || decision.Envelope == nil || row.Issue != "" || row.DecisionDigest != decision.Envelope.Digest || !row.At.Equal(decision.At) || row.ProfileID != researchstore.Hash([]byte(row.Profile)) {
			return result, fmt.Errorf("parameter audit cycle, decision or profile mismatch")
		}
		raw, err := json.Marshal(decision.Envelope)
		if err != nil {
			return result, err
		}
		binding, err := verifyDecisionParametersBinding([]byte(row.Profile), raw, code)
		if err != nil {
			return result, err
		}
		binding.ProactiveBefore, err = verifyDecisionProactiveBefore(row, raw, decision.Envelope, code)
		if err != nil {
			return result, err
		}
		binding.ProactiveIssue = row.ProactiveCaptureIssue
		binding.CycleInputs, err = verifyCycleInputs([]byte(row.Profile), decision.Envelope, row.CycleObservation)
		if err != nil {
			return result, err
		}
		var capturedAt []time.Time
		if binding.CycleInputs != nil {
			capturedAt = []time.Time{binding.CycleInputs.InputsCapturedAt}
		}
		binding.ConsumedAI2, err = verifyConsumedAI2WithSnapshots(decision.Envelope, row.AI2Observations, row.AI2Snapshots, capturedAt...)
		if err != nil {
			return result, err
		}
		usedAt := decision.Envelope.Input.At
		if len(capturedAt) == 1 {
			usedAt = capturedAt[0]
		}
		binding.ConsumedAI, err = verifyConsumedAIRecommendations([]byte(row.Profile), decision.Envelope, row.AIObservations, row.AIModels, definition, usedAt)
		if err != nil {
			return result, err
		}
		aiBound += len(binding.ConsumedAI)
		binding.ConsumedForecasts, err = verifyConsumedForecasts([]byte(row.Profile), decision.Envelope, row.ForecastObservations, row.ForecastParameters, definition, usedAt)
		if err != nil {
			return result, err
		}
		aiBound += len(binding.ConsumedForecasts)
		binding.ConsumedExperience, err = verifyConsumedExperience(row.Profile, decision.Envelope, row.ExperienceObservation, usedAt)
		if err != nil {
			return result, err
		}
		binding.ConsumedAdaptive, err = verifyConsumedAdaptive(row.Profile, decision.Envelope, row.AdaptiveObservation, usedAt)
		if err != nil {
			return result, err
		}
		bindings = append(bindings, decisionParameterAuditBinding{Cycle: row.Cycle, Binding: binding})
		delete(decisions, row.Cycle)
		sequence, previous = row.Sequence, row.Digest
	}
	if scanner.Err() != nil || len(decisions) != 0 || len(bindings) == 0 {
		return result, fmt.Errorf("parameter evidence is incomplete")
	}
	if definition != nil && aiBound == 0 {
		return result, fmt.Errorf("definition supplied without original AI provider observations")
	}
	result = decisionParameterAuditResult{Status: "VERIFIED_PARAMETER_AUDIT", ReadOnly: true, Scope: "decision_parameters_only", AuditID: researchstore.Hash(events), ProfilesID: researchstore.Hash(profiles), CodeID: code, Bindings: bindings}
	if definition != nil {
		result.AIDefinitionID = definition.Info().ID
	}
	return result, nil
}

func verifyDecisionProactiveBefore(row decisionParameterAuditRecord, raw []byte, envelope *decisionEnvelope, code string) (*decisionProactiveBeforeBinding, error) {
	// The enclosing verifier has checked the profile, its digest and its
	// association with this exact recorded decision.
	if row.ProactiveBeforeGzip == "" {
		if row.ProactiveCaptureIssue != "" && !envelope.Services.Proactive {
			return nil, fmt.Errorf("proactive decision capture status without an enabled dependency")
		}
		return nil, nil
	}
	if !envelope.Services.Proactive || row.ProactiveCaptureIssue != "" {
		return nil, fmt.Errorf("proactive decision snapshot does not match the enabled dependency")
	}
	state, err := readDecisionProactiveBefore(row.ProactiveBeforeGzip)
	if err != nil {
		return nil, err
	}
	if err := state.AvailableAt(envelope.Input.At); err != nil {
		return nil, err
	}
	profile, err := executionprofile.Parse([]byte(row.Profile))
	if err != nil {
		return nil, err
	}
	if _, err := replaceObservedProfileComponent(profile, "proactive", state.Artifact(), ""); err != nil {
		return nil, err
	}
	controller, err := state.Restore()
	if err != nil {
		return nil, err
	}
	if _, err := replayDecisionEnvelopeProactive(raw, code, controller); err != nil {
		return nil, err
	}
	calls := 0
	for _, call := range envelope.Calls {
		if strings.HasPrefix(call.Method, "proactive.") {
			calls++
		}
	}
	return &decisionProactiveBeforeBinding{SnapshotID: state.ID(), CallsVerified: calls}, nil
}

func runDecisionParameterAuditCheck(args []string, out, stderr io.Writer) error {
	f := flag.NewFlagSet("audit-parameters-check", flag.ContinueOnError)
	f.SetOutput(stderr)
	audit := f.String("audit", "", "sealed decision audit")
	auditID := f.String("expected-audit-sha256", "", "independently expected audit identity")
	profiles := f.String("profiles", "", "original parameter sidecar")
	profilesID := f.String("expected-profiles-sha256", "", "independently expected sidecar identity")
	code := f.String("code-sha256", "", "independently expected code identity")
	mib := f.Int("max-mib", 256, "shared input budget, MiB, 1–1024")
	definitionPath := f.String("definition", "", "optional exact frozen definition for original AI classifier/configuration binding")
	definitionID := f.String("expected-definition-sha256", "", "independently expected optional definition identity")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || *audit == "" || *profiles == "" || !decisionValidHash(*auditID) || !decisionValidHash(*profilesID) || !decisionValidHash(*code) || *mib < 1 || *mib > 1024 {
		return fmt.Errorf("pinned audit, parameters and code required")
	}
	budget := int64(*mib) << 20
	var definitions []*executionprofile.Definition
	if *definitionPath != "" || *definitionID != "" {
		if *definitionPath == "" || !decisionValidHash(*definitionID) {
			return fmt.Errorf("definition requires its exact expected identity")
		}
		raw, err := researchstore.ReadFile(*definitionPath, executionprofile.MaxBytes)
		if err != nil || researchstore.Hash(raw) != *definitionID || int64(len(raw)) >= budget {
			return fmt.Errorf("definition unavailable, different or over budget")
		}
		definition, err := executionprofile.ParseDefinition(raw)
		if err != nil {
			return err
		}
		definitions = append(definitions, definition)
		budget -= int64(len(raw))
	}
	a, err := researchstore.ReadFile(*audit, int(budget))
	if err != nil {
		return fmt.Errorf("decision audit file unavailable")
	}
	remaining := budget - int64(len(a))
	if remaining <= 0 {
		return fmt.Errorf("shared parameter audit budget exhausted")
	}
	p, err := researchstore.ReadFile(*profiles, int(remaining))
	if err != nil || researchstore.Hash(a) != *auditID || researchstore.Hash(p) != *profilesID {
		return fmt.Errorf("parameter audit input unavailable or identity differs")
	}
	result, err := verifyDecisionParameterAudit(a, p, *code, budget, definitions...)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(result)
}

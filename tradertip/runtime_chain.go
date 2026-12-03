package main

// A read-only join of native observations. No engine, issuer, key discovery or
// broker is constructed here. A complete recorded chain is not a trading grant.
import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/adaptation"
	"tradertip/internal/execution"
	"tradertip/internal/executionprofile"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
)

const runtimeChainMaxBytes = 256 << 20

type runtimeChainInputs struct {
	Events, Profiles, Preflights, Submissions, Fills, Checkpoint []byte
	OutcomeHistories                                             []byte
	Opening                                                      []byte
	AdaptiveReplay                                               bool
	AdaptiveSources                                              []byte
	AdaptiveSourceReplay                                         bool
	AccountingReplay                                             bool
	AccountingSources                                            []byte
	Definition                                                   *executionprofile.Definition
	CodeID                                                       string
}

type runtimeComponentCoverage struct {
	Name  string `json:"name"`
	State string `json:"state"`
}
type runtimeActionBinding struct {
	Failure                   *executionFailureObservation `json:"failure,omitempty"`
	RunIdentityVerified       *bool                        `json:"runIdentityVerified,omitempty"`
	KellyFinalControlVerified bool                         `json:"kellyFinalControlVerified,omitempty"`
	KellyFinalChecks          int                          `json:"kellyFinalChecks,omitempty"`
	KellySizingVerified       bool                         `json:"kellySizingVerified,omitempty"`
	KellyDatasetID            string                       `json:"kellyDatasetID,omitempty"`
	AdaptiveSizingID          string                       `json:"adaptiveSizingID,omitempty"`
	AdaptiveSizingVerified    bool                         `json:"adaptiveSizingVerified,omitempty"`
	FullSizingVerified        bool                         `json:"fullSizingVerified"`
	AdaptiveCapitalChecks     int                          `json:"adaptiveCapitalChecks,omitempty"`
	AdaptiveCapitalVerified   bool                         `json:"adaptiveCapitalVerified,omitempty"`
	ActionID                  string                       `json:"actionID"`
	Ticker                    string                       `json:"ticker"`
	Strategy                  string                       `json:"strategy,omitempty"`
	Side                      string                       `json:"side"`
	Outcome                   string                       `json:"outcome"`
	RequestID                 string                       `json:"requestID,omitempty"`
	BrokerOrderID             string                       `json:"brokerOrderID,omitempty"`
	PreflightID               string                       `json:"preflightID,omitempty"`
	FilledShares              int                          `json:"filledShares"`
	FilledNotionalRub         float64                      `json:"filledNotionalRub"`
	CommissionRub             float64                      `json:"commissionRub"`
	ExecutionCosts            *entryExecutionCosts         `json:"executionCosts,omitempty"`
	ExecutionCostsIssue       string                       `json:"executionCostsIssue,omitempty"`
}
type runtimeCycleBinding struct {
	CycleID       string                     `json:"cycleID"`
	DecisionID    string                     `json:"decisionID"`
	ProfileID     string                     `json:"profileID"`
	CycleInputsID string                     `json:"cycleInputsID"`
	At            time.Time                  `json:"at"`
	Actions       []runtimeActionBinding     `json:"actions"`
	Components    []runtimeComponentCoverage `json:"components"`
}
type runtimeChainResult struct {
	Schema                      string                              `json:"schema"`
	Status                      string                              `json:"status"`
	ReadOnly                    bool                                `json:"readOnly"`
	Scope                       string                              `json:"scope"`
	CodeID                      string                              `json:"codeID"`
	Session                     string                              `json:"session"`
	Inputs                      map[string]string                   `json:"inputs"`
	DefinitionID                string                              `json:"definitionID,omitempty"`
	Cycles                      []runtimeCycleBinding               `json:"cycles"`
	Requests                    int                                 `json:"requests"`
	OrderFills                  int                                 `json:"orderFills"`
	ReconciledPositions         int                                 `json:"reconciledPositions"`
	ClosingAccountMatched       bool                                `json:"closingAccountMatched"`
	CashReturn                  *runtimeCapitalReturn               `json:"cashReturn,omitempty"`
	CashReturnIssue             string                              `json:"cashReturnIssue,omitempty"`
	MarketReturn                *runtimeMarketReturn                `json:"marketReturn,omitempty"`
	MarketReturnIssue           string                              `json:"marketReturnIssue,omitempty"`
	CheckpointFillCursorMatched bool                                `json:"checkpointFillCursorMatched"`
	RecordedExecutionLinked     bool                                `json:"recordedExecutionLinked"`
	MissingBindings             []string                            `json:"missingBindings"`
	FullProfileReady            bool                                `json:"fullProfileReady"`
	ValidatedOOS                bool                                `json:"validatedOOS"`
	ExecutionAuthorized         bool                                `json:"executionAuthorized"`
	LiveApproved                bool                                `json:"liveApproved"`
	OutcomeEvidence             []runtimeOutcomeEvidenceBinding     `json:"outcomeEvidence,omitempty"`
	AdaptiveSources             []runtimeAdaptiveSourceBinding      `json:"adaptiveSources,omitempty"`
	AccountingEvidence          []runtimeAccountingBinding          `json:"accountingEvidence,omitempty"`
	AccountingCheckpoint        *runtimeAccountingCheckpointBinding `json:"accountingCheckpoint,omitempty"`
	Opening                     *runtimeOpeningBinding              `json:"opening,omitempty"`
}

type runtimeCycle struct {
	decision              decisionAuditRecord
	candidates            []Action
	outcomes              map[int][]decisionAuditRecord
	sizing                map[int]decisionAuditRecord
	after, offered, ended bool
	profile               decisionParameterAuditRecord
	account               cycleAccountObservation
}

func sameRuntimeActionOrigin(a, b Action) bool {
	return a.Ticker == b.Ticker && a.IsBuy == b.IsBuy && a.Short == b.Short && a.Cover == b.Cover && a.Strategy == b.Strategy && a.PolicyID == b.PolicyID && a.PolicyContextID == b.PolicyContextID && entryDecisionID(a.EntryDecision) == entryDecisionID(b.EntryDecision) && a.ProactBranch == b.ProactBranch
}

// Placement has an attempt and a return; manual publication can additionally
// fail. These are different from one-shot refusals, not duplicate successes.
func runtimeActionOutcome(rows []decisionAuditRecord) (decisionAuditRecord, error) {
	for _, r := range rows {
		if err := validateExecutionFailureRecord(r); err != nil {
			return decisionAuditRecord{}, err
		}
	}
	if len(rows) == 0 || len(rows) > 3 {
		return decisionAuditRecord{}, fmt.Errorf("runtime action has missing or repeated outcomes")
	}
	first := rows[0]
	if first.Outcome == "placement_attempt" {
		if len(rows) < 2 || rows[1].Outcome != "placement_returned_success" && rows[1].Outcome != "placement_returned_error" || !reflect.DeepEqual(first.Actions, rows[1].Actions) {
			return decisionAuditRecord{}, fmt.Errorf("runtime placement return is incomplete or changed")
		}
		if len(rows) == 3 && (rows[1].Outcome != "placement_returned_error" || rows[2].Outcome != "insufficient_funds_after_placement" || !reflect.DeepEqual(first.Actions, rows[2].Actions)) {
			return decisionAuditRecord{}, fmt.Errorf("runtime placement has inconsistent trailing outcome")
		}
		return rows[len(rows)-1], nil
	}
	if first.Outcome == "manual_proposal" {
		if len(rows) > 2 || len(rows) == 2 && (rows[1].Outcome != "proposal_unavailable" || !reflect.DeepEqual(first.Actions, rows[1].Actions)) {
			return decisionAuditRecord{}, fmt.Errorf("runtime proposal has inconsistent outcome")
		}
		return rows[len(rows)-1], nil
	}
	if len(rows) != 1 || first.Outcome == "" || first.Outcome == "placement_returned_success" || first.Outcome == "placement_returned_error" || first.Outcome == "proposal_unavailable" || first.Outcome == "insufficient_funds_after_placement" {
		return decisionAuditRecord{}, fmt.Errorf("runtime action outcome has no initiating stage")
	}
	allowed := strings.Fields("agent_owned_entry exit_below_lot exit_retry_halted risk_entry_denied order_error_cooldown insufficient_funds_cooldown accounting_mismatch daily_entry_limit daily_loss_breaker pilot_quota_clock pilot_quota_history_unknown contrarian_quota cell_pilot_quota trend_pilot_quota side_pilot_quota ai_confirm_quota short_pilot_quota session_entry_denied after_loss_cooldown loss_recovery_level ai_confirmation_pending risk_size_zero position_below_minimum adaptive_cap_below_minimum monte_carlo_audit_unavailable monte_carlo_lot_unavailable risk_cap_zero cash_reserve_zero monte_carlo_binding_unavailable working_order_deduplicated order_rate_limit")
	allowed = append(allowed, portfolioEntryScopeMismatch, portfolioCycleStrategyMismatch, portfolioCycleHistoryMismatch, portfolioCycleThresholdMismatch, portfolioCycleUniverseMismatch)
	known := false
	for _, code := range allowed {
		known = known || code == first.Outcome
	}
	if strings.HasPrefix(first.Outcome, "monte_carlo_gate:") && len(first.Outcome) > len("monte_carlo_gate:") && len(first.Outcome) < 128 {
		known = true
	}
	if !known {
		return decisionAuditRecord{}, fmt.Errorf("unknown native runtime refusal")
	}
	return first, nil
}

func runtimeCycles(records []decisionAuditRecord) ([]string, map[string]*runtimeCycle, error) {
	order := []string{}
	cycles := map[string]*runtimeCycle{}
	var active string
	var previousAt time.Time
	lastIndex := -1
	for _, r := range records {
		if r.At.Before(previousAt) {
			return nil, nil, fmt.Errorf("runtime event clock moved backwards")
		}
		previousAt = r.At
		switch r.Stage {
		case "session_start", "session_end":
			continue
		case "decision":
			if active != "" || r.Envelope == nil || len(order) >= 4096 {
				return nil, nil, fmt.Errorf("interleaved runtime cycle")
			}
			active = r.Cycle
			lastIndex = -1
			cycles[r.Cycle] = &runtimeCycle{decision: r, outcomes: map[int][]decisionAuditRecord{}, sizing: map[int]decisionAuditRecord{}}
			order = append(order, r.Cycle)
		case "capture_error":
			return nil, nil, fmt.Errorf("runtime decision capture failed")
		default:
			c := cycles[r.Cycle]
			if active != r.Cycle || c == nil || r.At.Before(c.decision.At) {
				return nil, nil, fmt.Errorf("runtime event has foreign cycle or clock")
			}
			switch r.Stage {
			case "after_rebalance":
				if c.after || c.offered {
					return nil, nil, fmt.Errorf("runtime rebalance stage repeated or reordered")
				}
				c.after = true
			case "execution_candidates":
				if !c.after || c.offered {
					return nil, nil, fmt.Errorf("runtime candidates repeated or reordered")
				}
				c.offered = true
				c.candidates = r.Actions
				if len(c.candidates) > 4096 {
					return nil, nil, fmt.Errorf("runtime action budget exceeded")
				}
				for _, candidate := range c.candidates {
					if !manualEntry(candidate, c.decision.Envelope.Input.State.Positions[candidate.Ticker]) {
						continue
					}
					found := false
					for _, raw := range c.decision.Envelope.Output.Actions {
						a := raw
						if a.Ticker == candidate.Ticker && a.IsBuy == candidate.IsBuy && a.Short == candidate.Short && a.Cover == candidate.Cover && a.Strategy == candidate.Strategy && reflect.DeepEqual(a.Strats, candidate.Strats) {
							found = true
							break
						}
					}
					if !found {
						return nil, nil, fmt.Errorf("runtime entry candidate has no original decision action")
					}
				}
			case "adaptive_sizing":
				if c.decision.AdaptiveSizingVersion != 1 || !c.offered || r.ActionIndex < 0 || r.ActionIndex >= len(c.candidates) || r.ActionIndex < lastIndex || len(r.Actions) != 1 || r.AdaptiveSizing == nil || len(c.outcomes[r.ActionIndex]) != 0 {
					return nil, nil, fmt.Errorf("adaptive sizing has no candidate or follows its outcome")
				}
				if _, exists := c.sizing[r.ActionIndex]; exists {
					return nil, nil, fmt.Errorf("adaptive sizing repeated for one candidate")
				}
				if !sameRuntimeActionOrigin(c.candidates[r.ActionIndex], r.Actions[0]) || c.candidates[r.ActionIndex].Trial != r.Actions[0].Trial || !manualEntry(r.Actions[0], c.decision.Envelope.Input.State.Positions[r.Actions[0].Ticker]) {
					return nil, nil, fmt.Errorf("adaptive sizing changed candidate origin or sized a reduction")
				}
				c.sizing[r.ActionIndex] = r
				lastIndex = r.ActionIndex
			case "execution_outcome":
				if !c.offered || r.ActionIndex < 0 || r.ActionIndex >= len(c.candidates) || r.ActionIndex < lastIndex || len(r.Actions) != 1 || !sameRuntimeActionOrigin(c.candidates[r.ActionIndex], r.Actions[0]) {
					return nil, nil, fmt.Errorf("runtime action does not belong to its candidate")
				}
				c.outcomes[r.ActionIndex] = append(c.outcomes[r.ActionIndex], r)
				lastIndex = r.ActionIndex
			case "cycle_end":
				if !c.after || !c.offered || len(c.outcomes) != len(c.candidates) {
					return nil, nil, fmt.Errorf("runtime cycle ended without complete action coverage")
				}
				for i := range c.candidates {
					if _, err := runtimeActionOutcome(c.outcomes[i]); err != nil {
						return nil, nil, err
					}
				}
				c.ended = true
				active = ""
			default:
				return nil, nil, fmt.Errorf("unknown runtime stage")
			}
		}
	}
	if active != "" || len(order) == 0 {
		return nil, nil, fmt.Errorf("empty or unsealed runtime cycles")
	}
	return order, cycles, nil
}

func runtimeConfiguration(profile string) ([]byte, risk.Config, execution.CostModel, EngineConfig, []runtimeComponentCoverage, error) {
	var doc struct {
		Components []struct{ Name, State, Artifact string }
	}
	var riskCfg risk.Config
	var costs execution.CostModel
	var engine EngineConfig
	if json.Unmarshal([]byte(profile), &doc) != nil {
		return nil, riskCfg, costs, engine, nil, fmt.Errorf("runtime profile invalid")
	}
	coverage := []runtimeComponentCoverage{}
	var raw []byte
	for _, part := range doc.Components {
		coverage = append(coverage, runtimeComponentCoverage{part.Name, part.State})
		if part.Name == "configuration" {
			raw = []byte(part.Artifact)
		}
	}
	var cfg struct {
		Risk  risk.Config
		Costs execution.CostModel
	}
	if json.Unmarshal(raw, &cfg) != nil {
		return nil, riskCfg, costs, engine, nil, fmt.Errorf("runtime configuration missing")
	}
	engine, _, costs, _, err := decisionParameterConfiguration(raw)
	return raw, cfg.Risk, costs, engine, coverage, err
}

func verifyRuntimeChain(in runtimeChainInputs) (runtimeChainResult, error) {
	var zero runtimeChainResult
	if in.AccountingReplay != (in.AccountingSources != nil) {
		return zero, fmt.Errorf("runtime accounting replay requires explicit catalogue and opt-in")
	}
	if in.AdaptiveReplay && in.OutcomeHistories == nil {
		return zero, fmt.Errorf("adaptive replay requires exact consumed outcome catalogue")
	}
	if in.AdaptiveSourceReplay != (in.AdaptiveSources != nil) {
		return zero, fmt.Errorf("original adaptive replay requires explicit catalogue and opt-in")
	}
	inputs := map[string][]byte{"audit": in.Events, "profiles": in.Profiles, "preflights": in.Preflights, "submissions": in.Submissions, "fills": in.Fills, "checkpoint": in.Checkpoint}
	if in.OutcomeHistories != nil {
		inputs["outcomeHistories"] = in.OutcomeHistories
	}
	if in.Opening != nil {
		inputs["opening"] = in.Opening
	}
	if in.AdaptiveSources != nil {
		inputs["adaptiveSources"] = in.AdaptiveSources
	}
	if in.AccountingSources != nil {
		inputs["accountingSources"] = in.AccountingSources
	}
	total := 0
	for _, raw := range inputs {
		if len(raw) > runtimeChainMaxBytes-total {
			return zero, fmt.Errorf("runtime chain exceeds shared budget")
		}
		total += len(raw)
	}
	if in.Definition != nil {
		total += len(in.Definition.Artifact())
	}
	if total > runtimeChainMaxBytes {
		return zero, fmt.Errorf("runtime definition exceeds shared budget")
	}
	definitions := []*executionprofile.Definition{}
	if in.Definition != nil {
		// The existing verifier's optional definition contract is specific to
		// original AI observations. Plain native candle definitions are joined
		// below, without weakening that older CLI's rejection of unused inputs.
		for _, raw := range bytes.Split(bytes.TrimSpace(in.Profiles), []byte{'\n'}) {
			var row struct{ AIObservations, ForecastObservations []string }
			if json.Unmarshal(raw, &row) != nil {
				return zero, fmt.Errorf("runtime profile unavailable")
			}
			if len(row.AIObservations)+len(row.ForecastObservations) > 0 {
				definitions = append(definitions, in.Definition)
				break
			}
		}
	}
	parameters, err := verifyDecisionParameterAudit(in.Events, in.Profiles, in.CodeID, int64(runtimeChainMaxBytes), definitions...)
	if err != nil {
		return zero, err
	}
	records, err := readDecisionAudit(bytes.NewReader(in.Events), runtimeChainMaxBytes)
	if err != nil {
		return zero, err
	}
	order, cycles, err := runtimeCycles(records)
	if err != nil {
		return zero, err
	}
	byCycle := map[string]decisionParametersBinding{}
	for _, row := range parameters.Bindings {
		byCycle[row.Cycle] = row.Binding
	}
	for _, raw := range bytes.Split(bytes.TrimSpace(in.Profiles), []byte{'\n'}) {
		var p decisionParameterAuditRecord
		if decisionStrictJSON(raw, &p) != nil || cycles[p.Cycle] == nil {
			return zero, fmt.Errorf("runtime profile belongs to foreign cycle")
		}
		c := cycles[p.Cycle]
		c.profile = p
		var obs cycleInputsObservation
		if decisionStrictJSON([]byte(p.CycleObservation), &obs) != nil || obs.Account == nil || byCycle[p.Cycle].CycleInputs == nil {
			return zero, fmt.Errorf("runtime chain requires original account/risk inputs for every cycle")
		}
		c.account = *obs.Account
	}
	opening, err := prepareRuntimeOpening(in, records[0].Session, cycles[order[0]])
	if err != nil {
		return zero, err
	}
	submissions, preflights := in.Submissions, in.Preflights
	if opening != nil {
		submissions, preflights = opening.submissions, opening.preflights
	}
	history, err := parseSubmissionHistory(submissions)
	if err != nil {
		return zero, err
	}
	pairs := map[string]entryPreflightPair{}
	if len(preflights) > 0 {
		if _, err := verifyEntryPreflightBundle(preflights, submissions, in.CodeID, maxEntryPreflightJournalBytes); err != nil {
			return zero, err
		}
		all, err := readEntryPreflights(bytes.NewReader(preflights), maxEntryPreflightJournalBytes)
		if err != nil {
			return zero, err
		}
		for _, pair := range all {
			pairs[pair.Prepared.Request.RequestID] = pair
		}
	}
	intents := map[string]submissionHistoryRecord{}
	for _, row := range history {
		x := row.Intent
		if x.Version != 1 || !x.BrokerBound || x.Request == nil || x.CycleID == "" || cycles[x.CycleID] == nil || intents[x.DecisionActionID].Intent.ID != "" {
			return zero, fmt.Errorf("runtime intent is legacy, foreign, or duplicated for an action")
		}
		if x.AccountSHA256 != "" && x.AccountSHA256 != researchstore.Hash([]byte(cycles[x.CycleID].account.Snapshot.AccountID)) {
			return zero, fmt.Errorf("runtime submission belongs to another account")
		}
		intents[x.DecisionActionID] = row
	}
	result := runtimeChainResult{Schema: "recorded-runtime-chain-v1", Status: "VERIFIED_RECORDED_RUNTIME_CHAIN", ReadOnly: true, Scope: "declared_session_decision_account_risk_intent_preflight_fill_checkpoint", CodeID: in.CodeID, Session: records[0].Session, Inputs: map[string]string{}, Cycles: []runtimeCycleBinding{}, MissingBindings: []string{}, RecordedExecutionLinked: true}
	for name, raw := range inputs {
		result.Inputs[name] = researchstore.Hash(raw)
	}
	gaps := map[string]bool{"market_source_independent_attestation": true, "compiled_binary_source_binding": true, "independent_evaluation": true, "controlled_full_profile_publisher": true, "actual_broker_sandbox_acceptance": true}
	if opening == nil && cycles[order[0]].account.OpeningID != "" {
		gaps["original_opening_capture_not_supplied"] = true
	}
	if opening != nil {
		result.Opening = opening.binding
		for gap := range opening.gaps {
			gaps[gap] = true
		}
	}
	var definitionConfiguration string
	if in.Definition != nil {
		result.DefinitionID = in.Definition.Info().ID
		var d struct {
			Components []struct{ Name, Artifact string }
			Pipeline   executionprofile.Pipeline
		}
		if json.Unmarshal(in.Definition.Artifact(), &d) != nil {
			return zero, fmt.Errorf("runtime definition invalid")
		}
		for _, part := range d.Components {
			if part.Name == "configuration" {
				definitionConfiguration = part.Artifact
			}
		}
		for _, id := range order {
			names := []string{}
			for _, q := range cycles[id].decision.Envelope.Input.Quotes {
				owned, err := q.restore()
				if err != nil {
					return zero, err
				}
				names = append(names, owned.Ticker)
			}
			if !reflect.DeepEqual(names, d.Pipeline.Universe) {
				return zero, fmt.Errorf("runtime universe differs from frozen definition")
			}
		}
		gaps["raw_market_and_indicator_pipeline_replay"] = true
	} else {
		gaps["frozen_strategy_definition"] = true
	}
	usedPairs := map[string]bool{}
	orderRequests := map[string]string{}
	for _, id := range order {
		c := cycles[id]
		binding := byCycle[id]
		cfg, riskCfg, costs, engine, coverage, err := runtimeConfiguration(c.profile.Profile)
		if err != nil {
			return zero, err
		}
		var adaptiveDeclaration struct {
			ConfiguredComponents map[string]bool
			SafetyLatches        map[string]bool
		}
		if json.Unmarshal(cfg, &adaptiveDeclaration) != nil {
			return zero, fmt.Errorf("adaptive runtime declaration unavailable")
		}
		var originalAdaptiveRule string
		var capturedParts struct {
			Components []struct{ Name, State, Artifact string }
		}
		if json.Unmarshal([]byte(c.profile.Profile), &capturedParts) != nil {
			return zero, fmt.Errorf("runtime component profile unavailable")
		}
		for _, part := range capturedParts.Components {
			if part.Name == "adaptive" && part.State == "CAPTURED" {
				view, err := adaptation.Parse([]byte(part.Artifact))
				if err != nil {
					return zero, err
				}
				rule, err := view.RuleDefinition()
				if err != nil {
					return zero, err
				}
				originalAdaptiveRule = rule.ID()
			}
		}
		if in.Definition != nil && string(cfg) != definitionConfiguration {
			return zero, fmt.Errorf("runtime configuration differs from frozen definition")
		}
		if !binding.CycleInputs.BrokerValuationVerified || binding.CycleInputs.MissingQuoteTimings > 0 {
			gaps["broker_or_market_observation_incomplete"] = true
		}
		for i := range coverage {
			part := &coverage[i]
			switch part.Name {
			case "configuration":
				part.State = "VERIFIED_PARAMETERS"
			case "tuning":
				if part.State == "CAPTURED" && binding.PolicyID != "" {
					part.State = "VERIFIED_CONSUMED_POLICY"
				}
			case "experienceModel":
				if binding.ConsumedExperience != nil {
					if binding.ConsumedExperience.Mode == "FROZEN_RESEARCH" {
						part.State = "VERIFIED_ORIGINAL_INFERENCE_INPUTS"
						gaps["experience_training_provenance"] = true
					} else if binding.ConsumedExperience.Mode == "RESEARCH_ONLY" {
						part.State = "VERIFIED_NOT_CONSUMED_RELEASE_HOLD"
					} else {
						gaps["experience_snapshot_unavailable"] = true
					}
				}
			case "adaptive":
				if binding.ConsumedAdaptive != nil && binding.ConsumedAdaptive.Mode == "CAPTURED" {
					part.State = "VERIFIED_ORIGINAL_BLOCKING_INPUTS"
					gaps["adaptive_sizing_and_final_capital_inputs"] = true
					gaps["adaptive_outcome_provenance"] = true
				}
			case "ai":
				if len(binding.ConsumedAI) > 0 || len(binding.ConsumedForecasts) > 0 {
					part.State = "VERIFIED_ORIGINAL_PROVIDER_INPUTS"
					gaps["ai_training_and_accuracy_provenance"] = true
				}
			case "ai2":
				if len(binding.ConsumedAI2) > 0 {
					part.State = "VERIFIED_ORIGINAL_PROVIDER_INPUTS"
					gaps["ai2_runtime_rules_and_training_provenance"] = true
				}
			}
			if part.State != "DISABLED" && !strings.HasPrefix(part.State, "VERIFIED_") {
				gaps["runtime_component_"+part.Name] = true
			}
		}
		row := runtimeCycleBinding{CycleID: id, DecisionID: c.decision.Envelope.Digest, ProfileID: binding.SourceProfileID, CycleInputsID: binding.CycleInputs.ObservationID, At: c.decision.At, Actions: []runtimeActionBinding{}, Components: coverage}
		for i := range c.candidates {
			outcome, err := runtimeActionOutcome(c.outcomes[i])
			if err != nil {
				return zero, err
			}
			a := outcome.Actions[0]
			aid := id + "/execution/" + strconv.Itoa(i)
			x := runtimeActionBinding{ActionID: aid, Ticker: a.Ticker, Strategy: a.Strategy, Side: "SELL", Outcome: outcome.Outcome}
			if a.IsBuy {
				x.Side = "BUY"
			}
			for _, record := range c.outcomes[i] {
				if record.Failure != nil {
					copied := *record.Failure
					x.Failure = &copied
				}
			}
			if sizing, found := c.sizing[i]; found {
				if !sameRuntimeActionOrigin(sizing.Actions[0], a) || sizing.Actions[0].Trial != a.Trial || sizing.At.After(c.outcomes[i][0].At) {
					return zero, fmt.Errorf("adaptive sizing does not precede its original outcome")
				}
				if err := verifyAdaptiveSizingRead(sizing.AdaptiveSizing, c.decision.At, sizing.At, adaptiveDeclaration.ConfiguredComponents["adaptive"], adaptiveDeclaration.SafetyLatches["adaptiveRequired"], originalAdaptiveRule); err != nil {
					return zero, err
				}
				x.AdaptiveSizingID, x.AdaptiveSizingVerified = sizing.Digest, true
				read := sizing.AdaptiveSizing
				if read.Schema == adaptiveKellySizingSchema {
					if err := verifyKellySizingRead(read.Kelly, read.CompletedAt, sizing.At, engine.KellyCap, riskCfg.PerTradeRisk); err != nil {
						return zero, err
					}
					before := read.After
					owned := sizing.Actions[0]
					if owned.Short && owned.ProactMul > 0 && owned.ProactMul < 1 {
						before = int(float64(before) * owned.ProactMul)
					}
					found := false
					for _, wire := range c.decision.Envelope.Input.Quotes {
						q, err := wire.restore()
						if err != nil {
							return zero, err
						}
						if q.Ticker == owned.Ticker {
							if found {
								return zero, fmt.Errorf("Kelly sizing quote ambiguous")
							}
							found = true
							if q.ModelFactor > 0 && q.ModelFactor != 1 {
								before = int(float64(before) * q.ModelFactor)
							}
						}
					}
					if !found || read.Kelly.Before != before {
						return zero, fmt.Errorf("Kelly input count differs from original model/adaptive sizing")
					}
					x.KellySizingVerified, x.KellyDatasetID = true, read.Kelly.Admission.DatasetSHA256
					if engine.KellyCap {
						gaps["kelly_initial_risk_and_outcome_provenance"] = true
					}
				} else if read.Kelly != nil {
					return zero, fmt.Errorf("legacy adaptive schema supplied unversioned Kelly data")
				} else if engine.KellyCap {
					gaps["original_kelly_sizing_inputs"] = true
				}
			} else if c.decision.AdaptiveSizingVersion == 1 && runtimeOutcomeRequiresSizing(a, c.decision.Envelope.Input.State.Positions[a.Ticker], outcome.Outcome) {
				return zero, fmt.Errorf("original adaptive sizing event missing")
			} else if c.decision.AdaptiveSizingVersion == 0 && runtimeOutcomeRequiresSizing(a, c.decision.Envelope.Input.State.Positions[a.Ticker], outcome.Outcome) {
				gaps["original_adaptive_sizing_event"] = true
			}
			intent, hasIntent := intents[aid]
			if hasIntent {
				if outcome.Outcome != "placement_returned_success" && outcome.Outcome != "placement_returned_error" && outcome.Outcome != "insufficient_funds_after_placement" && outcome.Outcome != "manual_proposal" {
					return zero, fmt.Errorf("runtime submission follows a refusal")
				}
				req := intent.Intent.Request
				if req.Ticker != a.Ticker || req.IsBuy != a.IsBuy || req.Shares != a.Shares || req.Limit != a.Price {
					return zero, fmt.Errorf("runtime request differs from final original action")
				}
				rows := c.outcomes[i]
				if intent.Intent.At.Before(rows[0].At) || outcome.Outcome != "manual_proposal" && intent.Intent.At.After(outcome.At) {
					return zero, fmt.Errorf("runtime intent outside dispatch clocks")
				}
				x.RequestID = intent.Intent.ID
				result.Requests++
				pair, hasPair := pairs[x.RequestID]
				if hasPair {
					p := pair.Prepared
					if p.Preflight.Account.AccountID == "" {
						gaps["native_preflight_account_unverified"] = true
					} else if p.Preflight.Account.AccountID != c.account.Snapshot.AccountID {
						return zero, fmt.Errorf("runtime preflight belongs to another account")
					}
					if p.CycleID != id || p.ActionID != aid || !reflect.DeepEqual(p.Preflight.Action, financialAction(a)) || !reflect.DeepEqual(p.Preflight.RiskConfig, riskCfg) || p.Preflight.MaxOrderShare != engine.MaxShare || p.Preflight.Reservations.Costs != costs || p.Preflight.StartedAt.Before(c.decision.At) {
						return zero, fmt.Errorf("runtime preflight action, risk, costs or limits differ from decision profile")
					}
					if c.account.PositionRunID != "" || p.Preflight.PositionRunID != "" {
						matched := sameObservedRun(true, c.account.PositionRunID, p.Preflight.PositionRunID)
						if c.account.PositionRunID != "" && p.Preflight.PositionRunID != "" && !matched {
							return zero, fmt.Errorf("runtime preflight run identity differs from original cycle")
						}
						x.RunIdentityVerified = &matched
						if !matched {
							gaps["runtime_position_run_identity_unverified"] = true
						}
					}
					usedPairs[x.RequestID] = true
					x.PreflightID = p.Digest
					if pair.Concluded.Schema == entryAdaptivePreflightRecordSchema || pair.Concluded.Schema == entryKellyPreflightRecordSchema {
						for _, check := range pair.Concluded.AdaptiveChecks {
							read := check.Control
							if check.Trial != a.Trial || check.Trial && entryDecisionID(check.EntryDecision) != entryDecisionID(a.EntryDecision) || read.Required != adaptiveDeclaration.SafetyLatches["adaptiveRequired"] || read.ScoreFloor != engine.AdvTrialScore || read.TrialSize != engine.AdvTrialSize || (read.Mode == "DISABLED") != !adaptiveDeclaration.ConfiguredComponents["adaptive"] {
								return zero, fmt.Errorf("adaptive capital control differs from decision owner inputs")
							}
							if read.Mode == "CAPTURED" {
								view, err := adaptation.Parse([]byte(read.State))
								if err != nil {
									return zero, err
								}
								rule, err := view.RuleDefinition()
								if err != nil || rule.ID() != originalAdaptiveRule {
									return zero, fmt.Errorf("adaptive capital rules differ from original decision profile")
								}
							}
						}
						x.AdaptiveCapitalChecks, x.AdaptiveCapitalVerified = len(pair.Concluded.AdaptiveChecks), true
					} else {
						gaps["adaptive_final_capital_inputs"] = true
					}
					if pair.Concluded.Schema == entryKellyPreflightRecordSchema {
						if !engine.KellyCap {
							return zero, fmt.Errorf("final Kelly receipt differs from original owner configuration")
						}
						covered, err := verifyKellyPreflightPair(p, pair.Concluded)
						if err != nil {
							return zero, err
						}
						x.KellyFinalControlVerified, x.KellyFinalChecks = covered, len(pair.Concluded.KellyChecks)
						if !covered {
							gaps["kelly_independent_final_control"] = true
						}
					} else if engine.KellyCap {
						gaps["kelly_independent_final_control"] = true
					}
					if pair.Concluded.Outcome == "uncertain_adapter_result" {
						gaps["uncertain_adapter_result"] = true
					}
				} else {
					gaps["native_preflight_missing"] = true
					if engine.KellyCap {
						gaps["kelly_independent_final_control"] = true
					}
				}
				if intent.Completion != nil {
					x.BrokerOrderID = intent.Completion.BrokerOrderID
					if x.BrokerOrderID == "" {
						if !hasPair || pair.Concluded.Outcome != "not_dispatched" && pair.Concluded.Outcome != "adapter_guard_unsent" && pair.Concluded.Outcome != "adapter_rejected" {
							return zero, fmt.Errorf("runtime completion lacks a verified unsent/rejected outcome")
						}
					} else if orderRequests[x.BrokerOrderID] != "" {
						return zero, fmt.Errorf("runtime broker order identity is missing or reused")
					}
					if x.BrokerOrderID != "" {
						orderRequests[x.BrokerOrderID] = aid
					}
				} else {
					gaps["unresolved_submission"] = true
				}
				delete(intents, aid)
			} else if outcome.Outcome == "placement_returned_success" || outcome.Outcome == "placement_returned_error" || outcome.Outcome == "insufficient_funds_after_placement" {
				gaps["placement_without_original_intent"] = true
				result.RecordedExecutionLinked = false
			}
			row.Actions = append(row.Actions, x)
		}
		result.Cycles = append(result.Cycles, row)
	}
	if len(intents) != 0 || len(usedPairs) != len(pairs) {
		return zero, fmt.Errorf("runtime contains orphaned intents or preflights")
	}
	benchmarks := map[string]entryPreflightBinding{}
	for _, pair := range pairs {
		if r := pair.Concluded.Response; r != nil {
			if _, exists := benchmarks[r.ID]; exists {
				return zero, fmt.Errorf("runtime broker response identity reused")
			}
			benchmark := entryPreflightBinding{Outcome: pair.Concluded.Outcome}
			benchmark.bindExecutionBenchmark(pair)
			if pair.Prepared.Preflight.Account.AccountID == "" {
				benchmark.ExecutionCostsIssue = "preflight_account_unverified"
			}
			benchmarks[r.ID] = benchmark
		}
	}
	if err := reconcileRuntimeFills(in, order, cycles, history, orderRequests, benchmarks, &result, gaps, opening); err != nil {
		return zero, err
	}
	if in.OutcomeHistories != nil {
		if err := verifyRuntimeOutcomeEvidence(in, order, cycles, pairs, &result, gaps); err != nil {
			return zero, err
		}
	}
	if opening != nil {
		result.Schema = "recorded-runtime-chain-v3-opening-boundary"
	}
	if in.AdaptiveReplay {
		result.Schema = "recorded-runtime-chain-v4-adaptive-replay"
	}
	if in.AdaptiveSourceReplay {
		if err := verifyRuntimeAdaptiveSources(in, order, cycles, pairs, &result, gaps); err != nil {
			return zero, err
		}
		result.Schema = "recorded-runtime-chain-v5-original-adaptive-sources"
	}
	if in.AccountingReplay {
		if err := verifyRuntimeAccounting(in, pairs, &result, gaps); err != nil {
			return zero, err
		}
		if err := verifyRuntimeAccountingCheckpoint(in, cycles[order[len(order)-1]].account, pairs, &result, gaps); err != nil {
			return zero, err
		}
		result.Schema = "recorded-runtime-chain-v6-independent-holds"
	}
	for gap := range gaps {
		result.MissingBindings = append(result.MissingBindings, gap)
	}
	sort.Strings(result.MissingBindings)
	return result, nil
}

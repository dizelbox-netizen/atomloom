package main

// Optional source coverage for the *original* consumed datasets. The native
// fill input is the same exact prefix acknowledged by the checked checkpoint.
// Adaptive aggregate arithmetic is separately opt-in. Training weights, omitted
// admission/hold events and release authority are not established here.
import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"tradertip/internal/adaptation"
	"tradertip/internal/model"
	"tradertip/internal/reconciliation"
	"tradertip/internal/researchstore"
	"tradertip/internal/trades"
)

type runtimeOutcomeEvidenceBinding struct {
	AdaptiveAggregatesVerified                                           bool   `json:"adaptiveAggregatesVerified,omitempty"`
	AdaptiveReplayIssue                                                  string `json:"adaptiveReplayIssue,omitempty"`
	Consumer, SourceID, DatasetID, Status                                string
	At                                                                   time.Time
	ExpectedRecords, CashMatched, EntryRiskMatched, EntryDecisionMatched int
	DatasetMatched, ObservedSourcesMatched                               bool
	Issues                                                               map[string]int
	Scope                                                                string
}

type runtimeOutcomeCatalogue struct {
	Datasets [][]trades.Trade `json:"datasets"`
}

func parseRuntimeOutcomeCatalogue(raw []byte) (map[string][]trades.Trade, error) {
	var catalogue runtimeOutcomeCatalogue
	if decisionStrictJSON(raw, &catalogue) != nil || catalogue.Datasets == nil || len(catalogue.Datasets) > 64 {
		return nil, fmt.Errorf("bounded non-null consumed outcome catalogue required")
	}
	out := map[string][]trades.Trade{}
	count := 0
	for _, rows := range catalogue.Datasets {
		count += len(rows)
		if rows == nil || count > maxKellySnapshotRecords {
			return nil, fmt.Errorf("complete outcome catalogue exceeds shared record budget")
		}
		encoded, err := json.Marshal(rows)
		if err != nil {
			return nil, fmt.Errorf("invalid consumed outcome dataset")
		}
		id := researchstore.Hash(encoded)
		if _, exists := out[id]; exists {
			return nil, fmt.Errorf("repeated consumed outcome dataset")
		}
		out[id] = rows
	}
	return out, nil
}

func matchRuntimeOutcomeSource(ctx context.Context, consumer, sourceID, dataset string, at time.Time, expected int, selected, history []trades.Trade, fills []byte, datasetMatched, requireRisk bool) (runtimeOutcomeEvidenceBinding, error) {
	b := runtimeOutcomeEvidenceBinding{Consumer: consumer, SourceID: sourceID, DatasetID: dataset, At: at, ExpectedRecords: expected,
		DatasetMatched: datasetMatched, Issues: map[string]int{}, Scope: "exact_consumed_dataset_and_acknowledged_observed_entries_not_training_or_release"}
	if expected < 0 || datasetMatched && expected != len(selected) {
		return b, fmt.Errorf("consumed outcome count differs from dataset")
	}
	if !datasetMatched {
		b.Status = "DATASET_UNMATCHED"
		b.Issues["exact_consumed_dataset_unavailable"]++
		return b, nil
	}
	if len(selected) == 0 {
		b.Status = "NO_CONSUMED_OUTCOMES"
		return b, nil
	}
	report, err := reconciliation.AuditOutcomeEvidence(ctx, history, fills, at)
	if err != nil {
		return b, err
	}
	byID := map[string]reconciliation.OutcomeAuditRow{}
	for _, row := range report.Rows {
		if row.FinancialEligible {
			byID[row.ID] = row
		}
	}
	for _, tr := range selected {
		row, exists := byID[tr.ID]
		if !exists {
			b.Issues["financial_execution_source_unmatched"]++
			continue
		}
		b.CashMatched++
		if row.Evidence != nil {
			if row.Evidence.InitialRiskMatched {
				b.EntryRiskMatched++
			} else if requireRisk {
				b.Issues[row.Evidence.InitialRiskIssue]++
			}
			if row.Evidence.EntryDecisionMatched {
				b.EntryDecisionMatched++
			} else {
				b.Issues[row.Evidence.EntryDecisionIssue]++
			}
		}
	}
	b.ObservedSourcesMatched = b.CashMatched == len(selected) && b.EntryDecisionMatched == len(selected) && (!requireRisk || b.EntryRiskMatched == len(selected))
	b.Status = "SOURCE_GAPS"
	if b.ObservedSourcesMatched {
		b.Status = "MATCHED_OBSERVED_ENTRY_SOURCES"
	}
	return b, nil
}

func verifyRuntimeOutcomeEvidence(in runtimeChainInputs, order []string, cycles map[string]*runtimeCycle, pairs map[string]entryPreflightPair, result *runtimeChainResult, gaps map[string]bool) error {
	catalogue, err := parseRuntimeOutcomeCatalogue(in.OutcomeHistories)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	result.Schema = "recorded-runtime-chain-v2-outcome-sources"
	result.OutcomeEvidence = []runtimeOutcomeEvidenceBinding{}
	used := map[string]bool{}
	add := func(consumer, id, dataset string, at time.Time, expected int, selected, history []trades.Trade, matched, risk bool) error {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("runtime outcome source audit exceeded time budget")
		}
		if len(result.OutcomeEvidence) >= 4096 {
			return fmt.Errorf("runtime outcome source checks exceed budget")
		}
		binding, err := matchRuntimeOutcomeSource(ctx, consumer, id, dataset, at, expected, selected, history, in.Fills, matched, risk)
		if err != nil {
			return err
		}
		if !binding.ObservedSourcesMatched && binding.Status != "NO_CONSUMED_OUTCOMES" {
			gaps["consumed_outcome_source_"+consumer] = true
		}
		result.OutcomeEvidence = append(result.OutcomeEvidence, binding)
		return nil
	}
	adaptive := func(consumer, raw string, at time.Time) error {
		view, err := adaptation.Parse([]byte(raw))
		if err != nil {
			return err
		}
		info := view.Info()
		rows, exists := catalogue[info.DatasetSHA256]
		used[info.DatasetSHA256] = exists || used[info.DatasetSHA256]
		selected, admission := trades.PrepareLearningOutcomes(rows, at)
		matched := exists && len(rows) == len(selected) && len(selected) == info.Observations && admission.DatasetSHA256 == info.DatasetSHA256
		if err := add(consumer, info.ID, info.DatasetSHA256, at, info.Observations, selected, rows, matched, false); err != nil {
			return err
		}
		if in.AdaptiveReplay {
			last := &result.OutcomeEvidence[len(result.OutcomeEvidence)-1]
			gaps["adaptive_admission_and_hold_provenance"] = true
			if !matched {
				last.AdaptiveReplayIssue = "exact_dataset_unavailable"
			} else if info.FeedbackPolicyVersion != adaptation.FeedbackPolicyVersion {
				last.AdaptiveReplayIssue = "legacy_feedback_policy_unverified"
			} else {
				if err := view.VerifyOutcomes(rows, at); err != nil {
					return fmt.Errorf("consumed adaptive aggregate replay failed: %w", err)
				}
				last.AdaptiveAggregatesVerified = true
			}
			if !last.AdaptiveAggregatesVerified {
				gaps["adaptive_aggregate_replay_unverified"] = true
			}
		}
		return nil
	}
	kelly := func(consumer string, r *kellySizingRead) error {
		if r == nil || !r.Enabled || r.Mode != "CAPTURED" {
			return nil
		}
		if r.Schema != kellySizingSchema {
			if len(result.OutcomeEvidence) >= 4096 {
				return fmt.Errorf("runtime outcome source checks exceed budget")
			}
			result.OutcomeEvidence = append(result.OutcomeEvidence, runtimeOutcomeEvidenceBinding{Consumer: consumer, SourceID: r.ControlID, DatasetID: r.Admission.DatasetSHA256, At: r.At, Status: "LEGACY_REPLAY_UNVERIFIED", Issues: map[string]int{"legacy_financial_policy": 1}, Scope: "historical_replay_only"})
			gaps["consumed_outcome_source_"+consumer] = true
			return nil
		}
		selected, admission := prepareKellyHistory(r.Input, r.At)
		return add(consumer, r.ControlID, r.Admission.DatasetSHA256, r.At, r.Admission.Accepted, selected, r.Input, admission.DatasetSHA256 == r.Admission.DatasetSHA256, true)
	}
	for _, id := range order {
		c := cycles[id]
		if c.profile.ExperienceObservation != "" {
			var doc experienceConsumption
			if decisionStrictJSON([]byte(c.profile.ExperienceObservation), &doc) != nil {
				return fmt.Errorf("consumed experience evidence unavailable")
			}
			if doc.Mode == "FROZEN_RESEARCH" {
				info, err := model.InspectSnapshot([]byte(doc.Model))
				if err != nil {
					return err
				}
				rows, exists := catalogue[info.DatasetSHA256]
				used[info.DatasetSHA256] = exists || used[info.DatasetSHA256]
				selected, admission := model.PrepareTrainingOutcomes(rows, doc.At)
				matched := exists && info.TrainingPolicyVersion == model.CurrentTrainingPolicyVersion && len(rows) == len(selected) && len(selected) == info.Trades && admission.DatasetSHA256 == info.DatasetSHA256
				if err := add("experience", info.ID, info.DatasetSHA256, doc.At, info.Trades, selected, rows, matched, false); err != nil {
					return err
				}
			}
		}
		if c.profile.AdaptiveObservation != "" {
			var doc adaptiveBlockingRead
			if decisionStrictJSON([]byte(c.profile.AdaptiveObservation), &doc) != nil {
				return fmt.Errorf("consumed adaptive evidence unavailable")
			}
			if doc.Mode == "CAPTURED" {
				if err := adaptive("adaptive_blocking", doc.State, doc.CapturedAt); err != nil {
					return err
				}
			}
		}
		indices := make([]int, 0, len(c.sizing))
		for i := range c.sizing {
			indices = append(indices, i)
		}
		sort.Ints(indices)
		for _, i := range indices {
			r := c.sizing[i].AdaptiveSizing
			if r.Mode == "CAPTURED" {
				if err := adaptive("adaptive_sizing", r.State, r.CapturedAt); err != nil {
					return err
				}
			}
			if err := kelly("kelly_sizing", r.Kelly); err != nil {
				return err
			}
		}
	}
	ids := make([]string, 0, len(pairs))
	for id := range pairs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		p := pairs[id]
		for _, c := range p.Concluded.AdaptiveChecks {
			if c.Control.Mode == "CAPTURED" {
				if err := adaptive("adaptive_final_capital", c.Control.State, c.Control.CapturedAt); err != nil {
					return err
				}
			}
		}
		keys := make([]string, 0, len(p.Concluded.KellySources))
		for key := range p.Concluded.KellySources {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			var r kellySizingRead
			if decisionStrictJSON([]byte(p.Concluded.KellySources[key]), &r) != nil {
				return fmt.Errorf("final Kelly evidence unavailable")
			}
			if err := kelly("kelly_final_capital", &r); err != nil {
				return err
			}
		}
	}
	for dataset := range catalogue {
		if !used[dataset] {
			return fmt.Errorf("outcome catalogue contains an unconsumed dataset")
		}
	}
	return nil
}

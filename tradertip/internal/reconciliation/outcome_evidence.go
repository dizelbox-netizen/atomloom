package reconciliation

import (
	"context"
	"time"

	"tradertip/internal/filljournal"
	"tradertip/internal/trades"
)

// OutcomeEvidence separates internally consistent claims from agreement with
// the original recorded entry deltas. Native records remain local observations,
// not broker signatures, accepted protective stops or independent approval.
type OutcomeEvidence struct {
	EntryExecutions      int
	InitialRiskMatched   bool
	EntryDecisionMatched bool
	InitialRiskIssue     string `json:",omitempty"`
	EntryDecisionIssue   string `json:",omitempty"`
}

type OutcomeEvidenceSummary struct {
	FinancialAndRiskEligible         int
	FinancialAndDecisionEligible     int
	FinancialRiskAndDecisionEligible int
}

type observedEntry struct {
	record filljournal.Record
	shares int
}

// AuditOutcomeEvidence preserves the v1 audit API for exact historical replay.
// In v2 every matched lifecycle also checks original sizing/decision sources.
func AuditOutcomeEvidence(ctx context.Context, history []trades.Trade, fills []byte, asOf time.Time) (OutcomeAudit, error) {
	return auditOutcomes(ctx, history, fills, asOf, true)
}

func matchOutcomeEvidence(tr trades.Trade, entries []observedEntry, at time.Time) OutcomeEvidence {
	e := OutcomeEvidence{EntryExecutions: len(entries)}
	if len(entries) == 0 {
		e.InitialRiskIssue, e.EntryDecisionIssue = "lifecycle_source_unavailable", "lifecycle_source_unavailable"
		return e
	}
	e.InitialRiskIssue = matchInitialRisk(tr, entries, at)
	e.EntryDecisionIssue = matchEntryDecision(tr, entries)
	e.InitialRiskMatched, e.EntryDecisionMatched = e.InitialRiskIssue == "", e.EntryDecisionIssue == ""
	return e
}

func matchInitialRisk(tr trades.Trade, entries []observedEntry, at time.Time) string {
	if trades.VerifyInitialRisk(tr, at) != nil {
		return "original_initial_risk_unavailable_or_invalid"
	}
	if len(tr.InitialRisk.Legs) != len(entries) {
		return "initial_risk_entry_coverage_differs"
	}
	for i, entry := range entries {
		r, leg := entry.record, tr.InitialRisk.Legs[i]
		o := r.Order
		when, err := time.Parse(time.RFC3339Nano, leg.At)
		// IR1 does not establish the denominator for a reversal's split fill.
		if o == nil || !r.Buy || entry.shares != r.Shares || err != nil || !when.Equal(r.At) ||
			leg.OrderID != o.OrderID || leg.Shares != entry.shares || leg.RequestedShares != o.RequestedShares ||
			leg.CumulativeShares != o.CumulativeShares || leg.CumulativeNotional != o.CumulativeNotional ||
			leg.FillPrice != r.Price || leg.LimitPrice != o.SizingLimitPrice || leg.StopDist != o.SizingStopDist {
			return "initial_risk_differs_from_recorded_entry"
		}
	}
	return ""
}

func matchEntryDecision(tr trades.Trade, entries []observedEntry) string {
	if reason := trades.ContextLearningExclusion(tr); reason != "" {
		return reason
	}
	for _, entry := range entries {
		o := entry.record.Order
		if o == nil || o.EntryDecision == nil {
			return "entry_execution_decision_unavailable"
		}
		if o.EntryDecision.Validate() != nil || o.EntryDecision.ID != tr.EntryDecision.ID ||
			o.PolicyID != tr.PolicyID || o.PolicyContextID != tr.PolicyContextID {
			return "entry_decision_differs_from_recorded_entry"
		}
	}
	return ""
}

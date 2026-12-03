package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"tradertip/internal/broker"
)

const maxSubmissionLookups = 20

var errSubmissionInspectionBusy = errors.New("order processing in progress")
var errSubmissionInspectionScope = errors.New("invalid submission inspection scope")
var errSubmissionInspectionOffset = errors.New("invalid submission inspection offset")

type submissionInspectionItem struct {
	PreflightStatus   string  `json:"preflightStatus"`
	PreflightRecordID string  `json:"preflightRecordID,omitempty"`
	CycleID           string  `json:"cycleId,omitempty"`
	DecisionActionID  string  `json:"decisionActionId,omitempty"`
	ProactMCID        string  `json:"proactMcId,omitempty"`
	Completed         bool    `json:"completed"`
	BrokerOrderID     string  `json:"brokerOrderId,omitempty"`
	ProactBranch      string  `json:"proactBranch,omitempty"`
	ProactMul         float64 `json:"proactMul,omitempty"`

	IntentID    string                        `json:"intentId"`
	Ticker      string                        `json:"ticker"`
	CreatedAt   time.Time                     `json:"createdAt"`
	Status      string                        `json:"status"`
	Observation *broker.SubmissionObservation `json:"observation,omitempty"`
	LocalFills  *localOrderFills              `json:"localFills,omitempty"`
	Comparison  string                        `json:"localFillComparison,omitempty"`
}

type submissionInspection struct {
	PreflightJournalStatus string `json:"preflightJournalStatus"`
	Scope                  string `json:"scope"`
	TotalMatched           int    `json:"totalMatched"`

	At                     time.Time                  `json:"at"`
	ReadOnly               bool                       `json:"readOnly"`
	RequiresReconciliation bool                       `json:"requiresReconciliation"`
	TotalPending           int                        `json:"totalPending"`
	Truncated              bool                       `json:"truncated"`
	Offset                 int                        `json:"offset"`
	NextOffset             *int                       `json:"nextOffset,omitempty"`
	Items                  []submissionInspectionItem `json:"items"`
	LocalCapturedAt        time.Time                  `json:"localCapturedAt"`
	FillJournalStatus      string                     `json:"fillJournalStatus"`
	LegacyFillRecords      int                        `json:"legacyFillRecords"`
}

func (e *Engine) requiresReconciliation() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	_ = e.checkPendingStateLocked()
	issues, uncertain := e.accountingOrderViewLocked()
	return e.workingSyncPending || len(issues) > 0 || len(uncertain) > 0
}

// InspectSubmissions never applies fills, completes intents, clears a hold,
// cancels or submits an order. Do not hold execution locks across broker reads.
func (e *Engine) InspectSubmissions(ctx context.Context, offset int) (submissionInspection, error) {
	return e.InspectSubmissionHistory(ctx, offset, "pending")
}

func (e *Engine) InspectSubmissionHistory(ctx context.Context, offset int, scope string) (submissionInspection, error) {
	report := submissionInspection{At: time.Now().UTC(), ReadOnly: true, Offset: offset, Items: []submissionInspectionItem{}}
	if scope == "" {
		scope = "pending"
	}
	report.Scope = scope
	if scope != "pending" && scope != "completed" && scope != "all" {
		return report, errSubmissionInspectionScope
	}
	if offset < 0 {
		return report, errSubmissionInspectionOffset
	}
	if e.statePath == "" {
		return report, fmt.Errorf("submission journal not configured")
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if !e.orderMu.TryLock() {
		return report, errSubmissionInspectionBusy
	}
	if !e.fillMu.TryLock() {
		e.orderMu.Unlock()
		return report, errSubmissionInspectionBusy
	}
	history, err := readSubmissionHistory(e.statePath + ".submissions.jsonl")
	var local orderFillJournal
	if err == nil {
		local, err = readOrderFillJournal(ctx, e.statePath+".fills.jsonl")
	}
	preflights, preflightErr := readEntryPreflightFile(ctx, e.statePath+".entry-preflights.jsonl")
	report.PreflightJournalStatus = "replayed_native_inputs"
	if errors.Is(preflightErr, os.ErrNotExist) {
		report.PreflightJournalStatus = "missing"
	} else if preflightErr != nil {
		report.PreflightJournalStatus = "invalid_or_incomplete"
	}
	report.LocalCapturedAt = time.Now().UTC()
	e.fillMu.Unlock()
	e.orderMu.Unlock()
	if err != nil {
		return report, err
	}
	var pending []submissionHistoryRecord
	owners := make(map[string]string)
	for _, row := range history {
		if row.Completion == nil {
			report.TotalPending++
		} else if id := row.Completion.BrokerOrderID; id != "" {
			if _, exists := owners[id]; exists {
				owners[id] = "" // ambiguous across journal records
			} else {
				owners[id] = row.Intent.ID
			}
		}
		if scope == "all" || (scope == "pending" && row.Completion == nil) || (scope == "completed" && row.Completion != nil) {
			pending = append(pending, row)
		}
	}
	report.TotalMatched = len(pending)
	report.RequiresReconciliation = e.requiresReconciliation() || report.TotalPending > 0
	if report.PreflightJournalStatus == "invalid_or_incomplete" {
		report.RequiresReconciliation = true
	}
	report.LegacyFillRecords = local.LegacyRecords
	report.FillJournalStatus = "missing"
	if local.Available {
		report.FillJournalStatus = "validated_local_evidence_only"
	}
	if offset > len(pending) {
		return report, errSubmissionInspectionOffset
	}
	pending = pending[offset:]
	if len(pending) > maxSubmissionLookups {
		pending = pending[:maxSubmissionLookups]
		report.Truncated = true
		next := offset + len(pending)
		report.NextOffset = &next
	}
	br := e.br
	reader, canRead := br.(broker.SubmissionReader)
	account := submissionAccountSHA256(br)
	preflightByID := map[string]entryPreflightPair{}
	for _, pair := range preflights {
		preflightByID[pair.Prepared.Request.RequestID] = pair
	}
	for _, row := range pending {
		intent := row.Intent
		accountFinding := submissionAccountFinding(intent, account)
		item := submissionInspectionItem{CycleID: intent.CycleID, DecisionActionID: intent.DecisionActionID, ProactMCID: intent.ProactMCID, IntentID: intent.ID, Ticker: intent.Ticker, CreatedAt: intent.At, Completed: row.Completion != nil, ProactBranch: intent.ProactBranch, ProactMul: intent.ProactMul}
		item.PreflightStatus = "not_recorded"
		if report.PreflightJournalStatus == "invalid_or_incomplete" {
			item.PreflightStatus = "invalid_or_incomplete"
		} else if pair, ok := preflightByID[intent.ID]; ok {
			if intent.Request == nil || *intent.Request != pair.Prepared.Request || intent.CycleID != pair.Prepared.CycleID || intent.DecisionActionID != pair.Prepared.ActionID {
				item.PreflightStatus = "identity_mismatch"
				report.RequiresReconciliation = true
			} else {
				item.PreflightStatus = "replayed_code_declared"
				if pair.Prepared.CodeID == "" {
					item.PreflightStatus = "replayed_code_unbound"
				}
				item.PreflightRecordID = pair.Concluded.Digest
			}
		}
		if row.Completion != nil {
			item.BrokerOrderID = row.Completion.BrokerOrderID
		}
		switch {
		case intent.Version != 1 || !intent.BrokerBound || intent.Request == nil:
			item.Status = "legacy_without_broker_id"
		case !canRead:
			item.Status = "lookup_unavailable"
		case accountFinding != "":
			item.Status = accountFinding
		case ctx.Err() != nil:
			item.Status = "not_checked_timeout"
		default:
			observation, lookupErr := reader.LookupSubmission(ctx, *intent.Request)
			if ctx.Err() != nil {
				item.Status = "not_checked_timeout"
				report.RequiresReconciliation = true
				report.Items = append(report.Items, item)
				continue
			}
			if lookupErr == nil {
				lookupErr = observation.Validate(*intent.Request, time.Now())
			}
			if lookupErr == nil && (adaptiveSourceHash([]byte(observation.AccountID)) != account || submissionAccountSHA256(br) != account) {
				lookupErr = broker.ErrSubmissionMismatch
			}
			if lookupErr == nil && item.Completed && item.BrokerOrderID != "" && item.BrokerOrderID != observation.Order.ID {
				lookupErr = broker.ErrSubmissionMismatch
			}
			if owner, exists := owners[observation.Order.ID]; lookupErr == nil && exists && owner != intent.ID {
				lookupErr = broker.ErrSubmissionMismatch
			}
			switch {
			case lookupErr == nil:
				item.Status = "observed_requires_review"
				item.Observation = &observation
				if fills, ok := local.Orders[observation.Order.ID]; ok {
					item.LocalFills = &fills
					item.Comparison = compareOrderFills(fills, observation.Order)
				} else if local.LegacyRecords > 0 {
					item.Comparison = "legacy_fills_unattributed"
				} else {
					item.Comparison = "no_attributed_fill_evidence"
				}
			case errors.Is(lookupErr, broker.ErrSubmissionNotLocated):
				item.Status = "not_found_unresolved"
			case errors.Is(lookupErr, broker.ErrSubmissionMismatch):
				item.Status = "identity_mismatch"
			default:
				item.Status = "lookup_failed"
			}
		}
		if item.Status != "observed_requires_review" || item.Comparison != "quantities_prices_fees_match_snapshot" {
			report.RequiresReconciliation = true
		}
		report.Items = append(report.Items, item)
	}
	return report, nil
}

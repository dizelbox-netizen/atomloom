package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/filljournal"
	"tradertip/internal/proactive"
	"tradertip/internal/researchstore"
)

// This is an inspection of separately timed observations. No path writes a
// budget, completes an intent or changes an execution hold.
type dayOrderComparison struct {
	ID               string          `json:"id,omitempty"`
	RequestID        string          `json:"requestId,omitempty"`
	RequestSource    string          `json:"requestSource,omitempty"`
	Ticker           string          `json:"ticker,omitempty"`
	VenueStatus      string          `json:"venueStatus,omitempty"`
	Finding          string          `json:"finding"`
	IndividualLookup *dayOrderLookup `json:"individualLookup,omitempty"`
}

type dayOrderLookup struct {
	Status         string        `json:"status"`
	ObservedAt     *time.Time    `json:"observedAt,omitempty"`
	Order          *broker.Order `json:"order,omitempty"`
	FillComparison string        `json:"fillComparison,omitempty"`
}

type dayOrderReport struct {
	Schema                    string                  `json:"schema"`
	Broker                    broker.SandboxDayOrders `json:"broker"`
	SubmissionSHA256          string                  `json:"submissionSHA256,omitempty"`
	FillSHA256                string                  `json:"fillSHA256,omitempty"`
	LocalSubmissionsAvailable bool                    `json:"localSubmissionsAvailable"`
	LocalFillsAvailable       bool                    `json:"localFillsAvailable"`
	LegacyFills               int                     `json:"legacyFills"`
	Rows                      []dayOrderComparison    `json:"rows"`
	LocalCapturedAt           time.Time               `json:"localCapturedAt"`
	ControllerBudget          *proactive.BudgetState  `json:"controllerBudget,omitempty"`
	ControllerBudgetReason    string                  `json:"controllerBudgetReason,omitempty"`
	BudgetVerified            bool                    `json:"budgetVerified"`
}

func (e *Engine) inspectSandboxDayOrders(ctx context.Context) (dayOrderReport, error) {
	var empty dayOrderReport
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	e.mu.Lock()
	br, path, controller := e.br, e.statePath, e.cfg.Proactive
	e.mu.Unlock()
	reader, ok := br.(interface {
		ReadSandboxDayOrders(context.Context, time.Time) (broker.SandboxDayOrders, error)
	})
	account := submissionAccountSHA256(br)
	if !ok || executionEnvironment(br) != "SANDBOX" || account == "" || path == "" {
		return empty, fmt.Errorf("sandbox day inspection unavailable")
	}
	// The local journals and broker are independent observations. Do not
	// hold execution locks while reading either source for a dashboard.
	through := time.Now().UTC()
	raw, err := readEngineCheckpoint(path + ".submissions.jsonl")
	present := err == nil
	if !present && !errors.Is(err, os.ErrNotExist) {
		return empty, err
	}
	history, err := parseSubmissionHistory(raw)
	if err != nil {
		return empty, err
	}
	fills, err := filljournal.ReadThrough(ctx, path+".fills.jsonl", through)
	if err != nil {
		return empty, err
	}
	localAt := time.Now().UTC()
	remote, err := reader.ReadSandboxDayOrders(ctx, through)
	if err != nil {
		return empty, err
	}
	if remote.AccountSHA256 != account || submissionAccountSHA256(br) != account {
		return empty, fmt.Errorf("sandbox day orders account differs from selected account")
	}
	localFills := summarizeOrderFillJournal(fills)
	report := compareDayOrders(remote, history, localFills, fills.OrderObservations)
	if lookup, ok := br.(broker.SubmissionReader); ok {
		enrichUnlistedDayOrders(ctx, &report, lookup, history, localFills, fills.OrderObservations)
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	if submissionAccountSHA256(br) != account {
		return empty, fmt.Errorf("selected sandbox account changed during inspection")
	}
	report.LocalSubmissionsAvailable, report.LocalFillsAvailable = present, fills.Available
	if present {
		report.SubmissionSHA256 = researchstore.Hash(raw)
	}
	report.FillSHA256, report.LocalCapturedAt = fills.SourceSHA256, localAt
	if controller != nil {
		budget, reason := controller.BudgetStatus()
		report.ControllerBudget = &budget
		report.ControllerBudgetReason = reason
	}
	return report, nil
}

// Look up only recorded requests. The list's coverage and each separately
// timed lookup remain distinct observations, including for cross-day fills.
func enrichUnlistedDayOrders(ctx context.Context, report *dayOrderReport, reader broker.SubmissionReader, history []submissionHistoryRecord, fills orderFillJournal, observations map[string]filljournal.OrderObservation) {
	const maxLookups = 5
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	byRequest := make(map[string]submissionHistoryRecord, len(history))
	byExchange := make(map[string]submissionHistoryRecord)
	conflicts := make(map[string]bool)
	listed := make(map[string]string, len(report.Broker.Rows))
	for _, row := range report.Broker.Rows {
		listed[row.ID] = row.RequestID
	}
	for _, h := range history {
		byRequest[h.Intent.ID] = h
		if h.Completion != nil && h.Completion.BrokerOrderID != "" {
			id := h.Completion.BrokerOrderID
			_, exists := byExchange[id]
			conflicts[id] = exists
			byExchange[id] = h
		}
	}
	results := make(map[string]*dayOrderLookup)
	for i := range report.Rows {
		row := &report.Rows[i]
		var h submissionHistoryRecord
		switch row.Finding {
		case "local_request_not_in_broker_list":
			h = byRequest[row.RequestID]
		case "local_fill_without_day_order":
			h = byExchange[row.ID]
		default:
			continue
		}
		if !h.Intent.BrokerBound || h.Intent.Request == nil || h.Completion != nil && h.Completion.BrokerOrderID == "" {
			continue
		}
		if finding := submissionAccountFinding(h.Intent, report.Broker.AccountSHA256); finding != "" {
			row.Finding = finding
			continue
		}
		if conflicts[row.ID] {
			row.IndividualLookup = &dayOrderLookup{Status: "identity_mismatch"}
			continue
		}
		if result, ok := results[h.Intent.ID]; ok {
			row.IndividualLookup = result
			continue
		}
		if len(results) == maxLookups {
			row.IndividualLookup = &dayOrderLookup{Status: "not_checked_limit"}
			continue
		}
		result := lookupUnlistedDayOrder(ctx, report.Broker, reader, h, fills, observations)
		if result.Order != nil {
			id := result.Order.ID
			localOwner := byExchange[id].Intent.ID
			listOwner, isListed := listed[id]
			if conflicts[id] || localOwner != "" && localOwner != h.Intent.ID ||
				isListed && listOwner != h.Intent.ID {
				result = dayOrderLookup{Status: "identity_mismatch"}
			}
		}
		results[h.Intent.ID] = &result
		row.IndividualLookup = &result
	}
}

func lookupUnlistedDayOrder(ctx context.Context, day broker.SandboxDayOrders, reader broker.SubmissionReader, h submissionHistoryRecord, fills orderFillJournal, observations map[string]filljournal.OrderObservation) dayOrderLookup {
	if ctx.Err() != nil {
		return dayOrderLookup{Status: "not_checked_timeout"}
	}
	o, err := reader.LookupSubmission(ctx, *h.Intent.Request)
	switch {
	case ctx.Err() != nil:
		return dayOrderLookup{Status: "not_checked_timeout"}
	case errors.Is(err, broker.ErrSubmissionNotLocated):
		return dayOrderLookup{Status: "not_found_unresolved"}
	case errors.Is(err, broker.ErrSubmissionMismatch):
		return dayOrderLookup{Status: "identity_mismatch"}
	case err != nil:
		return dayOrderLookup{Status: "lookup_failed"}
	}
	if err := o.Validate(*h.Intent.Request, time.Now()); err != nil {
		if errors.Is(err, broker.ErrSubmissionMismatch) {
			return dayOrderLookup{Status: "identity_mismatch"}
		}
		return dayOrderLookup{Status: "lookup_failed"}
	}
	id := o.Order.ID
	if researchstore.Hash([]byte(o.AccountID)) != day.AccountSHA256 || h.Completion != nil && h.Completion.BrokerOrderID != id {
		return dayOrderLookup{Status: "identity_mismatch"}
	}
	if o.RetrievedAt.Before(day.Through) || o.RetrievedAt.Before(day.ReceivedAt) {
		return dayOrderLookup{Status: "lookup_failed"}
	}
	return dayOrderLookup{Status: "observed", ObservedAt: &o.RetrievedAt, Order: &o.Order,
		FillComparison: compareDayOrderFills(o.Order, fills, observations[id])}
}

func compareDayOrderFills(order broker.Order, fills orderFillJournal, observed filljournal.OrderObservation) string {
	if observed.AfterThrough {
		return "local_observation_after_cutoff"
	}
	if f, ok := fills.Orders[order.ID]; ok {
		return compareOrderFills(f, order)
	}
	if order.FilledShares != 0 || fills.LegacyRecords != 0 {
		return "no_attributed_fill_evidence"
	}
	switch {
	case order.Commission == nil:
		return "zero_filled_fee_unknown"
	case *order.Commission > 0:
		return "zero_filled_with_reported_fee"
	default:
		return "zero_filled_zero_reported_fee"
	}
}

func compareDayOrders(remote broker.SandboxDayOrders, history []submissionHistoryRecord, fills orderFillJournal, observations map[string]filljournal.OrderObservation) dayOrderReport {
	r := dayOrderReport{Schema: "sandbox-day-order-comparison-v1", Broker: remote, LegacyFills: fills.LegacyRecords, Rows: []dayOrderComparison{}}
	local := make(map[string]submissionHistoryRecord, len(history))
	exchangeOwners := make(map[string][]submissionHistoryRecord)
	for _, h := range history {
		local[h.Intent.ID] = h
		if h.Completion != nil && h.Completion.BrokerOrderID != "" {
			id := h.Completion.BrokerOrderID
			exchangeOwners[id] = append(exchangeOwners[id], h)
		}
	}
	listedRequests := make(map[string]bool, len(remote.Rows))
	for _, b := range remote.Rows {
		if b.RequestID != "" {
			listedRequests[b.RequestID] = true
		}
	}
	seen := make(map[string]bool, len(remote.Rows))
	exchangeIDs := make(map[string]bool, len(remote.Rows))
	for _, b := range remote.Rows {
		row := dayOrderComparison{ID: b.ID, RequestID: b.RequestID, VenueStatus: b.VenueStatus}
		h, ok := local[b.RequestID]
		owners := exchangeOwners[b.ID]
		// Some Sandbox list rows omit the request ID. Use only a unique,
		// account-bound completion that the list does not contradict.
		if b.RequestID == "" && len(owners) == 1 {
			owner := owners[0]
			if !listedRequests[owner.Intent.ID] && owner.Intent.BrokerBound && owner.Intent.Request != nil &&
				submissionAccountFinding(owner.Intent, remote.AccountSHA256) == "" {
				h, ok = owner, true
				row.RequestID, row.RequestSource = owner.Intent.ID, "local_completion"
			}
		}
		accountFinding := submissionAccountFinding(h.Intent, remote.AccountSHA256)
		seen[row.RequestID] = true
		exchangeIDs[b.ID] = true
		if b.Order != nil {
			row.Ticker = b.Order.Ticker
		}
		switch {
		case ok && accountFinding == "submission_account_mismatch":
			row.Finding = accountFinding
		case len(owners) > 0 && (!ok || len(owners) > 1 || h.Completion == nil || h.Completion.BrokerOrderID != b.ID):
			row.Finding = "exchange_id_conflict"
		case !ok:
			row.Finding = "no_matching_local_request"
		case !h.Intent.BrokerBound || h.Intent.Request == nil:
			row.Finding = "unbound_local_request"
		case accountFinding != "":
			row.Finding = accountFinding
		case b.Order == nil:
			row.Finding = "broker_details_unverified"
		case h.Intent.Request.Ticker != b.Order.Ticker || h.Intent.Request.IsBuy != b.Order.IsBuy || h.Intent.Request.Shares != b.Order.Shares:
			row.Finding = "request_terms_differ"
		case b.VenueType != "ORDER_TYPE_LIMIT" && b.VenueType != "ORDER_TYPE_MARKET":
			row.Finding = "order_type_unverified"
		case (b.VenueType == "ORDER_TYPE_LIMIT") != (h.Intent.Request.Limit > 0):
			row.Finding = "order_type_mismatch"
		case h.Intent.Request.Limit > 0 && !h.Intent.Request.AllowsPrice(b.Order.Price):
			row.Finding = "limit_reference_unconfirmed"
		case b.Order.FilledShares > 0 && !h.Intent.Request.AllowsPrice(b.Order.FilledPrice):
			row.Finding = "execution_outside_request_limit"
		case h.Completion == nil:
			row.Finding = "local_completion_missing"
		case h.Completion.BrokerOrderID == "" || h.Completion.BrokerOrderID != b.ID:
			row.Finding = "exchange_id_unconfirmed"
		case h.Intent.At.After(remote.Through) || h.Completion.At.After(remote.Through):
			row.Finding = "local_observation_after_cutoff"
		default:
			row.Finding = compareDayOrderFills(*b.Order, fills, observations[b.ID])
		}
		r.Rows = append(r.Rows, row)
	}
	for _, h := range history {
		at := h.Intent.At
		if seen[h.Intent.ID] || !at.IsZero() && (at.Before(remote.From) || at.After(remote.Through)) {
			continue
		}
		row := dayOrderComparison{RequestID: h.Intent.ID, Ticker: h.Intent.Ticker, Finding: "local_request_not_in_broker_list"}
		if at.IsZero() {
			row.Finding = "undated_local_request"
		} else if h.Intent.BrokerBound && h.Intent.Request != nil {
			if finding := submissionAccountFinding(h.Intent, remote.AccountSHA256); finding != "" {
				row.Finding = finding
			}
		}
		if h.Completion != nil {
			row.ID = h.Completion.BrokerOrderID
		}
		r.Rows = append(r.Rows, row)
	}
	// A fill today can belong to an order created before midnight. Surface
	// it for cross-day tracing even if the journal also includes a later fill.
	for id, observed := range observations {
		if !exchangeIDs[id] && !observed.LatestThrough.IsZero() && !observed.LatestThrough.Before(remote.From) {
			r.Rows = append(r.Rows, dayOrderComparison{ID: id, Ticker: fills.Orders[id].Ticker, Finding: "local_fill_without_day_order"})
		}
	}
	sort.Slice(r.Rows, func(i, j int) bool {
		a, b := r.Rows[i], r.Rows[j]
		if a.ID != b.ID {
			return a.ID < b.ID
		}
		if a.RequestID != b.RequestID {
			return a.RequestID < b.RequestID
		}
		return a.Finding < b.Finding
	})
	return r
}

package main

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"tradertip/internal/broker"
)

type checkpointedSubmission struct {
	AccountSHA256 string `json:"accountSHA256"`
	BrokerOrderID string `json:"brokerOrderID"`
}

type submissionRecovery struct {
	Receipt checkpointedSubmission
	Pending *submissionEvent // nil while the normal submission transaction is in progress
}

const submissionRecoveryReason = "checkpointed broker submission awaiting exact reconciliation"

func submissionAccountSHA256(b broker.Broker) string {
	selected, ok := b.(interface{ SelectedAccountID() string })
	if !ok {
		return ""
	}
	if id := selected.SelectedAccountID(); strings.TrimSpace(id) != "" {
		return adaptiveSourceHash([]byte(id))
	}
	return ""
}

func submissionAccountFinding(intent submissionEvent, selected string) string {
	if intent.AccountSHA256 == "" || selected == "" {
		return "submission_account_unverified"
	}
	if intent.AccountSHA256 != selected {
		return "submission_account_mismatch"
	}
	return ""
}

func validSubmissionReceipts(st *engineStateJSON) bool {
	if len(st.SubmissionReceipts) == 0 {
		return true
	}
	if st.AccountingVersion != 3 || st.FillJournal == nil || len(st.SubmissionReceipts) > 10000 {
		return false
	}
	orders := make(map[string]bool, len(st.SubmissionReceipts))
	for id, r := range st.SubmissionReceipts {
		u, err := uuid.Parse(id)
		if err != nil || u == uuid.Nil || u.String() != id || !decisionValidHash(r.AccountSHA256) ||
			strings.TrimSpace(r.BrokerOrderID) == "" || len(r.BrokerOrderID) > 256 || orders[r.BrokerOrderID] {
			return false
		}
		orders[r.BrokerOrderID] = true
	}
	return true
}

func (e *Engine) submissionReceipt(id, orderID, status string) checkpointedSubmission {
	_, bound := e.br.(broker.RequestOrderBroker)
	account := submissionAccountSHA256(e.br)
	if !bound || account == "" || id == "" || orderID == "" || len(orderID) > 256 ||
		(status != statusWorking && status != statusPartial && status != statusFilled && status != statusCanceled) {
		return checkpointedSubmission{}
	}
	return checkpointedSubmission{account, orderID}
}

// Caller holds fillMu and mu. Include this binding only in the final checkpoint,
// after admission, reservations, fills and submission diagnostics are recorded.
func (e *Engine) stageSubmissionReceiptLocked(id string, receipt checkpointedSubmission) {
	if receipt.AccountSHA256 == "" {
		return
	}
	if e.submissionRecovery == nil {
		e.submissionRecovery = make(map[string]submissionRecovery)
	}
	e.submissionRecovery[id] = submissionRecovery{Receipt: receipt}
}

// A recoverable restriction is derived from the durable pending request and
// receipt. Independent holds remain in their own journal and checkpoint.
func (e *Engine) submissionHoldLocked(ticker string) bool {
	for _, row := range e.submissionRecovery {
		if row.Pending != nil && row.Pending.Ticker == ticker {
			return true
		}
	}
	return false
}

func pendingMatchesSubmission(p *PendingOrder, request broker.OrderRequest) bool {
	return p.Ticker == request.Ticker && p.IsBuy == request.IsBuy && p.Shares == request.Shares
}

// The request's existing durable hold already prevents trading the ticker.
// A failed read cannot settle it, and a later verified result can still do so.
func (e *Engine) checkpointedOrderHoldLocked(p *PendingOrder, account string) bool {
	if account == "" {
		return false
	}
	for _, row := range e.submissionRecovery {
		if row.Pending != nil && row.Receipt.AccountSHA256 == account && row.Receipt.BrokerOrderID == p.OrderID &&
			pendingMatchesSubmission(p, *row.Pending.Request) {
			return true
		}
	}
	return false
}

func (e *Engine) orderUncertainLocked(ticker string) bool {
	return e.orderUncertainBeyondStatusReadLocked(ticker) || e.workingOrderReadPendingLocked(ticker)
}

func (e *Engine) orderUncertainBeyondStatusReadLocked(ticker string) bool {
	return e.uncertainTickers["*"] || e.uncertainTickers[ticker] || e.submissionHoldLocked(ticker)
}

const workingOrderReadPendingReason = "Брокер временно не вернул статус заявки. Робот повторит сверку"

// An empty ticker checks whether any working order is awaiting a retry.
func (e *Engine) workingOrderReadPendingLocked(ticker string) bool {
	for _, p := range e.pending {
		if p != nil && p.statusReadPending && (ticker == "" || p.Ticker == ticker) {
			return true
		}
	}
	return false
}

func (e *Engine) addPendingAccountingHoldsLocked(state *accountingSafetyState) {
	if len(e.closedOutbox) != 0 && state.Issues["*"] == "" {
		state.Issues["*"] = closedTradePublicationPendingReason
	}
	for _, row := range e.submissionRecovery {
		if intent := row.Pending; intent != nil {
			if state.Issues[intent.Ticker] == "" {
				state.Issues[intent.Ticker] = submissionRecoveryReason
			}
			state.Uncertain[intent.Ticker] = true
		}
	}
	for _, p := range e.pending {
		if p != nil && p.statusReadPending {
			if state.Issues[p.Ticker] == "" {
				state.Issues[p.Ticker] = workingOrderReadPendingReason
			}
			state.Uncertain[p.Ticker] = true
		}
	}
}

func (e *Engine) accountingOrderViewLocked() (map[string]string, map[string]bool) {
	if len(e.submissionRecovery) == 0 && len(e.closedOutbox) == 0 && !e.workingOrderReadPendingLocked("") {
		return e.accountingIssues, e.uncertainTickers
	}
	state := copyAccountingSafety(&accountingSafetyState{Issues: e.accountingIssues, Uncertain: e.uncertainTickers})
	e.addPendingAccountingHoldsLocked(state)
	return state.Issues, state.Uncertain
}

// Caller owns orderMu. Broker reads do not hold the ledger or fill mutex.
func (e *Engine) reconcileCheckpointedSubmissions(parent context.Context, startup bool) {
	if parent.Err() != nil {
		return
	}
	reader, ok := e.br.(broker.SubmissionReader)
	account := submissionAccountSHA256(e.br)
	if !ok || account == "" {
		return
	}
	e.mu.Lock()
	now := time.Now()
	if !startup && now.Before(e.nextSubmissionRecovery) {
		e.mu.Unlock()
		return
	}
	var candidates []submissionRecovery
	for _, row := range e.submissionRecovery {
		if row.Pending != nil && row.Receipt.AccountSHA256 == account {
			candidates = append(candidates, row)
			if len(candidates) == maxSubmissionLookups {
				break
			}
		}
	}
	if len(candidates) != 0 {
		e.nextSubmissionRecovery = now.Add(30 * time.Second)
	}
	e.mu.Unlock()
	if len(candidates) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	if _, detailed := e.br.(broker.ContextDetailedOrderBroker); startup && detailed && !e.fillRecoveryBlocked() {
		// The open-order list can omit a terminal order or show a newer partial
		// fill. Account for the exchange status before checking the request receipt.
		requests := make(map[string]broker.OrderRequest, len(candidates))
		for _, item := range candidates {
			requests[item.Receipt.BrokerOrderID] = *item.Pending.Request
		}
		e.refreshWorkingOrdersSerial(ctx, requests)
	}
	for _, item := range candidates {
		if ctx.Err() != nil {
			return
		}
		request := *item.Pending.Request
		observation, err := reader.LookupSubmission(ctx, request)
		if err != nil || observation.Validate(request, time.Now()) != nil ||
			adaptiveSourceHash([]byte(observation.AccountID)) != account || submissionAccountSHA256(e.br) != account || observation.Order.ID != item.Receipt.BrokerOrderID {
			continue
		}
		if ctx.Err() != nil || !e.fillMu.TryLock() {
			return
		}
		if row, ok := e.submissionMatchesCheckpoint(ctx, item, observation.Order); ok && observation.Validate(request, time.Now()) == nil {
			e.completeSubmission(item.Pending.ID, item.Pending.Ticker, observation.Order.ID, row.Completion != nil)
		}
		e.fillMu.Unlock()
	}
}

func readCheckpointedSubmissionRecord(path, id, ticker string, receipt checkpointedSubmission) (submissionHistoryRecord, bool) {
	history, err := readSubmissionHistory(path)
	if err != nil {
		return submissionHistoryRecord{}, false
	}
	var matched submissionHistoryRecord
	for _, row := range history {
		if row.Intent.ID == id {
			matched = row
		} else if row.Completion != nil && row.Completion.BrokerOrderID == receipt.BrokerOrderID {
			return submissionHistoryRecord{}, false
		}
	}
	return matched, submissionRecordMatchesReceipt(matched, ticker, receipt)
}

func submissionRecordMatchesReceipt(row submissionHistoryRecord, ticker string, receipt checkpointedSubmission) bool {
	return row.Intent.Ticker == ticker && row.Intent.Request != nil && row.Intent.BrokerBound &&
		row.Intent.AccountSHA256 == receipt.AccountSHA256 &&
		(row.Completion == nil || row.Completion.BrokerOrderID == receipt.BrokerOrderID)
}

// Verify the original receipt and the exact journal prefix acknowledged by
// this checkpoint. Recovery never feeds the broker observation to applyFill.
func (e *Engine) submissionMatchesCheckpoint(ctx context.Context, item submissionRecovery, order broker.Order) (submissionHistoryRecord, bool) {
	st, err := LoadEngineState(e.statePath)
	if err != nil || st == nil || st.FillJournal == nil || st.SubmissionReceipts[item.Pending.ID] != item.Receipt {
		return submissionHistoryRecord{}, false
	}
	e.mu.Lock()
	valid := e.checkPendingStateLocked() == nil && e.fillCheckpoint.initialized && !e.fillCheckpoint.blocked && *st.FillJournal == e.fillCheckpoint.cursor
	e.mu.Unlock()
	if !valid {
		return submissionHistoryRecord{}, false
	}
	record, ok := readCheckpointedSubmissionRecord(e.statePath+".submissions.jsonl", item.Pending.ID, item.Pending.Ticker, item.Receipt)
	if !ok || *record.Intent.Request != *item.Pending.Request {
		return submissionHistoryRecord{}, false
	}
	fills, err := readOrderFillJournal(ctx, e.statePath+".fills.jsonl")
	if err != nil || fills.Available && fills.SourceSHA256 != st.FillJournal.SHA256 || !fills.Available && st.FillJournal.Bytes != 0 {
		return submissionHistoryRecord{}, false
	}
	local, hasFill := fills.Orders[order.ID]
	if order.FilledShares == 0 {
		if hasFill || order.Commission != nil && *order.Commission != 0 {
			return submissionHistoryRecord{}, false
		}
	} else if !hasFill || compareOrderFills(local, order) != "quantities_prices_fees_match_snapshot" {
		return submissionHistoryRecord{}, false
	}
	switch order.Status {
	case statusWorking, statusPartial:
		for _, row := range st.Pending {
			if row.OrderID == order.ID {
				return record, row.Ticker == order.Ticker && row.IsBuy == order.IsBuy && row.Shares == order.Shares && row.Status == order.Status &&
					row.Filled == order.FilledShares && sameFillAmount(row.FilledNotional, float64(order.FilledShares)*order.FilledPrice) &&
					(row.Filled == 0 && row.FilledCommission == 0 || row.FeeSource == "broker" && order.Commission != nil && sameFillAmount(row.FilledCommission, *order.Commission)) && ctx.Err() == nil
			}
		}
	case statusFilled, statusCanceled:
		for _, row := range st.Pending {
			if row.OrderID == order.ID {
				return submissionHistoryRecord{}, false // the reservation must first be removed by the normal lifecycle
			}
		}
		return record, ctx.Err() == nil
	}
	return submissionHistoryRecord{}, false
}

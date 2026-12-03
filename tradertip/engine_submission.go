package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/google/uuid"
	"tradertip/internal/broker"
	"tradertip/internal/durablefile"
	"tradertip/internal/proactive"
	"tradertip/internal/strategy"
	"tradertip/internal/strictjson"
)

var (
	errOpeningRangeAlreadySubmitted = errors.New("заявка на пробой по этой бумаге уже подготовлена в текущей сессии")
	errOpeningRangeNotSent          = errors.New("заявка на пробой не отправлена брокеру")
)

func (e *Engine) openingRangeRequestID(a Action) string {
	d := a.EntryDecision
	if d == nil || !strategy.IsOpeningRange(d.Strategy) || d.Market == nil || !a.IsBuy || a.Cover || a.Short {
		return ""
	}
	day := behaviorMidnight(d.Market.BarBegin).Format(time.DateOnly)
	key := "tradertip/opening-range/" + submissionAccountSHA256(e.br) + "/" + day + "/" + a.Ticker
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(key)).String()
}

// Caller holds orderMu from this check through appending the new intent.
func (e *Engine) openingRangeSubmissionID(ctx context.Context, a Action, at time.Time) (string, error) {
	id := e.openingRangeRequestID(a)
	if id == "" {
		return "", nil
	}
	if e.statePath == "" {
		return "", fmt.Errorf("для заявки ORB нужен журнал поручений")
	}
	history, err := readSubmissionHistory(e.statePath + ".submissions.jsonl")
	if err != nil {
		return "", fmt.Errorf("не удалось сверить поручения ORB: %w", err)
	}
	retryID := uuid.NewSHA1(uuid.NameSpaceOID, []byte("tradertip/opening-range-retry/"+id)).String()
	var first submissionHistoryRecord
	for _, record := range history {
		switch record.Intent.ID {
		case retryID:
			return "", errOpeningRangeAlreadySubmitted
		case id:
			first = record
		}
	}
	if first.Intent.ID == "" {
		return id, nil
	}

	// Only a documented pre-dispatch refusal on this candle can release a
	// second identity. A broker rejection can also have an empty completion.
	market := a.EntryDecision.Market
	account := submissionAccountSHA256(e.br)
	intent, completion := first.Intent, first.Completion
	if completion == nil || completion.BrokerOrderID != "" || intent.Request == nil ||
		account == "" || intent.AccountSHA256 != account || !intent.Request.IsBuy ||
		market.IntervalMinutes != 1 || market.VolumeReceiptID == "" || market.ValidateFreshness(at) != nil ||
		!intent.At.Truncate(time.Minute).Equal(market.BarBegin.Add(time.Minute)) {
		return "", errOpeningRangeAlreadySubmitted
	}
	pairs, err := readEntryPreflightFile(ctx, e.statePath+".entry-preflights.jsonl")
	if err != nil {
		return "", fmt.Errorf("%w: не удалось подтвердить, что первая заявка не отправлена: %v", errOpeningRangeAlreadySubmitted, err)
	}
	for _, pair := range pairs {
		p, c := pair.Prepared, pair.Concluded
		if p.Request == *intent.Request && p.CycleID == intent.CycleID && p.ActionID == intent.DecisionActionID &&
			!p.At.Before(intent.At) && submissionCompletionWithinPreflight(first, p, c) &&
			!p.Preflight.Action.Cover && !p.Preflight.Action.Short && c.Response == nil &&
			(c.Outcome == "not_dispatched" || c.Outcome == "adapter_guard_unsent") {
			return retryID, nil
		}
	}
	return "", errOpeningRangeAlreadySubmitted
}

func (e *Engine) unsentSubmissionError(a Action, prepared *entryPreflightRecord, err error) error {
	if prepared != nil && prepared.Request.RequestID == e.openingRangeRequestID(a) {
		return unsentOpeningRangeReadError(err)
	}
	return unsentReductionError(a, err)
}

// Called only when the ORB entry could not have reached the broker.
func unsentOpeningRangeReadError(err error) error {
	if transientBrokerReadError(err) {
		return fmt.Errorf("%w: %w", errOpeningRangeNotSent, err)
	}
	return err
}

type submissionEvent struct {
	PilotFlags   pilotEntryFlags      `json:"pilotFlags,omitempty"`
	ProactMCID   string               `json:"proactMcId,omitempty"`
	ProactExit   *proactive.EntryExit `json:"proactExit,omitempty"`
	ProactBranch string               `json:"proactBranch,omitempty"`
	ProactMul    float64              `json:"proactMul,omitempty"`

	CycleID          string               `json:"cycleId,omitempty"`
	DecisionActionID string               `json:"decisionActionId,omitempty"`
	Version          int                  `json:"version,omitempty"`
	Request          *broker.OrderRequest `json:"request,omitempty"`
	BrokerBound      bool                 `json:"brokerBound,omitempty"`
	AccountSHA256    string               `json:"accountSHA256,omitempty"`
	BrokerOrderID    string               `json:"brokerOrderId,omitempty"`
	ID               string               `json:"id"`
	Ticker           string               `json:"ticker"`
	Done             bool                 `json:"done"`
	At               time.Time            `json:"at"`
}

// Persist intent BEFORE the broker call. After an interrupted request the next
// process must reconcile, never generate another request and hope it is safe.
func (e *Engine) beginSubmission(a Action, limit float64, contextForAudit ...context.Context) (broker.OrderRequest, error) {
	var link decisionCorrelation
	if len(contextForAudit) > 0 {
		link = decisionLink(contextForAudit[0])
	}
	return e.beginSubmissionWithID(a, limit, e.openingRangeRequestID(a), link)
}

func (e *Engine) beginSubmissionWithID(a Action, limit float64, id string, link decisionCorrelation) (broker.OrderRequest, error) {
	a.ProactExit = proactive.CopyEntryExit(a.ProactExit)
	if err := e.validateProactiveExitAction(a, time.Now()); err != nil {
		return broker.OrderRequest{}, err
	}
	if id == "" {
		id = uuid.NewString()
	}
	request := broker.OrderRequest{RequestID: id, Ticker: a.Ticker, IsBuy: a.IsBuy, Shares: a.Shares, Limit: limit}
	_, bound := e.br.(broker.RequestOrderBroker)
	account := ""
	if bound {
		account = submissionAccountSHA256(e.br)
	}
	if e.statePath == "" {
		if bound {
			return request, fmt.Errorf("durable submission journal required before broker request")
		}
		request.RequestID = "" // legacy deterministic test/replay adapters
		return request, nil
	}
	if err := request.Validate(); err != nil {
		return request, err
	}
	if err := e.claimProactiveMC(a, request.RequestID, time.Now()); err != nil {
		return request, err
	}
	e.mu.Lock()
	checkpointErr := e.ensureFillCheckpointLocked()
	e.mu.Unlock()
	if checkpointErr != nil {
		return request, checkpointErr
	}
	if !validDecisionCorrelation(link) {
		return request, fmt.Errorf("invalid durable submission decision origin")
	}
	err := appendAccountingJSON(e.statePath+".submissions.jsonl", submissionEvent{PilotFlags: entryPilotFlags(a), ProactMCID: a.ProactMCID, Version: 1, ID: request.RequestID, Ticker: a.Ticker, Request: &request, BrokerBound: bound, AccountSHA256: account, At: time.Now().UTC(), CycleID: link.CycleID, DecisionActionID: link.ActionID, ProactBranch: a.ProactBranch, ProactMul: a.ProactMul, ProactExit: proactive.CopyEntryExit(a.ProactExit)})
	if err != nil {
		e.mu.Lock()
		e.accountingHaltLocked(a.Ticker, "cannot persist order intent: "+err.Error())
		e.mu.Unlock()
	}
	return request, err
}

func (e *Engine) finishSubmission(id, ticker, brokerOrderID string) {
	e.completeSubmission(id, ticker, brokerOrderID, false)
}

// Caller serializes broker order processing. A failed append can leave the
// completion present on disk, so recovery confirms those bytes before reusing them.
func (e *Engine) completeSubmission(id, ticker, brokerOrderID string, alreadyRecorded bool) {
	if id == "" {
		return
	}
	path := e.statePath + ".submissions.jsonl"
	var err error
	if alreadyRecorded {
		err = syncSubmissionJournal(path)
	} else {
		err = appendAccountingJSON(path, submissionEvent{Version: 1, ID: id, Ticker: ticker, BrokerOrderID: brokerOrderID, Done: true, At: time.Now().UTC()})
	}
	if err != nil {
		e.handleSubmissionCompletionError(path, id, ticker, brokerOrderID)
		return
	}
	e.mu.Lock()
	delete(e.submissionRecovery, id)
	e.mu.Unlock()
}

func syncSubmissionJournal(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	syncErr := f.Sync()
	closeErr := f.Close()
	if syncErr != nil {
		return syncErr
	}
	if closeErr != nil {
		return closeErr
	}
	return durablefile.SyncDir(filepath.Dir(path))
}

func (e *Engine) handleSubmissionCompletionError(path, id, ticker, brokerOrderID string) {
	e.mu.Lock()
	recovery, tracked := e.submissionRecovery[id]
	e.mu.Unlock()
	if tracked && recovery.Receipt.BrokerOrderID == brokerOrderID {
		if row, ok := readCheckpointedSubmissionRecord(path, id, ticker, recovery.Receipt); ok {
			// The acknowledged broker order is already in a durable checkpoint.
			// Its journal completion can be retried after checking that checkpoint.
			recovery.Pending = &row.Intent
			e.mu.Lock()
			e.submissionRecovery[id] = recovery
			e.mu.Unlock()
			return
		}
	}
	e.mu.Lock()
	e.uncertainExecutionLocked(ticker, id)
	e.mu.Unlock()
}

func (e *Engine) restoreSubmissions(checkpoint ...*engineStateJSON) {
	if e.statePath == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	history, err := readSubmissionHistory(e.statePath + ".submissions.jsonl")
	if err != nil {
		e.uncertainExecutionLocked("*", "submission journal: "+err.Error())
		return
	}
	e.submissionRecovery = nil
	var receipts map[string]checkpointedSubmission
	if len(checkpoint) > 0 && checkpoint[0] != nil && !e.fillCheckpoint.blocked {
		receipts = checkpoint[0].SubmissionReceipts
	}
	completedOrders := make(map[string]int)
	if len(receipts) > 0 {
		for _, row := range history {
			if row.Completion != nil && row.Completion.BrokerOrderID != "" {
				completedOrders[row.Completion.BrokerOrderID]++
			}
		}
	}
	seen := make(map[string]bool, len(receipts))
	for _, row := range history {
		intent := row.Intent
		receipt, checkpointed := receipts[intent.ID]
		if checkpointed {
			seen[intent.ID] = true
			allowedCompletions := 0
			if row.Completion != nil {
				allowedCompletions = 1
			}
			if !submissionRecordMatchesReceipt(row, intent.Ticker, receipt) || completedOrders[receipt.BrokerOrderID] != allowedCompletions {
				e.uncertainExecutionLocked(intent.Ticker, "submission journal differs from checkpoint for "+intent.ID)
				continue
			}
		}
		if row.Completion != nil {
			continue
		}
		if checkpointed {
			if e.submissionRecovery == nil {
				e.submissionRecovery = make(map[string]submissionRecovery)
			}
			e.submissionRecovery[intent.ID] = submissionRecovery{Receipt: receipt, Pending: &intent}
			continue
		}
		e.uncertainExecutionLocked(intent.Ticker, intent.ID)
	}
	for id := range receipts {
		if !seen[id] {
			e.uncertainExecutionLocked("*", "checkpointed submission missing from journal: "+id)
		}
	}
}

type submissionHistoryRecord struct {
	Intent     submissionEvent
	Completion *submissionEvent
}

// Startup and diagnostics use the same validated history. Completed requests
// remain evidence: terminal status does not guarantee settled commissions.
func readPendingSubmissions(path string) ([]submissionEvent, error) {
	history, err := readSubmissionHistory(path)
	if err != nil {
		return nil, err
	}
	var out []submissionEvent
	for _, row := range history {
		if row.Completion == nil {
			out = append(out, row.Intent)
		}
	}
	return out, nil
}

func readSubmissionHistory(path string) ([]submissionHistoryRecord, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > 64<<20 {
		return nil, fmt.Errorf("submission journal exceeds diagnostic size limit")
	}
	if info.Size() > 0 {
		last := []byte{0}
		if _, err := f.ReadAt(last, info.Size()-1); err != nil || last[0] != '\n' {
			return nil, fmt.Errorf("incomplete submission journal record")
		}
	}
	raw, err := io.ReadAll(io.LimitReader(f, (64<<20)+1))
	if err != nil {
		return nil, err
	}
	return parseSubmissionHistory(raw)
}

func parseSubmissionHistory(raw []byte) ([]submissionHistoryRecord, error) {
	if len(raw) > 64<<20 {
		return nil, fmt.Errorf("submission journal exceeds diagnostic size limit")
	}
	if len(raw) > 0 && raw[len(raw)-1] != '\n' {
		return nil, fmt.Errorf("incomplete submission journal record")
	}
	history := map[string]submissionHistoryRecord{}
	s := bufio.NewScanner(bytes.NewReader(raw))
	s.Buffer(make([]byte, 4096), 1<<20)
	for s.Scan() {
		var ev submissionEvent
		d := json.NewDecoder(bytes.NewReader(s.Bytes()))
		d.DisallowUnknownFields()
		if strictjson.Check(s.Bytes()) != nil || d.Decode(&ev) != nil || !validSubmissionEvent(ev) {
			return nil, fmt.Errorf("invalid submission journal")
		}
		row, exists := history[ev.ID]
		if ev.Done {
			if !exists || row.Completion != nil || row.Intent.Ticker != ev.Ticker || row.Intent.Version != ev.Version || (!ev.At.IsZero() && ev.At.Before(row.Intent.At)) {
				return nil, fmt.Errorf("submission completion has no matching intent")
			}
			row.Completion = &ev
			history[ev.ID] = row
		} else {
			if exists {
				return nil, fmt.Errorf("reused submission identity")
			}
			history[ev.ID] = submissionHistoryRecord{Intent: ev}
		}
	}
	if err := s.Err(); err != nil {
		return nil, err
	}
	out := make([]submissionHistoryRecord, 0, len(history))
	for _, row := range history {
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Intent.At.Equal(out[j].Intent.At) {
			return out[i].Intent.ID < out[j].Intent.ID
		}
		return out[i].Intent.At.Before(out[j].Intent.At)
	})
	return out, nil
}

// Version 0 remains readable, but contains only a local ID, not a recoverable
// broker request. Version 1 binds immutable request details to the journal ID.
func validSubmissionEvent(ev submissionEvent) bool {
	if ev.AccountSHA256 != "" && (ev.Version != 1 || ev.Done || !ev.BrokerBound || !decisionValidHash(ev.AccountSHA256)) {
		return false
	}
	if ev.PilotFlags != 0 && (ev.Version != 1 || ev.Done || ev.PilotFlags&^allPilotFlags != 0) {
		return false
	}
	if !validDecisionCorrelation(decisionCorrelation{ev.CycleID, ev.DecisionActionID}) {
		return false
	}
	if !validProactiveMCID(ev.ProactMCID) {
		return false
	}
	if ev.ID == "" || ev.Ticker == "" || !validProactiveAttribution(ev.ProactBranch, ev.ProactMul) {
		return false
	}
	if p := ev.ProactExit; p != nil && (ev.Request == nil || ev.ProactMul <= 0 || !p.Matches(ev.Ticker, ev.ProactBranch, ev.Request.IsBuy, ev.At)) {
		return false
	}
	if ev.Version == 0 {
		return ev.ProactMCID == "" && ev.Request == nil && !ev.BrokerBound && ev.BrokerOrderID == "" && ev.ProactBranch == "" && ev.ProactMul == 0 && ev.ProactExit == nil
	}
	if ev.Version != 1 || ev.At.IsZero() {
		return false
	}
	id, err := uuid.Parse(ev.ID)
	if err != nil || id == uuid.Nil || id.String() != ev.ID {
		return false
	}
	if ev.Done {
		return ev.ProactMCID == "" && ev.Request == nil && !ev.BrokerBound && ev.ProactBranch == "" && ev.ProactMul == 0 && ev.ProactExit == nil
	}
	return ev.BrokerOrderID == "" && ev.Request != nil && ev.Request.Validate() == nil && ev.Request.RequestID == ev.ID && ev.Request.Ticker == ev.Ticker
}

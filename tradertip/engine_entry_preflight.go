package main

// Financial observations are detached from strategy/model state. They record
// native inputs, not a trading permit or a signed broker attestation.
import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
)

const entryPreflightSchema = "native-entry-preflight-v1"
const entryPreflightRunSchema = "native-entry-preflight-v2-run-position"
const entryPreflightRecordSchema = "entry-preflight-request-v1"
const entryAdaptivePreflightRecordSchema = "entry-preflight-request-v2-adaptive-capital"
const maxEntryPreflightBytes = 4 << 20
const maxEntryPreflightJournalBytes = 64 << 20
const maxEntryEvidenceChecks = 32

type entryFinancialAction struct {
	Ticker          string `json:"ticker"`
	Buy             bool   `json:"buy"`
	Short, Cover    bool
	Shares          int `json:"shares"`
	Price, StopDist float64
}

func financialAction(a Action) entryFinancialAction {
	return entryFinancialAction{a.Ticker, a.IsBuy, a.Short, a.Cover, a.Shares, a.Price, a.StopDist}
}
func (a entryFinancialAction) action() Action {
	return Action{Ticker: a.Ticker, IsBuy: a.Buy, Short: a.Short, Cover: a.Cover, Shares: a.Shares, Price: a.Price, StopDist: a.StopDist}
}

type entryWorkingOrder struct {
	ID, Ticker, Status string
	Buy, Short         bool
	Shares, Filled     int
}
type entryWorkingObservation struct {
	StartedAt, CheckedAt time.Time
	Local                []entryWorkingOrder
	Broker               []broker.Order
	Costs                execution.CostModel
	Leverage, Reserve    float64
}
type entryStopObservation struct {
	At      time.Time
	Config  risk.Config
	Allowed bool
}
type entryQuoteObservation struct {
	Ticker    string
	Quote     broker.Quote
	CheckedAt time.Time
}
type entryPreflightObservation struct {
	Schema                                                                                                     string
	StartedAt, CompletedAt, AccountCheckedAt                                                                   time.Time
	Action                                                                                                     entryFinancialAction
	Account                                                                                                    broker.AccountSnapshot
	PositionEpoch                                                                                              uint64
	PositionRunID                                                                                              string `json:",omitempty"`
	Ledger                                                                                                     map[string]cycleLedgerPosition
	Working                                                                                                    entryWorkingObservation
	RiskUpdate                                                                                                 risk.UpdateObservation
	StopRisk                                                                                                   entryStopObservation
	RiskConfig                                                                                                 risk.Config
	MaxOrderShare                                                                                              float64
	Quotes                                                                                                     []entryQuoteObservation
	Reservations                                                                                               cycleReservationObservation
	ShortLeverage, ShortNotional, ShortMargin, UpperPrice, Notional, ResultingNotional, CostReserve, Spendable float64
}
type entryEvidenceCheck struct {
	At            time.Time
	Action        entryFinancialAction
	PositionEpoch uint64
	PositionRunID string `json:",omitempty"`
	Ledger        map[string]cycleLedgerPosition
	StopRisk      *entryStopObservation `json:",omitempty"`
	Outcome       string
	Issue         string `json:",omitempty"`
}
type entryPreflightRecord struct {
	AccountingRequired             *bool                      `json:"accountingRequired,omitempty"`
	AccountingAdapterGuardRequired *bool                      `json:"accountingAdapterGuardRequired,omitempty"`
	AccountingChecks               []accountingControlRead    `json:"accountingChecks,omitempty"`
	KellyRequired                  *bool                      `json:"kellyRequired,omitempty"`
	KellyAdapterGuardRequired      *bool                      `json:"kellyAdapterGuardRequired,omitempty"`
	KellySources                   map[string]string          `json:"kellySources,omitempty"`
	KellyChecks                    []kellyEntryCheck          `json:"kellyChecks,omitempty"`
	AdaptiveChecks                 []adaptiveCapitalCheck     `json:"adaptiveChecks,omitempty"`
	Schema                         string                     `json:"schema"`
	CodeID                         string                     `json:"codeID,omitempty"`
	CycleID                        string                     `json:"cycleId,omitempty"`
	ActionID                       string                     `json:"decisionActionId,omitempty"`
	Request                        broker.OrderRequest        `json:"request"`
	At                             time.Time                  `json:"at"`
	Phase                          string                     `json:"phase"`
	Preflight                      *entryPreflightObservation `json:"preflight,omitempty"`
	Checks                         []entryEvidenceCheck       `json:"checks,omitempty"`
	Issue                          string                     `json:"issue,omitempty"`
	AdapterCalled                  bool                       `json:"adapterCalled,omitempty"`
	Outcome                        string                     `json:"outcome,omitempty"`
	ResponseAt                     time.Time                  `json:"responseAt"`
	Response                       *broker.Order              `json:"response,omitempty"`
	Previous                       string                     `json:"previous"`
	Digest                         string                     `json:"digest"`
}

func copyPreflightOrder(order broker.Order) broker.Order {
	if order.Commission != nil {
		v := *order.Commission
		order.Commission = &v
	}
	return order
}
func preflightLedger(input map[string]entryLedgerEvidence) map[string]cycleLedgerPosition {
	if len(input) > 4096 {
		return nil
	}
	result := make(map[string]cycleLedgerPosition, len(input))
	for ticker, p := range input {
		result[ticker] = cycleLedgerPosition{p.quantity, p.average, p.commission, p.realized, p.version.Life, p.version.Revision}
	}
	return result
}

// Same native calculation for preflight and offline verification. No endpoint,
// mutable engine, timestamp renewal or arbitrary financial limit is involved.
func entryWorkingReserve(local []entryWorkingOrder, orders []broker.Order, cost execution.CostModel, leverage float64) (float64, error) {
	known := map[string]entryWorkingOrder{}
	for _, p := range local {
		if p.Status != statusWorking && p.Status != statusPartial {
			continue
		}
		if p.ID == "" {
			return 0, fmt.Errorf("invalid local working-order identity")
		}
		if _, exists := known[p.ID]; exists {
			return 0, fmt.Errorf("invalid local working-order identity")
		}
		known[p.ID] = p
	}
	seen := map[string]bool{}
	reserved := 0.
	for _, o := range orders {
		if o.ID == "" || seen[o.ID] || o.Shares <= 0 || o.FilledShares < 0 || o.FilledShares >= o.Shares || (o.Status != broker.StatusWorking && o.Status != broker.StatusPartial) {
			return 0, fmt.Errorf("invalid broker working-order identity or quantity")
		}
		seen[o.ID] = true
		p, ok := known[o.ID]
		if !ok || p.Ticker != o.Ticker || p.Buy != o.IsBuy || p.Shares != o.Shares || p.Filled != o.FilledShares {
			return 0, fmt.Errorf("broker and local working orders differ; reconcile first")
		}
		if o.Price <= 0 || !finiteReplay(o.Price) {
			return 0, fmt.Errorf("working-order reservation price unavailable")
		}
		if p.Buy || p.Short {
			n := o.Shares - o.FilledShares
			notional := float64(n) * o.Price
			_, fees := cost.TotalCost(o.Price, n, o.IsBuy)
			margin := notional
			if p.Short && !p.Buy {
				margin /= leverage
			}
			reserved += margin + math.Max(notional*.002, fees)
		}
		delete(known, o.ID)
	}
	if len(known) != 0 {
		return 0, fmt.Errorf("local working order missing at broker; reconcile first")
	}
	if !finiteReplay(reserved) {
		return 0, fmt.Errorf("invalid working-order reserve")
	}
	return reserved, nil
}

func entryStopRisk(a Action, equity float64, cfg risk.Config) error {
	if !a.IsBuy || a.Cover || a.Short || a.StopDist == 0 {
		return nil
	}
	if a.StopDist < 0 || !finiteReplay(a.StopDist) || !validFractionFlag(cfg.PerTradeRisk, false) || equity <= 0 || !finiteReplay(equity) {
		return fmt.Errorf("invalid entry stop risk inputs")
	}
	loss := float64(a.Shares) * (a.Price * a.StopDist)
	budget := equity * cfg.PerTradeRisk
	if loss <= 0 || !finiteReplay(loss) || loss-budget > math.Max(1e-8, budget*1e-12) {
		return fmt.Errorf("entry stop risk exceeds per-trade capital limit")
	}
	return nil
}
func (e *Engine) checkEntryStopRiskObserved(a Action, equity float64, observation *entryStopObservation) error {
	// Preserve the original unspecified/reduction fast path, without reading a
	// different config simply to fill optional evidence.
	if !a.IsBuy || a.Cover || a.Short || a.StopDist == 0 {
		if observation != nil {
			*observation = entryStopObservation{At: time.Now(), Allowed: true}
		}
		return nil
	}
	cfg := e.rk.Config()
	err := entryStopRisk(a, equity, cfg)
	if observation != nil {
		*observation = entryStopObservation{At: time.Now(), Config: cfg, Allowed: err == nil}
	}
	return err
}

func preflightRecordDigest(r entryPreflightRecord) (string, error) {
	r.Digest = ""
	raw, err := json.Marshal(r)
	return researchstore.Hash(raw), err
}

// Refuse symlinks/nonregular files, alias changes, partial writes and resource
// exhaustion before appending. Keep the existing Go 1.21 module contract.
func appendEntryPreflight(path string, record entryPreflightRecord) error {
	raw, err := json.Marshal(record)
	if err != nil || len(raw) > maxEntryPreflightBytes {
		return fmt.Errorf("entry preflight record unavailable or over budget")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	var f *os.File
	if os.IsNotExist(err) {
		f, err = openEntryPreflightFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR|os.O_APPEND)
	} else if err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("entry preflight journal must be a regular file")
		}
		f, err = openEntryPreflightFile(path, os.O_RDWR|os.O_APPEND)
	}
	if err != nil {
		return err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil {
		return err
	}
	if !actual.Mode().IsRegular() || info != nil && !os.SameFile(info, actual) || actual.Size()+int64(len(raw)+1) > maxEntryPreflightJournalBytes {
		return fmt.Errorf("entry preflight journal changed or exceeded budget")
	}
	if actual.Size() > 0 {
		last := []byte{0}
		if _, err := f.ReadAt(last, actual.Size()-1); err != nil || last[0] != '\n' {
			return fmt.Errorf("incomplete prior entry preflight record")
		}
	}
	raw = append(raw, '\n')
	n, err := f.Write(raw)
	if err != nil {
		return err
	}
	if n != len(raw) {
		return io.ErrShortWrite
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func (e *Engine) prepareEntryPreflight(ctx context.Context, a Action, request broker.OrderRequest, basis *brokerEntryEvidence) (*entryPreflightRecord, error) {
	if basis == nil || request.RequestID == "" || e.statePath == "" {
		return nil, nil
	} // explicitly unobserved legacy/reduction path
	if err := verifyEntryPreflight(basis.preflight); err != nil {
		e.mu.Lock()
		e.accountingHaltLocked("*", "original entry preflight unavailable or inconsistent")
		e.mu.Unlock()
		return nil, err
	}
	e.mu.Lock()
	adaptiveChecks := append([]adaptiveCapitalCheck(nil), basis.adaptiveChecks...)
	financialChecks := append([]entryEvidenceCheck(nil), basis.checks...)
	e.mu.Unlock()
	if err := verifyAdaptiveCapitalChecks(basis.preflight, adaptiveChecks, financialChecks); err != nil {
		e.HoldNewEntries("original adaptive capital observation unavailable")
		return nil, err
	}
	link := decisionLink(ctx)
	r := &entryPreflightRecord{Schema: entryAdaptivePreflightRecordSchema, Request: request, At: time.Now().UTC(), Phase: "prepared", Preflight: basis.preflight, CycleID: link.CycleID, ActionID: link.ActionID}
	e.mu.Lock()
	r.AccountingChecks = append([]accountingControlRead(nil), basis.accountingChecks...)
	e.mu.Unlock()
	if len(r.AccountingChecks) > 0 {
		required := true
		_, adapter := e.br.(broker.ContextOrderBroker)
		r.AccountingRequired, r.AccountingAdapterGuardRequired = &required, &adapter
	}
	if err := verifyAccountingPrepared(*r); err != nil {
		e.HoldNewEntries("original independent hold preparation unavailable")
		return nil, err
	}
	if e.cfg.KellyCap {
		if basis.kellyIssue != "" || verifyKellyEntryChecks(basis.preflight, basis.kellySources, basis.kellyChecks) != nil {
			e.HoldNewEntries("original Kelly capital observation unavailable")
			return nil, fmt.Errorf("original Kelly capital observation unavailable")
		}
		required := true
		_, adapterGuard := e.br.(broker.ContextOrderBroker)
		r.Schema, r.KellyRequired, r.KellyAdapterGuardRequired = entryKellyPreflightRecordSchema, &required, &adapterGuard
		r.KellySources, r.KellyChecks = copyKellySources(basis.kellySources), append([]kellyEntryCheck(nil), basis.kellyChecks...)
	}
	if e.decisionAudit != nil {
		r.CodeID = e.decisionAudit.journal.codeID
	}
	var err error
	r.Digest, err = preflightRecordDigest(*r)
	if err == nil {
		err = appendEntryPreflight(e.statePath+".entry-preflights.jsonl", *r)
	}
	if err != nil {
		e.mu.Lock()
		e.accountingHaltLocked("*", "cannot retain original entry preflight")
		e.mu.Unlock()
		return nil, err
	}
	return r, nil
}
func (e *Engine) finishEntryPreflight(prepared *entryPreflightRecord, basis *brokerEntryEvidence, called bool, at time.Time, response *broker.Order, callErr error) {
	if prepared == nil {
		return
	}
	r := entryPreflightRecord{Schema: prepared.Schema, CodeID: prepared.CodeID, CycleID: prepared.CycleID, ActionID: prepared.ActionID, Request: prepared.Request, At: time.Now().UTC(), Phase: "concluded", Previous: prepared.Digest, AdapterCalled: called, ResponseAt: at, Response: response, Outcome: "not_dispatched"}
	r.AccountingRequired, r.AccountingAdapterGuardRequired = prepared.AccountingRequired, prepared.AccountingAdapterGuardRequired
	if prepared.Schema == entryKellyPreflightRecordSchema {
		r.KellyRequired, r.KellyAdapterGuardRequired = prepared.KellyRequired, prepared.KellyAdapterGuardRequired
		r.KellySources, r.KellyChecks = copyKellySources(basis.kellySources), append([]kellyEntryCheck(nil), basis.kellyChecks...)
	}
	if called {
		var unsent *broker.UnsentSubmissionError
		var uncertain *broker.UncertainExecutionError
		switch {
		case errors.As(callErr, &unsent):
			r.Outcome = "adapter_guard_unsent"
		case errors.As(callErr, &uncertain):
			r.Outcome = "uncertain_adapter_result"
		case callErr != nil:
			r.Outcome = "adapter_rejected"
		default:
			r.Outcome = "adapter_returned_ok"
		}
	}
	e.mu.Lock()
	r.Checks = append([]entryEvidenceCheck(nil), basis.checks...)
	r.AdaptiveChecks = append([]adaptiveCapitalCheck(nil), basis.adaptiveChecks...)
	r.AccountingChecks = append([]accountingControlRead(nil), basis.accountingChecks...)
	r.Issue = basis.captureIssue
	e.mu.Unlock()
	if basis.kellyIssue != "" {
		r.Issue = basis.kellyIssue
	}
	if prepared.Schema == entryKellyPreflightRecordSchema {
		_, replayErr := verifyKellyPreflightPair(*prepared, r)
		if replayErr != nil || basis.kellyIssue != "" {
			if r.Issue == "" {
				r.Issue = "original_final_kelly_observation_invalid"
			}
			e.HoldNewEntries("original final Kelly checks unavailable; execution amounts preserved")
		}
	}
	if _, checkErr := verifyAccountingPreflightPair(*prepared, r); checkErr != nil {
		if r.Issue == "" {
			r.Issue = "original_final_accounting_checks_invalid"
		}
		e.HoldNewEntries("original final independent hold checks unavailable; preserve execution amounts")
	}
	var err error
	r.Digest, err = preflightRecordDigest(r)
	if err == nil {
		err = appendEntryPreflight(e.statePath+".entry-preflights.jsonl", r)
	}
	if err != nil {
		e.mu.Lock()
		e.accountingHaltLocked("*", "cannot retain final entry checks; financial fills must still be accounted")
		e.mu.Unlock()
	}
}

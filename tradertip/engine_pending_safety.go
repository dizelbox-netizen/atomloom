package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"tradertip/internal/proactive"
	"tradertip/internal/trades"
)

// Validate local financial watermarks before any consumer treats them as
// capacity, fills or actionable intent. Legacy zero notional/fee is unknown,
// not invented evidence. Do not infer broker execution from this validation.
func pendingStateError(p *PendingOrder) error {
	if p == nil {
		return fmt.Errorf("missing pending order row")
	}
	if !validDecisionCorrelation(decisionCorrelation{p.CycleID, p.DecisionActionID}) {
		return fmt.Errorf("invalid pending decision origin")
	}
	if p.pilotFlags != 0 && (p.pilotFlags&pilotClassified == 0 || p.pilotFlags&^(allPilotFlags|pilotClassified) != 0) {
		return fmt.Errorf("invalid pending pilot classification")
	}
	active := p.Status == statusWorking || p.Status == statusPartial
	proposed := p.Status == statusProposed
	if p.statusReadPending && !active {
		return fmt.Errorf("status read pending for an inactive order")
	}
	if !active && !proposed && p.Status != statusFilled && p.Status != statusCanceled && p.Status != statusError {
		return fmt.Errorf("unknown pending order status")
	}
	for _, v := range []float64{p.Price, p.StopDist, p.FilledNotional, p.FilledCommission, p.ProactMul} {
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("invalid pending order monetary value")
		}
	}
	if notional := p.Price * float64(p.Shares); math.IsNaN(notional) || math.IsInf(notional, 0) {
		return fmt.Errorf("pending order notional overflow")
	}
	if active || proposed {
		if strings.TrimSpace(p.Ticker) == "" || p.Shares <= 0 || p.Filled < 0 || p.Filled > p.Shares {
			return fmt.Errorf("invalid pending order ticker or quantity")
		}
		if active && strings.TrimSpace(p.OrderID) == "" {
			return fmt.Errorf("active pending order has no broker ID")
		}
		if proposed && (p.OrderID != "" || p.Filled != 0 || p.FilledNotional != 0 || p.FilledCommission != 0) {
			return fmt.Errorf("unsubmitted proposal contains broker execution")
		}
	}
	return nil
}

// Caller holds mu. Preserve the source row, and latch the existing durable
// account hold. Readers must neither panic nor turn damaged state into cash.
func (e *Engine) pendingUsableLocked(p *PendingOrder) bool {
	if err := pendingStateError(p); err != nil {
		e.accountingHaltLocked("*", "invalid pending state: "+err.Error())
		if p != nil && p.Ticker != "" && (p.Status == statusWorking || p.Status == statusPartial || p.OrderID != "") && !e.uncertainTickers[p.Ticker] {
			e.uncertainExecutionLocked(p.Ticker, "invalid pending order state")
		}
		return false
	}
	return true
}

func (e *Engine) checkPendingStateLocked() error {
	if e.pendingCheckpointIssue != "" {
		return fmt.Errorf("pending checkpoint requires review: %s", e.pendingCheckpointIssue)
	}
	local, brokerIDs := map[string]bool{}, map[string]bool{}
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			return fmt.Errorf("invalid pending state; reconcile before order processing")
		}
		active := p.Status == statusWorking || p.Status == statusPartial || p.Status == statusProposed
		if !active {
			continue
		}
		if p.ID != "" && local[p.ID] || p.OrderID != "" && brokerIDs[p.OrderID] {
			e.accountingHaltLocked("*", "duplicate local or broker pending order identity")
			return fmt.Errorf("duplicate pending identity; reconcile before order processing")
		}
		if p.ID != "" {
			local[p.ID] = true
		}
		if p.OrderID != "" {
			brokerIDs[p.OrderID] = true
		}
	}
	return nil
}

// Owned display-only copy. Invalid rows remain visible, without a confirmable
// revision. Non-finite numbers cannot be JSON encoded: explicitly mark their
// display as unavailable, keeping the original in memory/checkpoint untouched.
func (e *Engine) pendingViewLocked(p *PendingOrder, index int, selectionErr error) *PendingOrder {
	if p == nil {
		e.pendingUsableLocked(p)
		return &PendingOrder{ID: fmt.Sprintf("invalid-pending-%d", index), Status: statusError, StateIssue: "Повреждённая запись заявки: требуется сверка с брокером"}
	}
	cp := *p
	cp.ProactExit = proactive.CopyEntryExit(p.ProactExit)
	cp.EntryDecision = trades.CopyEntryDecision(p.EntryDecision)
	cp.Strats = append([]float64(nil), p.Strats...)
	if e.pendingUsableLocked(p) {
		cp.Revision = proposalRevision(p)
		if p.Status == statusProposed && cp.Revision == "" {
			cp.StateIssue = "Некорректные параметры предложения: требуется сверка"
			e.accountingHaltLocked("*", "pending proposal metadata cannot be encoded")
		}
	} else {
		cp.Revision = ""
		cp.StateIssue = "Повреждённое состояние заявки: требуется сверка с брокером"
	}
	if cp.StateIssue == "" && e.stalePositionExitProposalLocked(p) {
		cp.Status, cp.Revision, cp.ErrMsg = statusCanceled, "", stalePositionProposal
	}
	if cp.Status == statusProposed && !localExitProposal(p) {
		if p.PortfolioSelectionID != e.portfolioSelectionID() {
			cp.Status, cp.Revision, cp.ErrMsg = statusCanceled, "", stalePortfolioProposal
		} else if selectionErr != nil {
			cp.Status, cp.Revision, cp.ErrMsg = statusCanceled, "", selectionErr.Error()
		}
	}
	if cp.Status == statusProposed && p.legacyPilotEntry {
		cp.Status, cp.Revision, cp.ErrMsg = statusCanceled, "", legacyPilotProposal
	}
	if _, err := json.Marshal(&cp); err != nil {
		e.accountingHaltLocked("*", "pending order cannot be encoded for display")
		cp.Revision = ""
		cp.StateIssue = "Некорректные значения заявки: числовая оценка недоступна; требуется сверка с брокером"
		cp.Price, cp.StopDist, cp.FilledNotional, cp.FilledCommission, cp.ProactMul = 0, 0, 0, 0, 0
		cp.EntryDecision, cp.ProactExit, cp.Strats = nil, nil, nil
	}
	return &cp
}

// Keep confirmation identities stable across repeated restore and advance the
// allocator beyond both checkpoint and in-memory IDs. Older working rows may
// have no local ID; their nonempty broker ID still prevents duplication.
func (e *Engine) observePendingIDLocked(id string) {
	if strings.HasPrefix(id, "ord") {
		number, namespace, qualified := strings.Cut(strings.TrimPrefix(id, "ord"), "-")
		if qualified && !validPositionRunID(namespace) {
			return
		}
		if n, err := strconv.Atoi(number); err == nil && n > e.nextOrdID && n < int(^uint(0)>>1) {
			e.nextOrdID = n
		}
	}
}

// A terminal row may be intentionally absent from the checkpoint. Qualify new
// IDs with the existing random runtime identity so a restart cannot reuse its
// local handle even when the old ordinal high-water mark is no longer known.
// Restored IDs stay unchanged; clients must treat all handles as opaque strings.
func (e *Engine) nextPendingIDLocked() string {
	if !e.positionSigner.ready || e.nextOrdID == int(^uint(0)>>1) {
		e.pendingCheckpointIssue = "runtime order identity unavailable"
		e.accountingHaltLocked("*", e.pendingCheckpointIssue)
		return "unavailable-order-identity"
	}
	e.nextOrdID++
	return fmt.Sprintf("ord%d-%s", e.nextOrdID, e.positionSigner.prefix)
}

func pendingCheckpointRow(p *PendingOrder) pendingOrderJSON {
	return pendingOrderJSON{
		PilotFlags: p.pilotFlags, StatusReadPending: p.statusReadPending,
		CycleID: p.CycleID, DecisionActionID: p.DecisionActionID,
		ProactExit:     proactive.CopyEntryExit(p.ProactExit),
		ExitIntentID:   p.ExitIntentID,
		PositionLifeID: p.PositionLifeID, Trial: p.Trial,
		ExecutionType: p.ExecutionType,
		ID:            p.ID, Created: p.Created, Ticker: p.Ticker, IsBuy: p.IsBuy,
		Short: p.Short, Cover: p.Cover, Shares: p.Shares, Price: p.Price, StopDist: p.StopDist,
		Reason: p.Reason, Filled: p.Filled, FilledNotional: p.FilledNotional, Status: p.Status, Protect: p.Protect,
		FilledCommission: p.FilledCommission, FeeSource: p.FeeSource,
		Updated: p.Updated, OrderID: p.OrderID, ErrMsg: p.ErrMsg,
		Strategy: p.Strategy, Strats: p.Strats, ProactMCID: p.ProactMCID, ProactBranch: p.ProactBranch, ProactMul: p.ProactMul,
		EntryDecision: trades.CopyEntryDecision(p.EntryDecision), PolicyID: p.PolicyID, PolicyContextID: p.PolicyContextID,
		PortfolioSelectionID: p.PortfolioSelectionID,
	}
}

func samePendingCheckpointRow(a, b pendingOrderJSON) bool {
	x, err := json.Marshal(a)
	if err != nil {
		return false
	}
	y, err := json.Marshal(b)
	return err == nil && bytes.Equal(x, y)
}

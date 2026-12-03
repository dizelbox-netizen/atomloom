package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/broker"
)

var errWorkingEntryCancellation = errors.New("working entry cancellation")
var errPositionAwaitingOrderStatus = errors.New("сверка позиции отложена до ответа брокера по заявке")

func retryableCycleAccountRead(err error) bool {
	return errors.Is(err, broker.ErrAccountSnapshotStale) || errors.Is(err, errPositionAwaitingOrderStatus) || transientBrokerReadError(err)
}

// Local submissions/cancellations cannot interleave with the fill/position
// observation. Remote executions still can: reconcile compares, never consumes
// their quantity from a position snapshot in place of an attributed fill.
func (e *Engine) readReconciledAccount(ctx context.Context) (broker.AccountSnapshot, error) {
	return e.readReconciledAccountObserved(ctx, nil)
}

func (e *Engine) readReconciledAccountObserved(ctx context.Context, observed **cycleAccountObservation) (broker.AccountSnapshot, error) {
	started := time.Now()
	if err := e.orderMu.LockContext(ctx); err != nil {
		return broker.AccountSnapshot{}, err
	}
	defer e.orderMu.Unlock()
	return e.readReconciledAccountSerial(ctx, observed, started)
}

// Keep the order status, reconciled capital and cancellation under one order
// boundary. Fills and new valuations can tighten the limits on working entries.
func (e *Engine) readCycleAccount(ctx context.Context, observed **cycleAccountObservation, clock func() time.Time, retryUntil time.Time) (broker.AccountSnapshot, error) {
	started := time.Now()
	if err := e.orderMu.LockContext(ctx); err != nil {
		return broker.AccountSnapshot{}, err
	}
	defer e.orderMu.Unlock()
	snapshot, err := e.readReconciledAccountSerial(ctx, observed, started)
	// A transient read can fail while the current Sandbox M5 is still fresh.
	// Repeat reconciliation once on a flat account, before any cancellation.
	if !retryUntil.IsZero() && ctx.Err() == nil && retryableCycleAccountRead(err) &&
		!e.busyTrading() && !e.requiresReconciliation() && time.Now().Before(retryUntil) {
		retry, cancel := context.WithDeadline(ctx, retryUntil)
		snapshot, err = e.readReconciledAccountSerial(retry, observed, time.Now())
		cancel()
	}
	for err == nil && e.hasActiveWorkingEntries() {
		state, riskErr := e.updateRiskCheckpointObserved(snapshot, time.Now(), nil)
		if riskErr != nil {
			return broker.AccountSnapshot{}, riskErr
		}
		riskHold := ""
		if state.Halted {
			riskHold = state.HaltReason
			if riskHold == "" {
				riskHold = "контур риска приостановил входы"
			}
		} else if plan := e.cfg.Proactive; plan != nil {
			riskHold = plan.WorkingEntryRiskReason()
		}
		selectionErr := e.checkPortfolioSelection()
		now := clock()
		scale := 1.0
		if ad := e.adaptiveSource(); ad != nil && ad.Enabled() {
			ad.onDayStart(now)
			scale = ad.scale()
		}
		limits := e.rk.Config()
		cancelled, cancelErr := e.cancelSelectedOrdersSerial(ctx, func(p *PendingOrder) (string, bool) {
			if !e.activeWorkingEntryLocked(p) {
				return "", false
			}
			reason := e.workingEntryCancellationReasonLocked(p, now, selectionErr)
			if reason == "" && riskHold != "" {
				reason = "снята — " + riskHold
			}
			if reason == "" {
				reason = e.workingEntryCapitalCancellationLocked(p, snapshot, scale, limits)
			}
			return reason, reason != ""
		}, false)
		if cancelErr != nil {
			return broker.AccountSnapshot{}, fmt.Errorf("%w: %w", errWorkingEntryCancellation, cancelErr)
		}
		if cancelled == 0 {
			break
		}
		// A fill during cancellation can change the limits for other orders.
		snapshot, err = e.readReconciledAccountSerial(ctx, observed, time.Now())
	}
	return snapshot, err
}

// Caller holds orderMu through any state update that uses this snapshot.
func (e *Engine) readReconciledAccountSerial(ctx context.Context, observed **cycleAccountObservation, started time.Time) (broker.AccountSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return broker.AccountSnapshot{}, err
	}
	if e.needsWorkingOrderSync() {
		readCtx, cancel, err := engineOperationContext(ctx)
		if err != nil {
			return broker.AccountSnapshot{}, err
		}
		err = e.syncWorkingSerial(readCtx)
		cancel()
		if err != nil {
			return broker.AccountSnapshot{}, fmt.Errorf("повторная сверка рабочих заявок: %w", err)
		}
	}
	observe := func() (broker.AccountSnapshot, error) {
		if err := ctx.Err(); err != nil {
			return broker.AccountSnapshot{}, err
		}
		snapshot, err := broker.ReadAccountSnapshotContext(ctx, e.br)
		if err != nil {
			return broker.AccountSnapshot{}, err
		}
		if selected, ok := e.br.(interface{ SelectedAccountID() string }); ok && snapshot.AccountID != "" && snapshot.AccountID != selected.SelectedAccountID() {
			return broker.AccountSnapshot{}, fmt.Errorf("broker snapshot belongs to a different account")
		}
		return snapshot, nil
	}
	previous := e.workingPositionBasis()
	e.refreshWorkingSerial(ctx)
	snapshot, err := observe()
	if err != nil {
		return broker.AccountSnapshot{}, err
	}
	advances, lagging := e.pendingPositionRefresh(snapshot.Positions, previous)
	retryAccount := lagging
	if len(advances) > 0 {
		// The account RPC can observe fills that posted after the preceding order RPC.
		requests := make(map[string]broker.OrderRequest, len(advances))
		for _, advance := range advances {
			for _, p := range advance.orders {
				requests[p.OrderID] = broker.OrderRequest{Ticker: p.Ticker, IsBuy: p.IsBuy, Shares: p.Shares}
			}
		}
		e.refreshWorkingOrdersSerial(ctx, requests)
		retryAccount = retryAccount || e.confirmedPositionAdvances(advances)
	}
	if retryAccount {
		snapshot, err = observe()
		if err != nil {
			return broker.AccountSnapshot{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return broker.AccountSnapshot{}, err
	}
	if err := e.reconcile(snapshot.Positions); err != nil {
		return broker.AccountSnapshot{}, err
	}
	e.mu.Lock()
	repairReadHold := len(e.accountingIssues) == 1 && e.accountingIssues["*"] == sandboxWorkingReadHold
	e.mu.Unlock()
	if repairReadHold && len(snapshot.Positions) == 0 && snapshot.BlockedCash == 0 {
		fresh, err := e.reconcileStartupReadSerial(ctx, snapshot.AccountID)
		if err != nil {
			return broker.AccountSnapshot{}, fmt.Errorf("повторная сверка после сбоя чтения заявок Sandbox: %w", err)
		}
		snapshot = fresh
	}
	if observed != nil {
		*observed = e.accountCycleObservation(snapshot, started)
		e.decisionAudit.activeSegment().prepareOpening(e.statePath, *observed)
	}
	return snapshot, nil
}

type pendingPositionAdvance struct {
	orders   []*PendingOrder
	target   int
	increase bool
}

type positionObservationBasis struct {
	quantity int
	average  float64
}

func (p positionObservationBasis) matches(observed broker.Position) bool {
	return p.quantity == observed.Qty && (observed.Qty == 0 || math.Abs(p.average-observed.AvgPrice) <= .01)
}

func (e *Engine) observesDetailedOrders() bool {
	if _, native := e.br.(broker.ContextDetailedOrderBroker); !native {
		_, detailed := e.br.(detailedOrderBroker)
		return detailed
	}
	return true
}

// Capture the position basis before polling known working orders. The order
// lock keeps the basis and the following refresh in the same local sequence.
func (e *Engine) workingPositionBasis() map[string]positionObservationBasis {
	if !e.observesDetailedOrders() {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var basis map[string]positionObservationBasis
	for _, order := range e.pending {
		if order == nil || order.OrderID == "" || order.Status != statusWorking && order.Status != statusPartial ||
			pendingStateError(order) != nil || e.orderUncertainBeyondStatusReadLocked(order.Ticker) {
			continue
		}
		position, known := e.ledger[order.Ticker]
		if known && position == nil {
			continue
		}
		if basis == nil {
			basis = make(map[string]positionObservationBasis)
		}
		value := positionObservationBasis{}
		if known {
			value = positionObservationBasis{quantity: position.qty, average: position.avg}
		}
		basis[order.Ticker] = value
	}
	return basis
}

// Each discrepancy must match either the basis before the just-confirmed
// execution or possible fills of known working orders in the same direction.
// Only attributed fills and a second broker snapshot can clear the discrepancy.
func (e *Engine) pendingPositionRefresh(positions []broker.Position, before map[string]positionObservationBasis) ([]pendingPositionAdvance, bool) {
	if !e.observesDetailedOrders() || e.fillRecoveryBlocked() {
		return nil, false
	}
	observed, valid := indexPositionObservation(positions)
	if !valid {
		return nil, false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	type quantityChange struct{ before, after int }
	changes := make(map[string]quantityChange, len(observed))
	for ticker, p := range observed {
		changes[ticker] = quantityChange{after: p.Qty}
	}
	lagging := false
	for ticker, p := range e.ledger {
		if p == nil {
			return nil, false
		}
		remote := observed[ticker]
		if p.qty == remote.Qty {
			if remote.Qty != 0 && math.Abs(p.avg-remote.AvgPrice) > .01 {
				return nil, false
			}
			delete(changes, ticker)
			continue
		}
		if prior, ok := before[ticker]; ok && prior.matches(remote) && !e.orderUncertainLocked(ticker) {
			lagging = true
			delete(changes, ticker)
			continue
		}
		changes[ticker] = quantityChange{before: p.qty, after: remote.Qty}
	}
	if len(changes) == 0 {
		return nil, lagging
	}
	orders := make(map[string][]*PendingOrder, len(changes))
	for _, p := range e.pending {
		if p == nil || p.Status != statusWorking && p.Status != statusPartial {
			continue
		}
		change, needed := changes[p.Ticker]
		if !needed {
			continue
		}
		if p.IsBuy != (change.after > change.before) || e.orderUncertainBeyondStatusReadLocked(p.Ticker) || pendingStateError(p) != nil {
			return nil, false
		}
		orders[p.Ticker] = append(orders[p.Ticker], p)
	}
	advances := make([]pendingPositionAdvance, 0, len(changes))
	for ticker, change := range changes {
		// The difference can be wider than int for signed position quantities.
		increase := change.after > change.before
		unexplained := uint(change.after) - uint(change.before)
		if !increase {
			unexplained = uint(change.before) - uint(change.after)
		}
		for _, p := range orders[ticker] {
			remaining := uint(p.Shares - p.Filled)
			if remaining >= unexplained {
				unexplained = 0
				break
			}
			unexplained -= remaining
		}
		if unexplained != 0 {
			return nil, false
		}
		advances = append(advances, pendingPositionAdvance{orders: orders[ticker], target: change.after, increase: increase})
	}
	return advances, lagging
}

func (e *Engine) confirmedPositionAdvances(advances []pendingPositionAdvance) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, advance := range advances {
		ticker := advance.orders[0].Ticker
		position := e.ledger[ticker]
		if position == nil || e.orderUncertainLocked(ticker) ||
			advance.increase && position.qty < advance.target || !advance.increase && position.qty > advance.target {
			return false
		}
	}
	return true
}

func indexPositionObservation(ps []broker.Position) (map[string]broker.Position, bool) {
	observed := make(map[string]broker.Position, len(ps))
	for _, p := range ps {
		_, duplicate := observed[p.Ticker]
		if strings.TrimSpace(p.Ticker) == "" || duplicate || p.Qty == 0 || p.Qty == -int(^uint(0)>>1)-1 ||
			p.AvgPrice <= 0 || math.IsNaN(p.AvgPrice) || math.IsInf(p.AvgPrice, 0) || math.IsInf(float64(p.Qty)*p.AvgPrice, 0) {
			return nil, false
		}
		observed[p.Ticker] = p
	}
	return observed, true
}

// Caller holds e.mu and fillMu. Validate the full list before changing any
// position. Known positions (including flat tombstones) are an execution ledger,
// not a cache of the last endpoint response.
func (e *Engine) reconcilePositionsLocked(ps []broker.Position) error {
	observed, valid := indexPositionObservation(ps)
	if !valid {
		e.uncertainExecutionLocked("*", "invalid position observation")
		e.recordPositionObservationLocked(ps, "invalid or duplicate position")
		return fmt.Errorf("invalid or duplicate position observation; ledger unchanged")
	}
	active, awaitingStatus := map[string]bool{}, map[string]bool{}
	for _, p := range e.pending {
		if p == nil {
			e.uncertainExecutionLocked("*", "invalid local pending state during position observation")
			return fmt.Errorf("invalid local pending state")
		}
		if p.Status == statusWorking || p.Status == statusPartial {
			active[p.Ticker] = true
			if p.statusReadPending {
				awaitingStatus[p.Ticker] = true
			}
		}
	}
	disputed, deferred := false, false
	for _, p := range ps {
		lp, known := e.ledger[p.Ticker]
		if known && lp == nil {
			e.uncertainExecutionLocked("*", "invalid local ledger during position observation")
			disputed = true
			continue
		}
		if known && lp.qty == p.Qty && math.Abs(lp.avg-p.AvgPrice) <= .01 {
			continue
		}
		if awaitingStatus[p.Ticker] {
			// The portfolio can include a fill before we can attribute it.
			deferred = true
			continue
		}
		if known {
			e.recordPositionDiscrepancyLocked(p.Ticker, lp, p.Qty, p.AvgPrice)
			disputed = true
		} else if active[p.Ticker] || e.orderUncertainLocked(p.Ticker) {
			// This may be an entry already sent by us, still missing from the
			// fill endpoint. Importing it would consume that entry twice.
			e.recordPositionDiscrepancyLocked(p.Ticker, &ledgerPos{}, p.Qty, p.AvgPrice)
			disputed = true
		}
	}
	for ticker, lp := range e.ledger {
		if lp == nil {
			e.uncertainExecutionLocked("*", "invalid local ledger during position observation")
			disputed = true
			continue
		}
		if _, ok := observed[ticker]; !ok && lp.qty != 0 {
			if awaitingStatus[ticker] {
				deferred = true
				continue
			}
			e.recordPositionDiscrepancyLocked(ticker, lp, 0, 0)
			disputed = true
		}
	}
	if disputed {
		e.recordPositionObservationLocked(ps, "position snapshot differs from attributed executions")
		return fmt.Errorf("position snapshot requires execution reconciliation; ledger unchanged")
	}
	if deferred {
		return errPositionAwaitingOrderStatus
	}
	for _, p := range ps {
		if _, known := e.ledger[p.Ticker]; !known {
			// Persist the complete import before changing any ledger row.
			if err := e.recordPositionObservationLocked(ps, "external holdings imported with unknown entry history"); err != nil {
				return err
			}
			break
		}
	}
	for _, p := range ps {
		if _, known := e.ledger[p.Ticker]; known {
			continue
		}
		// Only an entirely unknown external holding can be imported. Its
		// entry costs/features are unknown; block additions, permit verified
		// reductions through the existing common order boundary.
		opened := p.Qty
		if opened < 0 {
			opened = -opened
		}
		e.accountingHaltLocked(p.Ticker, "imported holding has no attributed entry history or verified entry fees")
		e.ledger[p.Ticker] = &ledgerPos{qty: p.Qty, opened: opened, avg: p.AvgPrice, commissionEstimated: true}
		e.positionChangedLocked(p.Ticker, 0, p.Qty)
	}
	return nil
}

// Preserve the whole rejected observation as evidence; numbers are strings so
// a malformed numeric response cannot prevent recording the reason for a hold.
func (e *Engine) recordPositionObservationLocked(ps []broker.Position, reason string) error {
	if e.statePath == "" {
		return nil
	}
	type position struct {
		Ticker  string `json:"ticker"`
		Qty     int    `json:"qty"`
		Average string `json:"average"`
	}
	positions := make([]position, 0, len(ps))
	for _, p := range ps {
		positions = append(positions, position{p.Ticker, p.Qty, strconv.FormatFloat(p.AvgPrice, 'g', -1, 64)})
	}
	local := make([]position, 0, len(e.ledger))
	for ticker, p := range e.ledger {
		if p != nil {
			local = append(local, position{ticker, p.qty, strconv.FormatFloat(p.avg, 'g', -1, 64)})
		}
	}
	sort.Slice(local, func(i, j int) bool { return local[i].Ticker < local[j].Ticker })
	err := appendAccountingJSON(e.statePath+".position-observations.jsonl", struct {
		Version  int        `json:"version"`
		At       time.Time  `json:"observed_at"`
		Reason   string     `json:"reason"`
		Local    []position `json:"local"`
		Observed []position `json:"observed"`
	}{1, time.Now().UTC(), reason, local, positions})
	if err != nil {
		e.uncertainExecutionLocked("*", "cannot preserve position observation")
		return fmt.Errorf("cannot persist position observation: %w", err)
	}
	return nil
}

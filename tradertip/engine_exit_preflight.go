package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"tradertip/internal/broker"
)

var errReductionReadUnavailable = errors.New("сокращение отложено из-за временной недоступности сверки с брокером")
var errReductionOrderSettled = errors.New("брокер подтвердил состояние связанной заявки, позиция пересчитана")

type exitOrderRecheck struct {
	order *PendingOrder
	// Zero means the order was absent from the list and needs a terminal state.
	listedFill int
}

// Only call this for a read or a preflight deadline. A transport failure from
// a cancellation or order submission can carry an unknown execution outcome.
func transientBrokerReadError(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	switch status.Code(err) {
	case codes.Unavailable, codes.DeadlineExceeded, codes.Canceled, codes.ResourceExhausted:
		return true
	}
	return false
}

func reductionReadError(a Action, err error) error {
	if a.ExitIntentID != "" && transientBrokerReadError(err) {
		return fmt.Errorf("%w: %w", errReductionReadUnavailable, err)
	}
	return err
}

// Called under orderMu, before cancellations and again before submission.
// The first observation may contain fills that a subsequent confirmed cancel
// accounts for. The final observation must match the consumed fill watermark.
func (e *Engine) verifyExitOrderSet(a Action, exact bool) ([]broker.Order, error) {
	return e.verifyExitOrderSetContext(context.Background(), a, exact)
}

func (e *Engine) verifyExitOrderSetContext(ctx context.Context, a Action, exact bool) ([]broker.Order, error) {
	started := time.Now()
	orders, err := broker.ReadWorkingOrders(ctx, e.br)
	if a.ExitIntentID != "" && sandboxWorkingReadUnavailable(e.br, err) {
		return nil, fmt.Errorf("%w: %w", errReductionReadUnavailable, err)
	}
	err = reductionReadError(a, err)
	if errors.Is(err, errReductionReadUnavailable) {
		return nil, err
	}
	if err == nil {
		// Apply the same retrieval-age bound used for account observations.
		err = (broker.AccountSnapshot{RetrievedAt: started}).Validate(time.Now())
	}
	rechecks, err := e.compareExitOrderSet(a, exact, orders, err)
	if err != nil {
		return nil, err
	}
	if len(rechecks) == 0 {
		return orders, nil
	}
	for _, check := range rechecks {
		if err := e.confirmExitOrder(ctx, a, check); err != nil {
			return nil, err
		}
	}
	// The action was sized before these observations. The next
	// cycle derives the remaining reduction from the checkpointed position.
	return nil, errReductionOrderSettled
}

func (e *Engine) compareExitOrderSet(a Action, exact bool, orders []broker.Order, readErr error) ([]exitOrderRecheck, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	reject := func(cause error, p *PendingOrder, raw *broker.Order) ([]exitOrderRecheck, error) {
		if p == nil {
			p = &PendingOrder{Ticker: a.Ticker, IsBuy: a.IsBuy, Shares: a.Shares}
		}
		e.recordRejectedObservationLocked(p, submittedObservation(raw), "exit_preflight", cause, raw)
		e.uncertainExecutionLocked(a.Ticker, "exit working-order verification: "+cause.Error())
		return nil, cause
	}
	if readErr != nil {
		return reject(fmt.Errorf("cannot verify exit working orders: %w", readErr), nil, nil)
	}
	local := map[string]*PendingOrder{}
	for _, p := range e.pending {
		if p == nil {
			return reject(fmt.Errorf("invalid local order state"), nil, nil)
		}
		if p.Ticker != a.Ticker || (p.Status != statusWorking && p.Status != statusPartial) {
			continue
		}
		if p.OrderID == "" || local[p.OrderID] != nil {
			return reject(fmt.Errorf("invalid local exit order identity"), p, nil)
		}
		local[p.OrderID] = p
	}
	seen := make(map[string]bool, len(orders))
	canRecheck := a.ExitIntentID != "" && e.observesDetailedOrders() && !e.fillCheckpoint.blocked
	var rechecks []exitOrderRecheck
	for i := range orders {
		o := &orders[i]
		os := &broker.OrderState{Status: o.Status, FilledShares: o.FilledShares, Price: o.FilledPrice, Commission: o.Commission}
		st, validationErr := checkedEngineObservation(&PendingOrder{Shares: o.Shares}, os)
		if validationErr == nil && (strings.TrimSpace(o.ID) == "" || strings.TrimSpace(o.Ticker) == "" || seen[o.ID] ||
			o.FilledShares >= o.Shares || (st != statusWorking && st != statusPartial) ||
			o.Price < 0 || math.IsNaN(o.Price) || math.IsInf(o.Price, 0)) {
			validationErr = fmt.Errorf("invalid or duplicate broker exit order")
		}
		if validationErr != nil {
			return reject(validationErr, nil, o)
		}
		seen[o.ID] = true
		if o.Ticker != a.Ticker {
			continue
		}
		p := local[o.ID]
		if p == nil || p.Ticker != o.Ticker || p.IsBuy != o.IsBuy || p.Shares != o.Shares ||
			(p.ExecutionType != "" && o.ExecutionType != "" && p.ExecutionType != o.ExecutionType) {
			return reject(fmt.Errorf("external or changed order conflicts with exit; reconciliation required"), p, o)
		}
		if _, err := checkedEngineObservation(p, os); err != nil {
			return reject(err, p, o)
		}
		if exact && p.Filled != o.FilledShares {
			if !canRecheck {
				return reject(fmt.Errorf("new unconsumed executions before exit"), p, o)
			}
			rechecks = append(rechecks, exitOrderRecheck{order: p, listedFill: o.FilledShares})
		}
		delete(local, o.ID)
	}
	if len(local) > 0 && !canRecheck {
		return reject(fmt.Errorf("local active exit orders missing at broker"), nil, nil)
	}
	for _, p := range local {
		rechecks = append(rechecks, exitOrderRecheck{order: p})
	}
	sort.Slice(rechecks, func(i, j int) bool { return rechecks[i].order.OrderID < rechecks[j].order.OrderID })
	return rechecks, nil
}

// Called under orderMu. The active list can reveal a change, but accounting uses
// the addressed broker observation and rejects a cumulative fill below the list.
func (e *Engine) confirmExitOrder(ctx context.Context, a Action, check exitOrderRecheck) error {
	p := check.order
	observed, err := e.readOrderStateContext(ctx, p.OrderID)
	if err == nil {
		return e.applyPreflightFillObservation(p, observed, check.listedFill)
	}
	err = reductionReadError(a, err)
	if errors.Is(err, errReductionReadUnavailable) {
		return err
	}
	e.mu.Lock()
	e.rejectOrderObservationLocked(p, nil, "exit_preflight", err)
	e.mu.Unlock()
	return fmt.Errorf("cannot confirm exit order %s: %w", p.OrderID, err)
}

func (e *Engine) checkBrokerReduction(a Action, held int) error {
	return e.checkBrokerReductionContext(context.Background(), a, held, positionObservationBasis{})
}

func (e *Engine) checkBrokerReductionContext(ctx context.Context, a Action, held int, beforePreparation positionObservationBasis) error {
	ctx, cancel, err := boundedEngineContext(ctx, broker.AccountSnapshotTTL)
	if err != nil {
		return reductionReadError(a, err)
	}
	defer cancel()
	started := time.Now()
	orders, err := e.verifyExitOrderSetContext(ctx, a, true)
	if err != nil {
		return err
	}
	positions, actual, err := e.readExitPosition(ctx, a.Ticker, started)
	positionMatched := actual.Qty == held
	if err == nil && !positionMatched && a.ExitIntentID != "" && e.observesDetailedOrders() &&
		beforePreparation.quantity != 0 && beforePreparation.matches(actual) {
		// A cancellation can confirm a late fill while the positions endpoint
		// still returns exactly the basis from before this exit preparation.
		// Re-read once within the original deadline. Only a matching observation
		// of the new ledger position can authorize the replacement.
		positions, actual, err = e.readExitPosition(ctx, a.Ticker, started)
		e.mu.Lock()
		p := e.ledger[a.Ticker]
		positionMatched = p != nil && p.qty == held && (positionObservationBasis{quantity: p.qty, average: p.avg}).matches(actual)
		e.mu.Unlock()
		if err == nil && positionMatched {
			orders, err = e.verifyExitOrderSetContext(ctx, a, true)
			if err != nil {
				return err
			}
		}
	}
	err = reductionReadError(a, err)
	if errors.Is(err, errReductionReadUnavailable) {
		return err
	}
	if err != nil {
		e.mu.Lock()
		e.recordPositionObservationLocked(positions, "exit position observation unavailable or invalid")
		e.uncertainExecutionLocked(a.Ticker, "cannot verify exit position")
		e.mu.Unlock()
		return fmt.Errorf("cannot verify exit position: %w", err)
	}
	capacity, capacityErr := broker.ReductionCapacity(a.Ticker, a.IsBuy, actual.Qty, orders)
	if !positionMatched || capacityErr != nil {
		e.mu.Lock()
		e.recordPositionObservationLocked(positions, "exit position or reserved quantity differs from local state")
		e.uncertainExecutionLocked(a.Ticker, "exit capacity requires reconciliation")
		e.mu.Unlock()
		return fmt.Errorf("exit position or existing orders require reconciliation")
	}
	if a.Shares > capacity {
		return fmt.Errorf("outstanding exits plus new reduction exceed verified position")
	}
	return nil
}

func (e *Engine) readExitPosition(ctx context.Context, ticker string, started time.Time) ([]broker.Position, broker.Position, error) {
	positions, err := broker.ReadPositions(ctx, e.br)
	if err == nil {
		// Verify the position and retrieval age without depending on cash services.
		err = (broker.AccountSnapshot{RetrievedAt: started, Positions: positions}).Validate(time.Now())
	}
	if err != nil {
		return positions, broker.Position{}, err
	}
	for _, p := range positions {
		if p.Ticker == ticker {
			return positions, p, nil
		}
	}
	return positions, broker.Position{}, nil
}

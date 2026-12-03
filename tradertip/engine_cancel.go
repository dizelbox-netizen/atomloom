package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"
	"tradertip/internal/broker"
)

// Caller holds orderMu. A cancel acknowledgement is followed by the final fill
// query when supported by the adapter. Pending remains visible until checkpoint.
func (e *Engine) cancelOrderSerial(p *PendingOrder, reason string) error {
	return e.cancelOrderSerialContext(context.Background(), p, reason)
}

func (e *Engine) cancelOrderSerialContext(ctx context.Context, p *PendingOrder, reason string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if p == nil {
		return fmt.Errorf("missing order to cancel")
	}
	e.mu.Lock()
	active := p.Status == statusWorking || p.Status == statusPartial
	orderID, ticker := p.OrderID, p.Ticker
	e.mu.Unlock()
	if active {
		if orderID == "" {
			e.mu.Lock()
			e.uncertainExecutionLocked(ticker, "missing order ID")
			e.mu.Unlock()
			return fmt.Errorf("%s: active order has no broker ID", ticker)
		}
		var err error
		if b, ok := e.br.(broker.ContextCancelBroker); ok {
			err = b.CancelOrderContext(ctx, orderID)
		} else {
			err = e.br.CancelOrder(orderID)
		}
		if err == nil {
			if err := e.refreshFinalFillContext(ctx, p); err != nil {
				return err
			}
		} else if err = e.reconcileCancellationContext(ctx, p, err); err != nil {
			var unsent *broker.UnsentCancellationError
			if !errors.As(err, &unsent) {
				e.mu.Lock()
				e.uncertainExecutionLocked(ticker, orderID)
				e.mu.Unlock()
			}
			return err
		}
	}
	e.fillMu.Lock()
	defer e.fillMu.Unlock()
	e.mu.Lock()
	if p.Status != statusFilled && p.Status != statusError {
		p.Status = statusCanceled
	}
	p.Updated = time.Now()
	e.settleExitContinuationLocked(p)
	entry := broker.Entry{Ticker: p.Ticker, IsBuy: p.IsBuy, Short: p.Short, Shares: max(0, p.Shares-p.Filled), Price: p.Price, Status: p.Status, OrderID: p.OrderID, Message: reason}
	switch p.Status {
	case statusFilled:
		entry.Shares = p.Filled
		if p.Filled > 0 {
			entry.FillPrice = p.FilledNotional / float64(p.Filled)
		}
		if p.FeeSource == "broker" {
			entry.Commission = p.FilledCommission
		}
		entry.Message = "исполнение подтверждено при сверке отмены"
	case statusError:
		entry.Message = "заявка отклонена"
	}
	e.mu.Unlock()
	if err := e.saveStateSerial(); err != nil {
		return err
	}
	if e.jn != nil {
		e.jn.Add(entry)
	}
	log.Printf("[engine] итог отмены %s (%s): %s", p.ID, ticker, entry.Status)
	return nil
}

func (e *Engine) reconcileCancellationContext(ctx context.Context, p *PendingOrder, cause error) error {
	var unknown *broker.UncertainCancellationError
	reconciler, ok := e.br.(broker.CancellationReconciler)
	if !ok || e.statePath == "" || !errors.As(cause, &unknown) || unknown.OrderID != p.OrderID || e.fillRecoveryBlocked() {
		return cause
	}
	err := reconciler.ReconcileCancellationContext(ctx, p.OrderID, func(order broker.Order) error {
		if order.ID != p.OrderID || order.Ticker != p.Ticker || order.IsBuy != p.IsBuy || order.Shares != p.Shares {
			return fmt.Errorf("terminal cancellation does not match the recorded order")
		}
		if err := e.applyFinalFillObservation(p, submittedObservation(&order)); err != nil {
			return err
		}
		e.fillMu.Lock()
		defer e.fillMu.Unlock()
		e.mu.Lock()
		cursor := e.fillCheckpoint.cursor
		ready := e.fillCheckpoint.initialized && !e.fillCheckpoint.blocked
		e.mu.Unlock()
		fills, err := readOrderFillJournal(ctx, e.statePath+".fills.jsonl")
		if err != nil || !ready || (fills.Available && fills.SourceSHA256 != cursor.SHA256) || (!fills.Available && cursor.Bytes != 0) {
			return fmt.Errorf("cannot verify the checkpointed executions after cancellation")
		}
		local, hasFill := fills.Orders[order.ID]
		if order.FilledShares == 0 && !hasFill || order.FilledShares > 0 && hasFill && compareOrderFills(local, order) == "quantities_prices_fees_match_snapshot" {
			return nil
		}
		return fmt.Errorf("terminal cancellation amounts differ from the checkpointed executions")
	})
	if err != nil {
		return errors.Join(cause, err)
	}
	return nil
}

// Selection happens under mu; network calls never do. Unlike the previous
// implementation, orders stay in pending until their final broker state is known.
func (e *Engine) cancelMatching(match func(*PendingOrder) bool, reason string, suspendExits bool) (int, error) {
	return e.cancelMatchingContext(context.Background(), match, reason, suspendExits)
}

func (e *Engine) cancelMatchingContext(ctx context.Context, match func(*PendingOrder) bool, reason string, suspendExits bool) (int, error) {
	return e.cancelSelectedOrdersContext(ctx, func(p *PendingOrder) (string, bool) { return reason, match(p) }, suspendExits)
}

func (e *Engine) cancelSelectedOrdersContext(ctx context.Context, selectOrder func(*PendingOrder) (string, bool), suspendExits bool) (int, error) {
	ctx, cancel, err := engineOperationContext(ctx)
	if err != nil {
		return 0, err
	}
	defer cancel()
	if err := e.orderMu.LockContext(ctx); err != nil {
		return 0, err
	}
	defer e.orderMu.Unlock()
	return e.cancelSelectedOrdersSerial(ctx, selectOrder, suspendExits)
}

// Caller holds orderMu from selection through final execution reconciliation.
func (e *Engine) cancelSelectedOrdersSerial(ctx context.Context, selectOrder func(*PendingOrder) (string, bool), suspendExits bool) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if suspendExits {
		e.fillMu.Lock()
		e.mu.Lock()
		for ticker := range e.exitContinuations {
			e.suspendExitLocked(ticker, "owner cleared orders; complete position closure manually")
		}
		e.mu.Unlock()
		err := e.saveStateSerial()
		e.fillMu.Unlock()
		if err != nil {
			return 0, err
		}
	}
	e.mu.Lock()
	firstErr := e.checkPendingStateLocked()
	type cancellation struct {
		order  *PendingOrder
		reason string
	}
	var targets []cancellation
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			continue
		}
		if reason, ok := selectOrder(p); ok {
			targets = append(targets, cancellation{p, reason})
		}
	}
	e.mu.Unlock()
	if len(targets) == 0 {
		return 0, firstErr
	}
	removed := map[*PendingOrder]bool{}
	for _, target := range targets {
		if err := e.cancelOrderSerialContext(ctx, target.order, target.reason); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		removed[target.order] = true
	}
	e.mu.Lock()
	kept := e.pending[:0]
	for _, p := range e.pending {
		if !removed[p] {
			kept = append(kept, p)
		}
	}
	e.pending = kept
	e.mu.Unlock()
	e.fillMu.Lock()
	err := e.saveStateSerial()
	e.fillMu.Unlock()
	if firstErr == nil {
		firstErr = err
	}
	return len(removed), firstErr
}

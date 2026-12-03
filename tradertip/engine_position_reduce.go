package main

import (
	"context"
	"fmt"
	"math"
	"time"

	"tradertip/internal/broker"
)

// ReducePosition never infers an entry from a stale portfolio row. The caller
// supplies the observed side; cancellation and submission share orderMu. This
// is a bounded manual request, not an automatic exit continuation.
func (e *Engine) ReducePosition(ctx context.Context, ticker string, qty int, side string) error {
	return e.reducePosition(ctx, ticker, qty, side, "", false, 0)
}

func (e *Engine) ReduceObservedPosition(ctx context.Context, ticker string, qty int, side, reference string) error {
	return e.reducePosition(ctx, ticker, qty, side, reference, true, 0)
}

func (e *Engine) ReduceObservedLimitPosition(ctx context.Context, ticker string, qty int, side, reference string, limit float64) error {
	if limit <= 0 || math.IsNaN(limit) || math.IsInf(limit, 0) {
		return fmt.Errorf("укажите положительную конечную лимитную цену")
	}
	return e.reducePosition(ctx, ticker, qty, side, reference, true, limit)
}

func (e *Engine) reducePosition(ctx context.Context, ticker string, qty int, side, reference string, observed bool, limit float64) error {
	ctx, cancel, err := engineOperationContext(ctx)
	if err != nil {
		return err
	}
	defer cancel()
	a := Action{Ticker: ticker, Shares: qty, IsBuy: side == "short", Cover: side == "short", Reason: "ручное сокращение позиции " + side + " из веб-интерфейса", PositionRef: reference, positionClient: observed, positionRequired: true}
	a.Price, a.preserveLimit = limit, limit > 0
	if !observed {
		e.bindCurrentPosition(&a)
	}
	err = e.withOrderLock(ctx, func() error { return e.reducePositionSerial(ctx, a, side) })
	if err == nil {
		e.ensureProtectsContext(ctx)
	}
	return err
}

func (e *Engine) reducePositionSerial(ctx context.Context, a Action, side string) error {
	ticker, qty := a.Ticker, a.Shares
	if side != "long" && side != "short" {
		return fmt.Errorf("укажите направление закрываемой позиции: long или short")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := e.validateOrderInput(a); err != nil {
		return err
	}
	if err := e.acceptPositionAction(&a, nil, time.Now()); err != nil {
		return err
	}
	// Reject unknown accounting state before touching an existing protection.
	if err := e.checkAccountingOrder(a); err != nil {
		return err
	}
	capacity := func() int {
		if p := e.ledger[ticker]; p != nil {
			if a.IsBuy && p.qty < 0 && p.qty != -int(^uint(0)>>1)-1 {
				return -p.qty
			}
			if !a.IsBuy && p.qty > 0 {
				return p.qty
			}
		}
		return 0
	}
	e.mu.Lock()
	if err := e.checkPositionActionLocked(a); err != nil {
		e.mu.Unlock()
		return err
	}
	before := capacity()
	if before == 0 || qty > before {
		e.mu.Unlock()
		return fmt.Errorf("%s: направление или количество позиции изменилось; обновите портфель", ticker)
	}
	var entries []*PendingOrder
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			continue
		}
		if p == nil || p.Ticker != ticker || (p.Status != statusWorking && p.Status != statusPartial) {
			continue
		}
		// A passive limit must not take down independent protection while it
		// waits. Its owner can explicitly resolve the competing order first.
		if a.preserveLimit {
			e.mu.Unlock()
			return fmt.Errorf("%s: уже есть рабочая заявка; лимитное сокращение требует её отдельной сверки или отмены", ticker)
		}
		// Do not churn or duplicate a market exit already in flight, including
		// a partially filled request from a previous browser click/restart.
		if p.IsBuy == a.IsBuy && p.ExecutionType == "market" {
			e.mu.Unlock()
			return fmt.Errorf("%s: рыночная заявка на сокращение уже выполняется", ticker)
		}
		if p.IsBuy != a.IsBuy {
			entries = append(entries, p)
		}
	}
	e.mu.Unlock()
	if _, verified := e.br.(broker.AccountSnapshotter); verified {
		if _, err := e.verifyExitOrderSetContext(ctx, a, false); err != nil {
			return err
		}
	}
	// Prevent a working entry from restoring exposure after the requested exit.
	// Same-side limits are handled by the common urgent-exit pipeline, which
	// consumes their final fills and reduces the requested quantity accordingly.
	for _, p := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := e.checkPositionAction(a); err != nil {
			return err
		}
		if err := e.cancelOrderSerialContext(ctx, p, "ручное сокращение — отмена наращивающей заявки"); err != nil {
			return err
		}
	}
	e.mu.Lock()
	after := capacity()
	held := 0
	if p := e.ledger[ticker]; p != nil {
		held = p.qty
	}
	var lifeErr error
	if held != 0 {
		lifeErr = e.checkPositionActionLocked(a)
	}
	e.mu.Unlock()
	if lifeErr != nil {
		return lifeErr
	}
	if after == 0 && held != 0 {
		return fmt.Errorf("%s: направление позиции изменилось во время отмены", ticker)
	}
	a.Shares = min(after, qty-max(0, before-after))
	if a.Shares <= 0 {
		return nil
	}
	return e.placeSerial(ctx, a, nil)
}

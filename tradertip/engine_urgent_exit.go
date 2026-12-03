package main

import (
	"context"
	"errors"
	"fmt"
	"tradertip/internal/broker"
)

var errReductionVenueUnavailable = errors.New("сокращение отложено: брокер не подтвердил доступность инструмента")

func urgentMarketExit(a Action) bool {
	return a.Price == 0 && !a.Protect && ((!a.IsBuy && !a.Short) || (a.IsBuy && a.Cover))
}

// Caller holds orderMu through the subsequent risk checks and submission.
// Only confirmed final fills can change the exit quantity. Unknown outcomes
// keep the existing durable hold and prevent any replacement.
func (e *Engine) prepareUrgentExitSerial(ctx context.Context, a *Action, ref *PendingOrder) (bool, error) {
	position := func() int {
		if p := e.ledger[a.Ticker]; p != nil {
			if a.IsBuy {
				return -p.qty
			}
			return p.qty
		}
		return 0
	}
	e.mu.Lock()
	if err := e.checkPositionActionLocked(*a); err != nil {
		e.mu.Unlock()
		return false, err
	}
	before := position()
	if before <= 0 || (ref != nil && ref.Status != statusProposed) {
		e.mu.Unlock()
		return false, fmt.Errorf("%s: urgent exit has no matching position or valid reference", a.Ticker)
	}
	desired := min(a.Shares, before)
	var limits []*PendingOrder
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			continue
		}
		conflict := (p.IsBuy == a.IsBuy && p.ExecutionType != "market") || (a.ExitIntentID != "" && p.IsBuy != a.IsBuy)
		if p != ref && p.Ticker == a.Ticker && conflict &&
			(p.Status == statusWorking || p.Status == statusPartial) {
			limits = append(limits, p)
		}
	}
	e.mu.Unlock()
	// Read feasibility before removing a working limit or protection. Only
	// this pre-mutation refusal permits a durable exit to wait for reopening.
	if a.EODExit || a.ExitIntentID != "" || len(limits) > 0 {
		if venue, ok := e.br.(broker.TradingAvailability); ok {
			_, market := e.br.(broker.MarketOrders)
			if err := venue.TradingAvailableContext(ctx, a.Ticker, market); err != nil {
				return false, errReductionVenueUnavailable
			}
		}
	}
	for _, p := range limits {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		if err := e.checkPositionAction(*a); err != nil {
			return false, err
		}
		if err := e.cancelOrderSerialContext(ctx, p, "срочный выход — отмена конфликтующей заявки"); err != nil {
			return false, err
		}
		if err := e.checkAccountingUncertainty(a.Ticker); err != nil {
			return false, err
		}
	}
	e.mu.Lock()
	after := position()
	if p := e.ledger[a.Ticker]; p != nil && p.qty != 0 {
		if err := e.checkPositionActionLocked(*a); err != nil {
			e.mu.Unlock()
			return false, err
		}
	}
	if a.ExitIntentID != "" && after > 0 {
		if in, ok := e.exitContinuations[a.Ticker]; !ok || in.ID != a.ExitIntentID || in.Suspended {
			e.uncertainExecutionLocked(a.Ticker, "position changed while preparing automatic exit")
			e.mu.Unlock()
			return false, fmt.Errorf("%s: exit position lifecycle changed", a.Ticker)
		}
	}
	reserved := 0
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			continue
		}
		if p == ref || p.Ticker != a.Ticker || p.IsBuy != a.IsBuy ||
			(p.Status != statusWorking && p.Status != statusPartial) {
			continue
		}
		n := max(0, p.Shares-p.Filled)
		if p.ExecutionType != "market" || p.OrderID == "" || n > max(0, after)-reserved {
			e.uncertainExecutionLocked(a.Ticker, p.OrderID)
			e.mu.Unlock()
			return false, fmt.Errorf("%s: urgent exit cannot reconcile outstanding orders", a.Ticker)
		}
		reserved += n
	}
	e.mu.Unlock()
	// A partial requested reduction must also subtract fills during cancellation.
	// Never enlarge the requested reduction, including when another entry fills.
	a.Shares = max(0, min(after, desired-max(0, before-after))-reserved)
	if a.ExitIntentID != "" {
		// Full automatic closure also covers confirmed late fills of old entries,
		// canceled above. It never places a new exposure-increasing order.
		a.Shares = max(0, after-reserved)
	}
	return a.Shares == 0, nil
}

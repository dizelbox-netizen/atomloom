package main

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
)

var errReductionNotSent = errors.New("выход отложен: заявку не отправили, робот повторит сверку в следующем цикле")

// Use only where the engine or adapter proved that this request was not sent.
func unsentReductionError(a Action, err error) error {
	if a.ExitIntentID != "" && transientBrokerReadError(err) {
		return fmt.Errorf("%w: %w", errReductionNotSent, err)
	}
	return err
}

// A full automatic reduction remains binding until its position closes. It is
// not a new trading signal and cannot authorize an entry or another position.
type exitContinuation struct {
	ID          string    `json:"id"`
	Ticker      string    `json:"ticker"`
	IsBuy       bool      `json:"isBuy"`
	Remaining   int       `json:"remaining"`
	CreatedAt   time.Time `json:"createdAt"`
	Reason      string    `json:"reason"`
	Suspended   bool      `json:"suspended"`
	PauseReason string    `json:"pauseReason,omitempty"`
}

func (e *Engine) exitEventLocked(in exitContinuation, event string) {
	if e.statePath == "" {
		return
	}
	if err := appendAccountingJSON(e.statePath+".exits.jsonl", struct {
		At    time.Time `json:"at"`
		Event string    `json:"event"`
		exitContinuation
	}{time.Now().UTC(), event, in}); err != nil {
		e.uncertainExecutionLocked(in.Ticker, "cannot persist exit continuation journal")
	}
}

func (e *Engine) suspendExitLocked(ticker, reason string) {
	in, ok := e.exitContinuations[ticker]
	if !ok || in.Suspended {
		return
	}
	in.Suspended, in.PauseReason = true, reason
	e.exitContinuations[ticker] = in
	e.exitEventLocked(in, "suspended")
}

// Called with the fill and ledger checkpoint locks held. Recorded executions,
// not a changed quote, discharge an obligation; a reversal ends its generation.
func (e *Engine) advanceExitContinuationLocked(ticker string, before, after int) {
	in, ok := e.exitContinuations[ticker]
	if !ok {
		return
	}
	if before == 0 || (before < 0) != in.IsBuy {
		e.suspendExitLocked(ticker, "position identity requires reconciliation")
		return
	}
	if after == 0 || (before < 0) != (after < 0) {
		delete(e.exitContinuations, ticker)
		in.Remaining = 0
		e.exitEventLocked(in, "completed")
		return
	}
	in.Remaining = after
	if after < 0 {
		in.Remaining = -after
	}
	e.exitContinuations[ticker] = in
}

// A confirmed partial cancellation permits another bounded reduction. A
// no-progress cancellation or rejection suspends retries instead of spinning.
func (e *Engine) settleExitContinuationLocked(p *PendingOrder) {
	if p == nil || p.ExitIntentID == "" {
		return
	}
	in, ok := e.exitContinuations[p.Ticker]
	if !ok || in.ID != p.ExitIntentID {
		return
	}
	if p.Status == statusError || (p.Status == statusCanceled && p.Filled == 0) {
		e.suspendExitLocked(p.Ticker, "exit rejected or canceled without execution; manual resolution required")
	}
}

func (e *Engine) checkExitContinuationLocked(a Action) error {
	in, ok := e.exitContinuations[a.Ticker]
	if a.ExitIntentID != "" && (!ok || in.ID != a.ExitIntentID || in.Suspended || a.IsBuy != in.IsBuy || !urgentMarketExit(a)) {
		return fmt.Errorf("%s: stale or suspended exit continuation", a.Ticker)
	}
	return nil
}

// Cycle is the only automatic registration path. Manual reductions still pass
// through place and do not silently acquire an indefinite execution policy.
func (e *Engine) placeAutomatic(ctx context.Context, a Action) (result error) {
	defer func(original context.Context) { e.observeExecutionFailure(original, a, "placement", result) }(ctx)
	a.automaticExecution = true
	ctx, cancel, err := engineOperationContext(ctx)
	if err != nil {
		return err
	}
	defer cancel()
	if err := e.orderMu.LockContext(ctx); err != nil {
		return err
	}
	defer e.orderMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if urgentMarketExit(a) {
		if err := e.validateOrderInput(a); err != nil {
			return err
		}
		if err := e.checkAccountingOrder(a); err != nil {
			return err
		}
		e.fillMu.Lock()
		e.mu.Lock()
		err := e.checkExitContinuationLocked(a)
		held := 0
		if p := e.ledger[a.Ticker]; p != nil {
			held = p.qty
			if a.IsBuy {
				held = -held
			}
		}
		in, exists := e.exitContinuations[a.Ticker]
		if err == nil && exists {
			if in.Suspended || in.IsBuy != a.IsBuy {
				err = fmt.Errorf("%s: automatic exit suspended", a.Ticker)
			} else {
				a.ExitIntentID = in.ID
			}
		} else if err == nil && held > 0 && (a.EODExit || a.Shares >= held) {
			in = exitContinuation{ID: uuid.NewString(), Ticker: a.Ticker, IsBuy: a.IsBuy, Remaining: held, CreatedAt: time.Now().UTC(), Reason: a.Reason}
			if e.exitContinuations == nil {
				e.exitContinuations = make(map[string]exitContinuation)
			}
			e.exitContinuations[a.Ticker] = in
			e.exitEventLocked(in, "created")
			a.ExitIntentID = in.ID
		}
		e.mu.Unlock()
		if err == nil && a.ExitIntentID != "" {
			err = e.saveStateSerial()
		}
		e.fillMu.Unlock()
		if err != nil {
			return err
		}
	}
	err = e.placeSerial(ctx, a, nil)
	if err != nil && a.ExitIntentID != "" && !errors.Is(err, errReductionVenueUnavailable) &&
		!errors.Is(err, errReductionReadUnavailable) && !errors.Is(err, errReductionOrderSettled) && !errors.Is(err, errReductionNotSent) {
		e.fillMu.Lock()
		e.mu.Lock()
		e.suspendExitLocked(a.Ticker, "submission failed; inspect execution and reconciliation status")
		e.mu.Unlock()
		_ = e.saveStateSerial()
		e.fillMu.Unlock()
	}
	return err
}

func (e *Engine) exitContinuationActions(acts []Action, pos map[string]int) []Action {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.exitContinuations) == 0 {
		return acts
	}
	out := make([]Action, 0, len(acts)+len(e.exitContinuations))
	for _, a := range acts {
		if _, exists := e.exitContinuations[a.Ticker]; !exists {
			out = append(out, a)
		}
	}
	keys := make([]string, 0, len(e.exitContinuations))
	for k := range e.exitContinuations {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		in := e.exitContinuations[k]
		held := pos[k]
		if in.IsBuy {
			held = -held
		}
		if in.Suspended || held <= 0 || held != in.Remaining {
			continue
		}
		out = append(out, Action{Ticker: k, Shares: held, IsBuy: in.IsBuy, Cover: in.IsBuy, EODExit: true,
			ExitIntentID: in.ID, Reason: "завершение выхода: " + in.Reason})
	}
	return out
}

func (e *Engine) ExitContinuations() []exitContinuation {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]exitContinuation, 0, len(e.exitContinuations))
	for _, in := range e.exitContinuations {
		out = append(out, in)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Ticker < out[j].Ticker })
	return out
}

func (e *Engine) restoreExitContinuationsLocked(saved map[string]exitContinuation) {
	e.exitContinuations = make(map[string]exitContinuation, len(saved))
	for ticker, in := range saved {
		e.exitContinuations[ticker] = in
		p := e.ledger[ticker]
		held := 0
		if p != nil {
			held = p.qty
			if in.IsBuy {
				held = -held
			}
		}
		if in.ID == "" || in.Ticker != ticker || in.CreatedAt.IsZero() || in.Remaining <= 0 || held != in.Remaining {
			e.suspendExitLocked(ticker, "invalid exit checkpoint; reconciliation required")
			e.uncertainExecutionLocked(ticker, "invalid exit continuation checkpoint")
		}
	}
}

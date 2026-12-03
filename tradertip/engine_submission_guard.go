package main

import (
	"context"
	"time"

	"tradertip/internal/broker"
)

func (e *Engine) dispatchOrder(ctx context.Context, a Action, request broker.OrderRequest, ref *PendingOrder, heldBefore int, basis *brokerEntryEvidence, observedAt time.Time) (*broker.Order, bool, error) {
	if e.portfolioRoot != "" && manualEntry(a, heldBefore) {
		lock, err := lockPortfolioSelection(e.portfolioRoot)
		if err != nil {
			return nil, false, err
		}
		// Profile publication and the broker submission must have a defined
		// order across processes. Release before observing/accounting the fill.
		defer lock.Close()
	}
	if err := e.recheckSubmissionStage(ctx, a, request.Limit, ref, heldBefore, basis, "pre_dispatch"); err != nil {
		return nil, false, err
	}
	var order *broker.Order
	var err error
	switch b := e.br.(type) {
	case broker.ContextOrderBroker:
		submitCtx, cancel, contextErr := e.submissionContext(ctx, a, request.Limit, heldBefore, basis, observedAt)
		if contextErr != nil {
			return nil, false, contextErr
		}
		defer cancel()
		submitCtx, contextErr = broker.WithSubmissionGuard(submitCtx, request, func(operation context.Context) error {
			return e.recheckSubmissionStage(operation, a, request.Limit, ref, heldBefore, basis, "adapter_guard")
		})
		if contextErr != nil {
			return nil, false, contextErr
		}
		order, err = b.SubmitOrderContext(submitCtx, request)
	case broker.RequestOrderBroker:
		order, err = b.SubmitOrder(request)
	default:
		if a.IsBuy {
			order, err = e.br.Buy(a.Ticker, a.Shares, request.Limit)
		} else {
			order, err = e.br.Sell(a.Ticker, a.Shares, request.Limit)
		}
	}
	return order, true, err
}

// Caller holds orderMu, including when the native adapter invokes this under
// tradeMu after its waits. Never acquire either lock again or call the broker.
// The current attempt is already reserved; only safety is rechecked, without
// refunding/reapplying its quota or changing the durable request/evidence.
func (e *Engine) recheckSubmissionStage(ctx context.Context, a Action, limit float64, ref *PendingOrder, heldBefore int, basis *brokerEntryEvidence, stage string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := e.checkAccountingOrderEvidence(a, basis, stage+"_begin"); err != nil {
		return err
	}
	entry := manualEntry(a, heldBefore)
	if err := e.checkSubmissionSafetyObserved(a, ref, time.Now(), basis, stage, e.portfolioRoot != "" && !entry); err != nil {
		return err
	}
	if err := e.checkHistoricalRegime(a, time.Now()); err != nil {
		return err
	}
	if entry {
		if err := e.checkAdaptiveCapital(a, basis, time.Now()); err != nil {
			return err
		}
		if err := e.checkKellyCapitalObserved(a, basis, time.Now(), stage); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if entry {
		// These checks sample the server clock after acquiring the local lock;
		// neither context validation nor lock waits renew the observation.
		e.sessionSchedule.refresh()
		if err := e.checkEntryTimeWithClock(a.Ticker, limit > 0, time.Now); err != nil {
			return err
		}
		if stage == "adapter_guard" && e.sessionSchedule != nil {
			w := e.sessionDecision(a.Ticker, time.Now())
			if err := w.entryError(); err != nil {
				return err
			}
			deadline, ok := ctx.Deadline()
			if !ok || deadline.After(w.EntryDeadline) || deadline.After(w.ValidUntil) {
				w.EntryAllowed = false
				w.Reason = "calendar_transport_exceeds_window"
				return w.entryError()
			}
		}
		if err := e.checkCurrentBrokerEntryEvidence(a, basis); err != nil {
			return err
		}
	}
	if err := e.checkAccountingOrderEvidence(a, basis, stage+"_end"); err != nil {
		return err
	}
	if profile := e.portfolioProfile; entry && profile != nil {
		if err := profile.grant.CheckDefinition(profile.startup, time.Now()); err != nil {
			return err
		}
	}
	return ctx.Err()
}

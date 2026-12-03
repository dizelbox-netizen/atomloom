package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

var errAdaptiveResetUnavailable = errors.New("Сброс статистики адаптации не подтверждён")

func (e *Engine) adaptiveSource() *adaptive {
	if e == nil {
		return nil
	}
	e.adaptiveMu.RLock()
	defer e.adaptiveMu.RUnlock()
	return e.ad
}

func (e *Engine) UnblockTicker(ticker string) (string, error) {
	return e.unblockTicker(context.Background(), ticker)
}

func (e *Engine) unblockTicker(parent context.Context, ticker string) (string, error) {
	a := e.adaptiveSource()
	if a == nil {
		return "", fmt.Errorf("Адаптивная связь выключена")
	}
	ctx, cancel, err := engineOperationContext(parent)
	if err != nil {
		return "", err
	}
	defer cancel()
	if err := e.orderMu.LockContext(ctx); err != nil {
		return "", err
	}
	defer e.orderMu.Unlock()
	e.fillMu.Lock()
	defer e.fillMu.Unlock()
	if err := e.commitAdaptiveTickerReset(ctx, a, ticker); err != nil {
		return "", err
	}
	e.flushClosedOutboxSerial()
	msg := fmt.Sprintf("Статистика адаптации по %s сброшена. Новые закрытия будут учтены с этого момента", ticker)
	log.Printf("[адаптация] %s", msg)
	return msg, nil
}

// Caller serializes orders and fills through the adaptive checkpoint and its
// original transition. The controller can publish the new statistic afterward.
func (e *Engine) commitAdaptiveTickerReset(ctx context.Context, a *adaptive, ticker string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if a.tickers[ticker] == nil {
		return fmt.Errorf("Нет статистики адаптации по %s", ticker)
	}
	a.bindSourceLocked(e.statePath)
	at := time.Now()
	p := a.beginSourceLocked("TICKER_RESET", ticker, at, "OWNER")
	if a.sourceErr {
		e.holdAdaptiveReviewLocked()
		return errAdaptiveResetUnavailable
	}
	prepared := a.stateJSONLocked()
	delete(prepared.Tickers, ticker)
	prepared.TickerResets[ticker] = at
	if err := e.saveStateLocked(false, &prepared); err != nil {
		a.endSourceLocked(p, adaptiveResetCheckpointFailed)
		if a.sourceErr {
			e.holdAdaptiveReviewLocked()
		}
		return errAdaptiveResetUnavailable
	}
	a.applyTickerResetLocked(ticker, at)
	a.endSourceLocked(p, adaptiveResetCommitted)
	if a.sourceErr {
		e.holdAdaptiveReviewLocked()
		return fmt.Errorf("%w. Сброс записан, журнал требует сверки", errAdaptiveResetUnavailable)
	}
	return nil
}

// Confirmed outcomes cannot disappear into a controller being replaced. The
// counter also detects an initially prepared history overtaken before attach.
func (e *Engine) accountAdaptiveOutcome(t trades.Trade) {
	e.accountAdaptiveOutcomeOrigin(t, "DIRECT")
}

func (e *Engine) accountAdaptiveOutcomeOrigin(t trades.Trade, origin string) string {
	e.adaptiveMu.Lock()
	e.adaptiveOutcomeEpoch++
	review := false
	reason := ""
	if e.ad != nil {
		e.ad.mu.Lock()
		reason = e.ad.accountLockedOrigin(t, origin)
		review = e.ad.needsRebuild || e.ad.configInvalid
		e.ad.mu.Unlock()
	}
	e.adaptiveMu.Unlock()
	// Checkpointing takes e.mu before reading the adaptive source. Release
	// adaptiveMu before entering the independent durable safety journal.
	if review {
		e.mu.Lock()
		e.holdAdaptiveReviewLocked()
		e.mu.Unlock()
	}
	return reason
}

// Caller holds e.mu. A financial uncertainty is independent of whether the
// optional adaptive sizing strategy is enabled or even attached on restart.
func (e *Engine) holdAdaptiveReviewLocked() {
	e.accountingHaltLocked("*", adaptiveReviewReason)
}

// SetAdaptive is an initial attachment, not a hot research publisher. History
// I/O precedes execution locks. Replacing/detaching an active controller retains
// a durable entry hold and the original controller; reductions remain available.
func (e *Engine) attachAdaptive(a *adaptive) {
	e.adaptiveMu.RLock()
	old, epoch := e.ad, e.adaptiveOutcomeEpoch
	e.adaptiveMu.RUnlock()
	if old == a {
		return
	}
	if old != nil {
		e.HoldNewEntries("adaptive controller replacement requires controlled release")
		return
	}
	if a == nil {
		return
	}
	e.mu.Lock()
	src := e.trades
	var resolution *adaptiveAttributionResolution
	if src != nil && e.statePath != "" {
		j := e.ensureAccountingOriginalLocked()
		if !j.failed {
			resolution = j.adaptiveResolution
		}
	}
	e.mu.Unlock()
	loaded := false
	repaired := false
	if src != nil {
		now := time.Now()
		from := now.AddDate(0, 0, -14)
		if resolution == nil {
			loaded = a.loadRecent(src, from)
		} else {
			repaired = e.loadResolvedAdaptiveAttribution(a, *resolution, from)
			loaded = repaired
			if !repaired {
				a.rebuildFromStore(from, nil, true)
			}
		}
		a.onDayStart(time.Now())
	}
	e.orderMu.Lock()
	e.mu.Lock()
	e.adaptiveMu.Lock()
	if e.ad != nil || e.adaptiveOutcomeEpoch != epoch {
		e.adaptiveMu.Unlock()
		e.mu.Unlock()
		e.orderMu.Unlock()
		e.HoldNewEntries("adaptive history changed during attachment; review required")
		return
	}
	e.ad = a
	e.adStoreLoaded = loaded
	e.adaptiveAttributionReady = repaired
	e.adaptiveRequired = e.adaptiveRequired || a.Enabled()
	e.adaptiveMu.Unlock()
	a.mu.Lock()
	a.bindSourceLocked(e.statePath)
	review := a.needsRebuild || a.configInvalid
	a.mu.Unlock()
	if review {
		e.holdAdaptiveReviewLocked()
	}
	e.mu.Unlock()
	e.orderMu.Unlock()
}

type adaptiveEntryControl struct {
	scale float64
	trial bool
}

func (e *Engine) adaptiveEntryControl(a Action) (adaptiveEntryControl, error) {
	control, _, err := e.adaptiveEntryControlObserved(a, false)
	return control, err
}

// Caller holds mu and has confirmed that p is an active entry after account
// reconciliation. Only the outstanding quantity counts toward the order cap.
func (e *Engine) workingEntryCapitalCancellationLocked(p *PendingOrder, account broker.AccountSnapshot, scale float64, rc risk.Config) string {
	price, positionLimit := p.Price, rc.MaxPosShare
	if p.Short || p.ExecutionType == "market" {
		price = math.Max(price, account.MarketPricesRUB[p.Ticker])
	}
	if p.Short {
		positionLimit = rc.MaxShortShare
	}
	orderLimit := e.cfg.MaxShare
	if !validFractionFlag(orderLimit, true) || !validFractionFlag(positionLimit, true) {
		return "снята: лимит суммы заявки или позиции задан неверно"
	}
	remaining := p.Shares - p.Filled
	notional := float64(remaining) * price
	if orderLimit > 0 || positionLimit > 0 {
		if account.Equity <= 0 || !nonnegativeEntryAmount(account.Equity) || price <= 0 ||
			!nonnegativeEntryAmount(notional) {
			return "снята: стоимость остатка для проверки лимитов капитала не подтверждена"
		}
		if cap := account.Equity * orderLimit; orderLimit > 0 && notional > cap {
			return fmt.Sprintf("снята: остаток %.2f ₽ превышает лимит суммы заявки %.2f ₽", notional, cap)
		}
		if positionLimit > 0 {
			resulting := float64(remaining)
			if position := e.ledger[p.Ticker]; position != nil {
				resulting += math.Abs(float64(position.qty))
			}
			if value, cap := resulting*price, account.Equity*positionLimit; value > cap {
				return fmt.Sprintf("снята: позиция с остатком заявки %.2f ₽ превышает лимит позиции %.2f ₽", value, cap)
			}
		}
	}
	if scale == 1 && !p.Trial {
		return ""
	}
	limit := entryCapitalFraction(orderLimit, positionLimit)
	// An indicative price supports the ordinary check but cannot bound an
	// outstanding market order to the smaller adaptive or trial allowance.
	if !validFractionFlag(scale, false) || p.Trial && !validFractionFlag(e.cfg.AdvTrialSize, false) || limit == 0 || p.ExecutionType == "market" {
		return "снята: адаптивный лимит остатка нельзя подтвердить"
	}
	if p.Trial {
		scale *= e.cfg.AdvTrialSize
	}
	if constrainAdaptiveEntryQuantity(remaining, account.Equity, limit, scale, price) != remaining {
		return fmt.Sprintf("снята: остаток %.2f ₽ превышает адаптивный лимит %.2f ₽", notional, account.Equity*limit*scale)
	}
	return ""
}

// Recheck after broker RPCs using their verified capital/price basis. Current
// losses may tighten the bound; no second multiplication of an already-sized
// order occurs. Missing configured capital bounds cannot justify a larger bet.
func (e *Engine) checkAdaptiveCapital(a Action, basis *brokerEntryEvidence, now time.Time) error {
	capture := basis != nil && basis.preflight != nil
	check := adaptiveCapitalCheck{StartedAt: time.Now(), BasisAt: now, Action: financialAction(a), Trial: a.Trial, Outcome: "entry_denied"}
	if capture && a.Trial {
		check.EntryDecision = trades.CopyEntryDecision(a.EntryDecision)
	}
	if capture {
		check.Equity, check.BaseFraction, check.UpperPrice = basis.account.Equity, basis.baseFraction, basis.upperPrice
		defer func() {
			check.CompletedAt = time.Now()
			e.mu.Lock()
			defer e.mu.Unlock()
			if len(basis.adaptiveChecks) >= maxEntryEvidenceChecks {
				basis.captureIssue = "adaptive_checks_over_budget"
				return
			}
			basis.adaptiveChecks = append(basis.adaptiveChecks, check)
		}()
	}
	control, read, err := e.adaptiveEntryControlObserved(a, capture)
	check.Control = read
	if err != nil {
		return err
	}
	check.Outcome = "basis_denied"
	if err := e.checkBrokerEntryEvidenceObservedWithClock(a, basis, func() time.Time { return now }, &check.BrokerCheck); err != nil {
		return err
	}
	if control.scale >= 1 {
		check.Outcome = "allowed_unscaled"
		return nil
	}
	check.Outcome = "missing_capital_basis"
	if basis == nil || basis.baseFraction <= 0 {
		return fmt.Errorf("verified capital basis required for adaptive sizing")
	}
	cap := basis.account.Equity * basis.baseFraction * control.scale
	notional := basis.upperPrice * float64(a.Shares)
	check.Capacity, check.Notional, check.Outcome = cap, notional, "cap_exceeded"
	if math.IsNaN(cap) || math.IsInf(cap, 0) || math.IsNaN(notional) || math.IsInf(notional, 0) {
		return fmt.Errorf("entry exceeds current adaptive capital cap")
	}
	if notional > cap {
		return &adaptiveOrderLimit{Scale: control.scale, CapacityRUB: cap, RequiredRUB: notional}
	}
	check.Outcome = "allowed_scaled"
	return nil
}

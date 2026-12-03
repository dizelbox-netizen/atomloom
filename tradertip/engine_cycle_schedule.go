package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

// Start the Sandbox watchlist pass near M5 publication and reserve a later
// slot for one retry while the candle is still fresh.
const (
	sandboxClosedM5StartDelay = 60 * time.Second
	sandboxClosedM5RetryDelay = 85 * time.Second
)

type sandboxCycleTiming struct {
	step, start, retry, usable time.Duration
}

func candleCycleTiming(src CandleSource) sandboxCycleTiming {
	source, ok := src.(*sandboxTradingCandles)
	if !ok || source == nil {
		return sandboxCycleTiming{}
	}
	if source.interval == 1 {
		return sandboxCycleTiming{time.Minute, orbFirstReadDelay, orbRetryDelay, time.Minute}
	}
	return sandboxCycleTiming{sandboxConfirmationInterval, sandboxClosedM5StartDelay, sandboxClosedM5RetryDelay, trades.EntrySignalTTL}
}

// Request cancellation at the resting ORB deadline even when the next candle
// poll is scheduled later. The shared cancellation path verifies final fills.
func (e *Engine) expireORBBeforeTradeCycle(ctx context.Context, next time.Time, clock func() time.Time) {
	if deadline := e.nextORBWorkingExpiry(clock()); !deadline.IsZero() && deadline.Before(next) &&
		waitTradeWallDeadline(ctx, deadline, clock) {
		e.sessionSchedule.refreshWithClock(clock)
		cancelCtx, stop := context.WithTimeout(ctx, broker.OperationTimeout)
		defer stop()
		_, _ = e.expireWorking(cancelCtx, clock())
	}
}

// The metadata refresh is independent of account and candle reads. Give up
// quickly if MOEX has not published the file or its endpoint is slow.
const sandboxMetadataWarmupTimeout = 3 * time.Second

type sandboxMetadataWarmup struct {
	day   time.Time
	ready bool
}

func (w *sandboxMetadataWarmup) prepare(ctx context.Context, src CandleSource, at time.Time, interval, daysBack int, useMTF, preparing bool) {
	mixed, ok := src.(*sandboxTradingCandles)
	if !ok || mixed == nil || sandboxSignalStep(interval) == 0 {
		return
	}
	source, ok := mixed.intraday.(interface {
		PrepareMetadata(context.Context, time.Time, time.Time) error
	})
	if !ok {
		return
	}
	day := behaviorMidnight(at)
	// On weekends a verified pre-open publication is required for prefetch.
	if (!risk.MarketOpen(day.Add(12*time.Hour)) && !preparing) ||
		(w.day.Equal(day) && (w.ready || !preparing)) {
		return
	}
	w.day = day
	from := quoteHistoryStart(at, interval, daysBack, useMTF)
	if interval == 5 {
		from = sandboxM5ContextStart(at, from)
	}
	probe, cancel := context.WithTimeout(ctx, sandboxMetadataWarmupTimeout)
	defer cancel()
	err := source.PrepareMetadata(probe, from, at)
	w.ready = err == nil
	if w.ready {
		log.Printf("[engine] справочник лотов TQBR для %s подготовлен до торгового цикла", day.Format(time.DateOnly))
	} else if ctx.Err() == nil {
		log.Printf("[engine] справочник лотов TQBR для %s пока недоступен: %v", day.Format(time.DateOnly), err)
	}
}

func (s *runtimeSessionSchedule) plannedBehaviorOpen(at time.Time) time.Time {
	day := behaviorMidnight(at)
	reviewedHours := s != nil && s.reviewedSessionHours
	if reviewedHours {
		s.mu.RLock()
		checkpoint, issue := s.scheduleCheckpoint, s.issue
		s.mu.RUnlock()
		if issue == "" && !at.Before(checkpoint.ObservedAt) && !at.Before(checkpoint.ReceivedAt) && at.Before(checkpoint.ValidUntil) {
			// A known board record can explicitly close the whole day.
			if view := checkpoint.Calendar.Window(at, at.Add(time.Nanosecond), at); view.RecordID != "" {
				return checkpoint.Calendar.PlannedBoardOpening(at).In(risk.MSK)
			}
		}
	}
	if !risk.MarketOpen(day.Add(12 * time.Hour)) {
		return time.Time{}
	}
	if reviewedHours {
		return day.Add(7 * time.Hour)
	}
	return day.Add(10 * time.Hour)
}

// The morning publication is observed only after continuous trading begins.
// Prepare read-only inputs ahead of the planned opening and during the gap
// before the main session, without relying on it as permission to place orders.
func (s *runtimeSessionSchedule) behaviorPreparationWindow(at time.Time) bool {
	open := s.plannedBehaviorOpen(at)
	if open.IsZero() || at.Before(open.Add(-behaviorHistoryRefreshLead)) {
		return false
	}
	regularOpen := behaviorMidnight(at).Add(10 * time.Hour)
	return at.Before(open) || at.Before(regularOpen)
}

// Wake for preparation, a phase change, or the next calendar read at expiry.
// Every wake still reloads the schedule before considering admission.
func (s *runtimeSessionSchedule) nextClosedMarketPoll(at, next time.Time) time.Time {
	if s == nil || !s.reviewedSessionHours {
		return next
	}
	s.mu.RLock()
	checkpoint, issue := s.scheduleCheckpoint, s.issue
	s.mu.RUnlock()
	if issue != "" || checkpoint.Conflict || at.Before(checkpoint.ObservedAt) || at.Before(checkpoint.ReceivedAt) || !at.Before(checkpoint.ValidUntil) {
		return next
	}
	if checkpoint.ValidUntil.Before(next) {
		next = checkpoint.ValidUntil
	}
	if opening := checkpoint.Calendar.NextBoardOpening(at); !opening.IsZero() {
		if first := checkpoint.Calendar.PlannedBoardOpening(at); first.Equal(opening) {
			warmup := opening.Add(-behaviorHistoryRefreshLead)
			if warmup.After(at) && warmup.Before(next) {
				return warmup
			}
		}
		if opening.Before(next) {
			return opening
		}
	}
	return next
}

// A closed poll may skip Cycle, where the schedule is normally reloaded.
func (e *Engine) refreshTradeScheduleBeforePoll(clock func() time.Time) time.Time {
	at := clock()
	if s := e.sessionSchedule; s != nil && s.reviewedSessionHours && (!risk.MarketOpen(at) || !e.tradingMarketOpen(at)) {
		s.refreshWithClock(clock)
		at = clock()
	}
	return at
}

// Prepare history and the day's risk basis while the ordinary market cycle is paused.
// If reconciliation discovers exposure, continue into the normal cycle.
func (e *Engine) maintainClosedMarket(ctx context.Context, src CandleSource, stocks []Stock, at time.Time) bool {
	if e.tradingMarketOpen(at) || e.busyTrading() {
		return false
	}
	e.retryPendingClosedTrades()
	if ad := e.adaptiveSource(); ad != nil {
		ad.onDayStart(at)
	}
	preparing := e.sessionSchedule.behaviorPreparationWindow(at)
	if preparing {
		e.prefetchBehaviorHistory(ctx, src, stocks, at)
	}
	prepareBudget := preparing && e.needsPreopenBudget(at)
	if prepareBudget {
		probe, cancel := context.WithTimeout(ctx, broker.OperationTimeout)
		defer cancel()
		if err := e.preparePreopenBudget(probe, at); err != nil && ctx.Err() == nil {
			log.Printf("[engine] дневная база риска пока не подготовлена: %v", err)
		}
		return !e.busyTrading()
	}
	if !e.requiresReconciliation() {
		return true
	}
	probe, cancel := context.WithTimeout(ctx, broker.OperationTimeout)
	_, err := e.readReconciledAccount(probe)
	cancel()
	if err != nil && ctx.Err() == nil {
		log.Print("[engine] сверка счёта после закрытия рынка отложена до следующего опроса")
	}
	return !e.busyTrading()
}

func (e *Engine) needsPreopenBudget(at time.Time) bool {
	budget := e.cfg.Proactive
	if budget == nil {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	state := e.RiskState()
	today := at.In(risk.MSK).Format(time.DateOnly)
	saved := state.Day.In(risk.MSK).Format(time.DateOnly)
	return saved < today || saved == today && (state.DayStart <= 0 || !budget.HasSessionValuation(today))
}

func (e *Engine) preparePreopenBudget(ctx context.Context, at time.Time) error {
	return e.pollFlatRiskAccount(ctx, at, false)
}

// Use only reconciled cash on a flat account. Positions and working orders are
// valued in the normal cycle; a cash snapshot cannot clear an accounting hold.
func (e *Engine) pollFlatRiskAccount(ctx context.Context, at time.Time, pollIfBudgetReady bool) error {
	started := time.Now()
	if err := e.orderMu.LockContext(ctx); err != nil {
		return err
	}
	defer e.orderMu.Unlock()
	needsBudget := e.needsPreopenBudget(at)
	if !needsBudget && !pollIfBudgetReady {
		return nil
	}
	snapshot, err := e.readReconciledAccountSerial(ctx, nil, started)
	if err != nil {
		return err
	}
	if !needsBudget || e.busyTrading() || e.requiresReconciliation() {
		return nil
	}
	if snapshot.AccountID == "" || snapshot.Equity <= 0 || snapshot.BlockedCash != 0 || !snapshot.ReconcileMarkedEquity() {
		return fmt.Errorf("нужна подтверждённая оценка свободного капитала")
	}
	working, err := broker.ReadWorkingOrders(ctx, e.br)
	if err != nil || len(working) != 0 {
		return fmt.Errorf("не подтверждено отсутствие рабочих заявок у брокера")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err = e.updateRiskCheckpointObserved(snapshot, at, nil)
	return err
}

// In the scheduled entry cycle, one slow symbol must not use up the time
// remaining on the latest closed bar for every other symbol. A cycle with open
// exposure or unresolved orders keeps the ordinary quote budget for protection.
func (e *Engine) sandboxEntryQuoteUntil(at time.Time, timing sandboxCycleTiming) time.Time {
	if timing.step == 0 {
		return time.Time{}
	}
	closeAt := at.Truncate(timing.step)
	until := closeAt.Add(timing.usable)
	venue := e.sessionDecision("", at)
	if at.Before(closeAt.Add(timing.start)) || !at.Before(until) || !venue.marketOpen(at) ||
		venue.configuredWindowReason(e.cfg, at) != "" || !venue.EntryAllowed || e.busyTrading() || e.requiresReconciliation() {
		return time.Time{}
	}
	return until
}

// When a flat Sandbox starts after the last scheduled retry, reserve the next
// scheduled slot for the first full watchlist scan. Poll the account so any
// existing exposure can immediately bring back the full cycle.
func (e *Engine) maintainSandboxCandleGap(owner context.Context, src CandleSource, clock func() time.Time, starting bool) bool {
	timing := candleCycleTiming(src)
	if timing.step == 0 {
		return false
	}
	inGap := func(at time.Time) bool {
		elapsed := at.Sub(at.Truncate(timing.step))
		return (elapsed >= timing.usable || starting && elapsed > timing.retry) && e.tradingMarketOpen(at)
	}
	if !inGap(clock()) {
		return false
	}
	ctx, done, err := engineCycleContext(owner)
	if err != nil {
		return true
	}
	defer done()
	if err := e.cycleMu.LockContext(ctx); err != nil {
		return true
	}
	defer e.cycleMu.Unlock()
	at := clock()
	if !inGap(at) || e.busyTrading() || e.requiresReconciliation() {
		return false
	}
	observation := e.beginCycleObservation()
	observation.update(func(s *cycleObservation) {
		s.Stage, s.ClosedSandboxCandles = "account", true
	})
	probe, cancel := context.WithTimeout(ctx, broker.OperationTimeout)
	err = e.pollFlatRiskAccount(probe, at, true)
	cancel()
	if ctx.Err() != nil {
		observation.finish("cancelled", "account")
		return true
	}
	if err != nil {
		observation.finish("blocked", "account")
		log.Printf("[engine] состояние счёта не подтверждено: %v", err)
		return true
	}
	if e.busyTrading() || e.requiresReconciliation() {
		return false
	}
	next := at.Truncate(timing.step).Add(timing.step + timing.start)
	stage := "closed_m5"
	if timing.step == time.Minute {
		stage = "closed_m1"
	}
	observation.update(func(s *cycleObservation) {
		s.nextClosedCheckAt = next
		s.closedIntervalMinutes = int(timing.step / time.Minute)
	})
	observation.finish("waiting", stage)
	return true
}

func nextTradeCycleDelay(src CandleSource, refresh time.Duration, started, now time.Time, busy bool) time.Duration {
	return tradeCycleDelay(src, refresh, started, now, busy, risk.MarketOpen(now), cycleObservation{})
}

func (e *Engine) nextTradeCycleAt(src CandleSource, refresh time.Duration, started, now time.Time) time.Time {
	busy := e.busyTrading() || e.requiresReconciliation()
	next := now.Add(tradeCycleDelay(src, refresh, started, now, busy, e.tradingMarketOpen(now), e.CycleObservation()))
	advance := func(deadline time.Time) {
		// Catch a deadline crossed during the preceding pass once. Older
		// deadlines keep the regular retry cadence if reconciliation fails.
		if deadline.After(started) && deadline.Before(next) {
			next = deadline
		}
	}
	e.mu.Lock()
	iday, schedule := e.iday, e.sessionSchedule
	var intradayPositions []string
	for ticker, position := range e.ledger {
		if position == nil || position.qty == 0 {
			continue
		}
		if _, closing := e.exitContinuations[ticker]; closing {
			continue
		}
		advance(position.orbHoldingDeadline())
		advance(position.timeStopDeadline(e.cfg.TimeStop))
		if iday != nil && !iday.HoldOvernight(ticker) {
			intradayPositions = append(intradayPositions, ticker)
		}
	}
	e.mu.Unlock()
	for _, ticker := range intradayPositions {
		current := schedule.decision(iday, ticker, now)
		deadline := current.hardExitAt
		if current.HardExit {
			prior := schedule.decision(iday, ticker, started)
			if prior.HardExit {
				continue
			}
			// A finished or shortened phase may no longer expose its cutoff.
			// Recover the prior cutoff or retry immediately for a newly due exit.
			if !deadline.After(started) || deadline.After(now) {
				deadline = prior.hardExitAt
			}
			if !deadline.After(started) || deadline.After(now) {
				deadline = now
			}
		}
		advance(deadline)
	}
	return next
}

func sandboxCandleRetryAt(timing sandboxCycleTiming, started, now time.Time) time.Time {
	if timing.step == 0 {
		return time.Time{}
	}
	closeAt := now.Truncate(timing.step)
	retryAt := closeAt.Add(timing.retry)
	if started.Before(closeAt.Add(timing.start)) || !started.Before(retryAt) || !now.Before(closeAt.Add(timing.usable)) {
		return time.Time{}
	}
	return retryAt
}

func tradeCycleDelay(src CandleSource, refresh time.Duration, started, now time.Time, busy, marketOpen bool, observation cycleObservation) time.Duration {
	timing := candleCycleTiming(src)
	if timing.step == 0 || !marketOpen {
		return refresh
	}
	closeAt := now.Truncate(timing.step)
	target := closeAt.Add(timing.start)
	missingPrices := observation.State == "completed" && observation.InvalidPrices > observation.Quotes/2
	accountUnavailable := observation.State == "blocked" && observation.Stage == "account" && now.Before(observation.accountRetryUntil)
	orbUnsent := timing.step == time.Minute && observation.State == "completed" &&
		observation.PlacementOK == 0 && observation.orbRetryUntil.Equal(closeAt.Add(timing.usable))
	if retryAt := sandboxCandleRetryAt(timing, started, now); !busy && !retryAt.IsZero() &&
		!observation.StartedAt.Before(started) && observation.ClosedSandboxCandles &&
		(orbUnsent || observation.Decisions == 0 && (missingPrices || accountUnavailable)) {
		return max(0, retryAt.Sub(now))
	}
	if !target.After(now) {
		// A regular cycle may have started before the new candle was available.
		// Retry once if there is still time to use it.
		if started.Before(target) && now.Before(closeAt.Add(timing.usable)) {
			return 0
		}
		target = target.Add(timing.step)
	}
	// A flat engine can wait through the publication gap. Keep the usual
	// polling interval when there are positions or outstanding orders.
	idleGap := !busy && !now.Add(refresh).Before(target.Add(-timing.start))
	if until := target.Sub(now); idleGap || until < refresh {
		return until
	}
	return refresh
}

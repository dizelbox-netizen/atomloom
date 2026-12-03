package main

import (
	"sort"
	"time"

	"tradertip/internal/openingrange"
	"tradertip/internal/strategy"
)

const mandatoryExitPriceReadBudget = 2 * time.Second
const orbHoldingExitReason = "ORB: истёк срок удержания в 12 пятиминутных свечей"
const missedIntradayExitReason = "просроченный внутридневной выход"
const hardSessionExitReason = "выход до закрытия дня (жёсткий рез)"
const hardSessionShortExitReason = "выход до закрытия дня (жёсткий рез, шорт)"
const timeStopExitReason = "time-stop: превышено время удержания"
const timeStopShortExitReason = timeStopExitReason + " (шорт)"

// Manual confirmation is a decision gate for entries and discretionary exits.
// It cannot suspend a bounded urgent reduction or an existing exit obligation.
// This classification grants no order permission: placeAutomatic still checks
// current holdings, lot size, conflicting orders and uncertain execution.
func automaticRiskReduction(a Action, held int) bool {
	return a.Shares > 0 && isExit(a, held) &&
		(a.Protect || a.EODExit || a.ExitIntentID != "" ||
			(urgentMarketExit(a) && !isDiscretionaryExitReason(a.Reason)))
}

// The ledger only bounds time spent on price reads. Order placement still
// requires the ordinary account and execution checks.
func (e *Engine) mandatoryCycleExitsDue(at time.Time) bool {
	e.mu.Lock()
	var tickers []string
	for ticker, position := range e.ledger {
		if position == nil || position.qty == 0 {
			continue
		}
		if intent, closing := e.exitContinuations[ticker]; closing {
			if !intent.Suspended {
				e.mu.Unlock()
				return true
			}
		} else if position.orbHoldingExpired(at) || (e.winPeak[ticker] <= 0 && position.timeStopElapsed(e.cfg.TimeStop, at)) {
			e.mu.Unlock()
			return true
		} else if e.iday != nil && !e.iday.HoldOvernight(ticker) {
			if e.iday.MissedExit(ticker, position.entryTime, at) {
				e.mu.Unlock()
				return true
			}
			tickers = append(tickers, ticker)
		}
	}
	iday, schedule := e.iday, e.sessionSchedule
	e.mu.Unlock()
	for _, ticker := range tickers {
		if schedule.decision(iday, ticker, at).HardExit {
			return true
		}
	}
	return false
}

func (p *ledgerPos) orbHoldingExpired(at time.Time) bool {
	deadline := p.orbHoldingDeadline()
	return !deadline.IsZero() && !at.Before(deadline)
}

func (p *ledgerPos) orbHoldingDeadline() time.Time {
	if p == nil || p.qty <= 0 || !p.entryCaptured || p.entryDecision == nil || !p.entryDecision.Buy ||
		!strategy.IsOpeningRange(p.entryDecision.Strategy) || p.entryTime.IsZero() {
		return time.Time{}
	}
	// The evaluation settles the first fill before counting an M5 close
	// on the same minute. Later fills do not move the holding deadline.
	const step = openingrange.ReviewedSignalMinutes * time.Minute
	return p.entryTime.Add(-time.Nanosecond).Truncate(step).Add(openingrange.ReviewedMaxHoldBars * step)
}

func (p *ledgerPos) timeStopDeadline(timeout time.Duration) time.Time {
	if timeout <= 0 || p == nil || p.qty == 0 || p.entryTime.IsZero() {
		return time.Time{}
	}
	// Keep the original entry time for attribution and restart the holding
	// period on the most recent addition to the position.
	start := p.entryTime
	if p.lastAdd.After(start) {
		start = p.lastAdd
	}
	return start.Add(timeout)
}

func (p *ledgerPos) timeStopElapsed(timeout time.Duration, at time.Time) bool {
	deadline := p.timeStopDeadline(timeout)
	return !deadline.IsZero() && !at.Before(deadline)
}

type scheduledExit struct {
	action         Action
	keepUrgentExit bool
}

func scheduledMarketExit(ticker string, qty int, reason string) scheduledExit {
	short := qty < 0
	return scheduledExit{
		action: Action{Ticker: ticker, Shares: max(qty, -qty), IsBuy: short, Cover: short, Short: short,
			EODExit: true, Reason: reason},
		keepUrgentExit: reason != missedIntradayExitReason,
	}
}

// A scheduled exit supersedes other decisions for its ticker. The automatic
// placement path persists the obligation and rechecks holdings at submission.
func (e *Engine) mandatoryScheduledExits(at time.Time, positions map[string]int, marks map[string]positionPriceObservation, actions []Action) []Action {
	if len(positions) == 0 {
		return actions
	}
	e.mu.Lock()
	iday, schedule := e.iday, e.sessionSchedule
	e.mu.Unlock()
	due := make(map[string]scheduledExit)
	if iday != nil {
		for ticker, qty := range positions {
			if qty == 0 || iday.HoldOvernight(ticker) || !schedule.decision(iday, ticker, at).HardExit {
				continue
			}
			reason := hardSessionExitReason
			if qty < 0 {
				reason = hardSessionShortExitReason
			}
			due[ticker] = scheduledMarketExit(ticker, qty, reason)
		}
	}

	observedAt := time.Now()
	e.mu.Lock()
	for ticker, qty := range positions {
		p := e.ledger[ticker]
		if qty == 0 || p == nil || p.qty != qty {
			continue
		}
		var reason string
		_, hardExit := due[ticker]
		switch {
		case iday.MissedExit(ticker, p.entryTime, at):
			reason = missedIntradayExitReason
		case hardExit:
			continue
		case p.orbHoldingExpired(at):
			reason = orbHoldingExitReason
		case p.timeStopElapsed(e.cfg.TimeStop, at):
			mark := marks[ticker]
			usableMark := usablePositionObservation(mark, qty, observedAt, e.entryFreshnessRequired())
			// A fresh position mark can show that a tracked position has fallen
			// back to entry even when the strategy has no usable candle.
			if e.winPeak[ticker] > 0 && (!usableMark || p.avg <= 0 || (mark.Price-p.avg)*float64(qty) > 0) {
				continue
			}
			if usableMark {
				if _, profitable := e.projectedPositionExitNet(mark, qty, p.avg, p.realized-p.commission); profitable {
					continue
				}
			}
			reason = timeStopExitReason
			if qty < 0 {
				reason = timeStopShortExitReason
			}
		default:
			continue
		}
		due[ticker] = scheduledMarketExit(ticker, qty, reason)
	}
	e.mu.Unlock()
	if len(due) == 0 {
		return actions
	}
	out := make([]Action, 0, len(actions)+len(due))
	for _, action := range actions {
		close, overdue := due[action.Ticker]
		if !overdue {
			out = append(out, action)
		} else if close.keepUrgentExit && action.Shares == close.action.Shares && urgentMarketExit(action) &&
			!isDiscretionaryExitReason(action.Reason) && automaticRiskReduction(action, positions[action.Ticker]) {
			action.EODExit = true
			due[action.Ticker] = scheduledExit{action: action}
		}
	}
	tickers := make([]string, 0, len(due))
	for ticker := range due {
		tickers = append(tickers, ticker)
	}
	sort.Strings(tickers)
	for _, ticker := range tickers {
		out = append(out, due[ticker].action)
	}
	return out
}

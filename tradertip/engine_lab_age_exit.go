package main

import (
	"fmt"
	"slices"
	"time"

	"tradertip/internal/formulamarket"
	"tradertip/internal/risk"
)

// A missing candle-volume receipt prevents ordinary formula evaluation. An
// independent age clause can still require a reduction at an elapsed boundary.
// Never synthesize candles, mark a fill, or authorize entry from the book.
func (e *Engine) labAgeExits(at time.Time, cycle *labFormulaCycle, quotes []Quote, positions map[string]int, marks map[string]positionPriceObservation, actions []Action) []Action {
	if cycle == nil || len(cycle.exits) == 0 || e.sessionSchedule == nil || e.isManual() {
		return actions
	}
	if identity, ok := e.br.(interface{ Live() bool }); !ok || identity.Live() {
		return actions
	}
	for i := range quotes {
		q := &quotes[i]
		scan := q.labScan
		if scan == nil || scan.ExitState != "market_unavailable" || q.FormulaExit {
			continue
		}
		rule, ok := cycle.exits[q.Ticker]
		if !ok || rule.formula == nil || !rule.formula.Allows(q.Ticker) || rule.origin.Number == 0 ||
			scan.ExitRevision != rule.origin.RevisionID || scan.ExitNumber != rule.origin.Number {
			continue
		}
		if _, structure := labStructurePlan(rule); structure {
			continue
		}
		minutes := rule.formula.Minutes()
		qty, mark := positions[q.Ticker], marks[q.Ticker]
		if minutes <= 0 || minutes >= formulamarket.DailyFormulaMinutes || mark.Basis == "source_bar" ||
			!usablePositionObservation(mark, qty, at, true) || slices.ContainsFunc(actions, func(a Action) bool { return a.Ticker == q.Ticker }) {
			continue
		}
		step := time.Duration(minutes) * time.Minute
		midnight := behaviorMidnight(at)
		cut := midnight.Add(at.Sub(midnight).Truncate(step))
		if mark.At.Before(cut) || !e.sessionSchedule.closedObservation(q.Ticker, cut, at, step).InContinuousPhase(at) {
			continue
		}
		if action, ok := e.labAgeReduction(q.Ticker, qty, rule, cut, mark); ok {
			actions = append(actions, action)
			scan.ExitState = "matched"
		}
	}
	return actions
}

func (e *Engine) labAgeReduction(ticker string, qty int, rule labFormulaRule, cut time.Time, mark positionPriceObservation) (Action, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.ledger[ticker]
	if !p.labOwned() || p.qty != qty || !p.entryCaptured || p.entryDecisionIssue != "" || p.entryTime.IsZero() ||
		*p.entryDecision.StrategyOrigin != rule.origin || !rule.formula.ExitDueByAge(cut.Sub(p.entryTime)) {
		return Action{}, false
	}
	if _, pending := e.exitContinuations[ticker]; pending {
		return Action{}, false
	}
	for _, order := range e.pending {
		if order != nil && order.Ticker == ticker && (order.Status == statusWorking || order.Status == statusPartial || order.Status == statusProposed) {
			return Action{}, false
		}
	}
	life := e.positionLifeLocked(ticker)
	if life == "" {
		return Action{}, false
	}
	reason := fmt.Sprintf("Выход по сроку удержания стратегии №%d · M%d до %s МСК · %s %.8g", rule.origin.Number, rule.formula.Minutes(), cut.In(risk.MSK).Format("02.01 15:04"), mark.Basis, mark.Price)
	a := scheduledMarketExit(ticker, qty, reason).action
	a.PositionLifeID, a.positionRequired, a.positionAccepted, a.positionMaxShares = life, true, true, a.Shares
	a.reductionBook = mark.book
	return a, automaticRiskReduction(a, qty)
}

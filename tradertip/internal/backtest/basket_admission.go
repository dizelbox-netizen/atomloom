package backtest

import (
	"time"
	"tradertip/internal/intraday"
)

// BasketAdmissionAudit covers actionable opening signals that reached the
// flat-position admission branches. It is distinct from execution: scheduled
// candidates can subsequently fail cash, capacity, frequency or fill checks.
// HOLD decisions and protective/existing-position handling are outside scope.
type BasketAdmissionAudit struct {
	Schema    string
	Scope     string
	Journal   bool
	Evaluated int
	Scheduled int
	Rejected  map[string]int
	BySide    map[string]int
	Events    []BasketAdmissionEvent `json:",omitempty"`
}

// BasketAdmissionEvent records the first failed condition, not every condition
// that would also have failed. A known source interval yields SourceEnd and
// DecisionAt; zero times explicitly preserve an unknown legacy source clock.
// EntryScore is the engine's signal strength, never a probability of profit.
type BasketAdmissionEvent struct {
	Ticker, Side, Origin, Reason string
	Detail                       string `json:",omitempty"`
	SourceBegin, SourceEnd       time.Time
	DecisionAt                   time.Time
	SourceIntervalMinutes        int
	SignalBar, SourceBars        int
	DailyHalted, DrawdownHalted  bool
	Composite, EntryScore        *float64                  `json:",omitempty"`
	ExpectedNetReturn            *float64                  `json:",omitempty"`
	TechnicalBuyVotes            *uint8                    `json:",omitempty"`
	VWAP                         *intraday.VWAPObservation `json:",omitempty"`
}

func newBasketAdmissionAudit(journal bool) *BasketAdmissionAudit {
	return &BasketAdmissionAudit{Schema: "basket-entry-admission-v1",
		Scope:   "flat_position_actionable_signals_before_execution_not_all_strategy_decisions",
		Journal: journal, Rejected: map[string]int{}, BySide: map[string]int{}}
}

func (a *BasketAdmissionAudit) note(e BasketAdmissionEvent) {
	a.Evaluated++
	a.BySide[e.Side]++
	if e.Reason == "scheduled" {
		a.Scheduled++
	} else {
		a.Rejected[e.Reason]++
	}
	if a.Journal {
		a.Events = append(a.Events, e)
	}
}

func admissionScore(v float64) *float64 {
	if !finiteBasketValue(v) {
		return nil
	}
	return &v
}

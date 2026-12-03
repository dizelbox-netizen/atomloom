package backtest

import "time"

// BasketReversalExitMode is a fixed BACKTEST experiment, never an execution
// permission. There is deliberately no tunable confirmation-bar count.
type BasketReversalExitMode string

const (
	ReversalConfirmNextClose BasketReversalExitMode = "confirm_next_close"
	ReversalDelayNextClose   BasketReversalExitMode = "delay_next_close"
	ReversalProtectiveTimed  BasketReversalExitMode = "protective_timed"
)

type BasketReversalExitAudit struct {
	Schema, Scope string
	Mode          BasketReversalExitMode
	Actions       map[string]int
	Events        []BasketReversalExitEvent `json:",omitempty"`
	journal       bool
}

type BasketReversalExitEvent struct {
	Ticker, Action, Detail string
	EntryBar               int
	At, FirstAt            time.Time
}

type basketReversalState struct {
	entryBar int
	begin    time.Time
	firstAt  time.Time
}

func basketReversalConfigurationFailure(p BasketParams) string {
	if p.ReversalExitMode == "" {
		return ""
	}
	switch p.ReversalExitMode {
	case ReversalConfirmNextClose, ReversalDelayNextClose:
	case ReversalProtectiveTimed:
		if p.MaxHoldBars <= 0 {
			return "protective_timed_exit_requires_holding_limit"
		}
	default:
		return "invalid_reversal_exit_mode"
	}
	if p.Short || (p.Leverage != 0 && p.Leverage != 1) || (p.Risk.ShortLeverage != 0 && p.Risk.ShortLeverage != 1) {
		return "reversal_exit_requires_cash_long_only"
	}
	if !p.Intraday {
		return "reversal_exit_requires_intraday"
	}
	return ""
}

func newBasketReversalExitAudit(mode BasketReversalExitMode, journal bool) *BasketReversalExitAudit {
	if mode == "" {
		return nil
	}
	return &BasketReversalExitAudit{Schema: "basket-reversal-exit-v1", Mode: mode,
		Scope: "backtest_closed_source_confirmation_not_live_or_validated_edge", Actions: map[string]int{}, journal: journal}
}

func (a *BasketReversalExitAudit) note(ticker string, entry int, at, first time.Time, action, detail string) {
	if a == nil {
		return
	}
	a.Actions[action]++
	if a.journal {
		a.Events = append(a.Events, BasketReversalExitEvent{Ticker: ticker, EntryBar: entry,
			At: at, FirstAt: first, Action: action, Detail: detail})
	}
}

func (a *BasketReversalExitAudit) clear(s *basketReversalState, ticker string, entry int, at time.Time, reason string) {
	if !s.firstAt.IsZero() {
		a.note(ticker, entry, at, s.firstAt, "cleared_by_reduction", reason)
	}
	*s = basketReversalState{}
}

// observe is called once at a completed source bar, after all protected exits.
// It can only create a decision for the existing persistent reduction engine;
// no fill is invented here. Unknown clocks never confirm a reversal.
func (a *BasketReversalExitAudit) observe(s *basketReversalState, ticker string, entry int,
	begin time.Time, minutes int, eligible, earlyLoss bool) bool {
	if a == nil {
		return eligible
	}
	if begin.IsZero() || minutes <= 0 || entry < 0 {
		*s = basketReversalState{}
		a.note(ticker, entry, time.Time{}, time.Time{}, "invalid_clock", "")
		return false
	}
	at := begin.Add(time.Duration(minutes) * time.Minute)
	if earlyLoss {
		a.note(ticker, entry, at, s.firstAt, "early_loss_bypass", "")
		*s = basketReversalState{}
		return true
	}
	if a.Mode == ReversalProtectiveTimed {
		if eligible {
			a.note(ticker, entry, at, time.Time{}, "ordinary_reversal_skipped", "")
		}
		return false
	}
	if !s.firstAt.IsZero() && s.entryBar != entry {
		a.note(ticker, entry, at, s.firstAt, "position_reset", "")
		*s = basketReversalState{}
	}
	if !s.firstAt.IsZero() {
		if !begin.After(s.begin) {
			a.note(ticker, entry, at, s.firstAt, "duplicate_or_reversed_clock", "")
			return false
		}
		msk := time.FixedZone("MSK", 3*60*60)
		if !begin.Equal(s.begin.Add(time.Duration(minutes)*time.Minute)) || begin.In(msk).Format("2006-01-02") != s.begin.In(msk).Format("2006-01-02") {
			a.note(ticker, entry, at, s.firstAt, "gap_reset", "")
			*s = basketReversalState{}
		} else if a.Mode == ReversalDelayNextClose || eligible {
			action := "confirmed"
			if a.Mode == ReversalDelayNextClose {
				action = "delay_elapsed"
			}
			a.note(ticker, entry, at, s.firstAt, action, "")
			*s = basketReversalState{}
			return true
		} else {
			a.note(ticker, entry, at, s.firstAt, "signal_withdrawn", "")
			*s = basketReversalState{}
		}
	}
	if eligible {
		*s = basketReversalState{entryBar: entry, begin: begin, firstAt: at}
		a.note(ticker, entry, at, at, "armed", "")
	}
	return false
}

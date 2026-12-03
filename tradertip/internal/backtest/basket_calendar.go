package backtest

import (
	"time"

	"tradertip/internal/intraday"
	"tradertip/internal/sessioncalendar"
)

type BasketCalendarEvent struct {
	Ticker, Action        string
	Begin, Until, KnownAt time.Time
	Decision              sessioncalendar.Decision
}
type BasketCalendarAudit struct {
	Schema, CalendarID, Scope                   string
	Required                                    bool
	SourceIndependentlyAttested, LiveAuthorized bool
	UnsupportedVolumeWindows                    int
	Rejected                                    map[string]int
	Events                                      []BasketCalendarEvent
}

func newBasketCalendarAudit(p BasketParams) *BasketCalendarAudit {
	if p.SessionCalendar == nil && !p.RequireSessionCalendar {
		return nil
	}
	return &BasketCalendarAudit{Schema: "basket-session-calendar-v1", CalendarID: p.SessionCalendar.ID(), Required: p.RequireSessionCalendar,
		Scope: "causal_admission_and_retrospective_physical_feasibility_not_independent_regime_attestation", Rejected: map[string]int{}}
}
func (a *BasketCalendarAudit) note(ticker, action string, begin, end, known time.Time, d sessioncalendar.Decision) {
	if a == nil {
		return
	}
	if !d.Allowed {
		a.Rejected[d.Reason]++
	}
	a.Events = append(a.Events, BasketCalendarEvent{ticker, action, begin, end, known, d})
}

func validateBasketCalendar(a *BasketInputAudit, stocks []BasketStock, p BasketParams) {
	if p.RequireSessionCalendar && p.SessionCalendar == nil {
		a.note("", -1, "session_calendar_required", true)
	}
	if p.SessionCalendar != nil {
		for _, s := range stocks {
			if s.IntervalMinutes <= 0 {
				a.note(s.Ticker, -1, "calendar_interval_required", true)
			}
		}
	}
	if p.IntradayCalendarMargins {
		for _, minutes := range []int{p.IntradayEntryCutoffMin, p.IntradayProfitExitMin, p.IntradayExitMin} {
			if minutes < 0 || minutes > intraday.DefaultCloseMinutes {
				a.note("", -1, "invalid_intraday_calendar_margin", true)
				break
			}
		}
	}
}

// Keep the calendar's minimum safety margin when a later cutoff is requested.
func basketPhaseMargin(useConfigured bool, minimum time.Duration, minutes int) time.Duration {
	if !useConfigured {
		return minimum
	}
	return max(minimum, time.Duration(minutes)*time.Minute)
}

func basketCalendarEntry(p BasketParams, ticker string, begin, end, known time.Time) sessioncalendar.Decision {
	if p.SessionCalendar == nil && !p.RequireSessionCalendar {
		return sessioncalendar.Decision{Allowed: true}
	}
	configured := max(p.IntradayEntryCutoffMin, p.IntradayExitMin)
	lead := basketPhaseMargin(p.Intraday && p.IntradayCalendarMargins, intraday.DefaultEntryCutoff, configured)
	return p.SessionCalendar.EntryFor(ticker, begin, end, known, lead)
}
func basketCalendarWindow(p BasketParams, ticker string, begin, end, known time.Time) sessioncalendar.Decision {
	if p.SessionCalendar == nil && !p.RequireSessionCalendar {
		return sessioncalendar.Decision{Allowed: true}
	}
	return p.SessionCalendar.WindowFor(ticker, begin, end, known)
}

func basketCalendarSignalAt(p BasketParams, ticker string, begin, end, at time.Time) sessioncalendar.Decision {
	if !p.Intraday || p.SessionCalendar == nil {
		return basketCalendarWindow(p, ticker, begin, end, end)
	}
	d := p.SessionCalendar.ObservationFor(ticker, begin, end, at)
	if d.Allowed && !d.InContinuousPhase(at) {
		d.Allowed, d.Reason = false, "calendar_signal_phase_changed"
	}
	return d
}

// Market feasibility may use retrospective effective regimes. It must never
// replace the causal signal/entry policy or inform the strategy of future news.
func basketExecutionWindow(p BasketParams, ticker string, begin, end time.Time) sessioncalendar.Decision {
	if p.SessionCalendar == nil && !p.RequireSessionCalendar {
		return sessioncalendar.Decision{Allowed: true}
	}
	return p.SessionCalendar.ExecutionWindowFor(ticker, begin, end)
}

func basketCalendarExitDue(p BasketParams, ticker string, at time.Time) bool {
	lead := basketPhaseMargin(p.IntradayCalendarMargins, intraday.DefaultExitBefore, p.IntradayExitMin)
	return (p.SessionCalendar != nil || p.RequireSessionCalendar) && p.SessionCalendar.ExitDueFor(ticker, at, at, lead)
}

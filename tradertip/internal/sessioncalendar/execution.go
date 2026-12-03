package sessioncalendar

import "time"

const ExecutionBasis = "retrospective_physical_feasibility_only"

// ExecutionWindowFor checks the latest declared history of the physical market.
// Its source may have been published after the window. This is an execution
// feasibility check, never a signal, early notice, or substitute for WindowFor.
// Callers must also retain their causal admission and risk checks. Source truth
// and actual historical availability are not independently attested here.
func (c *Calendar) ExecutionWindowFor(ticker string, begin, end time.Time) Decision {
	base := c.executionWindow("", begin, end)
	if ticker == "" {
		return base
	}
	specific := c.executionWindow(ticker, begin, end)
	if base.RecordID == "" {
		if specific.RecordID != "" {
			return specific
		}
		return base
	}
	if specific.RecordID == "" || !base.Allowed {
		return base
	}
	if !specific.Allowed {
		return specific
	}
	base.RecordID = digest([]byte(base.RecordID + "|" + specific.RecordID))
	if specific.KnownAt.After(base.KnownAt) {
		base.KnownAt = specific.KnownAt
	}
	if specific.PhaseFrom.After(base.PhaseFrom) {
		base.PhaseFrom = specific.PhaseFrom
	}
	if specific.PhaseUntil.Before(base.PhaseUntil) {
		base.PhaseUntil = specific.PhaseUntil
	}
	return base
}

func (c *Calendar) executionWindow(ticker string, begin, end time.Time) Decision {
	d := Decision{Reason: "calendar_missing", Basis: ExecutionBasis}
	if c == nil {
		return d
	}
	d.CalendarID = c.id
	if begin.IsZero() || !end.After(begin) {
		d.Reason = "calendar_invalid_window"
		return d
	}
	rows := c.days[begin.In(msk).Format("2006-01-02")+"|"+ticker]
	if len(rows) == 0 {
		d.Reason = "calendar_day_unknown"
		return d
	}
	r := rows[len(rows)-1]
	d.RecordID, d.KnownAt = r.id, r.KnownAt
	for _, p := range r.Phases {
		if !begin.Before(p.From) && begin.Before(p.Until) {
			d.Mode, d.PhaseFrom, d.PhaseUntil = p.Mode, p.From, p.Until
			if p.Mode != Continuous {
				d.Reason = "calendar_mode_unsupported"
				return d
			}
			if end.After(p.Until) {
				d.Reason = "calendar_window_crosses_phase"
				return d
			}
			d.Allowed, d.Reason = true, ""
			return d
		}
	}
	d.Reason = "calendar_closed"
	return d
}

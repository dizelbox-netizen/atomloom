package main

import (
	"bytes"
	"encoding/json"
	"fmt"

	"tradertip/internal/backtest"
	"tradertip/internal/sessioncalendar"
)

// Preserve invalid raw declarations for the existing recorded rejection path.
// This only attaches a parseable immutable calendar; validation below still
// rejects missing, conflicting or malformed explicit declarations.
func captureBasketCalendar(raw []byte, p backtest.BasketParams) backtest.BasketParams {
	p.RequireSessionCalendar = p.RequireSessionCalendar || p.Intraday
	var declaration struct {
		Calendar json.RawMessage `json:"calendar"`
	}
	if json.Unmarshal(raw, &declaration) == nil && len(declaration.Calendar) > 0 && p.SessionCalendar == nil {
		if c, e := sessioncalendar.Parse(declaration.Calendar); e == nil {
			p.SessionCalendar = c
		}
	}
	return p
}

func bindBasketCalendar(d basketResearchDeclaration, p backtest.BasketParams) (backtest.BasketParams, error) {
	p.RequireSessionCalendar = p.RequireSessionCalendar || p.Intraday
	if len(d.Calendar) == 0 {
		if p.SessionCalendar != nil {
			return p, fmt.Errorf("session calendar must match an explicit research declaration")
		}
		if p.RequireSessionCalendar {
			return p, fmt.Errorf("intraday research requires an explicit historical session calendar")
		}
		return p, nil
	}
	c, e := sessioncalendar.Parse(d.Calendar)
	if e != nil {
		return p, e
	}
	if p.SessionCalendar != nil && !bytes.Equal(p.SessionCalendar.Artifact(), c.Artifact()) {
		return p, fmt.Errorf("conflicting research session calendars")
	}
	p.SessionCalendar = c
	return p, nil
}

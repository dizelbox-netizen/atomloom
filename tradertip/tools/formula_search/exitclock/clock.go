// Package exitclock is a research-only arbitration rule for the minute simulator.
// It never places, cancels or modifies a broker order.
package exitclock

import "time"

type Position struct {
	Symbol   string
	Strategy uint64
	Opened   time.Time
	Shares   int
}

// A Limit is bound to one position and one expected acknowledgement.
// A partial fill or a later status cannot authorize another sale.
type Limit struct {
	Position
	Eligible time.Time
}

type Intent struct {
	Limit
	Observed time.Time
}

// Observe records a formula decision only while the original protective order
// still has exclusive ownership. It uses no price from the execution minute.
func (i *Intent) Observe(order Limit, at time.Time, matched bool) bool {
	if order.Symbol == "" || order.Strategy == 0 || order.Opened.IsZero() || order.Shares <= 0 ||
		!at.After(order.Opened) || at.After(order.Eligible) || order.Eligible.Sub(at) > 5*time.Minute {
		return false
	}
	if !i.Observed.IsZero() && (i.Limit != order || !at.After(i.Observed)) {
		return false
	}
	if matched && i.Observed.IsZero() {
		*i = Intent{Limit: order, Observed: at}
	}
	return true
}

// Resolve consumes the intent even on a stale, filled or inconsistent report.
// An ordinary exit gets a new delay starting at acknowledgement, never at the
// earlier signal. The caller continues to model volume, costs and partial fills.
func (i *Intent) Resolve(order Limit, known time.Time, expired bool, delay time.Duration, end time.Time) (time.Time, bool) {
	prev := *i
	*i = Intent{}
	due := known.Add(delay)
	if !expired || prev.Observed.IsZero() || prev.Limit != order || !known.Equal(order.Eligible.Add(time.Minute)) ||
		delay <= 0 || delay > 5*time.Minute || delay%time.Minute != 0 || !due.Before(end) ||
		!prev.Observed.Before(known) || prev.Observed.Before(order.Eligible.Add(-delay)) {
		return time.Time{}, false
	}
	return due, true
}

// CrossesClose uses a midnight-aligned trading clock. An acknowledgement
// exactly at the close is processed first, so no conflict exists then.
func CrossesClose(minute, interval, delay int) bool {
	if minute < 0 || minute >= 1440 || interval < 1 || interval >= 1440 || delay < 1 || delay > 5 {
		return false
	}
	return interval-minute%interval <= delay
}

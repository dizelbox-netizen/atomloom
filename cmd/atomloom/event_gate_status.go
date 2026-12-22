package main

import (
	"regexp"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

var eventStatusTimestamp = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T([01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9](\.[0-9]{1,9})?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)

func parseEventStatusAt(raw string) (time.Time, error) {
	if len(raw) > 35 || !eventStatusTimestamp.MatchString(raw) {
		return time.Time{}, al.Reject(al.Invalid)
	}
	at, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil || at.Year() < 1 || at.UTC().Year() < 1 || at.UTC().Year() > 9999 {
		return time.Time{}, al.Reject(al.Invalid)
	}
	return at.UTC(), nil
}

// eventGateStatus projects a schedule from the current snapshot, not from
// historical state at at. An observed acceptance takes precedence over time.
func eventGateStatus(r process.Run, at time.Time) (al.Inputs, error) {
	if r.Event == nil || r.Due.IsZero() || !r.Deadline.After(r.Due) {
		return nil, al.Reject(al.Invalid)
	}
	accepted := r.Event.ID != ""
	phase := "waiting"
	switch {
	case accepted:
		phase = "matched"
	case at.Before(r.Due):
		phase = "not_open"
	case !at.Before(r.Deadline):
		phase = "expired"
	}
	return al.Inputs{
		"as_of":      at.UTC().Format(time.RFC3339Nano),
		"not_before": r.Due.UTC().Format(time.RFC3339Nano),
		"deadline":   r.Deadline.UTC().Format(time.RFC3339Nano),
		"accepted":   accepted,
		"phase":      phase,
	}, nil
}

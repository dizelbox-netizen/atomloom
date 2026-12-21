package process

import (
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

type Watch struct {
	Debounce, Cooldown, Idle       time.Duration
	Expires, Last, Sent, Since     time.Time
	Threshold                      int64
	Baseline, Candidate            int64
	Initialized, Missing, IdleSent bool
}

func (w *Watch) Observe(now time.Time, v *int64) []string {
	if !w.Expires.IsZero() && !now.Before(w.Expires) {
		return []string{"expired"}
	}
	if now.Before(w.Last) {
		return nil
	}
	if v == nil {
		var events []string
		if !w.Missing {
			events = append(events, "no_data")
		}
		w.Missing = true
		w.Since = time.Time{}
		if w.Initialized && w.Idle > 0 && !w.IdleSent && now.Sub(w.Last) >= w.Idle {
			w.IdleSent = true
			events = append(events, "idle")
		}
		return events
	}
	w.Last = now
	w.IdleSent = false
	var out []string
	if w.Missing {
		w.Missing = false
		out = append(out, "recovered")
	}
	if !w.Initialized {
		w.Baseline = *v
		w.Initialized = true
		return append(out, "baseline")
	}
	if *v == w.Baseline {
		w.Since = time.Time{}
		return out
	}
	if w.Since.IsZero() || w.Candidate != *v {
		w.Since = now
		w.Candidate = *v
	}
	if now.Sub(w.Since) < w.Debounce || !w.Sent.IsZero() && now.Sub(w.Sent) < w.Cooldown {
		return out
	}
	out = append(out, "changed")
	if *v > w.Baseline {
		out = append(out, "rise")
	} else {
		out = append(out, "fall")
	}
	if *v >= w.Threshold && w.Baseline < w.Threshold {
		out = append(out, "threshold")
	}
	w.Baseline = *v
	w.Sent = now
	w.Since = time.Time{}
	return out
}

func NextDaily(after time.Time, loc *time.Location, hour, minute int) (time.Time, error) {
	if loc == nil || hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return time.Time{}, al.Reject(al.Invalid)
	}
	x := after.In(loc).Truncate(time.Minute).Add(time.Minute)
	for range 3 * 24 * 60 {
		if x.Hour() == hour && x.Minute() == minute {
			return x, nil
		}
		x = x.Add(time.Minute)
	}
	return time.Time{}, al.Reject(al.Limit)
}

func NextInterval(due, now time.Time, d time.Duration, catchUp bool) (time.Time, error) {
	if d <= 0 {
		return time.Time{}, al.Reject(al.Invalid)
	}
	if !catchUp && !due.After(now) {
		due = due.Add(now.Sub(due) / d * d)
	}
	return due.Add(d), nil
}

func Admit(mode string, running, limit int) (string, error) {
	if limit < 1 || running < 0 {
		return "", al.Reject(al.Invalid)
	}
	switch mode {
	case "parallel":
		if running < limit {
			return "start", nil
		}
		return "queue", nil
	case "queue", "skip":
		if running == 0 {
			return "start", nil
		}
		return mode, nil
	}
	return "", al.Reject(al.Invalid)
}

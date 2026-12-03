package forecastbuffer

import (
	"math"
	"time"
)

type Plan struct {
	Issue, Signal       string
	Score               float64
	Entry, Exit, Reason string
}
type Feed struct {
	Disposition string `json:"disposition"`
	Issue       string `json:"issue"`
	TouchFeed   bool   `json:"touchFeed"`
	Task        *Task  `json:"task"`
}

// DecideFeed is the single native/research transition rule. Callers retain the
// original transient callback on KEEP; REPLACE never inherits permissions.
func DecideFeed(ticker string, old *Task, last time.Time, p *Plan, request, received time.Time, source string) Feed {
	if source == "" {
		source = "ai"
	}
	reject := func(issue string) Feed { return Feed{Disposition: "KEEP", Issue: issue} }
	if !tickerPattern.MatchString(ticker) || source != "ai" && source != "ai2" || request.IsZero() || received.Before(request) {
		return reject("buffer_feed_identity_or_clock_invalid")
	}
	if request.Before(last) || old != nil && (old.Source == source || old.Source == "" && source == "ai") && request.Before(old.Created) {
		return reject("buffer_feed_older_than_current")
	}
	cancel := func(issue string) Feed {
		d := "KEEP"
		if old != nil && (old.Source == source || old.Source == "" && source == "ai") {
			d = "DELETE"
		}
		return Feed{Disposition: d, Issue: issue, TouchFeed: true}
	}
	if p == nil {
		return Feed{Disposition: "KEEP", Issue: "buffer_model_not_ready", TouchFeed: true}
	}
	if p.Issue != "" {
		return cancel("buffer_model_refused")
	}
	if p.Signal == "" || p.Signal == "HOLD" {
		return cancel("buffer_model_hold")
	}
	if p.Signal != "BUY" && p.Signal != "SELL" || math.IsNaN(p.Score) || math.IsInf(p.Score, 0) || math.Abs(p.Score) > 1 {
		return cancel("buffer_plan_invalid")
	}
	entry, e := time.Parse(time.RFC3339, p.Entry)
	if e != nil {
		return cancel("buffer_entry_time_invalid")
	}
	if !entry.After(request) {
		return cancel("buffer_entry_not_future")
	}
	var exit time.Time
	if p.Exit != "" {
		exit, e = time.Parse(time.RFC3339, p.Exit)
		if e != nil || !exit.After(entry) {
			return cancel("buffer_exit_time_invalid")
		}
	}
	if old != nil && old.Source != source && !(old.Source == "" && source == "ai") && p.Score <= old.Score {
		return Feed{Disposition: "KEEP", Issue: "buffer_weaker_foreign_source", TouchFeed: true}
	}
	return Feed{Disposition: "REPLACE", TouchFeed: true, Task: &Task{Ticker: ticker, Signal: p.Signal, Score: p.Score, EntryAt: entry.UTC(), ExitAt: exit.UTC(), Created: request.UTC(), AvailableAt: received.UTC(), Reason: p.Reason, Source: source}}
}
func (v *Snapshot) Feed(ticker string, p *Plan, request, received time.Time, source string) (*Snapshot, Feed, error) {
	s := v.State()
	last := s.LastFeed[ticker]
	if source == "ai2" {
		last = s.LastFeed2[ticker]
	}
	step := DecideFeed(ticker, s.Tasks[ticker], last, p, request, received, source)
	if step.TouchFeed {
		if source == "ai2" {
			s.LastFeed2[ticker] = request
		} else {
			s.LastFeed[ticker] = request
		}
	}
	switch step.Disposition {
	case "REPLACE":
		s.Tasks[ticker] = step.Task
	case "DELETE":
		delete(s.Tasks, ticker)
	}
	next, e := Capture(s)
	return next, step, e
}

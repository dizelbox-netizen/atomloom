package main

import (
	"errors"
	"time"
	"tradertip/internal/aistrat"
	"tradertip/internal/forecastbuffer"
)

var errForecastBufferBusy = errors.New("forecast buffer capture busy")

func bufferTaskView(t *aiBufTask) *forecastbuffer.Task {
	if t == nil {
		return nil
	}
	view := &forecastbuffer.Task{Ticker: t.Ticker, Signal: t.Signal, Score: t.Score, EntryAt: t.EntryAt, ExitAt: t.ExitAt, Created: t.Created, AvailableAt: t.AvailableAt, ValidUntil: t.ValidUntil, Reason: t.Reason, Source: t.Source, AuthorityPresent: t.ai2Authority != nil}
	if t.forecastOrigin != nil {
		view.OriginID = t.forecastOrigin.ID()
	}
	if t.forecastOriginRejected != "" {
		view.OriginIssue = "buffer_forecast_origin_invalid"
	}
	return view
}

// Caller holds buffer.mu; only owned scalar/string/map copies, no callbacks or I/O.
func (b *forecastBuffer) captureStateLocked() forecastbuffer.State {
	s := forecastbuffer.State{Tasks: map[string]*forecastbuffer.Task{}, LastFeed: map[string]time.Time{}, LastFeed2: map[string]time.Time{}, Held: map[string]int{}}
	for k, t := range b.tasks {
		s.Tasks[k] = bufferTaskView(t)
	}
	for k, v := range b.lastFeed {
		s.LastFeed[k] = v
	}
	for k, v := range b.lastFeed2 {
		s.LastFeed2[k] = v
	}
	for k, v := range b.held {
		s.Held[k] = v
	}
	return s
}
func (b *forecastBuffer) trySnapshot() (*forecastbuffer.Snapshot, error) {
	if b == nil {
		return nil, errors.New("forecast buffer absent")
	}
	if !b.mu.TryLock() {
		return nil, errForecastBufferBusy
	}
	s := b.captureStateLocked()
	b.mu.Unlock()
	return forecastbuffer.Capture(s)
}

type bufferEntryObservation struct {
	State             string               `json:"state"`
	At                time.Time            `json:"at"`
	Ticker            string               `json:"ticker"`
	AuthorityObserved *bool                `json:"authorityObserved"`
	Result            forecastbuffer.Entry `json:"result"`
	Stable            bool                 `json:"stable"`
	Origin            string               `json:"origin,omitempty"`
	AI2ReleaseID      string               `json:"ai2ReleaseId,omitempty"`
}
type bufferProviderTrace struct {
	CheckProjection     bool   `json:"checkProjection,omitempty"`
	CheckInputWindow    bool   `json:"checkInputWindow,omitempty"`
	CheckReversalWindow bool   `json:"checkReversalWindow,omitempty"`
	ParametersID        string `json:"parametersID,omitempty"`
	parameters          string
	At                  time.Time                `json:"at"`
	Ticker              string                   `json:"ticker"`
	Source              *aistrat.ForecastSource  `json:"source"`
	Buffer              *bufferEntryObservation  `json:"buffer"`
	Fallback            *aistrat.ParametersInput `json:"fallback"`
	Issue               string                   `json:"issue"`
}

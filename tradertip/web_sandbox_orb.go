package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"time"

	"tradertip/internal/researchstore"
)

type sandboxORBView struct {
	Schema              string            `json:"schema"`
	State               string            `json:"state"`
	ReadOnly            bool              `json:"readOnly"`
	ExecutionAuthorized bool              `json:"executionAuthorized"`
	SignalMinutes       int               `json:"signalMinutes,omitempty"`
	Rows                []sandboxORBRow   `json:"rows"`
	Evaluation          orbEvaluationView `json:"evaluation"`
}

func (f *sandboxORBFeed) view(at time.Time) sandboxORBView {
	view := sandboxORBView{Schema: "sandbox-orb-observation-v1", State: "unavailable", ReadOnly: true, Rows: []sandboxORBRow{}}
	if f == nil {
		return view
	}
	view.SignalMinutes = orbSignalMinutes(f.observationSchema())
	open, first, last := f.observationWindow(at)
	through := at.Truncate(time.Minute)
	if through.Before(first) || through.After(last) {
		view.State = "outside_window"
		for _, ticker := range f.tickers {
			view.Rows = append(view.Rows, sandboxORBRow{Ticker: ticker, Status: "outside_window"})
		}
		return view
	}
	f.mu.RLock()
	if f.sampledThrough.Equal(through) {
		view.Rows = slices.Clone(f.rows)
	}
	f.mu.RUnlock()
	if len(view.Rows) == 0 {
		view.State = "waiting"
		for _, ticker := range f.tickers {
			view.Rows = append(view.Rows, sandboxORBRow{Ticker: ticker, Status: "waiting", Expected: int(through.Sub(open) / time.Minute)})
		}
		return view
	}
	view.State = "observing"
	for i, row := range view.Rows {
		if row.Status == "ready" {
			phase := f.schedule.closedObservation(row.Ticker, through, at, through.Sub(open))
			if !phase.Allowed || phase.RecordID != row.recordID || !at.Before(phase.PhaseUntil) || row.ObservedAt == nil || at.Before(*row.ObservedAt) {
				view.Rows[i] = sandboxORBRow{Ticker: row.Ticker, Status: "calendar_unconfirmed", Expected: row.Expected}
			}
		}
	}
	return view
}

func (d *dashboard) apiSandboxORB(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	at := time.Now()
	view := d.sandboxORB.view(at)
	root := d.researchRoot
	if root == "" && d.researchReportPath != "" {
		root = filepath.Dir(filepath.Dir(d.researchReportPath))
	}
	view.Evaluation = readORBEvaluationView(root, at)
	writeJSON(w, view)
}

type sandboxORBArchiveView struct {
	Schema              string                  `json:"schema"`
	State               string                  `json:"state"`
	ReadOnly            bool                    `json:"readOnly"`
	ExecutionAuthorized bool                    `json:"executionAuthorized"`
	SignalMinutes       int                     `json:"signalMinutes,omitempty"`
	Ticker              string                  `json:"ticker,omitempty"`
	Through             *time.Time              `json:"through,omitempty"`
	DecisionAt          *time.Time              `json:"decisionAt,omitempty"`
	ObservationID       string                  `json:"observationID,omitempty"`
	Signals             []sandboxORBSignal      `json:"signals,omitempty"`
	EntryBook           *sandboxORBBookView     `json:"entryBook,omitempty"`
	ExitBook            *sandboxORBExitBookView `json:"exitBook5m,omitempty"`
}

func (d *dashboard) apiSandboxORBArchive(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	view := sandboxORBArchiveView{Schema: "sandbox-orb-archive-v1", ReadOnly: true}
	respond := func(status int, state string) {
		view.State = state
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(view)
	}
	f := d.sandboxORB
	if f == nil || f.journal == "" {
		respond(http.StatusServiceUnavailable, "unavailable")
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(query["ticker"]) != 1 || len(query["day"]) != 1 || len(query["minute"]) > 1 ||
		len(query["signalMinutes"]) > 1 {
		respond(http.StatusBadRequest, "invalid_selection")
		return
	}
	var schemas []string
	switch query.Get("signalMinutes") {
	case "5":
		schemas = []string{orbObservationM5Schema}
	case "1":
		schemas = []string{orbObservationSchema}
	case "":
		schemas = []string{orbObservationM5Schema, orbObservationSchema}
	default:
		respond(http.StatusBadRequest, "invalid_selection")
		return
	}
	ticker, day, minute := query.Get("ticker"), query.Get("day"), query.Get("minute")
	loc := behaviorMidnight(time.Now()).Location()
	date, err := time.ParseInLocation(time.DateOnly, day, loc)
	if err != nil || date.Format(time.DateOnly) != day || !slices.Contains(f.tickers, ticker) {
		respond(http.StatusBadRequest, "invalid_selection")
		return
	}
	_, first, last := f.observationWindow(date)
	if minute != "" {
		const layout = "2006-01-02 15:04"
		requested := day + " " + minute
		at, err := time.ParseInLocation(layout, requested, loc)
		if err != nil || at.Format(layout) != requested || at.Before(first) || at.After(last) {
			respond(http.StatusBadRequest, "invalid_selection")
			return
		}
		first, last = at, at
	}
	if !f.archiveRead.TryLock() {
		respond(http.StatusServiceUnavailable, "busy")
		return
	}
	defer f.archiveRead.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	for through := last; !through.Before(first); through = through.Add(-time.Minute) {
		if ctx.Err() != nil {
			respond(http.StatusServiceUnavailable, "unavailable")
			return
		}
		var raw []byte
		var selected int
		for _, schema := range schemas {
			raw, err = researchstore.ReadFile(orbObservationPathForSchema(f.journal, ticker, through, schema), orbObservationMaxBytes)
			if !errors.Is(err, os.ErrNotExist) {
				selected = orbSignalMinutes(schema)
				break
			}
		}
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			respond(http.StatusServiceUnavailable, "unavailable")
			return
		}
		doc, err := decodeSandboxORBObservation(raw)
		if err != nil || orbSignalMinutes(doc.Schema) != selected || doc.Ticker != ticker || !doc.Through.Equal(through) {
			respond(http.StatusUnprocessableEntity, "invalid_evidence")
			return
		}
		if f.archive == nil {
			respond(http.StatusServiceUnavailable, "unavailable")
			return
		}
		if err := f.archive.replay(ctx, doc, nil); err != nil {
			if ctx.Err() != nil || errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
				respond(http.StatusServiceUnavailable, "unavailable")
				return
			}
			respond(http.StatusUnprocessableEntity, "invalid_evidence")
			return
		}
		view.Ticker, view.Through, view.DecisionAt = doc.Ticker, &doc.Through, &doc.DecisionAt
		view.SignalMinutes = orbSignalMinutes(doc.Schema)
		view.ObservationID, view.Signals = researchstore.Hash(raw), doc.Signals
		view.EntryBook = f.archivedEntryBook(doc, view.ObservationID)
		if view.EntryBook != nil && view.EntryBook.Status == "received" {
			view.ExitBook = f.archivedExitBook(doc, view.ObservationID, time.Now())
		}
		respond(http.StatusOK, "verified")
		return
	}
	respond(http.StatusOK, "missing")
}

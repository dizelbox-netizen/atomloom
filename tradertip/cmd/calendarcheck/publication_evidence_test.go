package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/researchstore"
	"tradertip/internal/sessioncalendar"
	"tradertip/internal/sessionfeed"
)

func TestPublishedWindowsChecksSourceValidityAndBothPhaseScopes(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	opening := time.Date(2025, time.November, 5, 7, 0, 0, 0, time.UTC)
	observed := opening.Add(20 * time.Minute)
	validUntil := opening.Add(8 * time.Hour)
	source := []byte("fixture of the exchange notice")
	sourceHash := researchstore.Hash(source)
	put := func(name string, raw []byte) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	put(sourceHash+".source", source)
	phase := sessioncalendar.Phase{From: opening, Until: validUntil, Mode: sessioncalendar.Continuous}
	record := sessioncalendar.Record{Day: "2025-11-05", KnownAt: observed, PublishedAt: observed,
		SourceURL: "https://www.moex.com/test", SourceSHA256: sourceHash, Phases: []sessioncalendar.Phase{phase}}
	tradable, halted := record, record
	tradable.Ticker, halted.Ticker = "TRADABLE", "HALTED"
	stop := opening.Add(6 * time.Hour)
	halted.Phases = []sessioncalendar.Phase{{From: opening, Until: stop, Mode: sessioncalendar.Continuous},
		{From: stop, Until: validUntil, Mode: sessioncalendar.Halt}}
	encode := func(value any) []byte {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	calendarRaw := encode(sessioncalendar.Document{Schema: sessioncalendar.Schema, Board: "TQBR",
		Records: []sessioncalendar.Record{record, tradable, halted}})
	cal, err := sessioncalendar.Parse(calendarRaw)
	if err != nil {
		t.Fatal(err)
	}
	pubRaw := encode(sessionfeed.Publication{Schema: sessionfeed.Schema, ObservedAt: observed,
		ValidUntil: validUntil, CalendarID: cal.ID(), Calendar: calendarRaw})
	path := put("publication.json", pubRaw)
	signal := opening.Add(time.Hour)
	windows := []publishedWindow{
		{Ticker: "TRADABLE", From: opening, Until: signal, AsOf: signal, Observation: true},
		{Ticker: "TRADABLE", From: opening, Until: observed.Add(-time.Minute), AsOf: observed.Add(-time.Minute), Observation: true},
		{Ticker: "UNKNOWN", From: signal, Until: signal.Add(time.Minute), AsOf: signal},
		{Ticker: "HALTED", From: stop, Until: stop.Add(time.Minute), AsOf: stop},
		{Ticker: "TRADABLE", From: validUntil.Add(-time.Minute), Until: validUntil.Add(time.Minute), AsOf: validUntil.Add(-time.Minute)},
	}
	windowsRaw := encode(struct {
		Schema  string
		Windows []publishedWindow
	}{publishedWindowsSchema, windows})
	args := []string{"--publication", path, "--publication-sha256", researchstore.Hash(pubRaw),
		"--windows", put("windows.json", windowsRaw), "--windows-sha256", researchstore.Hash(windowsRaw)}
	var output, diagnostic bytes.Buffer
	if run(args, &output, &diagnostic) != 0 {
		t.Fatal(diagnostic.String())
	}
	var report publishedWindowsReport
	if err := json.Unmarshal(output.Bytes(), &report); err != nil || report.ExecutionAuthorized || report.CalendarID != cal.ID() || len(report.Results) != len(windows) {
		t.Fatalf("invalid report %s, %v", output.String(), err)
	}
	want := []string{"", "calendar_publication_after_decision", "calendar_instrument_unconfirmed", "calendar_mode_unsupported", "calendar_publication_expired"}
	for i, result := range report.Results {
		decision := result.Decision
		if decision.Reason != want[i] || decision.Allowed != (want[i] == "") {
			t.Fatalf("window %d: got %+v, expected %q", i, decision, want[i])
		}
	}
	put(sourceHash+".source", []byte("replaced exchange notice"))
	output.Reset()
	if run(args, &output, &diagnostic) == 0 || output.Len() != 0 {
		t.Fatal("accepted replacement source bytes")
	}
}

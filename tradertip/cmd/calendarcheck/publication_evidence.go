package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"regexp"
	"time"

	"tradertip/internal/researchstore"
	"tradertip/internal/sessioncalendar"
	"tradertip/internal/sessionfeed"
	"tradertip/internal/strictjson"
)

const publishedWindowsSchema = "published-phase-windows-v1"

var publishedTicker = regexp.MustCompile(`^[A-Z0-9._-]{1,32}$`)

type publishedWindow struct {
	Ticker      string
	From, Until time.Time
	AsOf        time.Time
	Observation bool
}

type publishedWindowResult struct {
	Window   publishedWindow
	Decision sessioncalendar.Decision
}

type publishedWindowsReport struct {
	Schema, PublicationSHA256, CalendarID, WindowsSHA256 string
	ObservedAt, ValidUntil                               time.Time
	Results                                              []publishedWindowResult
	ExecutionAuthorized                                  bool
}

func runPublishedWindows(f *flag.FlagSet, publication, publicationHash, windows, windowsHash string, out, diagnostics io.Writer) int {
	mixed := false
	f.Visit(func(v *flag.Flag) {
		switch v.Name {
		case "publication", "publication-sha256", "windows", "windows-sha256":
		default:
			mixed = true
		}
	})
	if mixed || f.NArg() != 0 || publication == "" || windows == "" || !validDigest(publicationHash) || !validDigest(windowsHash) {
		fmt.Fprintln(diagnostics, "published-window check requires a publication, windows and both SHA256 values")
		return 1
	}
	pubRaw, pubErr := researchstore.ReadFile(publication, 2<<20)
	windowRaw, windowErr := researchstore.ReadFile(windows, 1<<20)
	if pubErr != nil || windowErr != nil || !matchesDigest(pubRaw, publicationHash) || !matchesDigest(windowRaw, windowsHash) {
		fmt.Fprintln(diagnostics, "archived publication or windows unavailable or changed")
		return 1
	}
	report, err := checkPublishedWindows(publication, pubRaw, publicationHash, windowRaw, windowsHash, time.Now())
	if err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	if json.NewEncoder(out).Encode(report) != nil {
		return 1
	}
	return 0
}

func checkPublishedWindows(path string, pubRaw []byte, pubHash string, raw []byte, windowsHash string, now time.Time) (publishedWindowsReport, error) {
	calendar, publication, issue := sessionfeed.Verify(path, pubRaw, now)
	if issue != "" {
		return publishedWindowsReport{}, fmt.Errorf("archived calendar publication rejected: %s", issue)
	}
	var document struct {
		Schema  string
		Windows []publishedWindow
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if strictjson.Check(raw) != nil || decoder.Decode(&document) != nil || document.Schema != publishedWindowsSchema ||
		len(document.Windows) == 0 || len(document.Windows) > 5000 {
		return publishedWindowsReport{}, fmt.Errorf("published clock windows rejected")
	}
	result := publishedWindowsReport{Schema: publishedWindowsSchema, PublicationSHA256: pubHash, CalendarID: calendar.ID(),
		WindowsSHA256: windowsHash, ObservedAt: publication.ObservedAt, ValidUntil: publication.ValidUntil,
		Results: make([]publishedWindowResult, 0, len(document.Windows))}
	for _, window := range document.Windows {
		if (window.Ticker != "" && !publishedTicker.MatchString(window.Ticker)) || window.From.IsZero() ||
			!window.Until.After(window.From) || window.Until.Sub(window.From) > 24*time.Hour ||
			window.AsOf.IsZero() || window.AsOf.After(now) ||
			(window.Observation && window.AsOf.Before(window.Until)) ||
			(!window.Observation && !window.AsOf.Equal(window.From)) {
			return publishedWindowsReport{}, fmt.Errorf("invalid observed or execution clock")
		}
		result.Results = append(result.Results, publishedWindowResult{window, publishedDecision(calendar, publication, window)})
	}
	return result, nil
}

func publishedDecision(calendar *sessioncalendar.Calendar, publication sessionfeed.Publication, window publishedWindow) sessioncalendar.Decision {
	denied := sessioncalendar.Decision{CalendarID: calendar.ID()}
	if window.AsOf.Before(publication.ObservedAt) {
		denied.Reason = "calendar_publication_after_decision"
		return denied
	}
	if !window.AsOf.Before(publication.ValidUntil) || window.Until.After(publication.ValidUntil) {
		denied.Reason = "calendar_publication_expired"
		return denied
	}
	check := calendar.WindowFor
	if window.Observation {
		check = calendar.ObservationFor
	}
	if board := check("", window.From, window.Until, window.AsOf); !board.Allowed || window.Ticker == "" {
		return board
	}
	if !calendar.HasInstrumentRecord(window.Ticker, window.AsOf) {
		denied.Reason = "calendar_instrument_unconfirmed"
		return denied
	}
	return check(window.Ticker, window.From, window.Until, window.AsOf)
}

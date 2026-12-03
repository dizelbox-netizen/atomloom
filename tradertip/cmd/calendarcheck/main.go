// calendarcheck evaluates a declared historical schedule without broker access.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"tradertip/internal/intraday"
	"tradertip/internal/researchstore"
	"tradertip/internal/sessioncalendar"
	"tradertip/internal/sessionfeed"
)

func run(args []string, out, diagnostics io.Writer) int {
	f := flag.NewFlagSet("calendarcheck", flag.ContinueOnError)
	f.SetOutput(diagnostics)
	name := f.String("calendar", "", "explicit declared calendar JSON")
	ticker := f.String("ticker", "", "instrument; empty means board scope")
	begin := f.String("from", "", "RFC3339 window beginning")
	until := f.String("until", "", "RFC3339 window end")
	known := f.String("known-at", "", "RFC3339 actual decision/observation clock")
	entry := f.Bool("entry", true, "apply independent existing30m entry buffer; false checks execution phase only")
	windows := f.String("windows", "", "separate coverage mode: explicit clock-only observation windows JSON")
	windowsHash := f.String("windows-sha256", "", "required SHA256 of exact windows bytes in coverage mode")
	calendarHash := f.String("calendar-sha256", "", "required SHA256 of exact calendar bytes in coverage mode")
	publicationUntil := f.String("publication-until", "", "emit a reviewed runtime publication, valid until this RFC3339 clock")
	publication := f.String("publication", "", "check windows against an archived runtime publication and its sources")
	publicationHash := f.String("publication-sha256", "", "SHA256 of exact archived runtime publication bytes")
	if f.Parse(args) != nil {
		return 1
	}
	if *publication != "" || *publicationHash != "" {
		return runPublishedWindows(f, *publication, *publicationHash, *windows, *windowsHash, out, diagnostics)
	}
	if *publicationUntil != "" {
		mixed := false
		f.Visit(func(v *flag.Flag) {
			switch v.Name {
			case "calendar", "calendar-sha256", "known-at", "publication-until":
			default:
				mixed = true
			}
		})
		if mixed || f.NArg() != 0 || *name == "" || !validDigest(*calendarHash) {
			fmt.Fprintln(diagnostics, "publication requires the reviewed calendar, exact SHA256, review time and expiry")
			return 1
		}
		at, e1 := time.Parse(time.RFC3339Nano, *known)
		expiry, e2 := time.Parse(time.RFC3339Nano, *publicationUntil)
		raw, e3 := researchstore.ReadFile(*name, 1<<20)
		if e1 != nil || e2 != nil || e3 != nil || !matchesDigest(raw, *calendarHash) {
			fmt.Fprintln(diagnostics, "review clocks or calendar identity invalid")
			return 1
		}
		cal, err := sessioncalendar.Parse(raw)
		if err != nil {
			fmt.Fprintln(diagnostics, err)
			return 1
		}
		publication, err := json.Marshal(sessionfeed.Publication{Schema: sessionfeed.Schema, ObservedAt: at, ValidUntil: expiry, CalendarID: cal.ID(), Calendar: raw})
		if err != nil {
			return 1
		}
		now := time.Now()
		if _, _, issue := sessionfeed.Verify(*name, publication, now); issue != "" || !now.Before(expiry) {
			fmt.Fprintln(diagnostics, "publication rejected or expired", issue)
			return 1
		}
		if _, err = fmt.Fprintln(out, string(publication)); err != nil {
			return 1
		}
		return 0
	}
	coverageMode := *windows != "" || *windowsHash != "" || *calendarHash != ""
	if coverageMode {
		mixed := false
		f.Visit(func(value *flag.Flag) {
			if value.Name != "calendar" && value.Name != "calendar-sha256" && value.Name != "windows" && value.Name != "windows-sha256" {
				mixed = true
			}
		})
		if mixed || f.NArg() != 0 || *name == "" || *windows == "" || !validDigest(*calendarHash) || !validDigest(*windowsHash) {
			fmt.Fprintln(diagnostics, "coverage requires calendar/windows and both exact SHA256 values, without single-window flags")
			return 1
		}
		calendarRaw, e1 := researchstore.ReadFile(*name, 1<<20)
		windowsRaw, e2 := researchstore.ReadFile(*windows, sessioncalendar.MaxWindowsBytes)
		if e1 != nil || e2 != nil || !matchesDigest(calendarRaw, *calendarHash) || !matchesDigest(windowsRaw, *windowsHash) {
			fmt.Fprintln(diagnostics, "coverage input unavailable, restricted or identity differs")
			return 1
		}
		calendar, err := sessioncalendar.Parse(calendarRaw)
		if err != nil {
			fmt.Fprintln(diagnostics, "calendar declaration rejected")
			return 1
		}
		report, err := sessioncalendar.AuditCoverage(calendar, windowsRaw)
		if err != nil {
			fmt.Fprintln(diagnostics, "calendar coverage inputs rejected")
			return 1
		}
		if json.NewEncoder(out).Encode(report) != nil {
			return 1
		}
		return 0
	}
	a, e1 := time.Parse(time.RFC3339Nano, *begin)
	b, e2 := time.Parse(time.RFC3339Nano, *until)
	k, e3 := time.Parse(time.RFC3339Nano, *known)
	if *name == "" || e1 != nil || e2 != nil || e3 != nil || len(f.Args()) != 0 {
		fmt.Fprintln(diagnostics, "explicit calendar and RFC3339 from/until/known-at required")
		return 1
	}
	raw, e := researchstore.ReadFile(*name, 1<<20)
	if e != nil {
		fmt.Fprintln(diagnostics, "calendar file unavailable or outside allowed bounds")
		return 1
	}
	c, e := sessioncalendar.Parse(raw)
	if e != nil {
		fmt.Fprintln(diagnostics, "calendar declaration rejected")
		return 1
	}
	d := c.WindowFor(*ticker, a, b, k)
	if *entry {
		d = c.EntryFor(*ticker, a, b, k, intraday.DefaultEntryCutoff)
	}
	value := struct {
		Schema, Scope                               string
		Decision                                    sessioncalendar.Decision
		SourceIndependentlyAttested, LiveAuthorized bool
	}{
		Schema: "calendarcheck-v1", Scope: "declared_schedule_consistency_only", Decision: d}
	if json.NewEncoder(out).Encode(value) != nil {
		return 1
	}
	return 0
}

func validDigest(value string) bool {
	raw, err := hex.DecodeString(value)
	return err == nil && len(raw) == sha256.Size && hex.EncodeToString(raw) == value
}

func matchesDigest(raw []byte, expected string) bool {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]) == expected
}
func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/sessioncalendar"
)

func TestCalendarCoverageCLIReadOnlyAndExactIdentities(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 2, 7, 0, 0, 0, time.UTC)
	hash := func(raw []byte) string { s := sha256.Sum256(raw); return hex.EncodeToString(s[:]) }
	calendar, _ := json.Marshal(sessioncalendar.Document{Schema: sessioncalendar.Schema, Board: "TQBR", Records: []sessioncalendar.Record{{
		Day: "2026-11-02", KnownAt: at.Add(-time.Hour), PublishedAt: at.Add(-time.Hour), SourceURL: "https://example.test/declared-fixture",
		SourceSHA256: hash([]byte("synthetic clock-only fixture")), Phases: []sessioncalendar.Phase{{From: at, Until: at.Add(time.Hour), Mode: sessioncalendar.Continuous}},
	}}})
	windows, _ := json.Marshal(sessioncalendar.ObservationWindows{Schema: sessioncalendar.WindowsSchema, Ticker: "A",
		Windows: []sessioncalendar.ObservationWindow{{From: at, Until: at.Add(time.Minute), AvailableAt: at.Add(time.Minute)}}})
	calendarPath, windowsPath := filepath.Join(root, "calendar.json"), filepath.Join(root, "windows.json")
	for name, raw := range map[string][]byte{calendarPath: calendar, windowsPath: windows} {
		if err := os.WriteFile(name, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"--calendar", calendarPath, "--calendar-sha256", hash(calendar), "--windows", windowsPath, "--windows-sha256", hash(windows)}
	var out, diagnostics bytes.Buffer
	if run(args, &out, &diagnostics) != 0 {
		t.Fatal(diagnostics.String())
	}
	var report sessioncalendar.CoverageReport
	if json.Unmarshal(out.Bytes(), &report) != nil || report.Windows != 1 || report.DeclaredContinuousAtBegin != 1 || report.WindowsSHA256 != hash(windows) || report.ExecutionAuthorized {
		t.Fatal(out.String())
	}
	for _, extra := range [][]string{{"--from", at.Format(time.RFC3339)}, {"--ticker", "A"}, {"--entry=false"}, {"unparsed-argument"}} {
		out.Reset()
		if run(append(append([]string{}, args...), extra...), &out, &diagnostics) == 0 || out.Len() != 0 {
			t.Fatal("mixed single-window/coverage command accepted", extra)
		}
	}
	for _, i := range []int{3, 7} {
		bad := append([]string{}, args...)
		bad[i] = strings.Repeat("0", 64)
		out.Reset()
		if run(bad, &out, &diagnostics) == 0 || out.Len() != 0 {
			t.Fatal("changed input identity accepted")
		}
	}
	// Missing identity, symlink input and metadata injection are all hard errors.
	link := filepath.Join(root, "link.json")
	if err := os.Symlink(windowsPath, link); err != nil {
		t.Fatal(err)
	}
	linked := append([]string{}, args...)
	linked[5] = link
	for _, bad := range [][]string{args[:6], linked} {
		out.Reset()
		if run(bad, &out, &diagnostics) == 0 || out.Len() != 0 {
			t.Fatal("unsafe coverage input accepted")
		}
	}
	for name, raw := range map[string][]byte{calendarPath: calendar, windowsPath: windows} {
		after, err := os.ReadFile(name)
		if err != nil || !bytes.Equal(raw, after) {
			t.Fatal("coverage modified source", err)
		}
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 3 {
		t.Fatal("coverage produced unexpected files")
	}
}

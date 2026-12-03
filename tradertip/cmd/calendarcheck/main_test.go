package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/sessioncalendar"
)

func TestCalendarCLIReadOnlyDecisionsAndExplicitClock(t *testing.T) {
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	at := time.Date(2026, 11, 4, 7, 0, 0, 0, time.UTC)
	h := sha256.Sum256([]byte("synthetic cli calendar fixture"))
	r := sessioncalendar.Record{Day: "2026-11-04", KnownAt: at.Add(-time.Hour), PublishedAt: at.Add(-2 * time.Hour), SourceURL: "https://example.test/calendar", SourceSHA256: hex.EncodeToString(h[:]),
		Phases: []sessioncalendar.Phase{{From: at, Until: at.Add(time.Hour), Mode: sessioncalendar.Continuous}}}
	raw, _ := json.Marshal(sessioncalendar.Document{Schema: sessioncalendar.Schema, Board: "TQBR", Records: []sessioncalendar.Record{r}})
	name := filepath.Join(root, "calendar.json")
	if e = os.WriteFile(name, raw, 0600); e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		from    string
		allowed bool
	}{{"2026-11-04T07:10:00Z", true}, {"2026-11-04T07:40:00Z", false}} {
		begin, _ := time.Parse(time.RFC3339, tc.from)
		var out, err bytes.Buffer
		args := []string{"-calendar", name, "-ticker", "A", "-from", tc.from, "-until", begin.Add(time.Minute).Format(time.RFC3339), "-known-at", tc.from}
		if run(args, &out, &err) != 0 {
			t.Fatal(err.String())
		}
		var value struct {
			Decision                                    sessioncalendar.Decision
			LiveAuthorized, SourceIndependentlyAttested bool
		}
		if json.Unmarshal(out.Bytes(), &value) != nil || value.Decision.Allowed != tc.allowed || value.LiveAuthorized || value.SourceIndependentlyAttested {
			t.Fatal(out.String())
		}
	}
	after, _ := os.ReadFile(name)
	if !bytes.Equal(after, raw) {
		t.Fatal("read-only CLI rewrote input")
	}
}

func TestCalendarCLIMissingClockRejectsWithoutCurrentTimeFallback(t *testing.T) {
	var out, err bytes.Buffer
	if run([]string{}, &out, &err) == 0 || out.Len() != 0 {
		t.Fatal("implicit now/default calendar accepted")
	}
}

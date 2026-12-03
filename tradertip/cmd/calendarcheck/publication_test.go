package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/researchstore"
	"tradertip/internal/sessioncalendar"
	"tradertip/internal/sessionfeed"
)

func TestReviewedSessionPublicationCLI(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Add(-time.Minute)
	expiry := at.Add(time.Hour)
	source := []byte("SYNTHETIC: market closed")
	sourceID := researchstore.Hash(source)
	rec := sessioncalendar.Record{Day: at.Format("2006-01-02"), KnownAt: at, PublishedAt: at,
		SourceURL: "https://www.moex.com/synthetic-test-only", SourceSHA256: sourceID, Phases: []sessioncalendar.Phase{}}
	data, _ := json.Marshal(sessioncalendar.Document{Schema: sessioncalendar.Schema, Board: "TQBR", Records: []sessioncalendar.Record{rec}})
	path := filepath.Join(dir, "calendar.json")
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	sourcePath := filepath.Join(dir, sourceID+".source")
	if err = os.WriteFile(sourcePath, source, 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--calendar", path, "--calendar-sha256", researchstore.Hash(data), "--known-at", at.Format(time.RFC3339Nano), "--publication-until", expiry.Format(time.RFC3339Nano)}
	var out, diag bytes.Buffer
	if run(args, &out, &diag) != 0 {
		t.Fatal(diag.String())
	}
	if _, pub, why := sessionfeed.Verify(path, out.Bytes(), time.Now()); why != "" || !pub.ValidUntil.Equal(expiry) {
		t.Fatal(pub.ValidUntil, why)
	}
	for _, bad := range [][]string{append(append([]string{}, args...), "--entry=false"), append(append([]string{}, args[:3]...), append([]string{strings.Repeat("0", 64)}, args[4:]...)...), append(append([]string{}, args[:7]...), at.Format(time.RFC3339Nano))} {
		out.Reset()
		if run(bad, &out, &diag) == 0 || out.Len() != 0 {
			t.Fatal("accepted invalid publication", bad)
		}
	}
	if err = os.Remove(sourcePath); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if run(args, &out, &diag) == 0 || out.Len() != 0 {
		t.Fatal("published without source")
	}
}

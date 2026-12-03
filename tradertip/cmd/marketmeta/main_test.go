package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/marketmeta"
)

func commandFixture(t *testing.T) *marketmeta.Snapshot {
	t.Helper()
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, time.UTC)
	s, err := marketmeta.Current([]byte(`{"securities":{"columns":["SECID","LOTSIZE","MINSTEP"],"data":[["A",10,0.01]]}}`), "A", at, at)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestMetadataCommandCaptureAndPinnedInspectionKeepAuthorityFalse(t *testing.T) {
	s := commandFixture(t)
	dir := t.TempDir()
	calls := 0
	capture := func(context.Context, string) (*marketmeta.Snapshot, error) { calls++; return s, nil }
	var out, errs bytes.Buffer
	if err := run([]string{"--capture-current", "--ticker", "A", "--directory", dir}, &out, &errs, capture); err != nil || calls != 1 {
		t.Fatal("capture failed", err)
	}
	var v map[string]interface{}
	json.Unmarshal(out.Bytes(), &v)
	if v["liveAuthorized"] != false || v["historicalValidityVerified"] != false || v["declaredPeriod"] != false || strings.Contains(out.String(), "sourceBase64") {
		t.Fatal("capture overstated authority or exposed source payload", out.String())
	}
	path := filepath.Join(dir, s.Info().ID+".json")
	out.Reset()
	if err := run([]string{"--inspect", path, "--expected-sha256", s.Info().ID}, &out, &errs, nil); err != nil || calls != 1 {
		t.Fatal("offline inspection failed", err)
	}
	raw, _ := os.ReadFile(path)
	if !bytes.Equal(raw, s.Artifact()) {
		t.Fatal("inspection changed artifact")
	}
}

func TestMetadataCommandRejectsUnpinnedChangedAndMixedInputs(t *testing.T) {
	s := commandFixture(t)
	dir := t.TempDir()
	path, _ := marketmeta.Save(dir, s)
	for _, args := range [][]string{
		{}, {"--inspect", path}, {"--inspect", path, "--expected-sha256", strings.Repeat("0", 64)},
		{"--capture-current", "--ticker", "A", "--directory", dir, "--inspect", path},
		{"--inspect", path, "--expected-sha256", s.Info().ID, "--directory", dir},
		{"--inspect", path, "--expected-sha256", s.Info().ID, "--coverage-from", "2026-01-12T10:00:00Z"},
	} {
		var out, errs bytes.Buffer
		if err := run(args, &out, &errs, nil); err == nil || out.Len() != 0 {
			t.Fatal("ambiguous/unpinned input accepted", args)
		}
	}
	os.WriteFile(path, append(s.Artifact(), '\n'), 0600)
	var out, errs bytes.Buffer
	if err := run([]string{"--inspect", path, "--expected-sha256", s.Info().ID}, &out, &errs, nil); err == nil {
		t.Fatal("changed exact artifact accepted")
	}
}

func TestMetadataCommandReportsCurrentReferenceCoverageRejectionOffline(t *testing.T) {
	s := commandFixture(t)
	path, _ := marketmeta.Save(t.TempDir(), s)
	var out, errs bytes.Buffer
	err := run([]string{"--inspect", path, "--expected-sha256", s.Info().ID, "--coverage-from", "2018-01-10T10:00:00+03:00", "--coverage-through", "2018-01-10T10:01:00+03:00"}, &out, &errs, nil)
	if err == nil || !strings.Contains(out.String(), "metadata_not_known_at_bar") || !strings.Contains(out.String(), `"liveAuthorized":false`) {
		t.Fatal("retrospective current data accepted", out.String(), err)
	}
}

func TestMetadataCommandRejectsSymbolicInput(t *testing.T) {
	s := commandFixture(t)
	dir := t.TempDir()
	path, _ := marketmeta.Save(dir, s)
	link := filepath.Join(dir, "link.json")
	os.Symlink(path, link)
	var out, errs bytes.Buffer
	if err := run([]string{"--inspect", link, "--expected-sha256", s.Info().ID}, &out, &errs, nil); err == nil || out.Len() != 0 {
		t.Fatal("symbolic metadata input followed")
	}
}

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/evidence"
)

func TestRunPreservesIncompleteObservationAndNeverOverwritesReport(t *testing.T) {
	at := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	p, err := evidence.Store(dir, broker.AccountEvidence{Version: 1, AccountID: "synthetic", Environment: "SANDBOX", From: at.Add(-time.Hour), To: at, StartedAt: at, FinishedAt: at, Failure: "read_rpc_failed"})
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "report.json")
	before, _ := os.ReadFile(p)
	var stdout bytes.Buffer
	args := []string{"--capture", p, "--out", out}
	if err := run(args, &stdout); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(stdout.Bytes(), []byte("INCOMPLETE")) {
		t.Fatal(stdout.String())
	}
	report, _ := os.ReadFile(out)
	if !bytes.Contains(report, []byte(`"mayClearHolds": false`)) {
		t.Fatal("hold safety absent")
	}
	if s, err := os.Stat(out); err != nil || s.Mode().Perm() != 0600 {
		t.Fatal("report privacy", err)
	}
	if err := run(args, &stdout); err == nil {
		t.Fatal("report was overwritten")
	}
	after, _ := os.ReadFile(p)
	if !bytes.Equal(before, after) {
		t.Fatal("source evidence changed")
	}
}

func TestRunCannotConnectOrAcceptMissingInputs(t *testing.T) {
	for _, args := range [][]string{nil, {"--token", "fixture"}, {"--capture", "missing"}, {"--capture", "missing", "--out", "out", "--trade"}} {
		if err := run(args, &bytes.Buffer{}); err == nil {
			t.Fatal("invalid flags accepted")
		}
	}
}

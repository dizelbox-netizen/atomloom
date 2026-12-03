package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestControlAuditSetterRecordsAppliedAndRejectedAttempts(t *testing.T) {
	j, path := testDecisionJournal(t)
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), &fakeBroker{}, nil)
	e.decisionAudit = &engineDecisionAudit{journal: j}
	if err := e.SetManualContext(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if err := e.SetManualContext(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := e.SetManualContext(ctx, true); err == nil {
		t.Fatal("cancelled control accepted")
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var controls []map[string]any
	s := bufio.NewScanner(bytes.NewReader(raw))
	for s.Scan() {
		var event map[string]any
		if err := json.Unmarshal(s.Bytes(), &event); err != nil {
			t.Fatal(err)
		}
		if event["Stage"] == "execution_control" {
			control, ok := event["ExecutionControl"].(map[string]any)
			if !ok {
				t.Fatal("missing control observation")
			}
			controls = append(controls, control)
		}
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	if len(controls) != 3 {
		t.Fatalf("setter attempts are absent from the existing audit journal: got %d want 3", len(controls))
	}
	for i, want := range []struct{ requested, observed, outcome, checkpoint string }{
		{"manual", "manual", "applied", "committed"},
		{"auto", "auto", "applied", "committed"},
		{"manual", "auto", "cancelled", "not_confirmed"},
	} {
		got := controls[i]
		if got["Requested"] != want.requested || got["Observed"] != want.observed || got["Outcome"] != want.outcome || got["Checkpoint"] != want.checkpoint {
			t.Fatalf("control %d misrepresents the setter result: %v", i, got)
		}
	}
}

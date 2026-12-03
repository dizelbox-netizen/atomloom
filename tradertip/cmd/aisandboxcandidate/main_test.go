package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"tradertip/internal/aistrat"
)

func TestSandboxCandidateCLIReviewSelectionAndStrictBoundary(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = filepath.Join(t.TempDir(), "storage")
	config := filepath.Join(t.TempDir(), "ai.json")
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, raw, 0600); err != nil {
		t.Fatal(err)
	}
	ai := aistrat.NewAIStrategy(cfg, nil)
	p, err := ai.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := ai.StageSandboxResearchCandidateContext(context.Background(), p.Artifact(), aistrat.SandboxCandidateOptions{Tickers: []string{"SBER"}, Forecast: true})
	if err != nil {
		t.Fatal(err)
	}
	base := []string{"--config", config, "--candidate", candidate.ID}
	var out bytes.Buffer
	if err := run(base, &out); err != nil {
		t.Fatal(err)
	}
	var review aistrat.SandboxTechnicalReview
	if json.Unmarshal(out.Bytes(), &review) != nil || !review.EligibleForObservation || review.ValidatedOOS || review.ExecutionAuthorized || review.LiveApproved {
		t.Fatal("review changed authority or omitted technical result", out.String())
	}
	if _, err := os.Stat(filepath.Join(cfg.Storage.Path, "model-admissions")); !os.IsNotExist(err) {
		t.Fatal("read-only review created selection state", err)
	}
	for _, args := range [][]string{{}, append(append([]string{}, base...), "--live"), append(append([]string{}, base...), "--action", "select"), append(append([]string{}, base...), "--sandbox"), append(append([]string{}, base...), "extra"), {"--config", filepath.Join(t.TempDir(), "missing.json"), "--candidate", candidate.ID}} {
		out.Reset()
		if err := run(args, &out); err == nil || out.Len() != 0 {
			t.Fatal("invalid command accepted", args, err)
		}
	}
	args := append(append([]string{}, base...), "--action", "select", "--sandbox", "--account", "00000000-0000-4000-8000-000000000001", "--expected-generation", "NONE")
	out.Reset()
	if err := run(args, &out); err != nil {
		t.Fatal(err)
	}
	var status aistrat.SandboxAdmissionStatus
	if json.Unmarshal(out.Bytes(), &status) != nil || status.State != "selected_for_next_start" || status.ExecutionAuthorized || status.LiveApproved || ai.SandboxAdmissionStatus().State != "not_selected" {
		t.Fatal("selection loaded runtime or granted execution", out.String())
	}
	out.Reset()
	if err := run(args, &out); err == nil || out.Len() != 0 {
		t.Fatal("stale selection replayed")
	}
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
)

func TestResearchReviewCLIInterruptedFixtureHelper(t *testing.T) {
	path := os.Getenv("TRADERTIP_REVIEW_CLI_FIXTURE")
	if path == "" {
		t.Skip("explicit isolated CLI child only")
	}
	if filepath.Base(path) != "research-config.json" {
		t.Fatal("isolated configuration required")
	}
	cfg, err := aistrat.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	ai := aistrat.NewAIStrategy(cfg, func(line string) {
		if strings.Contains(line, "worker research start evidence committed") {
			os.Exit(73)
		}
	})
	t.Fatal("expected process boundary not reached", ai.CatchUpClassifierContext(context.Background()))
}

func TestResearchReviewCLIStrictInspectAndExplicitAbandonment(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = filepath.Join(t.TempDir(), "research")
	path := filepath.Join(t.TempDir(), "research-config.json")
	raw, _ := json.Marshal(cfg)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-test.run=^TestResearchReviewCLIInterruptedFixtureHelper$")
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp", "TRADERTIP_REVIEW_CLI_FIXTURE=" + path}
	output, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 73 {
		t.Fatalf("actual interrupted fixture failed: %v %s", err, output)
	}
	barrierPath := filepath.Join(cfg.Storage.Path, "research-jobs", "current.json")
	before, _ := os.ReadFile(barrierPath)
	var out bytes.Buffer
	base := []string{"--config", path}
	if err := run(base, &out); err != nil {
		t.Fatal(err)
	}
	var proposal aistrat.ResearchReviewReport
	if json.Unmarshal(out.Bytes(), &proposal) != nil || !proposal.EligibleForAbandonment || proposal.ExecutionAuthorized || proposal.LiveApproved || proposal.OwnerAuthenticated {
		t.Fatal("inspection inferred authority", out.String())
	}
	after, _ := os.ReadFile(barrierPath)
	if !bytes.Equal(before, after) {
		t.Fatal("CLI inspect changed barrier")
	}
	for _, args := range [][]string{{}, append(append([]string{}, base...), "--live"), append(append([]string{}, base...), "--trade"), append(append([]string{}, base...), "--action", "abandon"), append(append([]string{}, base...), "--expected-proposal", proposal.ID), append(append([]string{}, base...), "extra"), {"--config", filepath.Join(t.TempDir(), "missing.json")}} {
		out.Reset()
		if err := run(args, &out); err == nil || out.Len() != 0 {
			t.Fatal("invalid CLI accepted", args)
		}
	}
	out.Reset()
	args := append(append([]string{}, base...), "--action", "abandon", "--expected-proposal", proposal.ID, "--reason", "explicit local synthetic review")
	if err := run(args, &out); err != nil {
		t.Fatal(err)
	}
	var result aistrat.ResearchReviewReport
	if json.Unmarshal(out.Bytes(), &result) != nil || result.State != "abandoned_without_success" || result.OriginalSuccessInferred || result.ExecutionAuthorized || result.LiveApproved {
		t.Fatal("abandonment invented success or trading authority", out.String())
	}
	out.Reset()
	if err := run(args, &out); err == nil || out.Len() != 0 {
		t.Fatal("stale CLI replay accepted")
	}
	if ai := aistrat.NewAIStrategy(cfg, nil); ai.Trained() || ai.SandboxAdmissionStatus().State != "not_selected" {
		t.Fatal("review trained or selected a model")
	}
}

func TestResearchReviewCLIRelabelActionsRemainExplicit(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = filepath.Join(t.TempDir(), "synthetic-research")
	path := filepath.Join(t.TempDir(), "config.json")
	raw, _ := json.Marshal(cfg)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	base := []string{"--config", path}
	var out bytes.Buffer
	if err := run(append(append([]string{}, base...), "--action", "inspect-relabel"), &out); err != nil {
		t.Fatal(err)
	}
	var report aistrat.RelabelRetirementReport
	if json.Unmarshal(out.Bytes(), &report) != nil || report.State != "not_required" || !report.ReadOnly || report.Eligible || report.Committed {
		t.Fatal(out.String())
	}
	for _, args := range [][]string{
		{"--action", "inspect-relabel", "--expected-proposal", strings.Repeat("a", 64)},
		{"--action", "retire-relabel"},
		{"--action", "retire-relabel", "--expected-proposal", strings.Repeat("a", 64)},
		{"--action", "inspect-retired-relabel"},
		{"--action", "inspect-retired-relabel", "--expected-proposal", "../escape"},
		{"--action", "inspect-retired-relabel", "--expected-proposal", strings.Repeat("a", 64), "--reason", "not a write"},
		{"--action", "retire-relabel", "--expected-proposal", strings.Repeat("a", 64), "--reason", "invalid\nreason"},
	} {
		out.Reset()
		if err := run(append(append([]string{}, base...), args...), &out); err == nil || out.Len() != 0 {
			t.Fatal("invalid action accepted", args, out.String())
		}
	}
}

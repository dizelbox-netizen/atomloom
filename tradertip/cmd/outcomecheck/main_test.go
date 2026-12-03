package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestOutcomeCheckRejectsTradingFlagsAndNeverOverwritesSource(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	history, fills, out := filepath.Join(root, "trades.json"), filepath.Join(root, "fills.jsonl"), filepath.Join(root, "report.json")
	if err := os.WriteFile(history, []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fills, nil, 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--trades", history, "--fills", fills, "--as-of", "2026-09-01T10:00:00Z", "--code-sha256", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "--out", out}
	var stdout bytes.Buffer
	if err := run(args, &stdout); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var report map[string]any
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	state := report["Report"].(map[string]any)
	if state["ExecutionAuthorized"] != false || state["LiveApproved"] != false || state["Eligible"] != float64(0) {
		t.Fatal("empty audit granted authority")
	}
	if err := run(args, &stdout); err == nil {
		t.Fatal("report overwritten")
	}
	for _, flag := range []string{"--trade", "--live", "--sandbox"} {
		if err := run(append(append([]string(nil), args...), flag), &stdout); err == nil {
			t.Fatal("trading flag accepted", flag)
		}
	}
	args[len(args)-1] = history
	if err := run(args, &stdout); err == nil {
		t.Fatal("history overwritten")
	}
	retained, _ := os.ReadFile(history)
	if string(retained) != "[]" {
		t.Fatal("source history changed")
	}
}

func TestOutcomeCheckRejectsLinkedAndNullInputs(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "history.json")
	if err := os.WriteFile(file, []byte("null"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "linked.json")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	if _, err := readCaptured(link); err == nil {
		t.Fatal("linked evidence accepted")
	}
	var out bytes.Buffer
	if err := run([]string{"--trades", file, "--fills", file, "--as-of", "2026-09-01T10:00:00Z", "--code-sha256", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "--out", filepath.Join(root, "out.json")}, &out); err == nil {
		t.Fatal("null history became an empty successful input")
	}
}

func TestOutcomeCheckEvidenceIsExplicitAndKeepsLegacyOutput(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	history, fills := filepath.Join(root, "trades.json"), filepath.Join(root, "fills.jsonl")
	if err := os.WriteFile(history, []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fills, nil, 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--trades", history, "--fills", fills, "--as-of", "2026-09-01T10:00:00Z", "--code-sha256", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "--out", filepath.Join(root, "v2.json"), "--evidence"}
	var out bytes.Buffer
	if err := run(args, &out); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "v2.json"))
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Report struct {
			Schema              string
			Evidence            *struct{ FinancialRiskAndDecisionEligible int }
			ExecutionAuthorized bool
		}
	}
	if json.Unmarshal(data, &state) != nil || state.Report.Schema != "observed-outcome-evidence-v2" || state.Report.Evidence == nil || state.Report.Evidence.FinancialRiskAndDecisionEligible != 0 || state.Report.ExecutionAuthorized {
		t.Fatal(string(data))
	}
	if !bytes.Contains(out.Bytes(), []byte("combined_eligible=0")) {
		t.Fatal(out.String())
	}
	if err := run(args, &out); err == nil {
		t.Fatal("v2 report overwritten")
	}
}

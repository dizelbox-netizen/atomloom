package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func TestDraftIntLiteralGridCLI(t *testing.T) {
	const example = "../../examples/audit-int-literal-grid"
	path := func(name string) string { return filepath.Join(example, name) }
	hash := func(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }
	read := func(file string) []byte {
		t.Helper()
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	exec := func(status int, args ...string) ([]byte, []byte) {
		t.Helper()
		var out, diagnostic bytes.Buffer
		if got := execute(t.Context(), args, &out, &diagnostic); got != status {
			t.Fatalf("got status %d; wanted %d: %s", got, status, diagnostic.Bytes())
		}
		return out.Bytes(), diagnostic.Bytes()
	}
	request, source := path("request.json"), path("incumbent.loom")
	const plan = "8ae1747de6d4b261599865f46c9675ab09eb068c17c09de5f18d2ebfdc93e946"
	requestPin, sourcePin := hash(read(request)), hash(read(source))
	raw, _ := exec(0, "audit-int-literal-grid", request, source, "--expect-request", requestPin,
		"--expect-file", sourcePin, "--expect-incumbent", plan)
	var report lab.IntLiteralGridReport
	if err := json.Unmarshal(raw, &report); err != nil || len(report.Trials) != 4 {
		t.Fatal("invalid stock report", err)
	}
	reportFile := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(reportFile, raw, 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"draft-int-literal-grid", request, source, reportFile, "--expect-request", requestPin,
		"--expect-file", sourcePin, "--expect-report", hash(raw), "--expect-incumbent", plan,
		"--first", "-1", "--second", "1"}
	out, stderr := exec(0, args...)
	var result lab.IntLiteralGridDraft
	var fields map[string]json.RawMessage
	if json.Unmarshal(out, &result) != nil || json.Unmarshal(out, &fields) != nil || len(fields) != 6 ||
		len(stderr) != 0 || result.Values != [2]int64{-1, 1} || result.CandidatePlan != report.Trials[1].PlanHash ||
		result.Status != "int_literal_grid_draft" || result.Schema != 1 || result.IncumbentPlan != plan {
		t.Fatal("incorrect stock draft")
	}
	formula := filepath.Join(t.TempDir(), "formula.json")
	if err := os.WriteFile(formula, result.Formula, 0600); err != nil {
		t.Fatal(err)
	}
	out, _ = exec(0, "contract", formula)
	var contract al.FormulaContract
	if json.Unmarshal(out, &contract) != nil || contract.Hash != result.CandidatePlan {
		t.Fatal("detached JSON must compile to the selected plan")
	}
	for _, index := range []int{5, 7, 9, 11} {
		stale := slices.Clone(args)
		stale[index] = strings.Repeat("0", 64)
		out, err := exec(1, stale...)
		if len(out) != 0 || !bytes.Contains(err, []byte(`"code":"conflict"`)) {
			t.Fatal("stale pin returned unexpected output")
		}
	}
	bad := slices.Clone(args)
	bad[1] = filepath.Join(t.TempDir(), "absent")
	bad[15] = "+1"
	out, err := exec(1, bad...)
	if len(out) != 0 || !bytes.Contains(err, []byte(`"code":"invalid_input"`)) {
		t.Fatal("malformed tuple must fail before opening paths")
	}
}

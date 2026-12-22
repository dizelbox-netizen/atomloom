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

func TestAuditIntLiteralGridCLI(t *testing.T) {
	const dir = "../../examples/audit-int-literal-grid"
	incumbent, request := filepath.Join(dir, "incumbent.loom"), filepath.Join(dir, "request.json")
	pin := func(path string) string {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	invoke := func(code int, args ...string) ([]byte, []byte) {
		t.Helper()
		var out, err bytes.Buffer
		if status := execute(t.Context(), args, &out, &err); status != code {
			t.Fatalf("status=%d diagnostic=%s", status, err.Bytes())
		}
		return out.Bytes(), err.Bytes()
	}
	raw, _ := invoke(0, "contract-text", incumbent)
	var before al.FormulaContract
	if err := json.Unmarshal(raw, &before); err != nil {
		t.Fatal(err)
	}
	args := []string{"audit-int-literal-grid", request, incumbent, "--expect-request", pin(request),
		"--expect-file", pin(incumbent), "--expect-incumbent", before.Hash}
	raw, stderr := invoke(0, args...)
	var report lab.IntLiteralGridReport
	var fields map[string]json.RawMessage
	if len(stderr) != 0 || json.Unmarshal(raw, &report) != nil || json.Unmarshal(raw, &fields) != nil ||
		len(fields) != 9 || report.Schema != 1 || report.Status != "int_literal_grid_audit" ||
		report.IncumbentPlan != before.Hash || report.Runs != 15 || report.Cases != 3 ||
		report.Baseline.Correct != 1 || len(report.Trials) != 4 {
		t.Fatal("unexpected result shape")
	}
	for i, want := range []int{1, 2, 2, 3} {
		if report.Trials[i].Correct != want || report.Trials[i].Improvements != want-1 ||
			report.Trials[i].Regressions != 0 || report.Trials[i].Failed != 0 {
			t.Fatalf("unexpected independent oracle score %d: %v", i, report.Trials[i])
		}
	}
	for _, i := range []int{4, 6, 8} {
		bad := slices.Clone(args)
		bad[i] = strings.Repeat("0", 64)
		out, err := invoke(1, bad...)
		if len(out) != 0 || !bytes.Contains(err, []byte(`"code":"conflict"`)) {
			t.Fatal("stale pin produced an unexpected result")
		}
	}
	bad := slices.Clone(args)
	bad[1] = filepath.Join(t.TempDir(), "absent")
	bad[2] = "-"
	out, err := invoke(1, bad...)
	if len(out) != 0 || !bytes.Contains(err, []byte(`"code":"invalid_input"`)) {
		t.Fatal("invalid path read files or produced a result")
	}
}

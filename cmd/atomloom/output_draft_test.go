package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestOutputDraftCLI(t *testing.T) {
	path := "../../examples/caption-timing-summary/flow.loom"
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	launch := func(args ...string) (int, []byte, []byte) {
		var out, err bytes.Buffer
		code := execute(t.Context(), args, &out, &err)
		return code, out.Bytes(), err.Bytes()
	}
	code, out, err := launch("contract-text", path)
	var contract struct {
		Plan string `json:"plan_hash"`
	}
	if code != 0 || len(err) != 0 || json.Unmarshal(out, &contract) != nil || !formulaPin(contract.Plan) {
		t.Fatal(code, string(err))
	}
	args := []string{"output-draft", "--profile", "v1", "--source", path, fmt.Sprintf("%x", sha256.Sum256(raw)),
		"--plan", contract.Plan, "--output", "overlap_count", "--name", "caption_overlap_only"}
	code, out, err = launch(args...)
	var got struct {
		Schema int    `json:"schema"`
		Status string `json:"status"`
		textdsl.OutputDraft
	}
	if code != 0 || len(err) != 0 || bytes.Count(out, []byte("\n")) != 1 || json.Unmarshal(out, &got) != nil || got.Schema != 1 || got.Status != "draft" ||
		got.SourceSHA256 != args[5] || got.SourcePlan != contract.Plan || got.Output != "overlap_count" || got.RetainedSteps != 3 || got.RemovedSteps != 6 ||
		got.RetainedInputs != 2 || got.RemovedInputs != 1 || got.DraftPlan == got.SourcePlan || !formulaPin(got.DraftPlan) || strings.Contains(got.Formula, "short_gap_ms") {
		t.Fatal(code, got, string(err))
	}
	_, other, _ := launch(args...)
	if !bytes.Equal(out, other) {
		t.Fatal("non-repeatable receipt")
	}
	fail := func(expected al.Code, argv []string) {
		t.Helper()
		code, out, err := launch(argv...)
		var shape map[string]any
		if code != 1 || len(out) != 0 || json.Unmarshal(err, &shape) != nil || shape["code"] != string(expected) || bytes.Contains(err, []byte("private-sentinel")) {
			t.Fatal(code, string(err), shape)
		}
	}
	set := func(i int, s string) []string { b := append([]string{}, args...); b[i] = s; return b }
	fail(al.Invalid, append(append([]string{}, args...), "--input", "private-sentinel"))
	fail(al.Invalid, set(2, "v2"))
	fail(al.Invalid, set(4, "-"))
	fail(al.Conflict, set(5, strings.Repeat("0", 64)))
	fail(al.Conflict, set(7, strings.Repeat("0", 64)))
	fail(al.Invalid, set(9, "private-sentinel"))
	f := filepath.Join(t.TempDir(), "private-sentinel.loom")
	body := append(append([]byte{}, raw...), []byte("\n# private-sentinel\n")...)
	if e := os.WriteFile(f, body, 0600); e != nil {
		t.Fatal(e)
	}
	fail(al.Conflict, set(4, f))
	over := filepath.Join(t.TempDir(), "private-sentinel-large")
	if e := os.WriteFile(over, make([]byte, textdsl.MaxBytes+1), 0600); e != nil {
		t.Fatal(e)
	}
	fail(al.Limit, set(4, over))
}

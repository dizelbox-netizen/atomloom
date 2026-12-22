package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestStudioWorkspaceCLI(t *testing.T) {
	dir := t.TempDir()
	const source = "loom 1; formula exact_text; input n: int64; let r = integer.add@1.0.0(left = $inputs.n, right = 0); output n = $steps.r;"
	const input = `{"n":9223372036854775807}`
	newDocument := func(formula, inputs string) al.Inputs {
		return al.Inputs{"format": "atomloom.studio.workspace", "version": int64(1), "formula": formula, "inputs": inputs}
	}
	put := func(name string, value al.Inputs) string {
		t.Helper()
		path := filepath.Join(dir, name)
		b, e := json.Marshal(value)
		if e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(path, b, 0600); e != nil {
			t.Fatal(e)
		}
		return path
	}
	file := put("workspace.json", newDocument(source, input))
	checked, err := command(t.Context(), []string{"check-workspace", file})
	if err != nil {
		t.Fatal(err)
	}
	contract := checked.(al.FormulaContract)
	if contract.Name != "exact_text" || !formulaPin(contract.Hash) {
		t.Fatal(contract)
	}
	result, err := command(t.Context(), []string{"run-workspace", file, "--expect-plan", contract.Hash})
	if err != nil || result.(al.Inputs)["n"] != int64(9223372036854775807) {
		t.Fatalf("workspace int64 not preserved: %v %v", result, err)
	}
	invalid := newDocument(source, input)
	invalid["profile"] = "kirov-live"
	bad := put("profile.json", invalid)
	short := put("bad-input.json", newDocument(source, `{"n":"not an integer"}`))
	for _, tc := range []struct {
		args []string
		code al.Code
	}{
		{[]string{"run-workspace", file}, al.Invalid},
		{[]string{"run-workspace", file, "--expect-plan", strings.Repeat("0", 64)}, al.Version},
		{[]string{"check-workspace", bad}, al.Invalid},
		{[]string{"check-workspace", short}, al.Invalid},
	} {
		if out, e := command(t.Context(), tc.args); out != nil || !al.Is(e, tc.code) {
			t.Fatalf("%v: got %v %v, wanted %v", tc.args[0], out, e, tc.code)
		}
	}
}

func TestCheckStudioWorkspaceDoesNotExecute(t *testing.T) {
	r := new(al.Registry)
	calls := 0
	if err := r.Register(al.Func{Descriptor: al.Spec{Name: "demo.inspect_only", Version: "1.0.0",
		Effect: al.Pure, Inputs: al.Ports{}, Output: al.Int},
		Apply: func(_ context.Context, _ al.Inputs) (any, error) { calls++; return int64(7), nil }}); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(al.Inputs{"format": "atomloom.studio.workspace", "version": 1, "formula": "loom 1; formula probe; let s = demo.inspect_only@1.0.0(); output s = $steps.s;", "inputs": "{}"})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "probe.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	snapshot := r.Snapshot()
	checked, err := studioWorkspaceCommand(t.Context(), snapshot, []string{"check-workspace", path, "--expect-workspace", hash})
	if err != nil || calls != 0 {
		t.Fatalf("check performed work: %d, %v", calls, err)
	}
	// Formatting changes file identity but not the plan, even on valid JSON.
	if err := os.WriteFile(path, append(raw, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	plan := checked.(al.FormulaContract).Hash
	if out, err := studioWorkspaceCommand(t.Context(), snapshot,
		[]string{"run-workspace", path, "--expect-plan", plan, "--expect-workspace", hash}); out != nil || !al.Is(err, al.Conflict) || calls != 0 {
		t.Fatalf("wrong workspace performed work: %v, %d, %v", out, calls, err)
	}
}

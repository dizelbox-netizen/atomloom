package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestDraftWorkspaceCompileOnly(t *testing.T) {
	var registry al.Registry
	calls := 0
	if err := registry.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.exact", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
		Apply:      func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["n"], nil },
	}); err != nil {
		t.Fatal(err)
	}
	atoms := registry.Snapshot()
	const loom = `loom 1; formula exact; input n:int64;
let a=fixture.exact@1.0.0(n=$inputs.n); output n=$steps.a;`
	plan, err := textdsl.CompileWorkflowDocument([]byte(loom), al.Compiler{Atoms: atoms})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	source, inputs := filepath.Join(dir, "draft.json"), filepath.Join(dir, "inputs.json")
	put := func(path string, raw []byte) string {
		t.Helper()
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	formula := append(plan.Canonical(), '\n')
	sample := []byte(" {\n \"n\": -9223372036854775808\n }\n")
	args := []string{"draft-workspace", source, inputs, "--expect-file", put(source, formula),
		"--expect-plan", plan.Hash(), "--expect-inputs", put(inputs, sample)}
	result, err := draftWorkspaceCommand(t.Context(), atoms, args)
	workspace, ok := result.(al.Inputs)
	if err != nil || !ok || len(workspace) != 4 || workspace["formula"] != string(formula) ||
		workspace["inputs"] != string(sample) || calls != 0 {
		t.Fatal("packaging changed bytes or called Apply", err, calls)
	}
	wire, err := json.Marshal(workspace)
	if err != nil {
		t.Fatal(err)
	}
	workspacePath := filepath.Join(dir, "workspace.json")
	put(workspacePath, wire)
	check, err := studioWorkspaceCommand(t.Context(), atoms, []string{"check-workspace", workspacePath})
	if err != nil || check.(al.FormulaContract).Hash != plan.Hash() || calls != 0 {
		t.Fatal("Workspace check changed the plan or called Apply", err, calls)
	}
	refuse := func(argv []string, code al.Code) {
		t.Helper()
		out, err := draftWorkspaceCommand(t.Context(), atoms, argv)
		if out != nil || !al.Is(err, code) || calls != 0 {
			t.Fatal("unexpected refusal", err, calls)
		}
	}
	for _, index := range []int{4, 6, 8} {
		bad := slices.Clone(args)
		bad[index] = strings.Repeat("0", 64)
		if index != 8 {
			bad[2] = filepath.Join(dir, "must-not-open")
		}
		refuse(bad, al.Conflict)
	}
	bad := slices.Clone(args)
	bad[8] = put(inputs, []byte(`{"n":"9223372036854775807"}`))
	refuse(bad, al.Invalid)
	bad[8] = put(inputs, []byte(`{"n":1,"n":2}`))
	refuse(bad, al.Invalid)
	bad[8] = put(inputs, []byte(" \n"))
	refuse(bad, al.Invalid)
	bad = slices.Clone(args)
	bad[4] = put(source, append([]byte(" "), formula...))
	bad[2] = filepath.Join(dir, "must-not-open")
	refuse(bad, al.Invalid)
}

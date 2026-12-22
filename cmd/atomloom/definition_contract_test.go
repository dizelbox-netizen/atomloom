package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestDefinitionContractCLI(t *testing.T) {
	const directory = "../../examples/definition-draft"
	bundle := filepath.Join(directory, "bundle.loom")
	reviewed := filepath.Join(directory, "reviewed-definition.loom")
	raw, err := os.ReadFile(bundle)
	if err != nil {
		t.Fatal(err)
	}
	call := func(code int, args ...string) ([]byte, string) {
		t.Helper()
		var out, log bytes.Buffer
		if got := execute(t.Context(), args, &out, &log); got != code {
			t.Fatalf("unexpected command status: %d (%s)", got, log.String())
		}
		return out.Bytes(), log.String()
	}
	entryRaw, _ := call(0, "contract-text", bundle)
	childRaw, _ := call(0, "contract-text", reviewed)
	var entry al.FormulaContract
	if err := json.Unmarshal(entryRaw, &entry); err != nil {
		t.Fatal(err)
	}
	args := []string{"definition-contract", "--profile", "v1", "--bundle", bundle, fmt.Sprintf("%x", sha256.Sum256(raw)),
		"--entry-plan", entry.Hash, "--operation", "local.select_bound@1.0.0"}
	report, log := call(0, args...)
	var wire struct {
		Schema      int             `json:"schema"`
		BundleSHA  string          `json:"bundle_sha256"`
		EntryPlan  string          `json:"entry_plan_sha256"`
		Operation  string          `json:"operation"`
		Contract   json.RawMessage `json:"contract"`
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(report, &wire); err != nil || json.Unmarshal(report, &fields) != nil ||
		len(fields) != 5 || wire.Schema != 1 || wire.BundleSHA != args[5] || wire.EntryPlan != args[7] ||
		wire.Operation != args[9] || !bytes.Equal(wire.Contract, bytes.TrimSpace(childRaw)) || log != "" ||
		bytes.Contains(report, []byte("unrelated-fixture-marker")) {
		t.Fatal("named contract differs from independently authored reference")
	}
	for _, tc := range []struct {
		i     int
		value string
		code  al.Code
	}{
		{2, "v2", al.Invalid},
		{5, strings.Repeat("0", 64), al.Conflict},
		{7, strings.Repeat("0", 64), al.Conflict},
		{9, "local.select_bound@2.0.0", al.Invalid},
		{9, "object.get_int64@1.0.0", al.Invalid},
	} {
		updated := slices.Clone(args)
		updated[tc.i] = tc.value
		output, stderr := call(1, updated...)
		var problem struct{ Code al.Code `json:"code"` }
		if len(output) != 0 || json.Unmarshal([]byte(stderr), &problem) != nil || problem.Code != tc.code {
			t.Fatal("unexpected partial result or refusal")
		}
	}
	again, log := call(0, "contract-text", bundle)
	if !bytes.Equal(again, entryRaw) || log != "" {
		t.Fatal("entry contract changed")
	}
}

func TestDefinitionContractNoDispatchAndExactVersion(t *testing.T) {
	var registry al.Registry
	calls := 0
	if err := registry.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.pure", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls++
			return in["n"], nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	const source = `loom bundle 1;
def local.versioned@1.0.0 {
  loom 1; formula first;
  input n:int64; let s=fixture.pure@1.0.0(n=$inputs.n); output n=$steps.s;
}
def local.versioned@2.0.0 {
  loom 1; formula second; input label:string; output label=$inputs.label;
}
entry { loom 1; formula selected_entry; input n:int64; let s=local.versioned@1.0.0(n=$inputs.n); output v=$steps.s; }
`
	atoms := registry.Snapshot()
	raw := []byte(source)
	bundle, err := textdsl.ParseBundle(raw)
	if err != nil {
		t.Fatal(err)
	}
	base := al.Compiler{Atoms: atoms}
	entry, err := bundle.Compile(base)
	if err != nil {
		t.Fatal(err)
	}
	local, err := bundle.Compiler(base)
	if err != nil {
		t.Fatal(err)
	}
	sha := fmt.Sprintf("%x", sha256.Sum256(raw))
	path := filepath.Join(t.TempDir(), "bundle.loom")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"local.versioned@1.0.0", "local.versioned@2.0.0"} {
		want, err := local.Compile(bundle.Definitions[key])
		if err != nil {
			t.Fatal(err)
		}
		got, err := definitionContractCommand(t.Context(), atoms, []string{
			"definition-contract", "--profile", "v1", "--bundle", path, sha,
			"--entry-plan", entry.Hash(), "--operation", key,
		})
		expected := textdsl.DefinitionContract{Schema: 1, BundleSHA: sha, EntryPlan: entry.Hash(), Operation: key, Contract: want.Contract()}
		wire, _ := json.Marshal(expected)
		if err != nil || !reflect.DeepEqual(got, json.RawMessage(wire)) || calls != 0 {
			t.Fatal("wrong exact definition or an operation was dispatched")
		}
	}
	over := make([]byte, textdsl.MaxDefinitionContractBytes+1)
	if _, err := textdsl.InspectDefinitionContract(t.Context(), atoms, over, sha, entry.Hash(), "local.versioned@1.0.0"); !al.Is(err, al.Limit) {
		t.Fatal("missing exact source cap")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := textdsl.InspectDefinitionContract(ctx, atoms, raw, sha, entry.Hash(), "local.versioned@1.0.0"); !al.Is(err, al.Canceled) || calls != 0 {
		t.Fatal("missing pre-compile cancellation")
	}
}

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func TestReferenceDraftWorkspaceVerifiedOnly(t *testing.T) {
	var registry al.Registry
	calls := 0
	spec := al.Spec{Name: "fixture.reference", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure}
	if err := registry.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) {
		calls++
		return in["n"], nil
	}}); err != nil {
		t.Fatal(err)
	}
	atoms := registry.Snapshot()
	const op = "fixture.reference@1.0.0"
	contract := lab.DraftContract{Description: "fictional integer archive", Inputs: al.Ports{"n": al.Int}, Outputs: al.Ports{"n": al.Int}, Allow: []string{op}}
	scenario := func(id, family string, n int64) lab.Scenario {
		return lab.Scenario{Schema: 1, ID: id, Family: family, Input: al.Inputs{"n": n}, Expected: al.Inputs{"n": n}}
	}
	sources := []lab.Scenario{scenario("trace-a", "family-a", 1), scenario("trace-b", "family-b", 2), scenario("trace-c", "family-c", 3)}
	traces := []lab.ReferenceTrace{}
	for _, s := range sources {
		traces = append(traces, lab.ReferenceTrace{ID: s.ID, Family: s.Family,
			Steps:   []lab.ReferenceStep{{ID: "observation", Use: op, Bindings: map[string]string{"n": "inputs.n"}}},
			Outputs: map[string]string{"n": "steps.observation"}})
	}
	calibration := []lab.Scenario{scenario("cal-id", "cal-family", 4)}
	artifact, artifactPin, err := lab.FreezeReferenceDraftWithSourceCases(t.Context(), atoms, contract, traces, sources, calibration)
	if err != nil || calls != 1 {
		t.Fatalf("fixture freeze: %v, calls %d", err, calls)
	}
	f, err := al.Decode(artifact)
	if err != nil {
		t.Fatal(err)
	}
	wire := f.(al.Inputs)
	planPin := wire["plan_sha256"].(string)
	// Use the canonical document's original bytes as stored in the
	// artifact, not a map re-encoding.
	var stored struct {
		Document json.RawMessage `json:"document"`
	}
	if err := json.Unmarshal(artifact, &stored); err != nil {
		t.Fatal(err)
	}
	document := stored.Document
	dir := t.TempDir()
	put := func(name string, body []byte) (string, string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if e := os.WriteFile(path, body, 0600); e != nil {
			t.Fatal(e)
		}
		sum := sha256.Sum256(body)
		return path, hex.EncodeToString(sum[:])
	}
	artifactPath, pin := put("artifact.json", artifact)
	if pin != artifactPin {
		t.Fatal("wrong artifact pin")
	}
	freshRaw := []byte(`[{"case_id":"fresh-a","family":"fresh-family-a","input":{"n":5},"expected":{"n":5}},{"case_id":"fresh-b","family":"fresh-family-b","input":{"n":6},"expected":{"n":6}}]`)
	fresh, freshPin := put("fresh.json", freshRaw)
	sampleRaw := []byte(" {\n \"n\": -9223372036854775808\n }\n")
	sample, samplePin := put("sample.json", sampleRaw)
	args := []string{"reference-draft-workspace", artifactPath, artifactPin, fresh, freshPin, sample, samplePin, "--expect-plan", planPin}
	calls = 0
	result, err := referenceDraftWorkspaceCommand(t.Context(), atoms, args)
	workspace, ok := result.(al.Inputs)
	if err != nil || !ok || len(workspace) != 4 || workspace["format"] != "atomloom.studio.workspace" ||
		workspace["version"] != int64(1) || workspace["formula"] != string(document) ||
		workspace["inputs"] != string(sampleRaw) || calls != 2 {
		t.Fatalf("fresh verified handoff: %v, calls %d", err, calls)
	}
	workBytes, err := json.Marshal(workspace)
	if err != nil {
		t.Fatal(err)
	}
	workspacePath, workspacePin := put("workspace.json", workBytes)
	check, err := studioWorkspaceCommand(t.Context(), atoms, []string{"check-workspace", workspacePath, "--expect-workspace", workspacePin})
	if err != nil || check.(al.FormulaContract).Hash != planPin || calls != 2 {
		t.Fatalf("workspace inspect changed plan or executed sample: %v, calls %d", err, calls)
	}
	plan, err := (al.Compiler{Atoms: atoms}).CompileJSON(document)
	if err != nil || plan.Hash() != planPin {
		t.Fatal("expected exact compiled plan", err)
	}
	// The sample retains exact int64 without being dispatched.
	sampleValue, err := al.Decode(sampleRaw)
	if err != nil || sampleValue.(al.Inputs)["n"] != int64(math.MinInt64) {
		t.Fatal("sample changed", err)
	}
	refuse := func(argv []string, code al.Code, wantCalls int) {
		t.Helper()
		calls = 0
		out, err := referenceDraftWorkspaceCommand(t.Context(), atoms, argv)
		if out != nil || !al.Is(err, code) || calls != wantCalls {
			t.Fatalf("expected nil %s and %d calls, got %v %v %d", code, wantCalls, out, err, calls)
		}
	}
	missing := filepath.Join(dir, "must-not-open")
	zero := strings.Repeat("0", 64)
	for _, index := range []int{2, 8} {
		bad := slices.Clone(args)
		bad[index], bad[3], bad[5] = zero, missing, missing
		refuse(bad, al.Conflict, 0)
	}
	unbound, unboundPin, err := lab.FreezeReferenceDraft(t.Context(), atoms, contract, traces, calibration)
	if err != nil {
		t.Fatal(err)
	}
	unboundPath, _ := put("unbound.json", unbound)
	bad := slices.Clone(args)
	bad[1], bad[2], bad[3], bad[5] = unboundPath, unboundPin, missing, missing
	refuse(bad, al.Denied, 0)

	var changed al.Registry
	staleSpec := spec
	staleSpec.Output = al.String
	if err := changed.Register(al.Func{Descriptor: staleSpec, Apply: func(_ context.Context, in al.Inputs) (any, error) {
		t.Fatal("stale catalog executed")
		return "invalid", nil
	}}); err != nil {
		t.Fatal(err)
	}
	stale := slices.Clone(args)
	stale[3], stale[5] = missing, missing
	if out, err := referenceDraftWorkspaceCommand(t.Context(), changed.Snapshot(), stale); out != nil || !al.Is(err, al.Conflict) {
		t.Fatalf("descriptor drift: %v %v", out, err)
	}

	bad = slices.Clone(args)
	bad[4], bad[5] = zero, missing
	refuse(bad, al.Conflict, 0)
	badFresh := func(body string, code al.Code, wantCalls int) {
		t.Helper()
		alt := slices.Clone(args)
		alt[3], alt[4] = put("bad-fresh.json", []byte(body))
		alt[5] = missing
		refuse(alt, code, wantCalls)
	}
	badFresh(`[{"case_id":"new-source-label","family":"new-source-family","input":{"n":1},"expected":{"n":1}}]`, al.Conflict, 0)
	badFresh(`[{"case_id":"new-cal-label","family":"new-cal-family","input":{"n":4},"expected":{"n":4}}]`, al.Conflict, 0)
	badFresh(`[{"case_id":"new-a","family":"new-a","input":{"n":5},"expected":{"n":5}},{"case_id":"new-b","family":"new-b","input":{"n":5},"expected":{"n":5}}]`, al.Conflict, 0)
	badFresh(`{"malformed":"fixture"}`, al.Invalid, 0)
	badFresh(`[{"case_id":"new-a","family":"new-a","input":{"n":5},"expected":{"n":6}}]`, al.Invalid, 1)
	bad = slices.Clone(args)
	bad[6] = zero
	refuse(bad, al.Conflict, 2)
	for _, malformed := range []string{`{"n":"-9223372036854775808"}`, `{"n":1,"n":2}`, `{"n":1,"extra":2}`} {
		bad[5], bad[6] = put("bad-sample.json", []byte(malformed))
		refuse(bad, al.Invalid, 2)
	}
	bad[5] = missing
	refuse(bad, al.Unavailable, 2)
	bad = slices.Clone(args)
	bad[7] = "--bad"
	refuse(bad, al.Invalid, 0)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	calls = 0
	if out, err := referenceDraftWorkspaceCommand(ctx, atoms, args); out != nil || !al.Is(err, al.Canceled) || calls != 0 {
		t.Fatalf("canceled handoff: %v %v %d", out, err, calls)
	}
	// A caller modifying the returned document must not mutate the pinned draft.
	opened, err := lab.OpenReferenceDraft(atoms, artifact, artifactPin)
	if err != nil {
		t.Fatal(err)
	}
	cases := []lab.Scenario{scenario("new-one", "new-family", 9)}
	_, detached, err := opened.VerifySourceBoundDocument(t.Context(), planPin, cases)
	if err != nil || !bytes.Equal(detached, document) {
		t.Fatal("verified document mismatch", err)
	}
	detached[0] = '!'
	_, again, err := opened.VerifySourceBoundDocument(t.Context(), planPin, cases)
	if err != nil || !bytes.Equal(again, document) {
		t.Fatal("verified document was not detached", err)
	}
}

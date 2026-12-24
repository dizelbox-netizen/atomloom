package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestReferenceProcedurePureReuse(t *testing.T) {
	var registry al.Registry
	calls := 0
	spec := al.Spec{Name: "fixture.reference_procedure", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure}
	if e := registry.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["n"], nil }}); e != nil {
		t.Fatal(e)
	}
	atoms := registry.Snapshot()
	op := spec.Key()
	contract := lab.DraftContract{Description: "synthetic identity", Inputs: al.Ports{"n": al.Int}, Outputs: al.Ports{"n": al.Int}, Allow: []string{op}}
	scenario := func(id, family string, n int64) lab.Scenario {
		return lab.Scenario{Schema: 1, ID: id, Family: family, Input: al.Inputs{"n": n}, Expected: al.Inputs{"n": n}}
	}
	source := []lab.Scenario{scenario("trace-a", "family-a", 1), scenario("trace-b", "family-b", 2), scenario("trace-c", "family-c", 3)}
	traces := []lab.ReferenceTrace{}
	for _, x := range source {
		traces = append(traces, lab.ReferenceTrace{ID: x.ID, Family: x.Family, Steps: []lab.ReferenceStep{{ID: "observation", Use: op, Bindings: map[string]string{"n": "inputs.n"}}}, Outputs: map[string]string{"n": "steps.observation"}})
	}
	raw, pin, e := lab.FreezeReferenceDraftWithSourceCases(t.Context(), atoms, contract, traces, source, []lab.Scenario{scenario("cal-a", "cal-family-a", 4)})
	if e != nil || calls != 1 {
		t.Fatal(e, calls)
	}
	v, e := al.Decode(raw)
	if e != nil {
		t.Fatal(e)
	}
	plan := v.(al.Inputs)["plan_sha256"].(string)
	dir := t.TempDir()
	put := func(name string, b []byte) (string, string) {
		t.Helper()
		p := filepath.Join(dir, name)
		if e := os.WriteFile(p, b, 0600); e != nil {
			t.Fatal(e)
		}
		h := sha256.Sum256(b)
		return p, hex.EncodeToString(h[:])
	}
	ref, p := put("reference.json", raw)
	if p != pin {
		t.Fatal(p)
	}
	fresh, freshPin := put("fresh.json", []byte(`[{"case_id":"fresh-a","family":"fresh-family-a","input":{"n":5},"expected":{"n":5}},{"case_id":"fresh-b","family":"fresh-family-b","input":{"n":6},"expected":{"n":6}}]`))
	prepare := []string{"reference-procedure-prepare", ref, pin, fresh, freshPin, "--expect-plan", plan, "--id", "archive", "--version", "1.0.0"}
	calls = 0
	out, e := referenceProcedure(t.Context(), atoms, prepare)
	if e != nil || calls != 2 {
		t.Fatal(e, calls)
	}
	capsuleBytes := []byte(out.(renderedText))
	capsule, capsulePin := put("capsule.json", capsuleBytes)
	if bytes.Contains(capsuleBytes, []byte(`"input":{"n":5}`)) {
		t.Fatal("raw fresh data retained")
	}
	if e = os.Remove(fresh); e != nil {
		t.Fatal(e)
	}
	inspect := []string{"reference-procedure-inspect", capsule, "--sha256", capsulePin, "--expect-plan", plan}
	out, e = referenceProcedure(t.Context(), atoms, inspect)
	if e != nil || calls != 2 {
		t.Fatal(e, calls)
	}
	id := out.(lab.ReferenceProcedureIdentity)
	if id.FreshCases != 2 || id.ProcedureSHA256 != capsulePin || id.ReferenceSHA256 != pin || id.PlanSHA256 != plan {
		t.Fatal(id)
	}
	sample, samplePin := put("sample.json", []byte(" {\n \"n\": -9223372036854775808\n }\n"))
	ws := []string{"reference-procedure-workspace", capsule, "--sha256", capsulePin, "--expect-plan", plan, "--sample", sample, "--expect-sample", samplePin}
	out, e = referenceProcedure(t.Context(), atoms, ws)
	if e != nil || calls != 2 {
		t.Fatal(e, calls)
	}
	w := out.(al.Inputs)
	if w["formula"] != string(id.Document) || w["inputs"] != " {\n \"n\": -9223372036854775808\n }\n" {
		t.Fatal(w)
	}
	run := []string{"reference-procedure-run", capsule, "--sha256", capsulePin, "--expect-plan", plan, "--input", sample, "--expect-input", samplePin}
	out, e = referenceProcedure(t.Context(), atoms, run)
	if e != nil || calls != 3 {
		t.Fatal(e, calls)
	}
	receipt := out.(al.Inputs)
	if receipt["input_sha256"] != samplePin || receipt["outputs"].(al.Inputs)["n"] != int64(math.MinInt64) {
		t.Fatal(receipt)
	}
	missing := filepath.Join(dir, "must-not-open")
	zero := strings.Repeat("0", 64)
	refuse := func(a []string, want al.Code) {
		t.Helper()
		before := calls
		out, e := referenceProcedure(t.Context(), atoms, a)
		if out != nil || al.CodeOf(e) != want || calls != before {
			t.Fatal(a, out, e, calls)
		}
	}
	for _, i := range []int{3, 5} {
		bad := slices.Clone(run)
		bad[i] = zero
		bad[7] = missing
		refuse(bad, al.Conflict)
	}
	bad := slices.Clone(run)
	bad[9] = zero
	refuse(bad, al.Conflict)
	bad = slices.Clone(ws)
	bad[9] = zero
	refuse(bad, al.Conflict)
	tamper, tamperPin := put("spaces.json", append(bytes.Clone(capsuleBytes), ' '))
	bad = slices.Clone(run)
	bad[1], bad[3], bad[7] = tamper, tamperPin, missing
	refuse(bad, al.Invalid)
	// Recomputed capsule pin still refuses a structurally invalid nested
	// reference identity, before input I/O.
	// Marshal a typed wire with original field order by exact token edit.
	wrong := bytes.Replace(capsuleBytes, []byte(`"fresh_cases":2`), []byte(`"fresh_cases":1`), 1)
	wrongPath, wrongPin := put("wrong-cases.json", wrong)
	bad = slices.Clone(run)
	bad[1], bad[3], bad[7] = wrongPath, wrongPin, missing
	refuse(bad, al.Invalid)
	// A capsule's bytes can be freshly hashed by an untrusted author. The
	// independent plan/catalog/nested-reference checks still reject mismatches.
	wrongCatalog := bytes.Replace(capsuleBytes, []byte(`"catalog_sha256":"`+id.CatalogSHA256+`"`), []byte(`"catalog_sha256":"`+zero+`"`), 1)
	wrongPath, wrongPin = put("wrong-catalog.json", wrongCatalog)
	bad = slices.Clone(run)
	bad[1], bad[3], bad[7] = wrongPath, wrongPin, missing
	refuse(bad, al.Conflict)
	// Legacy reference without source-input fingerprints cannot be prepared.
	legacy, legacyPin, e := lab.FreezeReferenceDraft(t.Context(), atoms, contract, traces, []lab.Scenario{scenario("cal-a", "cal-family-a", 4)})
	if e != nil {
		t.Fatal(e)
	}
	legacyPath, _ := put("legacy.json", legacy)
	bad = slices.Clone(prepare)
	bad[1], bad[2], bad[3] = legacyPath, legacyPin, missing
	refuse(bad, al.Denied)
	wrongFresh, wrongFreshPin := put("wrong-fresh.json", []byte(`[{"case_id":"fresh-a","family":"fresh-family-a","input":{"n":5},"expected":{"n":500}},{"case_id":"fresh-b","family":"fresh-family-b","input":{"n":6},"expected":{"n":6}}]`))
	bad = slices.Clone(prepare)
	bad[3], bad[4] = wrongFresh, wrongFreshPin
	if out, e = referenceProcedure(t.Context(), atoms, bad); out != nil || e == nil {
		t.Fatal(out, e)
	}
	var changed al.Registry
	spec.Output = al.String
	if e = changed.Register(al.Func{Descriptor: spec, Apply: func(context.Context, al.Inputs) (any, error) { t.Fatal("stale catalog executed"); return nil, nil }}); e != nil {
		t.Fatal(e)
	}
	bad = slices.Clone(run)
	bad[7] = missing
	if out, e = referenceProcedure(t.Context(), changed.Snapshot(), bad); out != nil || al.CodeOf(e) != al.Conflict {
		t.Fatal(out, e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if out, e = referenceProcedure(ctx, atoms, run); out != nil || al.CodeOf(e) != al.Canceled {
		t.Fatal(out, e)
	}
}

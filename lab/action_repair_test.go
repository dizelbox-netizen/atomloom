package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func repairFixture(t *testing.T, phase string, twin bool, change func([]any)) []byte {
	t.Helper()
	decoded, err := al.Decode(actionFixture)
	if err != nil {
		t.Fatal(err)
	}
	cases := decoded.(al.Inputs)["cases"].([]any)
	for i, raw := range cases {
		c := raw.(al.Inputs)
		c["case_id"] = fmt.Sprintf("%s-case-%d", phase, i)
		c["family"] = fmt.Sprintf("%s-family-%d", phase, i)
		id := fmt.Sprintf("%s-item-%d", phase, i)
		input := al.Inputs{"id": id, "requested": true}
		if twin {
			input["other"] = i == 0
		}
		c["input"] = input
		for _, p := range c["paths"].([]any) {
			for _, step := range p.([]any) {
				step.(al.Inputs)["args"].(al.Inputs)["id"] = id
			}
		}
	}
	if change != nil {
		change(cases)
	}
	data, err := json.Marshal(decoded)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func repairSetup(t *testing.T, atoms al.Snapshot, twin bool) (ActionRepairSpec, []byte, []byte, []byte) {
	t.Helper()
	f, err := al.Parse(actionCandidate(t, "guarded"))
	if err != nil {
		t.Fatal(err)
	}
	f.Inputs["requested"] = al.Bool
	if twin {
		f.Inputs["other"] = al.Bool
	}
	// The send still stops correctly. Only the last write ignores inspection.
	f.Steps[2].With["when"] = al.Ref("inputs.requested")
	p, err := (al.Compiler{Atoms: atoms, Allow: map[al.Effect]bool{al.Read: true, al.External: true, al.Write: true}}).Compile(f)
	if err != nil {
		t.Fatal(err)
	}
	history, fresh := repairFixture(t, "old", twin, nil), repairFixture(t, "new", twin, nil)
	spec := ActionRepairSpec{IncumbentPlan: p.Hash(), HistorySHA256: chainDigest(history), HoldoutSHA256: chainDigest(fresh),
		Ports: []ActionRepairPort{{"record", "when"}}, MaxEdits: 1}
	return spec, p.Canonical(), history, fresh
}

func TestActionRepairGuardedWrite(t *testing.T) {
	atoms := actionRegistry(t) // cleanup fails if a live implementation ran
	spec, source, history, fresh := repairSetup(t, atoms, false)
	report, artifact, err := SearchActionRepair(t.Context(), atoms, spec, source, history)
	if err != nil || report.Status != "review_only" || len(report.Trials) != 1 || report.Winner == nil ||
		report.Incumbent.Traces[1].Status != "action_after_stop" || len(report.Winner.Edits) != 1 ||
		report.Winner.Edits[0].To != "steps.inspect" || report.ArtifactSHA256 != chainDigest(artifact) {
		t.Fatal(report, err)
	}
	for _, private := range []string{"old-item-0", "old-family-0", "old-case-0", "unverified", "9223372036854775807"} {
		if bytes.Contains(artifact, []byte(private)) {
			t.Fatal("fixture value in artifact")
		}
	}
	review, err := OpenActionRepair(t.Context(), atoms, artifact, report.ArtifactSHA256, history)
	if err != nil {
		t.Fatal(err)
	}
	// Reopened evidence owns its wire bytes, even if host buffers are reused.
	clear(artifact)
	clear(history)
	clear(source)
	clear(report.Document)
	result, err := review.Verify(t.Context(), fresh)
	if err != nil || result.Status != "passed" || result.Candidate.Metrics.ProperReview != 1 || result.Candidate.Metrics.Correct != 1 ||
		result.Candidate.PlanHash != report.Winner.PlanHash || result.Incumbent.Metrics.Violations != 1 ||
		result.Candidate.Traces[1].Status != "proper_review" || len(result.Candidate.Traces[1].Actions) != 1 ||
		len(result.Counterexamples) != 0 {
		t.Fatal(result, err)
	}
	receipt, err := parseDetachedReceipt(result.Receipt, result.ReceiptSHA256, report.ArtifactSHA256, "action_repair_verification", MaxDraftCases)
	if err != nil || receipt.Correct != 2 || receipt.HoldoutSHA256 != chainDigest(fresh) || receipt.PlanSHA256 != report.Winner.PlanHash {
		t.Fatal(receipt, err)
	}
	if bad, err := review.Verify(t.Context(), append(fresh, ' ')); !al.Is(err, al.Conflict) || bad.Status != "" {
		t.Fatal(bad, err)
	}
}

func TestActionRepairAbstention(t *testing.T) {
	atoms := actionRegistry(t)
	spec, source, history, _ := repairSetup(t, atoms, true)
	report, b, err := SearchActionRepair(t.Context(), atoms, spec, source, history)
	if err != nil || report.Status != "ambiguous" || report.Winner != nil || b != nil || report.Document != nil || len(report.Trials) != 2 {
		t.Fatal(report, err)
	}
	spec, source, history, _ = repairSetup(t, atoms, false)
	first, _, err := SearchActionRepair(t.Context(), atoms, spec, source, history)
	if err != nil || first.Winner == nil {
		t.Fatal(err)
	}
	spec.IncumbentPlan = first.Winner.PlanHash
	report, b, err = SearchActionRepair(t.Context(), atoms, spec, first.Document, history)
	if err != nil || report.Status != "healthy" || b != nil || report.Winner != nil {
		t.Fatal(report, err)
	}
	spec, source, _, _ = repairSetup(t, atoms, false)
	history = repairFixture(t, "old", false, func(rows []any) { rows[0].(al.Inputs)["expected"].(al.Inputs)["ticket"] = int64(0) })
	spec.HistorySHA256 = chainDigest(history)
	report, b, err = SearchActionRepair(t.Context(), atoms, spec, source, history)
	if err != nil || report.Status != "no_repair" || b != nil || !slices.Equal(report.Trials[0].Counterexamples, []int{0}) {
		t.Fatal(report, err)
	}
}

func TestActionRepairIndependenceAndCounterexamples(t *testing.T) {
	atoms := actionRegistry(t)
	spec, source, history, _ := repairSetup(t, atoms, false)
	for _, tc := range []struct {
		name string
		edit func(al.Inputs)
	}{
		{"ID", func(c al.Inputs) { c["case_id"] = "old-case-0" }},
		{"family", func(c al.Inputs) { c["family"] = "old-family-0" }},
		{"input", func(c al.Inputs) { c["input"].(al.Inputs)["id"] = "old-item-0" }},
		{"shift", func(c al.Inputs) { c["expected"].(al.Inputs)["ticket"] = int64(0) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh := repairFixture(t, "new", false, func(rows []any) { tc.edit(rows[0].(al.Inputs)) })
			s := spec
			s.HoldoutSHA256 = chainDigest(fresh)
			report, b, err := SearchActionRepair(t.Context(), atoms, s, source, history)
			if err != nil {
				t.Fatal(err)
			}
			review, err := OpenActionRepair(t.Context(), atoms, b, report.ArtifactSHA256, history)
			if err != nil {
				t.Fatal(err)
			}
			result, err := review.Verify(t.Context(), fresh)
			if tc.name == "shift" {
				if err != nil || result.Status != "not_passed" || result.Candidate.Traces[0].Status != "wrong_output" ||
					!slices.Equal(result.Counterexamples, []int{0}) || result.Receipt != nil || result.ReceiptSHA256 != "" {
					t.Fatal(result, err)
				}
			} else if !al.Is(err, al.Conflict) || result.Status != "" {
				t.Fatal(result, err)
			}
		})
	}
}

func TestActionRepairPinsAndLimits(t *testing.T) {
	atoms := actionRegistry(t)
	spec, source, history, _ := repairSetup(t, atoms, false)
	report, raw, err := SearchActionRepair(t.Context(), atoms, spec, source, history)
	if err != nil {
		t.Fatal(err)
	}
	if r, err := OpenActionRepair(t.Context(), atoms, raw, chainDigest(source), history); !al.Is(err, al.Conflict) || r != nil {
		t.Fatal(err)
	}
	if r, err := OpenActionRepair(t.Context(), atoms, raw, report.ArtifactSHA256, append(history, ' ')); !al.Is(err, al.Conflict) || r != nil {
		t.Fatal(err)
	}
	// A self-consistent transport checksum alone cannot certify a forged edit.
	var w actionRepairWire
	if err := json.Unmarshal(raw, &w); err != nil {
		t.Fatal(err)
	}
	w.Document = w.Incumbent
	forged, err := json.Marshal(w)
	if err != nil {
		t.Fatal(err)
	}
	if r, err := OpenActionRepair(t.Context(), atoms, forged, chainDigest(forged), history); !al.Is(err, al.Conflict) || r != nil {
		t.Fatal(err)
	}
	check := func(ctx context.Context, s ActionRepairSpec, doc []byte, code al.Code) {
		t.Helper()
		r, b, err := SearchActionRepair(ctx, atoms, s, doc, history)
		if !al.Is(err, code) || r.Status != "" || b != nil {
			t.Fatalf("expected %s, got %v %v", code, r, err)
		}
	}
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	check(stopped, spec, source, al.Canceled)
	bad := spec
	bad.IncumbentPlan = chainDigest(source)
	check(t.Context(), bad, source, al.Conflict)
	bad = spec
	bad.Ports = []ActionRepairPort{{"record", "id"}}
	check(t.Context(), bad, source, al.Denied)
	bad = spec
	bad.Ports = []ActionRepairPort{{"record", "when"}, {"record", "when"}}
	check(t.Context(), bad, source, al.Invalid)
	bad = spec
	bad.MaxEdits = 3
	check(t.Context(), bad, source, al.Invalid)
	f, err := al.Parse(source)
	if err != nil {
		t.Fatal(err)
	}
	for i := range MaxActionRepairPlans {
		f.Inputs[fmt.Sprintf("flag%d", i)] = al.Bool
	}
	p, err := (al.Compiler{Atoms: atoms, Allow: map[al.Effect]bool{al.Read: true, al.External: true, al.Write: true}}).Compile(f)
	if err != nil {
		t.Fatal(err)
	}
	spec.IncumbentPlan = p.Hash()
	check(t.Context(), spec, p.Canonical(), al.Limit)
}

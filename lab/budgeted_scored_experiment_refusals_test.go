package lab

import (
	"bytes"
	"context"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestBudgetedRejectsInvalidAndFailedCandidates(t *testing.T) {
	reg := std.Registry()
	probes := 0
	for _, d := range []struct {
		name string
		fail bool
	}{
		{"test.budget_fail", true}, {"test.budget_spy", false},
	} {
		e := reg.Register(al.Func{Descriptor: al.Spec{Name: d.name, Version: "1.0.0", Inputs: al.Ports{"v": al.Bool}, Output: al.Bool, Effect: al.Pure},
			Apply: func(_ context.Context, in al.Inputs) (any, error) {
				probes++
				if d.fail {
					return nil, al.Reject(al.Failed)
				}
				return in["v"], nil
			}})
		if e != nil {
			t.Fatal(e)
		}
	}
	s := reg.Snapshot()
	base, cs, scorer, val, hold := scoredTriageFixture(t, s)
	validation, holdout := experimentTestJSON(t, val), experimentTestJSON(t, hold)
	base.ValidationSHA256, base.HoldoutSHA256 = chainDigest(validation), chainDigest(holdout)
	base.Contract.Allow = []string{"test.budget_fail@1.0.0", "test.budget_spy@1.0.0"}
	wide := ExperimentResourceBudget{MaxBudgetedExperimentCounter, MaxBudgetedExperimentCounter, MaxBudgetedExperimentCounter}
	spec := BudgetedScoredExperimentSpec{base, wide, wide}
	fn := func(id, op string) ExperimentCandidate {
		f := al.New(id, base.Contract.Inputs)
		f.Outputs["alert"] = f.Add("probe", op, al.Args{"v": al.Ref("inputs.conservative")})
		raw := experimentTestJSON(t, f)
		return ExperimentCandidate{ID: id, SHA256: chainDigest(raw), Formula: raw}
	}
	bad, good := fn("bad", "test.budget_fail@1.0.0"), fn("good", "test.budget_spy@1.0.0")
	// All candidates compile before the first dispatch, even if first sorted
	// candidate would have succeeded. Duplicate plan is not a new experiment.
	dup := good
	dup.ID = "zz"
	_, artifact, e := SelectBudgetedScoredExperiment(t.Context(), s, spec, []ExperimentCandidate{good, dup}, scorer, validation)
	if !al.Is(e, al.Conflict) || len(artifact) != 0 || probes != 0 {
		t.Fatalf("duplicate candidate ran: %v %d", e, probes)
	}
	invalid := good
	invalid.ID = "zz"
	invalid.SHA256 = bad.SHA256
	_, artifact, e = SelectBudgetedScoredExperiment(t.Context(), s, spec, []ExperimentCandidate{good, invalid}, scorer, validation)
	if !al.Is(e, al.Conflict) || len(artifact) != 0 || probes != 0 {
		t.Fatalf("pin-invalid candidate ran: %v %d", e, probes)
	}
	r, artifact, e := SelectBudgetedScoredExperiment(t.Context(), s, spec, []ExperimentCandidate{bad, cs[1]}, scorer, validation)
	if e != nil || r.Winner != "conservative" || r.Scores[0].Failed != len(val.Cases) || r.Scores[0].Counters != nil || len(artifact) == 0 || probes != len(val.Cases) {
		t.Fatalf("failure incorrectly comparable %+v %v probes %d", r, e, probes)
	}
	// Strict closed parsing including missing field and non-integer/null. All
	// transforms preserve other bytes and require a whole refusal.
	raw := experimentTestJSON(t, spec)
	for _, mutation := range [][]byte{
		bytes.Replace(raw, []byte(`"native_calls":1099511627776`), []byte(`"native_calls":null`), 1),
		bytes.Replace(raw, []byte(`"native_calls":1099511627776`), []byte(`"native_calls":1.5`), 1),
		bytes.Replace(raw, []byte(`"native_calls":1099511627776,`), nil, 1),
		bytes.Replace(raw, []byte(`"native_calls":1099511627776`), []byte(`"native_calls":1099511627777`), 1),
	} {
		if bytes.Equal(mutation, raw) {
			t.Fatal("mutation not applied")
		}
		if _, e = ParseBudgetedScoredExperimentSpec(mutation); e == nil {
			t.Fatal("accepted invalid budget")
		}
	}
}

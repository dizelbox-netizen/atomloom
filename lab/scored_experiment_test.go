package lab

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func scoredTriageFixture(t *testing.T, s al.Snapshot) (ScoredExperimentSpec, []ExperimentCandidate, []byte, experimentSplit, experimentSplit) {
	t.Helper()
	ports := al.Ports{"serial": al.Int, "conservative": al.Bool, "restrictive": al.Bool}
	var candidates []ExperimentCandidate
	for _, id := range []string{"restrictive", "conservative"} {
		f := al.New(id, ports)
		f.Outputs["alert"] = al.Ref("inputs." + id)
		raw := experimentTestJSON(t, f)
		candidates = append(candidates, ExperimentCandidate{ID: id, SHA256: chainDigest(raw), Formula: raw})
	}
	scorer := al.New("maintenance_cost", al.Ports{"actual": al.Object, "expected": al.Object})
	get := func(id string) al.Expr {
		return scorer.Add(id, "object.get_bool@1.0.0", al.Args{"object": al.Ref("inputs." + id), "field": al.Value("alert")})
	}
	actual, expected := get("actual"), get("expected")
	equal := scorer.Add("equal", "logic.equal_bool@1.0.0", al.Args{"a": actual, "b": expected})
	add, multiply := "integer.add@1.0.0", "integer.multiply@1.0.0"
	partial := scorer.Block("positive", add, al.Args{"left": al.Value(7), "right": al.Value(0), "when": actual},
		al.Control{Op: "if", Cases: map[string]string{"else": multiply}})
	penalty := scorer.Add("penalty", add, al.Args{"left": partial, "right": al.Value(-9)})
	chosen := scorer.Block("choice", multiply, al.Args{"left": penalty, "right": al.Value(0), "when": equal},
		al.Control{Op: "if", Cases: map[string]string{"else": add}})
	scorer.Outputs["score"] = scorer.Add("score", add, al.Args{"left": al.Value(10), "right": chosen})
	raw := experimentTestJSON(t, scorer)
	plan, e := al.Compile(s, scorer)
	if e != nil {
		t.Fatal(e)
	}
	spec := ScoredExperimentSpec{Schema: 1, Dataset: "maintenance", Revision: "v1", CutoffUnix: 100,
		ValidationMinMean: 7, HoldoutMinMean: 8,
		Contract: DraftContract{Description: "Alert triage", Inputs: ports, Outputs: al.Ports{"alert": al.Bool}, Allow: []string{}},
		Scorer: ExperimentScorer{SHA256: chainDigest(raw), PlanSHA256: plan.Hash(),
			Allow: []string{"object.get_bool@1.0.0", "logic.equal_bool@1.0.0", add, multiply}}}
	makeSplit := func(split string, at, serial int64, a, b, want [4]bool) experimentSplit {
		w := experimentSplit{Schema: 1, Dataset: spec.Dataset, Revision: spec.Revision, Split: split}
		for i := range a {
			id := fmt.Sprintf("%s-%d", split, i)
			w.Cases = append(w.Cases, experimentCase{ID: id, Group: id, AsOfUnix: at + int64(i),
				Input:    al.Inputs{"serial": serial + int64(i), "conservative": a[i], "restrictive": b[i]},
				Expected: al.Inputs{"alert": want[i]}})
		}
		return w
	}
	return spec, candidates, raw,
		makeSplit("validation", 90, 0, [4]bool{true, true, true, false}, [4]bool{true, false, false, false}, [4]bool{true, true, false, false}),
		makeSplit("holdout", 100, 4, [4]bool{true, false, true, false}, [4]bool{true, true, false, false}, [4]bool{true, true, false, false})
}

func TestScoredExperimentUsesExactScoringAndFrozenWinner(t *testing.T) {
	s := std.Registry().Snapshot()
	spec, candidates, scorer, val, hold := scoredTriageFixture(t, s)
	validation, holdout := experimentTestJSON(t, val), experimentTestJSON(t, hold)
	spec.ValidationSHA256, spec.HoldoutSHA256 = chainDigest(validation), chainDigest(holdout)
	parsed, e := ParseScoredExperimentSpec(experimentTestJSON(t, spec))
	if e != nil {
		t.Fatal(e)
	}
	r, artifact, e := SelectScoredExperiment(t.Context(), s, parsed, candidates, scorer, validation)
	if e != nil || r.Status != "selected" || r.Winner != "conservative" || len(r.Scores) != 2 ||
		r.Scores[0].TotalScore != 38 || r.Scores[1].TotalScore != 31 || r.Scores[0].Scored != 4 || r.Scores[1].Failed != 0 {
		t.Fatalf("bad validation %#v %v", r, e)
	}
	r2, artifact2, e := SelectScoredExperiment(t.Context(), s, spec, []ExperimentCandidate{candidates[1], candidates[0]}, scorer, validation)
	if e != nil || r2.Winner != r.Winner || !bytes.Equal(artifact, artifact2) ||
		bytes.Contains(artifact, []byte("validation-0")) || bytes.Contains(artifact, []byte(`"input"`)) {
		t.Fatalf("unstable or leaking artifact %v", e)
	}
	frozen, e := OpenScoredExperiment(s, artifact, chainDigest(artifact))
	if e != nil {
		t.Fatal(e)
	}
	ho, e := frozen.Verify(t.Context(), holdout)
	if e != nil || ho.Status != "not_passed" || ho.Winner != "conservative" || ho.TotalScore != 29 || ho.Scored != 4 {
		t.Fatalf("holdout may have reranked: %#v %v", ho, e)
	}
	if _, e = frozen.Verify(t.Context(), append(bytes.Clone(holdout), ' ')); !al.Is(e, al.Conflict) {
		t.Fatal("stale holdout pin accepted")
	}
	spec.HoldoutMinMean = 7
	_, artifact, e = SelectScoredExperiment(t.Context(), s, spec, candidates, scorer, validation)
	if e != nil {
		t.Fatal(e)
	}
	frozen, e = OpenScoredExperiment(s, artifact, chainDigest(artifact))
	if e != nil {
		t.Fatal(e)
	}
	ho, e = frozen.Verify(t.Context(), holdout)
	if e != nil || ho.Status != "passed" || ho.TotalScore != 29 {
		t.Fatalf("different predeclared floor not applied: %#v %v", ho, e)
	}
	hold.Cases[0].Group = val.Cases[0].Group
	holdout = experimentTestJSON(t, hold)
	spec.HoldoutSHA256 = chainDigest(holdout)
	_, artifact, e = SelectScoredExperiment(t.Context(), s, spec, candidates, scorer, validation)
	if e != nil {
		t.Fatal(e)
	}
	frozen, e = OpenScoredExperiment(s, artifact, chainDigest(artifact))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = frozen.Verify(t.Context(), holdout); !al.Is(e, al.Conflict) {
		t.Fatal("holdout overlap accepted")
	}
}

func TestScoredExperimentAbstainsAndDistinguishesScorerFailure(t *testing.T) {
	reg := std.Registry()
	calls := 0
	if e := reg.Register(al.Func{Descriptor: al.Spec{Name: "test.failed_candidate", Version: "1.0.0",
		Inputs: al.Ports{}, Output: al.Bool, Effect: al.Pure}, Apply: func(context.Context, al.Inputs) (any, error) {
		calls++
		return nil, al.Reject(al.Temporary)
	}}); e != nil {
		t.Fatal(e)
	}
	s := reg.Snapshot()
	spec, candidates, scorer, val, hold := scoredTriageFixture(t, s)
	validation := experimentTestJSON(t, val)
	spec.ValidationSHA256, spec.HoldoutSHA256 = chainDigest(validation), chainDigest(experimentTestJSON(t, hold))
	broken := al.New("failure", spec.Contract.Inputs)
	broken.Outputs["alert"] = broken.Add("failed", "test.failed_candidate@1.0.0", al.Args{})
	b := experimentTestJSON(t, broken)
	candidates = append(candidates, ExperimentCandidate{"failed", chainDigest(b), b})
	spec.Contract.Allow = []string{"test.failed_candidate@1.0.0"}
	r, _, e := SelectScoredExperiment(t.Context(), s, spec, candidates, scorer, validation)
	if e != nil || r.Winner != "conservative" || calls != 4 || r.Scores[1].Failed != 4 || r.Scores[1].Scored != 0 {
		t.Fatalf("candidate error not isolated: %#v %v", r, e)
	}
	calls = 0
	bad := spec
	bad.Scorer.PlanSHA256 = chainDigest(nil)
	if _, artifact, e := SelectScoredExperiment(t.Context(), s, bad, candidates, scorer, validation); !al.Is(e, al.Conflict) || artifact != nil || calls != 0 {
		t.Fatalf("stale scorer plan not preflighted: %v", e)
	}
	if _, artifact, e := SelectScoredExperiment(t.Context(), s, spec, candidates, append(bytes.Clone(scorer), ' '), validation); !al.Is(e, al.Conflict) || artifact != nil || calls != 0 {
		t.Fatalf("stale scorer bytes not preflighted: %v", e)
	}
	badScore := al.New("undershoot", al.Ports{"actual": al.Object, "expected": al.Object})
	badScore.Outputs["score"] = badScore.Add("score", "integer.add@1.0.0", al.Args{"left": al.Value(-1), "right": al.Value(0)})
	b = experimentTestJSON(t, badScore)
	p, e := al.Compile(s, badScore)
	if e != nil {
		t.Fatal(e)
	}
	bad.Scorer = ExperimentScorer{chainDigest(b), p.Hash(), []string{"integer.add@1.0.0"}}
	if r, artifact, e := SelectScoredExperiment(t.Context(), s, bad, candidates, b, validation); !al.Is(e, al.Limit) || artifact != nil || r.Scores != nil {
		t.Fatalf("invalid scorer concealed as an ordinary candidate failure: %#v %v", r, e)
	}
	brokenScorer := al.New("wrong_score_field", al.Ports{"actual": al.Object, "expected": al.Object})
	brokenScorer.Outputs["score"] = brokenScorer.Add("score", "object.get_int64@1.0.0",
		al.Args{"object": al.Ref("inputs.actual"), "field": al.Value("not_present")})
	b = experimentTestJSON(t, brokenScorer)
	p, e = al.Compile(s, brokenScorer)
	if e != nil {
		t.Fatal(e)
	}
	bad.Scorer = ExperimentScorer{chainDigest(b), p.Hash(), []string{"object.get_int64@1.0.0"}}
	if r, artifact, e := SelectScoredExperiment(t.Context(), s, bad, candidates, b, validation); !al.Is(e, al.Invalid) || artifact != nil || r.Scores != nil {
		t.Fatalf("scorer runtime failure concealed as an ordinary candidate failure: %#v %v", r, e)
	}
	twin := candidates[1]
	twin.ID = "twin"
	r, artifact, e := SelectScoredExperiment(t.Context(), s, spec, append(candidates, twin), scorer, validation)
	if e != nil || artifact != nil || r.Status != "ambiguous" {
		t.Fatalf("tie incorrectly ranked: %#v %v", r, e)
	}
	if winner, status := scoredExperimentWinner([]ScoredExperimentScore{{ID: "below", Scored: 2, TotalScore: 9}}, 2, 5); winner != "" || status != "no_selection" {
		t.Fatal("one-point below floor passed")
	}
}

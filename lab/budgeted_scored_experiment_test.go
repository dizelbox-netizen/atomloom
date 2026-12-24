package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"math/rand"
	"slices"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

// Independent integer frontier oracle. Explicit four-axis comparisons do not
// call implementation eligibility/dominance helpers.
func TestBudgetedFrontierOracle(t *testing.T) {
	rng := rand.New(rand.NewSource(1984))
	for trial := 0; trial < 300; trial++ {
		n := 2 + rng.Intn(7)
		floor := int64(rng.Intn(4))
		cases := 3
		b := ExperimentResourceBudget{int64(rng.Intn(7)), int64(rng.Intn(7)), int64(rng.Intn(7))}
		scores := make([]BudgetedExperimentScore, n)
		for i := range scores {
			k := ExperimentResourceBudget{int64(rng.Intn(7)), int64(rng.Intn(7)), int64(rng.Intn(7))}
			scores[i] = BudgetedExperimentScore{ScoredExperimentScore: ScoredExperimentScore{ID: string(rune('a' + i)), Scored: cases, TotalScore: int64(rng.Intn(13))}, Counters: &k}
			if rng.Intn(4) == 0 {
				scores[i].Failed = 1
				scores[i].Scored--
				scores[i].Counters = nil
			}
		}
		eligible := func(x BudgetedExperimentScore) bool {
			return x.Failed == 0 && x.Scored == 3 && x.TotalScore >= 3*floor && x.Counters != nil &&
				x.Counters.NativeCalls <= b.NativeCalls && x.Counters.StepBudgetUsed <= b.StepBudgetUsed && x.Counters.OutputByteBudgetUsed <= b.OutputByteBudgetUsed
		}
		want := []string{}
		for _, x := range scores {
			if !eligible(x) {
				continue
			}
			better := false
			for _, y := range scores {
				if !eligible(y) {
					continue
				}
				a := [4]int64{-x.TotalScore, x.Counters.NativeCalls, x.Counters.StepBudgetUsed, x.Counters.OutputByteBudgetUsed}
				z := [4]int64{-y.TotalScore, y.Counters.NativeCalls, y.Counters.StepBudgetUsed, y.Counters.OutputByteBudgetUsed}
				all, one := true, false
				for i := range a {
					if z[i] > a[i] {
						all = false
					}
					if z[i] < a[i] {
						one = true
					}
				}
				better = better || (all && one)
			}
			if !better {
				want = append(want, x.ID)
			}
		}
		rng.Shuffle(n, func(i, j int) { scores[i], scores[j] = scores[j], scores[i] })
		got, winner, status := budgetedFrontier(scores, cases, floor, b)
		if !slices.Equal(got, want) {
			t.Fatalf("trial %d got %v want %v", trial, got, want)
		}
		switch len(want) {
		case 0:
			if winner != "" || status != "no_selection" {
				t.Fatal(status)
			}
		case 1:
			if winner != want[0] || status != "selected" {
				t.Fatal(status)
			}
		default:
			if winner != "" || status != "ambiguous" {
				t.Fatal(status)
			}
		}
	}
}

func TestBudgetedScoredExperimentFrozenOnly(t *testing.T) {
	reg := std.Registry()
	calls := 0
	e := reg.Register(al.Func{Descriptor: al.Spec{Name: "test.budget_probe", Version: "1.0.0", Inputs: al.Ports{"value": al.Bool}, Output: al.Bool, Effect: al.Pure}, Apply: func(_ context.Context, in al.Inputs) (any, error) {
		calls++
		return in["value"], nil
	}})
	if e != nil {
		t.Fatal(e)
	}
	s := reg.Snapshot()
	base, candidates, scorer, val, hold := scoredTriageFixture(t, s)
	base.Contract.Allow = []string{"test.budget_probe@1.0.0"}
	costly := al.New("probe", base.Contract.Inputs)
	costly.Outputs["alert"] = costly.Add("measured", "test.budget_probe@1.0.0", al.Args{"value": al.Ref("inputs.conservative")})
	raw := experimentTestJSON(t, costly)
	probe := ExperimentCandidate{ID: "probe", SHA256: chainDigest(raw), Formula: raw}
	validation, holdout := experimentTestJSON(t, val), experimentTestJSON(t, hold)
	base.ValidationSHA256, base.HoldoutSHA256 = chainDigest(validation), chainDigest(holdout)
	wide := ExperimentResourceBudget{MaxBudgetedExperimentCounter, MaxBudgetedExperimentCounter, MaxBudgetedExperimentCounter}
	spec := BudgetedScoredExperimentSpec{base, wide, wide}
	parsed, e := ParseBudgetedScoredExperimentSpec(experimentTestJSON(t, spec))
	if e != nil {
		t.Fatal(e)
	}
	// Same score, but conservative direct path has no native call. The
	// probe is executed once per validation case, never re-run for counters.
	r, artifact, e := SelectBudgetedScoredExperiment(t.Context(), s, parsed, []ExperimentCandidate{probe, candidates[1]}, scorer, validation)
	if e != nil || r.Winner != "conservative" || calls != len(val.Cases) || len(artifact) == 0 {
		t.Fatalf("dominance: %+v %d %v", r, calls, e)
	}
	// The scorer has native operations but candidate-only direct output still
	// records zero native calls. Equivalent distinct plans are not deduplicated.
	if r.Scores[0].Counters.NativeCalls != 0 || r.Scores[1].Counters.NativeCalls != int64(len(val.Cases)) || r.Scores[0].TotalScore != r.Scores[1].TotalScore {
		t.Fatal("incorrect measured quality/cost")
	}
	if bytes.Contains(artifact, []byte("validation-0")) || bytes.Contains(artifact, []byte(`"input"`)) {
		t.Fatal("artifact leaked case values")
	}
	calls = 0
	_, again, e := SelectBudgetedScoredExperiment(t.Context(), s, parsed, []ExperimentCandidate{candidates[1], probe}, scorer, validation)
	if e != nil || !bytes.Equal(again, artifact) || calls != len(val.Cases) {
		t.Fatal("permutation changed frozen artifact or dispatch count", e)
	}
	frozen, e := OpenBudgetedScoredExperiment(s, artifact, chainDigest(artifact))
	if e != nil {
		t.Fatal(e)
	}
	before := calls
	h, e := frozen.Verify(t.Context(), holdout)
	if e != nil || h.Status != "not_passed" || h.Winner != "conservative" || h.TotalScore != 29 || calls != before {
		t.Fatalf("holdout reranking/quality %+v %v", h, e)
	}
	if _, e = frozen.Verify(t.Context(), append(bytes.Clone(holdout), ' ')); !al.Is(e, al.Conflict) {
		t.Fatal("accepted stale holdout", e)
	}
	// Cost-quality tradeoff: expensive quality exceeds cheap restrictive.
	r, artifact, e = SelectBudgetedScoredExperiment(t.Context(), s, parsed, []ExperimentCandidate{probe, candidates[0]}, scorer, validation)
	if e != nil || r.Status != "ambiguous" || r.Winner != "" || len(r.Frontier) != 2 || len(artifact) != 0 {
		t.Fatalf("tradeoff should abstain %+v %v", r, e)
	}
	// A strict budget filters probe. Only the frozen restrictive result may
	// run on holdout, where zero output-byte ceiling is deliberately infeasible.
	parsed.ValidationBudget.NativeCalls = 0
	parsed.HoldoutBudget.OutputByteBudgetUsed = 0
	parsed.Experiment.HoldoutMinMean = 0
	before = calls
	r, artifact, e = SelectBudgetedScoredExperiment(t.Context(), s, parsed, []ExperimentCandidate{probe, candidates[0]}, scorer, validation)
	// Validation ceiling rejects the probe after evaluation, not before runtime.
	// The probe work is not charged to the selected restrictive candidate.
	if e != nil || r.Winner != "restrictive" || len(artifact) == 0 || calls-before != len(val.Cases) ||
		r.Scores[0].Counters == nil || r.Scores[0].Counters.NativeCalls != int64(len(val.Cases)) ||
		r.Scores[1].Counters == nil || r.Scores[1].Counters.NativeCalls != 0 {
		t.Fatal("budget selection failed", r, e)
	}
	frozen, e = OpenBudgetedScoredExperiment(s, artifact, chainDigest(artifact))
	if e != nil {
		t.Fatal(e)
	}
	before = calls
	h, e = frozen.Verify(t.Context(), holdout)
	if e != nil || h.Status != "not_passed" || h.Winner != "restrictive" || h.Counters == nil || h.Counters.OutputByteBudgetUsed <= 0 || calls != before {
		t.Fatalf("budget holdout %+v %v", h, e)
	}
	// The pin must be independently retained before holdout access. A structurally
	// consistent change to a holdout ceiling cannot be opened with the old pin.
	// If a caller supplies a newly computed pin, this consistency check cannot
	// establish that the change predated access to the holdout.
	trusted := chainDigest(artifact)
	var repinnable budgetedExperimentArtifact
	if e = json.Unmarshal(artifact, &repinnable); e != nil {
		t.Fatal(e)
	}
	repinnable.Spec.HoldoutBudget.OutputByteBudgetUsed = MaxBudgetedExperimentCounter
	repinned := experimentTestJSON(t, repinnable)
	if _, e = OpenBudgetedScoredExperiment(s, repinned, trusted); !al.Is(e, al.Conflict) {
		t.Fatal("trusted old digest failed to reject altered artifact", e)
	}
	altered, e := OpenBudgetedScoredExperiment(s, repinned, chainDigest(repinned))
	if e != nil {
		t.Fatal("consistent repin should not be confused with an origin or anti-peeking proof", e)
	}
	changed, e := altered.Verify(t.Context(), holdout)
	if e != nil || changed.Status != "passed" || changed.Winner != "restrictive" {
		t.Fatal("consistent repin illustrates caller trust boundary", changed, e)
	}
	// Fresh group overlap is rejected even with honest new holdout bytes pin.
	hold.Cases[0].Group = val.Cases[0].Group
	holdout = experimentTestJSON(t, hold)
	parsed.Experiment.HoldoutSHA256 = chainDigest(holdout)
	_, artifact, e = SelectBudgetedScoredExperiment(t.Context(), s, parsed, []ExperimentCandidate{probe, candidates[0]}, scorer, validation)
	if e != nil {
		t.Fatal(e)
	}
	frozen, e = OpenBudgetedScoredExperiment(s, artifact, chainDigest(artifact))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = frozen.Verify(t.Context(), holdout); !al.Is(e, al.Conflict) {
		t.Fatal("accepted overlapping family", e)
	}
	// Altered frontier, even with a newly supplied digest, fails consistency.
	var tampered budgetedExperimentArtifact
	if e = json.Unmarshal(artifact, &tampered); e != nil {
		t.Fatal(e)
	}
	tampered.Selection.Frontier = []string{"probe"}
	modified := experimentTestJSON(t, tampered)
	if _, e = OpenBudgetedScoredExperiment(s, modified, chainDigest(modified)); !al.Is(e, al.Conflict) {
		t.Fatal("accepted inconsistent artifact", e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r, artifact, e = SelectBudgetedScoredExperiment(ctx, s, parsed, []ExperimentCandidate{probe, candidates[0]}, scorer, validation)
	if !al.Is(e, al.Canceled) || len(artifact) != 0 || r.Status != "" {
		t.Fatal("canceled selection produced report", e)
	}
}

package lab

import (
	"bytes"
	"context"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

// FrozenExperiment is a verified owner-pinned experiment. It contains only
// the selected executable plan; verification cannot re-rank hypotheses.
type FrozenExperiment struct {
	spec     ExperimentSpec
	winner   string
	plan     *al.Plan
	gate     draftGate
	excluded []splitIdentity
	pin      string
}

func OpenExperiment(s al.Snapshot, artifact []byte, pin string) (*FrozenExperiment, error) {
	if len(artifact) > MaxExperimentArtifactBytes {
		return nil, al.Reject(al.Limit)
	}
	if !validDigest(pin) {
		return nil, al.Reject(al.Invalid)
	}
	if chainDigest(artifact) != pin {
		return nil, al.Reject(al.Conflict)
	}
	var wire experimentArtifact
	if e := experimentDecode(artifact, &wire); e != nil {
		return nil, e
	}
	selection := wire.Selection
	if wire.Schema != 1 || wire.Type != "formula_experiment" ||
		!validExperimentSpec(wire.Spec) || selection.Status != "selected" ||
		selection.Cases < 2 || selection.Cases < wire.Spec.MinCorrect || selection.Cases > MaxDraftCases ||
		len(selection.Scores) < 2 || len(selection.Scores) > MaxExperimentCandidates ||
		len(wire.Excluded) != selection.Cases {
		return nil, al.Reject(al.Conflict)
	}
	ids, inputs, groups := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, fp := range wire.Excluded {
		if !validDigest(fp.ID) || !validDigest(fp.Input) || !validDigest(fp.Family) || ids[fp.ID] || inputs[fp.Input] {
			return nil, al.Reject(al.Conflict)
		}
		ids[fp.ID], inputs[fp.Input], groups[fp.Family] = true, true, true
	}
	if len(groups) < 2 {
		return nil, al.Reject(al.Conflict)
	}
	expectedPlan := ""
	for i, score := range selection.Scores {
		if !experimentLabel(score.ID) || !validDigest(score.SHA256) || !validDigest(score.PlanSHA256) ||
			(i > 0 && selection.Scores[i-1].ID >= score.ID) ||
			score.Correct < 0 || score.Correct > selection.Cases || score.Wrong < 0 || score.Wrong > selection.Cases ||
			score.Failed < 0 || score.Failed > selection.Cases || score.Correct+score.Wrong+score.Failed != selection.Cases {
			return nil, al.Reject(al.Conflict)
		}
		if score.ID == selection.Winner {
			expectedPlan = score.PlanSHA256
		}
	}
	winner, status := experimentWinner(selection.Scores, wire.Spec.MinCorrect)
	if winner != selection.Winner || status != selection.Status || expectedPlan == "" {
		return nil, al.Reject(al.Conflict)
	}
	reencoded, e := json.Marshal(wire)
	if e != nil || !bytes.Equal(artifact, reencoded) {
		return nil, al.Reject(al.Conflict)
	}
	ctx, cancel := context.WithTimeout(context.Background(), draftTime)
	defer cancel()
	g, e := newDraftContractGate(ctx, s, wire.Spec.Contract)
	if e != nil {
		return nil, e
	}
	p, e := g.compile(ctx, s, wire.Document)
	if e != nil {
		return nil, e
	}
	if p.Hash() != expectedPlan || !bytes.Equal(p.Canonical(), wire.Document) {
		return nil, al.Reject(al.Conflict)
	}
	return &FrozenExperiment{wire.Spec, winner, p, g, wire.Excluded, pin}, nil
}

// Verify checks the committed holdout bytes and split disjointness before any
// execution. It scores only the frozen winner, and never promotes a plan.
func (f *FrozenExperiment) Verify(ctx context.Context, holdout []byte) (ExperimentEvaluation, error) {
	if f == nil || f.plan == nil {
		return ExperimentEvaluation{}, al.Reject(al.Invalid)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if ctx.Err() != nil {
		return ExperimentEvaluation{}, al.Reject(al.Canceled)
	}
	cases, _, e := experimentCases(ctx, f.spec, holdout, "holdout", f.spec.HoldoutSHA256, f.gate, f.excluded)
	if e != nil {
		return ExperimentEvaluation{}, e
	}
	score, e := experimentScore(ctx, f.plan, cases, ExperimentScore{})
	if e != nil {
		return ExperimentEvaluation{}, e
	}
	status := "not_passed"
	if score.Correct == len(cases) {
		status = "passed"
	}
	return ExperimentEvaluation{
		Status: status, Winner: f.winner, PlanSHA256: f.plan.Hash(), ArtifactSHA: f.pin,
		HoldoutSHA: f.spec.HoldoutSHA256, Cases: len(cases),
		Correct: score.Correct, Wrong: score.Wrong, Failed: score.Failed,
	}, nil
}

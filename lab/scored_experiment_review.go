package lab

import (
	"bytes"
	"context"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

type ScoredExperimentEvaluation struct {
	Status           string `json:"status"`
	Winner           string `json:"winner"`
	PlanSHA256       string `json:"plan_sha256"`
	ScorerPlanSHA256 string `json:"scorer_plan_sha256"`
	ArtifactSHA256   string `json:"artifact_sha256"`
	HoldoutSHA256    string `json:"holdout_sha256"`
	Cases            int    `json:"cases"`
	TotalScore       int64  `json:"total_score"`
	Scored           int    `json:"scored"`
	Failed           int    `json:"failed"`
}

// FrozenScoredExperiment contains only the winner and original scorer.
type FrozenScoredExperiment struct {
	spec         ScoredExperimentSpec
	winner       string
	plan, scorer *al.Plan
	gate         draftGate
	excluded     []splitIdentity
	pin          string
}

// OpenScoredExperiment revalidates both compiled definitions before holdout.
func OpenScoredExperiment(s al.Snapshot, artifact []byte, pin string) (*FrozenScoredExperiment, error) {
	if len(artifact) > MaxScoredExperimentArtifactBytes {
		return nil, al.Reject(al.Limit)
	}
	if !validDigest(pin) {
		return nil, al.Reject(al.Invalid)
	}
	if chainDigest(artifact) != pin {
		return nil, al.Reject(al.Conflict)
	}
	var wire scoredExperimentArtifact
	if e := experimentDecode(artifact, &wire); e != nil {
		return nil, e
	}
	r := wire.Selection
	if wire.Schema != 1 || wire.Type != "scored_experiment" || !validScoredExperimentSpec(wire.Spec) ||
		r.Status != "selected" || r.Cases < 2 || r.Cases > MaxDraftCases || len(r.Scores) < 2 ||
		len(r.Scores) > MaxExperimentCandidates || len(wire.Excluded) != r.Cases {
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
	for i, score := range r.Scores {
		if !experimentLabel(score.ID) || !validDigest(score.SHA256) || !validDigest(score.PlanSHA256) ||
			(i > 0 && r.Scores[i-1].ID >= score.ID) ||
			score.Scored < 0 || score.Scored > r.Cases || score.Failed < 0 || score.Failed > r.Cases ||
			score.Scored+score.Failed != r.Cases || score.TotalScore < 0 ||
			score.TotalScore > int64(score.Scored)*MaxExperimentCaseScore {
			return nil, al.Reject(al.Conflict)
		}
		if score.ID == r.Winner {
			expectedPlan = score.PlanSHA256
		}
	}
	winner, status := scoredExperimentWinner(r.Scores, r.Cases, wire.Spec.ValidationMinMean)
	if winner != r.Winner || status != r.Status || expectedPlan == "" {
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
	p, e := g.compile(ctx, s, wire.Winner)
	if e != nil {
		return nil, e
	}
	scorer, e := compileExperimentScorer(ctx, s, wire.Spec.Scorer, wire.Scorer)
	if e != nil {
		return nil, e
	}
	if p.Hash() != expectedPlan || !bytes.Equal(p.Canonical(), wire.Winner) || !bytes.Equal(scorer.Canonical(), wire.Scorer) {
		return nil, al.Reject(al.Conflict)
	}
	return &FrozenScoredExperiment{wire.Spec, winner, p, scorer, g, wire.Excluded, pin}, nil
}

// Verify scores the already frozen winner only and never promotes it.
func (f *FrozenScoredExperiment) Verify(ctx context.Context, holdout []byte) (ScoredExperimentEvaluation, error) {
	if f == nil || f.plan == nil || f.scorer == nil {
		return ScoredExperimentEvaluation{}, al.Reject(al.Invalid)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if ctx.Err() != nil {
		return ScoredExperimentEvaluation{}, al.Reject(al.Canceled)
	}
	cases, _, e := experimentCases(ctx, f.spec.splitSpec(), holdout, "holdout", f.spec.HoldoutSHA256, f.gate, f.excluded)
	if e != nil {
		return ScoredExperimentEvaluation{}, e
	}
	score, e := scoreExperimentCases(ctx, f.plan, f.scorer, cases, ScoredExperimentScore{})
	if e != nil {
		return ScoredExperimentEvaluation{}, e
	}
	if ctx.Err() != nil {
		return ScoredExperimentEvaluation{}, al.Reject(al.Canceled)
	}
	status := "not_passed"
	if score.Scored == len(cases) && score.Failed == 0 && score.TotalScore >= int64(len(cases))*f.spec.HoldoutMinMean {
		status = "passed"
	}
	return ScoredExperimentEvaluation{Status: status, Winner: f.winner, PlanSHA256: f.plan.Hash(),
		ScorerPlanSHA256: f.scorer.Hash(), ArtifactSHA256: f.pin, HoldoutSHA256: f.spec.HoldoutSHA256,
		Cases: len(cases), TotalScore: score.TotalScore, Scored: score.Scored, Failed: score.Failed}, nil
}

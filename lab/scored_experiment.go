package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const MaxExperimentCaseScore int64 = 1_000_000
const MaxScoredExperimentArtifactBytes = 640 << 10

type ExperimentScorer struct {
	SHA256     string   `json:"sha256"`
	PlanSHA256 string   `json:"plan_sha256"`
	Allow      []string `json:"allow"`
}

type ScoredExperimentSpec struct {
	Schema            int              `json:"schema"`
	Dataset           string           `json:"dataset"`
	Revision          string           `json:"revision"`
	ValidationSHA256  string           `json:"validation_sha256"`
	HoldoutSHA256     string           `json:"holdout_sha256"`
	CutoffUnix        int64            `json:"cutoff_unix"`
	ValidationMinMean int64            `json:"validation_min_mean"`
	HoldoutMinMean    int64            `json:"holdout_min_mean"`
	Contract          DraftContract    `json:"contract"`
	Scorer            ExperimentScorer `json:"scorer"`
}

type ScoredExperimentScore struct {
	ID         string `json:"id"`
	SHA256     string `json:"sha256"`
	PlanSHA256 string `json:"plan_sha256"`
	TotalScore int64  `json:"total_score"`
	Scored     int    `json:"scored"`
	Failed     int    `json:"failed"`
}

type ScoredExperimentSelection struct {
	Status string                  `json:"status"`
	Cases  int                     `json:"cases"`
	Winner string                  `json:"winner,omitempty"`
	Scores []ScoredExperimentScore `json:"scores"`
}

type scoredExperimentArtifact struct {
	Schema    int                       `json:"schema"`
	Type      string                    `json:"type"`
	Spec      ScoredExperimentSpec      `json:"spec"`
	Selection ScoredExperimentSelection `json:"selection"`
	Winner    json.RawMessage           `json:"winner_document"`
	Scorer    json.RawMessage           `json:"scorer_document"`
	Excluded  []splitIdentity           `json:"excluded"`
}

func (s ScoredExperimentSpec) splitSpec() ExperimentSpec {
	return ExperimentSpec{Schema: s.Schema, Dataset: s.Dataset, Revision: s.Revision,
		ValidationSHA256: s.ValidationSHA256, HoldoutSHA256: s.HoldoutSHA256,
		CutoffUnix: s.CutoffUnix, MinCorrect: 1, Contract: s.Contract}
}

func validScoredExperimentSpec(s ScoredExperimentSpec) bool {
	return validExperimentSpec(s.splitSpec()) &&
		s.ValidationMinMean >= 0 && s.ValidationMinMean <= MaxExperimentCaseScore &&
		s.HoldoutMinMean >= 0 && s.HoldoutMinMean <= MaxExperimentCaseScore &&
		validDigest(s.Scorer.SHA256) && validDigest(s.Scorer.PlanSHA256)
}

// ParseScoredExperimentSpec handles a separate pure scored profile.
func ParseScoredExperimentSpec(raw []byte) (ScoredExperimentSpec, error) {
	if len(raw) > 32<<10 {
		return ScoredExperimentSpec{}, al.Reject(al.Limit)
	}
	v, e := al.Decode(raw)
	if e != nil {
		return ScoredExperimentSpec{}, al.Reject(al.CodeOf(e))
	}
	if !experimentKeys(v, "schema", "dataset", "revision", "validation_sha256", "holdout_sha256",
		"cutoff_unix", "validation_min_mean", "holdout_min_mean", "contract", "scorer") {
		return ScoredExperimentSpec{}, al.Reject(al.Invalid)
	}
	m := v.(al.Inputs)
	_, vFloorOK := m["validation_min_mean"].(int64)
	_, hFloorOK := m["holdout_min_mean"].(int64)
	if !vFloorOK || !hFloorOK || !experimentKeys(m["contract"], "description", "inputs", "outputs", "allow") ||
		!experimentKeys(m["scorer"], "sha256", "plan_sha256", "allow") {
		return ScoredExperimentSpec{}, al.Reject(al.Invalid)
	}
	var spec ScoredExperimentSpec
	if json.Unmarshal(raw, &spec) != nil || !validScoredExperimentSpec(spec) {
		return ScoredExperimentSpec{}, al.Reject(al.Invalid)
	}
	return spec, nil
}

func compileExperimentScorer(ctx context.Context, s al.Snapshot, spec ExperimentScorer, raw []byte) (*al.Plan, error) {
	g, e := newDraftContractGate(ctx, s, DraftContract{
		Description: "Exact integer scoring of actual and expected outputs",
		Inputs:      al.Ports{"actual": al.Object, "expected": al.Object},
		Outputs:     al.Ports{"score": al.Int}, Allow: spec.Allow,
	})
	if e != nil {
		return nil, e
	}
	p, e := g.compile(ctx, s, raw)
	if e != nil {
		return nil, e
	}
	if p.Hash() != spec.PlanSHA256 {
		return nil, al.Reject(al.Conflict)
	}
	return p, nil
}

// scoreExperimentCase preserves the legacy distinction between a failed
// candidate (counted by the legacy profile) and a scorer or policy failure.
func scoreExperimentCase(ctx context.Context, p, scorer *al.Plan, row Scenario) (int64, al.Code, error) {
	if ctx.Err() != nil {
		return 0, "", al.Reject(al.Canceled)
	}
	actual, code := evaluateComparedDraft(ctx, p, row)
	if ctx.Err() != nil || code == al.Canceled || code == al.Denied {
		return 0, "", al.Reject(experimentCodeOrCancel(ctx, code))
	}
	if code != "" {
		return 0, code, nil
	}
	score, code := evaluateComparedDraft(ctx, scorer, Scenario{
		Input: al.Inputs{"actual": actual, "expected": row.Expected},
	})
	if ctx.Err() != nil || code != "" {
		return 0, "", al.Reject(experimentCodeOrCancel(ctx, code))
	}
	value, ok := score["score"].(int64)
	if !ok {
		return 0, "", al.Reject(al.Invalid)
	}
	if value < 0 || value > MaxExperimentCaseScore {
		return 0, "", al.Reject(al.Limit)
	}
	return value, "", nil
}

func scoreExperimentCases(ctx context.Context, p, scorer *al.Plan, cases []Scenario, stat ScoredExperimentScore) (ScoredExperimentScore, error) {
	for _, row := range cases {
		value, candidateFailure, err := scoreExperimentCase(ctx, p, scorer, row)
		if err != nil {
			return ScoredExperimentScore{}, err
		}
		if candidateFailure != "" {
			stat.Failed++
			continue
		}
		stat.TotalScore += value
		stat.Scored++
	}
	return stat, nil
}

func scoredExperimentWinner(scores []ScoredExperimentScore, cases int, floor int64) (string, string) {
	winner, best, ties := "", floor*int64(cases)-1, 0
	for _, score := range scores {
		if score.Scored != cases || score.Failed != 0 || score.TotalScore < floor*int64(cases) || score.TotalScore < best {
			continue
		}
		if score.TotalScore > best {
			winner, best, ties = score.ID, score.TotalScore, 1
		} else {
			ties++
		}
	}
	switch ties {
	case 0:
		return "", "no_selection"
	case 1:
		return winner, "selected"
	default:
		return "", "ambiguous"
	}
}

// SelectScoredExperiment uses validation data only. A candidate runtime
// failure counts separately; any scoring failure aborts without an artifact.
func SelectScoredExperiment(ctx context.Context, s al.Snapshot, spec ScoredExperimentSpec, candidates []ExperimentCandidate, scorerRaw, validation []byte) (ScoredExperimentSelection, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	fail := func(e error) (ScoredExperimentSelection, []byte, error) { return ScoredExperimentSelection{}, nil, e }
	if !validScoredExperimentSpec(spec) || len(candidates) < 2 {
		return fail(al.Reject(al.Invalid))
	}
	if len(candidates) > MaxExperimentCandidates || len(scorerRaw) > MaxDraftBytes {
		return fail(al.Reject(al.Limit))
	}
	scorerRaw = bytes.Clone(scorerRaw)
	if chainDigest(scorerRaw) != spec.Scorer.SHA256 {
		return fail(al.Reject(al.Conflict))
	}
	scorer, e := compileExperimentScorer(ctx, s, spec.Scorer, scorerRaw)
	if e != nil {
		return fail(e)
	}
	g, e := newDraftContractGate(ctx, s, spec.Contract)
	if e != nil {
		return fail(e)
	}
	cases, excluded, e := experimentCases(ctx, spec.splitSpec(), validation, "validation", spec.ValidationSHA256, g, nil)
	if e != nil {
		return fail(e)
	}
	candidates = slices.Clone(candidates)
	slices.SortFunc(candidates, func(a, b ExperimentCandidate) int { return strings.Compare(a.ID, b.ID) })
	plans := make([]*al.Plan, len(candidates))
	report := ScoredExperimentSelection{Cases: len(cases), Scores: make([]ScoredExperimentScore, len(candidates))}
	total := len(scorerRaw)
	for i, c := range candidates {
		if !experimentLabel(c.ID) || !validDigest(c.SHA256) || (i > 0 && candidates[i-1].ID == c.ID) {
			return fail(al.Reject(al.Invalid))
		}
		if len(c.Formula) > MaxDraftBytes || total+len(c.Formula) > 1<<20 {
			return fail(al.Reject(al.Limit))
		}
		total += len(c.Formula)
		raw := bytes.Clone(c.Formula)
		if chainDigest(raw) != c.SHA256 {
			return fail(al.Reject(al.Conflict))
		}
		p, e := g.compile(ctx, s, raw)
		if e != nil {
			return fail(e)
		}
		plans[i] = p
		report.Scores[i] = ScoredExperimentScore{ID: c.ID, SHA256: c.SHA256, PlanSHA256: p.Hash()}
	}
	for i, p := range plans {
		report.Scores[i], e = scoreExperimentCases(ctx, p, scorer, cases, report.Scores[i])
		if e != nil {
			return fail(e)
		}
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	report.Winner, report.Status = scoredExperimentWinner(report.Scores, len(cases), spec.ValidationMinMean)
	if report.Winner == "" {
		return report, nil, nil
	}
	i := slices.IndexFunc(report.Scores, func(x ScoredExperimentScore) bool { return x.ID == report.Winner })
	spec.Contract.Allow = slices.Clone(spec.Contract.Allow)
	spec.Scorer.Allow = slices.Clone(spec.Scorer.Allow)
	slices.Sort(spec.Contract.Allow)
	slices.Sort(spec.Scorer.Allow)
	raw, e := json.Marshal(scoredExperimentArtifact{1, "scored_experiment", spec, report,
		plans[i].Canonical(), scorer.Canonical(), excluded})
	if e != nil {
		return fail(al.Reject(al.Invalid))
	}
	if len(raw) > MaxScoredExperimentArtifactBytes {
		return fail(al.Reject(al.Limit))
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	return report, raw, nil
}

package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

// BudgetedScoredExperiment is a separate, deterministic Lab profile. Counters
// measure charged candidate execution only, not CPU, memory, money or latency.
// These ceilings are tested after complete successful workload execution;
// they are not protective runtime quotas or a cap on total Lab expense.
const MaxBudgetedExperimentCounter int64 = 1 << 40

// ExperimentResourceBudget contains inclusive post-execution ceilings per
// candidate and per split, summed over its cases. Actual execution uses the
// existing draft runtime bounds. Scorer work, other candidates and incomplete
// workloads are not included in a comparable counter total.
type ExperimentResourceBudget struct {
	NativeCalls          int64 `json:"native_calls"`
	StepBudgetUsed       int64 `json:"step_budget_used"`
	OutputByteBudgetUsed int64 `json:"output_byte_budget_used"`
}

type BudgetedScoredExperimentSpec struct {
	Experiment       ScoredExperimentSpec     `json:"experiment"`
	ValidationBudget ExperimentResourceBudget `json:"validation_budget"`
	HoldoutBudget    ExperimentResourceBudget `json:"holdout_budget"`
}

type BudgetedExperimentScore struct {
	ScoredExperimentScore
	// Absent when any candidate case failed; partial counters are not comparable.
	Counters *ExperimentResourceBudget `json:"counters,omitempty"`
}

type BudgetedExperimentSelection struct {
	Status   string                    `json:"status"`
	Cases    int                       `json:"cases"`
	Winner   string                    `json:"winner,omitempty"`
	Frontier []string                  `json:"frontier"`
	Scores   []BudgetedExperimentScore `json:"scores"`
}

type budgetedExperimentArtifact struct {
	Schema    int                          `json:"schema"`
	Type      string                       `json:"type"`
	Spec      BudgetedScoredExperimentSpec `json:"spec"`
	Selection BudgetedExperimentSelection  `json:"selection"`
	Winner    json.RawMessage              `json:"winner_document"`
	Scorer    json.RawMessage              `json:"scorer_document"`
	Excluded  []splitIdentity              `json:"excluded"`
}

func validExperimentBudget(b ExperimentResourceBudget) bool {
	return b.NativeCalls >= 0 && b.NativeCalls <= MaxBudgetedExperimentCounter &&
		b.StepBudgetUsed >= 0 && b.StepBudgetUsed <= MaxBudgetedExperimentCounter &&
		b.OutputByteBudgetUsed >= 0 && b.OutputByteBudgetUsed <= MaxBudgetedExperimentCounter
}

func validBudgetedExperiment(s BudgetedScoredExperimentSpec) bool {
	return validScoredExperimentSpec(s.Experiment) &&
		validExperimentBudget(s.ValidationBudget) && validExperimentBudget(s.HoldoutBudget)
}

func ParseBudgetedScoredExperimentSpec(raw []byte) (BudgetedScoredExperimentSpec, error) {
	fail := func(code al.Code) (BudgetedScoredExperimentSpec, error) {
		return BudgetedScoredExperimentSpec{}, al.Reject(code)
	}
	if len(raw) > 32<<10 {
		return fail(al.Limit)
	}
	v, e := al.Decode(raw)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	if !experimentKeys(v, "experiment", "validation_budget", "holdout_budget") {
		return fail(al.Invalid)
	}
	m := v.(al.Inputs)
	for _, name := range []string{"validation_budget", "holdout_budget"} {
		if !experimentKeys(m[name], "native_calls", "step_budget_used", "output_byte_budget_used") {
			return fail(al.Invalid)
		}
		for _, x := range m[name].(al.Inputs) {
			if _, ok := x.(int64); !ok {
				return fail(al.Invalid)
			}
		}
	}
	var wire struct {
		Experiment       json.RawMessage          `json:"experiment"`
		ValidationBudget ExperimentResourceBudget `json:"validation_budget"`
		HoldoutBudget    ExperimentResourceBudget `json:"holdout_budget"`
	}
	if json.Unmarshal(raw, &wire) != nil {
		return fail(al.Invalid)
	}
	spec, e := ParseScoredExperimentSpec(wire.Experiment)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	result := BudgetedScoredExperimentSpec{spec, wire.ValidationBudget, wire.HoldoutBudget}
	if !validBudgetedExperiment(result) {
		return fail(al.Invalid)
	}
	return result, nil
}

func withinExperimentBudget(a, b ExperimentResourceBudget) bool {
	return a.NativeCalls <= b.NativeCalls && a.StepBudgetUsed <= b.StepBudgetUsed && a.OutputByteBudgetUsed <= b.OutputByteBudgetUsed
}

func budgetedEligible(s BudgetedExperimentScore, cases int, floor int64, b ExperimentResourceBudget) bool {
	return s.Scored == cases && s.Failed == 0 && s.TotalScore >= floor*int64(cases) && s.Counters != nil && withinExperimentBudget(*s.Counters, b)
}

func budgetedDominates(a, b BudgetedExperimentScore) bool {
	return a.TotalScore >= b.TotalScore && withinExperimentBudget(*a.Counters, *b.Counters) &&
		(a.TotalScore > b.TotalScore || *a.Counters != *b.Counters)
}

// A tie or genuine tradeoff never selects a winner. The frontier is sorted
// by ID, independent of candidate order; all four objectives are explicit.
func budgetedFrontier(scores []BudgetedExperimentScore, cases int, floor int64, b ExperimentResourceBudget) ([]string, string, string) {
	front := []string{}
	for i, x := range scores {
		if !budgetedEligible(x, cases, floor, b) {
			continue
		}
		dominated := false
		for j, y := range scores {
			if i != j && budgetedEligible(y, cases, floor, b) && budgetedDominates(y, x) {
				dominated = true
				break
			}
		}
		if !dominated {
			front = append(front, x.ID)
		}
	}
	slices.Sort(front)
	if len(front) == 1 {
		return front, front[0], "selected"
	}
	if len(front) == 0 {
		return front, "", "no_selection"
	}
	return front, "", "ambiguous"
}

func scoreBudgetedExperiment(ctx context.Context, p, scorer *al.Plan, cases []Scenario, score BudgetedExperimentScore) (BudgetedExperimentScore, error) {
	fail := func(e error) (BudgetedExperimentScore, error) { return BudgetedExperimentScore{}, e }
	var total ExperimentResourceBudget
	for _, row := range cases {
		if ctx.Err() != nil {
			return fail(al.Reject(al.Canceled))
		}
		actual, stats, code := evaluateDraftWithCounters(ctx, p, row, true)
		if ctx.Err() != nil || code == al.Canceled || code == al.Denied {
			return fail(al.Reject(experimentCodeOrCancel(ctx, code)))
		}
		if code != "" {
			score.Failed++
			continue
		}
		n := ExperimentResourceBudget{stats.NativeCalls, stats.StepBudgetUsed, stats.OutputByteBudgetUsed}
		if !validExperimentBudget(n) || n.NativeCalls > MaxBudgetedExperimentCounter-total.NativeCalls ||
			n.StepBudgetUsed > MaxBudgetedExperimentCounter-total.StepBudgetUsed ||
			n.OutputByteBudgetUsed > MaxBudgetedExperimentCounter-total.OutputByteBudgetUsed {
			return fail(al.Reject(al.Limit))
		}
		total.NativeCalls += n.NativeCalls
		total.StepBudgetUsed += n.StepBudgetUsed
		total.OutputByteBudgetUsed += n.OutputByteBudgetUsed
		result, code := evaluateComparedDraft(ctx, scorer, Scenario{Input: al.Inputs{"actual": actual, "expected": row.Expected}})
		if ctx.Err() != nil || code != "" {
			return fail(al.Reject(experimentCodeOrCancel(ctx, code)))
		}
		value, ok := result["score"].(int64)
		if !ok {
			return fail(al.Reject(al.Invalid))
		}
		if value < 0 || value > MaxExperimentCaseScore {
			return fail(al.Reject(al.Limit))
		}
		score.TotalScore += value
		score.Scored++
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	if score.Failed == 0 {
		score.Counters = &total
	}
	return score, nil
}

// SelectBudgetedScoredExperiment never consumes holdout bytes. Each candidate
// executes once per validation case, regardless of the number of objectives.
// Over-budget candidates still execute under the ordinary draft runtime bounds;
// only the completed report is filtered. Equal canonical plan identities
// conflict; behavioral equivalence is neither tested nor required.
func SelectBudgetedScoredExperiment(ctx context.Context, s al.Snapshot, spec BudgetedScoredExperimentSpec, candidates []ExperimentCandidate, scorerRaw, validation []byte) (BudgetedExperimentSelection, []byte, error) {
	fail := func(e error) (BudgetedExperimentSelection, []byte, error) {
		return BudgetedExperimentSelection{}, nil, e
	}
	if ctx == nil || !validBudgetedExperiment(spec) || len(candidates) < 2 {
		return fail(al.Reject(al.Invalid))
	}
	if len(candidates) > MaxExperimentCandidates || len(scorerRaw) > MaxDraftBytes {
		return fail(al.Reject(al.Limit))
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	base := spec.Experiment
	scorerRaw = bytes.Clone(scorerRaw)
	if chainDigest(scorerRaw) != base.Scorer.SHA256 {
		return fail(al.Reject(al.Conflict))
	}
	scorer, e := CompileBudgetedExperimentScorer(ctx, s, base.Scorer, scorerRaw)
	if e != nil {
		return fail(e)
	}
	g, e := newDraftContractGate(ctx, s, base.Contract)
	if e != nil {
		return fail(e)
	}
	cases, excluded, e := experimentCases(ctx, base.splitSpec(), validation, "validation", base.ValidationSHA256, g, nil)
	if e != nil {
		return fail(e)
	}
	candidates = slices.Clone(candidates)
	slices.SortFunc(candidates, func(a, b ExperimentCandidate) int { return strings.Compare(a.ID, b.ID) })
	plans := make([]*al.Plan, len(candidates))
	report := BudgetedExperimentSelection{Cases: len(cases), Scores: make([]BudgetedExperimentScore, len(candidates))}
	total := len(scorerRaw)
	seen := map[string]bool{}
	for i, c := range candidates {
		if !experimentLabel(c.ID) || !validDigest(c.SHA256) || (i > 0 && candidates[i-1].ID == c.ID) {
			return fail(al.Reject(al.Invalid))
		}
		if len(c.Formula) > MaxDraftBytes || len(c.Formula) > 1<<20-total {
			return fail(al.Reject(al.Limit))
		}
		total += len(c.Formula)
		raw := bytes.Clone(c.Formula)
		if chainDigest(raw) != c.SHA256 {
			return fail(al.Reject(al.Conflict))
		}
		p, e := g.compileBudgetedDocument(ctx, s, raw)
		if e != nil {
			return fail(e)
		}
		if seen[p.Hash()] {
			return fail(al.Reject(al.Conflict))
		}
		seen[p.Hash()] = true
		plans[i] = p
		report.Scores[i].ScoredExperimentScore = ScoredExperimentScore{ID: c.ID, SHA256: c.SHA256, PlanSHA256: p.Hash()}
	}
	for i, p := range plans {
		report.Scores[i], e = scoreBudgetedExperiment(ctx, p, scorer, cases, report.Scores[i])
		if e != nil {
			return fail(e)
		}
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	report.Frontier, report.Winner, report.Status = budgetedFrontier(report.Scores, len(cases), base.ValidationMinMean, spec.ValidationBudget)
	if report.Winner == "" {
		return report, nil, nil
	}
	i := slices.IndexFunc(report.Scores, func(x BudgetedExperimentScore) bool { return x.ID == report.Winner })
	spec.Experiment.Contract.Allow = slices.Clone(base.Contract.Allow)
	spec.Experiment.Scorer.Allow = slices.Clone(base.Scorer.Allow)
	slices.Sort(spec.Experiment.Contract.Allow)
	slices.Sort(spec.Experiment.Scorer.Allow)
	winnerDoc, e := budgetedPortable(plans[i])
	if e != nil {
		return fail(e)
	}
	scorerDoc, e := budgetedPortable(scorer)
	if e != nil {
		return fail(e)
	}
	raw, e := json.Marshal(budgetedExperimentArtifact{1, "budgeted_scored_experiment", spec, report, winnerDoc, scorerDoc, excluded})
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

type FrozenBudgetedExperiment struct {
	spec         BudgetedScoredExperimentSpec
	winner       string
	plan, scorer *al.Plan
	gate         draftGate
	excluded     []splitIdentity
	pin          string
}

// Open validates the supplied artifact's exact bytes, structural score bounds,
// frontier and compiled winner/scorer. The caller must trust and independently
// record the artifact digest before accessing holdout data. A newly computed
// digest of internally consistent altered bytes may open; pin matching is not
// proof of origin, independence, non-peeking or historical execution.
func OpenBudgetedScoredExperiment(s al.Snapshot, artifact []byte, pin string) (*FrozenBudgetedExperiment, error) {
	if len(artifact) > MaxScoredExperimentArtifactBytes {
		return nil, al.Reject(al.Limit)
	}
	if !validDigest(pin) {
		return nil, al.Reject(al.Invalid)
	}
	if chainDigest(artifact) != pin {
		return nil, al.Reject(al.Conflict)
	}
	var wire budgetedExperimentArtifact
	if e := experimentDecode(artifact, &wire); e != nil {
		return nil, e
	}
	r := wire.Selection
	if wire.Schema != 1 || wire.Type != "budgeted_scored_experiment" || !validBudgetedExperiment(wire.Spec) ||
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
	seen := map[string]bool{}
	expectedPlan := ""
	for i, score := range r.Scores {
		if !experimentLabel(score.ID) || !validDigest(score.SHA256) || !validDigest(score.PlanSHA256) || seen[score.PlanSHA256] ||
			(i > 0 && r.Scores[i-1].ID >= score.ID) || score.Scored < 0 || score.Scored > r.Cases || score.Failed < 0 || score.Failed > r.Cases ||
			score.Scored+score.Failed != r.Cases || score.TotalScore < 0 || score.TotalScore > int64(score.Scored)*MaxExperimentCaseScore ||
			(score.Failed == 0) != (score.Counters != nil) || (score.Counters != nil && !validExperimentBudget(*score.Counters)) {
			return nil, al.Reject(al.Conflict)
		}
		seen[score.PlanSHA256] = true
		if score.ID == r.Winner {
			expectedPlan = score.PlanSHA256
		}
	}
	front, winner, status := budgetedFrontier(r.Scores, r.Cases, wire.Spec.Experiment.ValidationMinMean, wire.Spec.ValidationBudget)
	if !slices.Equal(front, r.Frontier) || winner != r.Winner || status != r.Status || expectedPlan == "" {
		return nil, al.Reject(al.Conflict)
	}
	encoded, e := json.Marshal(wire)
	if e != nil || !bytes.Equal(encoded, artifact) {
		return nil, al.Reject(al.Conflict)
	}
	ctx, cancel := context.WithTimeout(context.Background(), draftTime)
	defer cancel()
	g, e := newDraftContractGate(ctx, s, wire.Spec.Experiment.Contract)
	if e != nil {
		return nil, e
	}
	p, e := g.compileBudgetedDocument(ctx, s, wire.Winner)
	if e != nil {
		return nil, e
	}
	scorer, e := CompileBudgetedExperimentScorer(ctx, s, wire.Spec.Experiment.Scorer, wire.Scorer)
	if e != nil {
		return nil, e
	}
	winnerDoc, e := budgetedPortable(p)
	if e != nil {
		return nil, e
	}
	scorerDoc, e := budgetedPortable(scorer)
	if e != nil {
		return nil, e
	}
	if p.Hash() != expectedPlan || !bytes.Equal(winnerDoc, wire.Winner) || !bytes.Equal(scorerDoc, wire.Scorer) {
		return nil, al.Reject(al.Conflict)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return &FrozenBudgetedExperiment{wire.Spec, winner, p, scorer, g, wire.Excluded, pin}, nil
}

type BudgetedExperimentEvaluation struct {
	Status           string                    `json:"status"`
	Winner           string                    `json:"winner"`
	PlanSHA256       string                    `json:"plan_sha256"`
	ScorerPlanSHA256 string                    `json:"scorer_plan_sha256"`
	ArtifactSHA256   string                    `json:"artifact_sha256"`
	HoldoutSHA256    string                    `json:"holdout_sha256"`
	Cases            int                       `json:"cases"`
	TotalScore       int64                     `json:"total_score"`
	Scored           int                       `json:"scored"`
	Failed           int                       `json:"failed"`
	Counters         *ExperimentResourceBudget `json:"counters,omitempty"`
}

// Verify never reranks or promotes. Holdout execution is confined to the
// already selected candidate and scorer on the pinned disjoint split. The
// resource ceilings determine the reported outcome only after execution.
func (f *FrozenBudgetedExperiment) Verify(ctx context.Context, holdout []byte) (BudgetedExperimentEvaluation, error) {
	fail := func(e error) (BudgetedExperimentEvaluation, error) { return BudgetedExperimentEvaluation{}, e }
	if ctx == nil || f == nil || f.plan == nil || f.scorer == nil {
		return fail(al.Reject(al.Invalid))
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	base := f.spec.Experiment
	cases, _, e := experimentCases(ctx, base.splitSpec(), holdout, "holdout", base.HoldoutSHA256, f.gate, f.excluded)
	if e != nil {
		return fail(e)
	}
	score, e := scoreBudgetedExperiment(ctx, f.plan, f.scorer, cases, BudgetedExperimentScore{})
	if e != nil {
		return fail(e)
	}
	status := "not_passed"
	if budgetedEligible(score, len(cases), base.HoldoutMinMean, f.spec.HoldoutBudget) {
		status = "passed"
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	return BudgetedExperimentEvaluation{status, f.winner, f.plan.Hash(), f.scorer.Hash(), f.pin, base.HoldoutSHA256, len(cases), score.TotalScore, score.Scored, score.Failed, score.Counters}, nil
}

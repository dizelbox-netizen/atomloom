package lab

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
)

// ScoredHoldoutGroupsReport records only the exact input bindings and aggregate
// outcome. Its labels certify neither dataset independence nor an approval.
type ScoredHoldoutGroupsReport struct {
	Schema           int    `json:"schema"`
	Status           string `json:"status"`
	PlanSHA256       string `json:"plan_sha256"`
	ScorerPlanSHA256 string `json:"scorer_plan_sha256"`
	ArtifactSHA256   string `json:"artifact_sha256"`
	HoldoutSHA256    string `json:"holdout_sha256"`
	Cases            int    `json:"cases"`
	Groups           int    `json:"groups"`
	FailingGroups    int    `json:"failing_groups"`
	PooledPassed     bool   `json:"pooled_passed"`
}

// VerifyGroups evaluates only the frozen winner on its committed holdout. The
// same exact integer mean floor applies to each declared group and the pool.
// Each group needs at least two cases. A failed execution yields no report.
func (f *FrozenScoredExperiment) VerifyGroups(ctx context.Context, holdout []byte) (ScoredHoldoutGroupsReport, error) {
	fail := func(code al.Code) (ScoredHoldoutGroupsReport, error) {
		return ScoredHoldoutGroupsReport{}, al.Reject(code)
	}
	if ctx == nil || f == nil || f.plan == nil || f.scorer == nil {
		return fail(al.Invalid)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	for _, plan := range []*al.Plan{f.plan, f.scorer} {
		if e := plan.RequirePure(); e != nil {
			return fail(al.CodeOf(e))
		}
		if len(plan.Capabilities()) != 0 {
			return fail(al.Denied)
		}
	}
	cases, _, err := experimentCases(ctx, f.spec.splitSpec(), holdout, "holdout", f.spec.HoldoutSHA256, f.gate, f.excluded)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	type groupStat struct {
		count int
		score int64
	}
	groups := make(map[string]groupStat)
	for _, row := range cases {
		if ctx.Err() != nil {
			return fail(al.Canceled)
		}
		if err := f.plan.ValidateInputs(row.Input); err != nil {
			return fail(al.CodeOf(err))
		}
		group := groups[row.Family]
		group.count++
		groups[row.Family] = group
	}
	for _, g := range groups {
		if g.count < 2 {
			return fail(al.Invalid)
		}
	}
	var total int64
	for _, row := range cases {
		score, candidateFailure, err := scoreExperimentCase(ctx, f.plan, f.scorer, row)
		if err != nil {
			return fail(al.CodeOf(err))
		}
		if candidateFailure != "" {
			return fail(candidateFailure)
		}
		g := groups[row.Family]
		// experimentCases caps rows at MaxDraftCases and scoreExperimentCase
		// caps every score at MaxExperimentCaseScore; these sums fit int64.
		g.score += score
		total += score
		groups[row.Family] = g
	}
	failing := 0
	floor := f.spec.HoldoutMinMean
	for _, g := range groups {
		if g.score < int64(g.count)*floor {
			failing++
		}
	}
	pooled := total >= int64(len(cases))*floor
	status := "not_passed"
	if pooled && failing == 0 {
		status = "passed"
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return ScoredHoldoutGroupsReport{Schema: 1, Status: status, PlanSHA256: f.plan.Hash(), ScorerPlanSHA256: f.scorer.Hash(),
		ArtifactSHA256: f.pin, HoldoutSHA256: f.spec.HoldoutSHA256, Cases: len(cases), Groups: len(groups),
		FailingGroups: failing, PooledPassed: pooled}, nil
}

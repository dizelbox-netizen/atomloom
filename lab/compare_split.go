package lab

import (
	"context"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

type SplitDraftComparison struct {
	Status     string          `json:"status"`
	Regression DraftComparison `json:"regression"`
	Fresh      DraftComparison `json:"fresh"`
}

// CompareDraftsSplit compares the pinned incumbent and candidate on two
// separate, prevalidated suites under one total draft budget. Exact normalized
// inputs, case IDs, and families may not overlap across suites. This neither
// detects semantic overlap nor attests that a caller's fresh data is unseen.
func CompareDraftsSplit(ctx context.Context, s al.Snapshot, c DraftContract, incumbent, candidate []byte, expectedIncumbentPlan string, regression, fresh []Scenario) (SplitDraftComparison, error) {
	return compareDraftsSplit(ctx, s, c, incumbent, candidate, expectedIncumbentPlan, "", regression, fresh)
}

// CompareDraftsSplitPinned checks both plan identities before either draft runs.
func CompareDraftsSplitPinned(ctx context.Context, s al.Snapshot, c DraftContract, incumbent, candidate []byte, expectedIncumbentPlan, expectedCandidatePlan string, regression, fresh []Scenario) (SplitDraftComparison, error) {
	if !validDigest(expectedIncumbentPlan) || !validDigest(expectedCandidatePlan) {
		return SplitDraftComparison{}, al.Reject(al.Invalid)
	}
	return compareDraftsSplit(ctx, s, c, incumbent, candidate, expectedIncumbentPlan, expectedCandidatePlan, regression, fresh)
}

func compareDraftsSplit(ctx context.Context, s al.Snapshot, c DraftContract, incumbent, candidate []byte, expectedIncumbentPlan, expectedCandidatePlan string, regression, fresh []Scenario) (SplitDraftComparison, error) {
	fail := func(code al.Code) (SplitDraftComparison, error) { return SplitDraftComparison{}, al.Reject(code) }
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if len(regression) == 0 || len(fresh) == 0 {
		return fail(al.Invalid)
	}
	if len(regression) > MaxDraftCases || len(fresh) > MaxDraftCases-len(regression) {
		return fail(al.Limit)
	}
	cases := append(slices.Clone(regression), fresh...)
	g, err := comparisonGate(ctx, s, c, incumbent, candidate, cases)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	ids, families, inputs := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for i, ex := range cases {
		if !motifLabelOK(ex.ID) || !motifLabelOK(ex.Family) {
			return fail(al.Invalid)
		}
		ex.Input = g.cases[i].Input
		normalized := identify(ex).Input
		if !validDigest(normalized) {
			return fail(al.Invalid)
		}
		if i < len(regression) {
			ids[ex.ID], families[ex.Family], inputs[normalized] = true, true, true
		} else if ids[ex.ID] || families[ex.Family] || inputs[normalized] {
			return fail(al.Conflict)
		}
	}
	before, err := g.compileComparedDocument(ctx, s, incumbent)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	if !validDigest(expectedIncumbentPlan) || before.Hash() != expectedIncumbentPlan {
		return fail(al.Conflict)
	}
	after, err := g.compileComparedDocument(ctx, s, candidate)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	if expectedCandidatePlan != "" && after.Hash() != expectedCandidatePlan {
		return fail(al.Conflict)
	}
	n := len(regression)
	known, err := compareDraftCases(ctx, before, after, g.cases[:n], nil, nil)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	held, err := compareDraftCases(ctx, before, after, g.cases[n:], nil, nil)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return SplitDraftComparison{Status: "draft_split_comparison", Regression: known, Fresh: held}, nil
}

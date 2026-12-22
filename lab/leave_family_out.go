package lab

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	MaxFamilyReviewCandidates  = 4
	MaxFamilyReviewCases       = 32
	MaxFamilyReviewFamilies    = 8
	MaxFamilyReviewEvaluations = 512
	MaxFamilyReviewSteps       = 65536
)

// FamilyReviewCandidate binds a caller-owned fixed document to an independently
// reviewed compiled plan identity. A matching pin is not an authorization.
type FamilyReviewCandidate struct {
	Document     []byte
	ExpectedPlan string
}

type FamilyReviewFold struct {
	FamilyIndex        int    `json:"family_index"`
	CalibrationCases   int    `json:"calibration_cases"`
	HeldCases          int    `json:"held_cases"`
	Status             string `json:"status"`
	SelectedPlan       string `json:"selected_plan,omitempty"`
	CalibrationCorrect int    `json:"calibration_correct"`
	HeldCorrect        int    `json:"held_correct"`
	HeldWrong          int    `json:"held_wrong"`
	HeldFailed         int    `json:"held_failed"`
}

type FamilyReview struct {
	Status      string             `json:"status"`
	Candidates  int                `json:"candidates"`
	Cases       int                `json:"cases"`
	Evaluations int                `json:"evaluations"`
	Folds       []FamilyReviewFold `json:"folds"`
}

// ReviewDraftsLeaveOneFamilyOut measures only the stability of selection from a
// fixed shortlist. Each fold evaluates its own calibration cases and selects a
// unique highest exact match only among plans without execution failures. Ties
// and no eligible plans skip that fold's held family. Equal normalized inputs
// are rejected even inside one family so duplicate cases cannot weight scores.
// There is no global winner or attestation of semantic independence.
func ReviewDraftsLeaveOneFamilyOut(ctx context.Context, atoms al.Snapshot, c DraftContract, candidates []FamilyReviewCandidate, cases []Scenario) (FamilyReview, error) {
	fail := func(code al.Code) (FamilyReview, error) { return FamilyReview{}, al.Reject(code) }
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if len(candidates) > MaxFamilyReviewCandidates || len(cases) > MaxFamilyReviewCases {
		return fail(al.Limit)
	}
	if len(candidates) < 2 || len(cases) < 3 {
		return fail(al.Invalid)
	}
	g, err := comparisonGate(ctx, atoms, c, nil, nil, cases)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	familyIndex := make(map[string]int)
	seenInput := make(map[string]bool)
	index := make([]int, len(cases))
	sizes := make([]int, 0, MaxFamilyReviewFamilies)
	steps := 0
	for i, c := range cases {
		if !motifLabelOK(c.ID) || !motifLabelOK(c.Family) {
			return fail(al.Invalid)
		}
		pin := Key(g.cases[i].Input)
		if !validDigest(pin) {
			return fail(al.Invalid)
		}
		if seenInput[pin] {
			return fail(al.Conflict)
		}
		seenInput[pin] = true
		f, exists := familyIndex[c.Family]
		if !exists {
			f = len(sizes)
			if f == MaxFamilyReviewFamilies {
				return fail(al.Limit)
			}
			familyIndex[c.Family] = f
			sizes = append(sizes, 0)
		}
		index[i] = f
		sizes[f]++
		n := g.cases[i].MaxSteps
		if n == 0 {
			n = 128
			g.cases[i].MaxSteps = n
		}
		steps += n
	}
	if len(sizes) < 3 {
		return fail(al.Invalid)
	}
	multiplier := (len(sizes)-1)*len(candidates) + 1
	if len(cases)*multiplier > MaxFamilyReviewEvaluations || steps*multiplier > MaxFamilyReviewSteps {
		return fail(al.Limit)
	}
	plans := make([]*al.Plan, len(candidates))
	seenPin := make(map[string]bool)
	for i, candidate := range candidates {
		pin := candidate.ExpectedPlan
		if !validDigest(pin) || seenPin[pin] {
			return fail(al.Invalid)
		}
		p, err := g.compileComparedDocument(ctx, atoms, candidate.Document)
		if err != nil {
			return fail(al.CodeOf(err))
		}
		if p.Hash() != pin {
			return fail(al.Conflict)
		}
		seenPin[pin] = true
		plans[i] = p
	}

	result := FamilyReview{Status: "review_only", Candidates: len(plans), Cases: len(cases), Folds: make([]FamilyReviewFold, 0, len(sizes))}
	run := func(p *al.Plan, i int, score *DraftComparisonSide) al.Code {
		if ctx.Err() != nil {
			return al.Canceled
		}
		ex := g.cases[i]
		out, code := evaluateComparedDraft(ctx, p, ex)
		if code == al.Canceled || code == al.Denied {
			return code
		}
		result.Evaluations++
		score.add(out, ex.Expected, code)
		return ""
	}
	for f, n := range sizes {
		row := FamilyReviewFold{FamilyIndex: f, CalibrationCases: len(cases) - n, HeldCases: n, Status: "no_selection"}
		best, ties := -1, 0
		for j, p := range plans {
			var score DraftComparisonSide
			for i, other := range index {
				if other != f {
					if code := run(p, i, &score); code != "" {
						return fail(code)
					}
				}
			}
			if score.Failed != 0 {
				continue
			}
			switch {
			case best < 0 || score.Correct > row.CalibrationCorrect:
				best, row.CalibrationCorrect, ties = j, score.Correct, 1
			case score.Correct == row.CalibrationCorrect:
				ties++
			}
		}
		if ties > 1 {
			row.Status = "ambiguous"
		} else if best >= 0 {
			row.Status = "evaluated"
			row.SelectedPlan = plans[best].Hash()
			var score DraftComparisonSide
			for i, other := range index {
				if other == f {
					if code := run(plans[best], i, &score); code != "" {
						return fail(code)
					}
				}
			}
			row.HeldCorrect, row.HeldWrong, row.HeldFailed = score.Correct, score.Wrong, score.Failed
		}
		result.Folds = append(result.Folds, row)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return result, nil
}

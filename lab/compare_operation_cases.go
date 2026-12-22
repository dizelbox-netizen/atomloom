package lab

import (
	"bytes"
	"context"
	"maps"
	"reflect"

	al "github.com/dizelbox-netizen/atomloom"
)

type OperationCaseComparison struct {
	CaseIndex int    `json:"case_index"`
	Baseline  string `json:"baseline"`
	Candidate string `json:"candidate"`
}

type OperationCasesReport struct {
	Schema              int                       `json:"schema"`
	Operation           string                    `json:"operation"`
	BaselinePlanSHA256  string                    `json:"baseline_plan_sha256"`
	CandidatePlanSHA256 string                    `json:"candidate_plan_sha256"`
	CasesSHA256         string                    `json:"cases_sha256"`
	Regressions         int                       `json:"regressions"`
	Improvements        int                       `json:"improvements"`
	Cases               []OperationCaseComparison `json:"cases"`
}

// ComparePinnedOperationCases compares two independently prepared pure plans
// against authored expected values. The caller binds the operation key to both
// plans in its admitted pack catalogs. The key is a label here, not a lookup.
// A regression means correct to non-correct on this suite only.
func ComparePinnedOperationCases(ctx context.Context, stock al.Snapshot, key string,
	baseline *al.Plan, baselinePin string, candidate *al.Plan, candidatePin string,
	caseFile []byte, casesPin string) (OperationCasesReport, error) {
	fail := func(code al.Code) (OperationCasesReport, error) { return OperationCasesReport{}, al.Reject(code) }
	if ctx == nil || baseline == nil || candidate == nil || !al.ValidOperationKey(key) ||
		!validDigest(baselinePin) || !validDigest(candidatePin) || !validDigest(casesPin) {
		return fail(al.Invalid)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if len(caseFile) > MaxFormulaReplayCasesBytes {
		return fail(al.Limit)
	}
	caseFile = bytes.Clone(caseFile)
	if chainDigest(caseFile) != casesPin || baseline.Hash() != baselinePin || candidate.Hash() != candidatePin {
		return fail(al.Conflict)
	}
	in, out := baseline.Inputs(), baseline.Outputs()
	if !maps.Equal(in, candidate.Inputs()) || !maps.Equal(out, candidate.Outputs()) {
		return fail(al.Conflict)
	}
	plans := []*al.Plan{baseline, candidate}
	for _, plan := range plans {
		if e := plan.RequirePure(); e != nil {
			return fail(al.CodeOf(e))
		}
		if len(plan.Capabilities()) != 0 {
			return fail(al.Denied)
		}
	}
	decoded, e := al.Decode(caseFile)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	suite, e := DecodeDraftCases(decoded)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	gate, e := newDraftGate(ctx, stock, DraftContract{Description: "Pinned pack operation case comparison", Inputs: in, Outputs: out}, suite)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	for _, c := range gate.cases {
		if ctx.Err() != nil {
			return fail(al.Canceled)
		}
		for _, plan := range plans {
			if e := plan.ValidateInputs(c.Input); e != nil {
				return fail(al.CodeOf(e))
			}
		}
	}
	report := OperationCasesReport{Schema: 1, Operation: key, BaselinePlanSHA256: baselinePin,
		CandidatePlanSHA256: candidatePin, CasesSHA256: casesPin, Cases: make([]OperationCaseComparison, 0, len(suite))}
	for i, c := range gate.cases {
		var outcomes [2]string
		for j, plan := range plans {
			if ctx.Err() != nil {
				return fail(al.Canceled)
			}
			got, code := evaluateComparedDraft(ctx, plan, c)
			switch code {
			case "":
				outcomes[j] = "wrong"
				if reflect.DeepEqual(got, c.Expected) {
					outcomes[j] = "correct"
				}
			case al.Invalid, al.Conflict:
				outcomes[j] = "rejected"
			case al.Limit, al.Canceled, al.Denied, al.Unavailable:
				return fail(code)
			default:
				return fail(al.Failed)
			}
		}
		if outcomes[0] == "correct" && outcomes[1] != "correct" {
			report.Regressions++
		}
		if outcomes[0] != "correct" && outcomes[1] == "correct" {
			report.Improvements++
		}
		report.Cases = append(report.Cases, OperationCaseComparison{CaseIndex: i, Baseline: outcomes[0], Candidate: outcomes[1]})
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return report, nil
}

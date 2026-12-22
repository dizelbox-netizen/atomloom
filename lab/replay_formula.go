package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"

	al "github.com/dizelbox-netizen/atomloom"
)

const MaxFormulaReplayCasesBytes = 1 << 20

type FormulaReplayCase struct {
	CaseIndex    int      `json:"case_index"`
	Outcome      string   `json:"outcome"`
	ErrorCode    al.Code  `json:"error_code,omitempty"`
	WrongOutputs []string `json:"wrong_outputs,omitempty"`
}
type FormulaReplayReport struct {
	Schema      int                 `json:"schema"`
	PlanHash    string              `json:"plan_hash"`
	CasesSHA256 string              `json:"cases_sha256"`
	Correct     int                 `json:"correct"`
	Wrong       int                 `json:"wrong"`
	Rejected    int                 `json:"rejected"`
	Cases       []FormulaReplayCase `json:"cases"`
}

// ReplayFormula tests one explicitly reviewed pure plan against an exact local
// suite. The plan and suite pins identify content, not its origin or approval.
func ReplayFormula(ctx context.Context, s al.Snapshot, c DraftContract, document, caseFile []byte, expectedPlan, expectedCases string) (FormulaReplayReport, error) {
	fail := func(code al.Code) (FormulaReplayReport, error) { return FormulaReplayReport{}, al.Reject(code) }
	if ctx == nil {
		return fail(al.Invalid)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if len(document) > MaxDraftBytes || len(caseFile) > MaxFormulaReplayCasesBytes {
		return fail(al.Limit)
	}
	if !validDigest(expectedPlan) || !validDigest(expectedCases) {
		return fail(al.Invalid)
	}
	raw := bytes.Clone(caseFile)
	if chainDigest(raw) != expectedCases {
		return fail(al.Conflict)
	}
	value, err := al.Decode(raw)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	cases, err := DecodeDraftCases(value)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	g, err := newDraftGate(ctx, s, c, cases)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	p, err := g.compileComparedDocument(ctx, s, bytes.Clone(document))
	if err != nil {
		return fail(al.CodeOf(err))
	}
	if err = p.RequirePure(); err != nil {
		return fail(al.CodeOf(err))
	}
	if p.Hash() != expectedPlan {
		return fail(al.Conflict)
	}
	for _, ex := range g.cases {
		if ctx.Err() != nil {
			return fail(al.Canceled)
		}
		if err := p.ValidateInputs(ex.Input); err != nil {
			return fail(al.CodeOf(err))
		}
	}
	report := FormulaReplayReport{Schema: 1, PlanHash: p.Hash(), CasesSHA256: expectedCases, Cases: make([]FormulaReplayCase, 0, len(g.cases))}
	size := 2
	for i, ex := range g.cases {
		if ctx.Err() != nil {
			return fail(al.Canceled)
		}
		result, code := evaluateComparedDraft(ctx, p, ex)
		row := FormulaReplayCase{CaseIndex: i}
		switch code {
		case "":
			if reflect.DeepEqual(result, ex.Expected) {
				row.Outcome = "correct"
				report.Correct++
			} else {
				row.Outcome, _, row.WrongOutputs = diagnosticSide(ex.Expected, result, "", false)
				report.Wrong++
			}
		case al.Invalid, al.Conflict:
			// Well-shaped cases can still be rejected by deterministic
			// data validation inside an ordinary pure operation.
			row.Outcome, row.ErrorCode = "rejected", code
			report.Rejected++
		case al.Limit, al.Canceled, al.Denied, al.Unavailable:
			return fail(code)
		default:
			// Unknown handler errors are infrastructure failures and may
			// themselves contain data; never publish caller-defined codes.
			return fail(al.Failed)
		}
		encoded, err := json.Marshal(row)
		if err != nil {
			return fail(al.Failed)
		}
		size += len(encoded) + 1
		if size > MaxDraftDetailsBytes {
			return fail(al.Limit)
		}
		report.Cases = append(report.Cases, row)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return report, nil
}

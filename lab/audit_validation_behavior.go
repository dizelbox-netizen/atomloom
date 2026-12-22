package lab

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"reflect"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	MaxValidationBehaviorCandidates    = 8
	MaxValidationBehaviorCases         = 24
	MaxValidationBehaviorCaseBytes     = 256 << 10
	MaxValidationBehaviorDocumentBytes = 1 << 20
	validationBehaviorSteps            = 128
)

type ValidationBehaviorCandidate struct {
	Document     []byte
	ExpectedPlan string
}

type ValidationBehaviorPlan struct {
	DraftComparisonSide
	Class           *int `json:"class,omitempty"`
	FirstFailedCase *int `json:"first_failed_case,omitempty"`
}

type ValidationBehaviorClass struct {
	Members []int `json:"members"`
}

type ValidationBehaviorWitness struct {
	LeftClass  int `json:"left_class"`
	RightClass int `json:"right_class"`
	CaseIndex  int `json:"case_index"`
}

type ValidationBehaviorReport struct {
	Status     string                      `json:"status"`
	Cases      int                         `json:"cases"`
	Candidates []ValidationBehaviorPlan    `json:"candidates"`
	Classes    []ValidationBehaviorClass   `json:"classes"`
	Witnesses  []ValidationBehaviorWitness `json:"witnesses"`
}

// AuditValidationBehavior groups complete, pinned pure candidates by exact
// observed outputs on one explicitly pinned validation suite. It returns no
// values or value fingerprints and neither selects nor verifies a winner.
func AuditValidationBehavior(ctx context.Context, atoms al.Snapshot, contract DraftContract, candidates []ValidationBehaviorCandidate, rawCases []byte, expectCases string) (ValidationBehaviorReport, error) {
	fail := func(code al.Code) (ValidationBehaviorReport, error) {
		return ValidationBehaviorReport{}, al.Reject(code)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if len(candidates) > MaxValidationBehaviorCandidates || len(rawCases) > MaxValidationBehaviorCaseBytes {
		return fail(al.Limit)
	}
	if len(candidates) < 2 || len(rawCases) == 0 || !validDigest(expectCases) {
		return fail(al.Invalid)
	}
	sum := sha256.Sum256(rawCases)
	if hex.EncodeToString(sum[:]) != expectCases {
		return fail(al.Conflict)
	}
	val, e := al.Decode(rawCases)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	items, ok := val.([]any)
	if !ok {
		return fail(al.Invalid)
	}
	if len(items) > MaxValidationBehaviorCases {
		return fail(al.Limit)
	}
	cases, e := DecodeDraftCases(items)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	g, e := comparisonGate(ctx, atoms, contract, nil, nil, cases)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	for i := range g.cases {
		for j := 0; j < i; j++ {
			if reflect.DeepEqual(g.cases[i].Input, g.cases[j].Input) {
				return fail(al.Conflict)
			}
		}
		g.cases[i].MaxSteps = validationBehaviorSteps
	}
	total := 0
	for _, item := range candidates {
		if len(item.Document) > MaxDraftBytes {
			return fail(al.Limit)
		}
		if len(item.Document) == 0 || !validDigest(item.ExpectedPlan) {
			return fail(al.Invalid)
		}
		total += len(item.Document)
		if total > MaxValidationBehaviorDocumentBytes {
			return fail(al.Limit)
		}
	}
	n := len(candidates)
	plans := make([]*al.Plan, n)
	planIDs := map[string]bool{}
	for i, item := range candidates {
		p, e := g.compileComparedDocument(ctx, atoms, item.Document)
		if e != nil {
			return fail(al.CodeOf(e))
		}
		if e = p.RequirePure(); e != nil {
			return fail(al.CodeOf(e))
		}
		if p.Hash() != item.ExpectedPlan || planIDs[p.Hash()] {
			return fail(al.Conflict)
		}
		planIDs[p.Hash()] = true
		plans[i] = p
	}
	report := ValidationBehaviorReport{Status: "validation_behavior", Cases: len(g.cases),
		Candidates: make([]ValidationBehaviorPlan, n), Classes: []ValidationBehaviorClass{}, Witnesses: []ValidationBehaviorWitness{}}
	for i, p := range plans {
		report.Candidates[i].DraftComparisonSide = draftComparisonSide(p)
	}
	// Zero means no observed difference, otherwise store one plus the first case
	// position. At most eight bounded results live at once; no traces are kept.
	var first [MaxValidationBehaviorCandidates][MaxValidationBehaviorCandidates]int
	for k, ex := range g.cases {
		var out [MaxValidationBehaviorCandidates]al.Inputs
		for i, p := range plans {
			x, code := evaluateComparedDraft(ctx, p, ex)
			if ctx.Err() != nil {
				return fail(al.Canceled)
			}
			switch code {
			case al.Canceled, al.Denied, al.Limit:
				return fail(code)
			}
			row := &report.Candidates[i]
			row.add(x, ex.Expected, code)
			if code != "" {
				if row.FirstFailedCase == nil {
					at := k
					row.FirstFailedCase = &at
				}
			} else {
				out[i] = x
			}
		}
		for i := range plans {
			for j := i + 1; j < n; j++ {
				if first[i][j] == 0 && out[i] != nil && out[j] != nil && !reflect.DeepEqual(out[i], out[j]) {
					first[i][j] = k + 1
				}
			}
		}
	}
	for i := range plans {
		row := &report.Candidates[i]
		if row.Failed != 0 {
			row.Status = "incomplete"
			continue
		}
		class := len(report.Classes)
		for j, v := range report.Classes {
			if first[v.Members[0]][i] == 0 {
				class = j
				break
			}
		}
		if class == len(report.Classes) {
			report.Classes = append(report.Classes, ValidationBehaviorClass{})
		}
		report.Classes[class].Members = append(report.Classes[class].Members, i)
		row.Class = &class
	}
	for i, c := range report.Classes {
		for j := i + 1; j < len(report.Classes); j++ {
			at := first[c.Members[0]][report.Classes[j].Members[0]]
			report.Witnesses = append(report.Witnesses, ValidationBehaviorWitness{i, j, at - 1})
		}
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return report, nil
}

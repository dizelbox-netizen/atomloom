package lab

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

// DetailedDraftComparison adds local diagnostics without changing the existing
// aggregate, measured or persisted report schemas. Port names come only from
// the declared output contract, not from values or error messages.
type DetailedDraftComparison struct {
	Comparison  DraftComparison       `json:"comparison"`
	Differences []DraftCaseDifference `json:"differences"`
}

type DraftCaseDifference struct {
	CaseIndex             int      `json:"case_index"`
	Incumbent             string   `json:"incumbent"`
	Candidate             string   `json:"candidate"`
	IncumbentCode         al.Code  `json:"incumbent_code,omitempty"`
	CandidateCode         al.Code  `json:"candidate_code,omitempty"`
	IncumbentWrongOutputs []string `json:"incumbent_wrong_outputs,omitempty"`
	CandidateWrongOutputs []string `json:"candidate_wrong_outputs,omitempty"`
}

const MaxDraftDetailsBytes = 64 << 10

type draftDetails struct {
	rows  []DraftCaseDifference
	bytes int
}

func diagnosticCode(c al.Code) al.Code {
	switch c {
	case "", al.Invalid, al.Limit, al.Unavailable, al.Conflict, al.Failed:
		return c
	default:
		return al.Failed
	}
}

func diagnosticSide(expected, actual al.Inputs, c al.Code, correct bool) (string, al.Code, []string) {
	if c != "" {
		return "failed", diagnosticCode(c), nil
	}
	if correct {
		return "correct", "", nil
	}
	var ports []string
	for name, want := range expected {
		got, ok := actual[name]
		if !ok || !reflect.DeepEqual(got, want) {
			ports = append(ports, name)
		}
	}
	slices.Sort(ports)
	return "wrong", "", ports
}

func (d *draftDetails) add(index int, expected, before, after al.Inputs, b, a al.Code, oldOK, newOK bool) error {
	var row DraftCaseDifference
	row.CaseIndex = index
	row.Incumbent, row.IncumbentCode, row.IncumbentWrongOutputs = diagnosticSide(expected, before, b, oldOK)
	row.Candidate, row.CandidateCode, row.CandidateWrongOutputs = diagnosticSide(expected, after, a, newOK)
	raw, err := json.Marshal(row)
	if err != nil {
		return al.Reject(al.Invalid)
	}
	d.bytes += len(raw)
	if len(d.rows) > 0 {
		d.bytes++
	}
	if d.bytes > MaxDraftDetailsBytes {
		return al.Reject(al.Limit)
	}
	d.rows = append(d.rows, row)
	return nil
}

// CompareDraftsDetailed validates both drafts and runs each exactly once per
// scenario, reporting the zero-based positions that did not pass on both sides.
func CompareDraftsDetailed(ctx context.Context, s al.Snapshot, contract DraftContract, incumbent, candidate []byte, cases []Scenario) (DetailedDraftComparison, error) {
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	g, err := comparisonGate(ctx, s, contract, incumbent, candidate, cases)
	if err != nil {
		return DetailedDraftComparison{}, err
	}
	d := draftDetails{rows: []DraftCaseDifference{}, bytes: 2}
	report, err := g.compareWithCounters(ctx, s, incumbent, candidate, nil, &d)
	if err != nil {
		return DetailedDraftComparison{}, err
	}
	if ctx.Err() != nil {
		return DetailedDraftComparison{}, al.Reject(al.Canceled)
	}
	return DetailedDraftComparison{Comparison: report, Differences: d.rows}, nil
}

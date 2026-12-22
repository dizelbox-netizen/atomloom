package lab

import (
	"bytes"
	"context"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

const MaxRegressionRecordBytes = 4 << 10

const (
	RegressionObserved   = "regression_observed"
	NoRegressionObserved = "no_regression_observed"
	RepeatedRejection    = "repeated_rejection"
	StaleRejection       = "stale_rejection"
	NoPriorRejection     = "no_prior_rejection"
)

// RegressionRecord is a reproducible aggregate report about caller-supplied
// synthetic cases, not an attestation, authorization or promotion decision.
type RegressionRecord struct {
	Schema      int             `json:"schema"`
	Type        string          `json:"type"`
	SuiteHash   string          `json:"suite_sha256"`
	Disposition string          `json:"disposition"`
	Comparison  DraftComparison `json:"comparison"`
}

func regressionDisposition(report DraftComparison) string {
	if report.Regressions > 0 {
		return RegressionObserved
	}
	return NoRegressionObserved
}

// RecordDraftRegression captures an aggregate and the fingerprint of the
// ordered normalized scenarios actually supplied to both draft plans. It
// omits raw values, labels, times and credentials. Only share artifacts from
// public synthetic data: a plain fingerprint is not a privacy guarantee.
func RecordDraftRegression(ctx context.Context, s al.Snapshot, c DraftContract, incumbent, candidate []byte, cases []Scenario) (RegressionRecord, error) {
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	g, err := comparisonGate(ctx, s, c, incumbent, candidate, cases)
	if err != nil {
		return RegressionRecord{}, err
	}
	examples := make([]al.Inputs, 0, len(g.cases))
	for _, ex := range g.cases {
		n := ex.MaxSteps
		if n == 0 {
			n = 1024
		}
		examples = append(examples, al.Inputs{"input": ex.Input, "expected": ex.Expected, "steps": n})
	}
	suite := Key(al.Inputs{"domain": "atomloom/regression-suite/v1", "inputs": g.in, "outputs": g.out, "examples": examples})
	if !validDigest(suite) {
		return RegressionRecord{}, al.Reject(al.Invalid)
	}
	report, err := g.compare(ctx, s, incumbent, candidate)
	if err != nil {
		return RegressionRecord{}, err
	}
	return RegressionRecord{Schema: 1, Type: "draft_regression", SuiteHash: suite, Disposition: regressionDisposition(report), Comparison: report}, nil
}

func validateRegressionRecord(record RegressionRecord) error {
	r := record.Comparison
	n := r.Cases
	if record.Schema != 1 || record.Type != "draft_regression" || !validDigest(record.SuiteHash) || record.Disposition != regressionDisposition(r) ||
		r.Status != "draft_comparison" || n < 1 || n > MaxDraftCases {
		return al.Reject(al.Invalid)
	}
	inBounds := func(v int) bool { return v >= 0 && v <= n }
	for _, side := range []DraftComparisonSide{r.Incumbent, r.Candidate} {
		if side.Status != "draft" || !validDigest(side.PlanHash) || side.StaticSteps < 0 || side.StaticSteps > draftSteps ||
			!inBounds(side.Correct) || !inBounds(side.Wrong) || !inBounds(side.Failed) || side.Correct+side.Wrong+side.Failed != n {
			return al.Reject(al.Invalid)
		}
	}
	for _, v := range []int{r.OutputDisagreements, r.ExecutionDisagreements, r.Regressions, r.Improvements} {
		if !inBounds(v) {
			return al.Reject(al.Invalid)
		}
	}
	diff := r.Incumbent.Failed - r.Candidate.Failed
	if diff < 0 {
		diff = -diff
	}
	if r.OutputDisagreements > n-max(r.Incumbent.Failed, r.Candidate.Failed) ||
		r.ExecutionDisagreements < diff || r.ExecutionDisagreements > r.Incumbent.Failed+r.Candidate.Failed ||
		r.OutputDisagreements+r.ExecutionDisagreements > n ||
		r.Regressions > min(r.Incumbent.Correct, n-r.Candidate.Correct) ||
		r.Improvements > min(r.Candidate.Correct, n-r.Incumbent.Correct) ||
		r.Incumbent.Correct-r.Regressions+r.Improvements != r.Candidate.Correct ||
		r.Regressions+r.Improvements > r.OutputDisagreements+r.ExecutionDisagreements {
		return al.Reject(al.Invalid)
	}
	return nil
}

// MarshalRegressionRecord returns the deterministic v1 aggregate representation.
func MarshalRegressionRecord(r RegressionRecord) ([]byte, error) {
	if e := validateRegressionRecord(r); e != nil {
		return nil, e
	}
	b, e := json.Marshal(r)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > MaxRegressionRecordBytes {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}

// ParseRegressionRecord validates canonical bytes, field sets and consistent
// counts, not who produced the report or whether it was truthfully evaluated.
func ParseRegressionRecord(b []byte) (RegressionRecord, error) {
	if len(b) > MaxRegressionRecordBytes {
		return RegressionRecord{}, al.Reject(al.Limit)
	}
	var r RegressionRecord
	if _, e := al.Decode(b); e != nil {
		return r, al.Reject(al.CodeOf(e))
	}
	if e := json.Unmarshal(b, &r); e != nil {
		return RegressionRecord{}, al.Reject(al.Invalid)
	}
	canonical, e := MarshalRegressionRecord(r)
	if e != nil || !bytes.Equal(b, canonical) {
		return RegressionRecord{}, al.Reject(al.Invalid)
	}
	return r, nil
}

// MatchRegressionRejection distinguishes an identical prior observed
// regression from older evidence needing re-evaluation. It never runs a plan
// or decides that any candidate can be skipped, accepted or promoted.
func MatchRegressionRejection(current, prior RegressionRecord) (string, error) {
	if e := validateRegressionRecord(current); e != nil {
		return "", e
	}
	if e := validateRegressionRecord(prior); e != nil {
		return "", e
	}
	if prior.Disposition != RegressionObserved {
		return NoPriorRejection, nil
	}
	if current == prior {
		return RepeatedRejection, nil
	}
	return StaleRejection, nil
}

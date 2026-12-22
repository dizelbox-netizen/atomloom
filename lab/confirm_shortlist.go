package lab

import (
	"context"
	"reflect"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	MaxShortlistCandidates    = 8
	MaxShortlistUnits         = 32
	MaxShortlistDocuments     = 1 << 20
	MaxShortlistContractBytes = 64 << 10
)

type ShortlistDocument struct {
	Document                 []byte
	SourceSHA256, PlanSHA256 string
}

type ShortlistEvidence struct {
	CandidateIndex      int    `json:"candidate_index"`
	SourceSHA256        string `json:"source_sha256"`
	PlanSHA256          string `json:"plan_sha256"`
	Wins                int    `json:"wins"`
	Losses              int    `json:"losses"`
	Ties                int    `json:"ties"`
	TailNumerator       uint64 `json:"tail_numerator"`
	TailDenominator     uint64 `json:"tail_denominator"`
	AdjustedNumerator   uint64 `json:"adjusted_numerator"`
	AdjustedDenominator uint64 `json:"adjusted_denominator"`
	PassesAlpha         bool   `json:"passes_alpha"`
	Evidence            string `json:"evidence"`
}

type ShortlistReport struct {
	Schema                int                 `json:"schema"`
	Status                string              `json:"status"`
	Units                 int                 `json:"units"`
	FamilySize            int                 `json:"family_size"`
	ContractSHA256        string              `json:"contract_sha256"`
	CasesSHA256           string              `json:"cases_sha256"`
	IncumbentSourceSHA256 string              `json:"incumbent_source_sha256"`
	IncumbentPlanSHA256   string              `json:"incumbent_plan_sha256"`
	Candidates            []ShortlistEvidence `json:"candidates"`
}

// ConfirmDraftShortlist evaluates exact paired correctness, not relative
// scores. Every document, plan, and oracle case must be admitted before any
// atom runs. The caller, not this function, establishes independent units.
func ConfirmDraftShortlist(ctx context.Context, atoms al.Snapshot, contractRaw []byte, contractPin string,
	caseRaw []byte, casePin string, incumbent ShortlistDocument, candidates []ShortlistDocument) (ShortlistReport, error) {
	fail := func(c al.Code) (ShortlistReport, error) { return ShortlistReport{}, al.Reject(c) }
	if ctx == nil || len(candidates) == 0 || !validDigest(contractPin) || !validDigest(casePin) {
		return fail(al.Invalid)
	}
	if len(candidates) > MaxShortlistCandidates || len(contractRaw) > MaxShortlistContractBytes ||
		len(caseRaw) > MaxFormulaReplayCasesBytes {
		return fail(al.Limit)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if chainDigest(contractRaw) != contractPin || chainDigest(caseRaw) != casePin {
		return fail(al.Conflict)
	}
	docs, e := shortlistDocuments(incumbent, candidates)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	raw, e := al.Decode(contractRaw)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	contract, e := DecodeDraftContract(raw)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	raw, e = al.Decode(caseRaw)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	rows, ok := raw.([]any)
	if !ok || len(rows) < 5 {
		return fail(al.Invalid)
	}
	if len(rows) > MaxShortlistUnits {
		return fail(al.Limit)
	}
	cases, e := DecodeDraftCases(rows)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	gate, e := newDraftGate(ctx, atoms, contract, cases)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	for i := range gate.cases {
		for j := 0; j < i; j++ {
			if reflect.DeepEqual(gate.cases[i].Input, gate.cases[j].Input) {
				return fail(al.Conflict)
			}
		}
		gate.cases[i].MaxSteps = validationBehaviorSteps
	}
	plans := make([]*al.Plan, len(docs))
	for i, doc := range docs {
		p, e := compileShortlistPlan(ctx, atoms, gate, doc)
		if e != nil {
			return fail(al.CodeOf(e))
		}
		for _, example := range gate.cases {
			if ctx.Err() != nil {
				return fail(al.Canceled)
			}
			if e = p.ValidateInputs(example.Input); e != nil {
				return fail(al.CodeOf(e))
			}
		}
		plans[i] = p
	}
	receipt := ShortlistReport{Schema: 1, Status: "paired_confirmation", Units: len(gate.cases), FamilySize: len(candidates),
		ContractSHA256: contractPin, CasesSHA256: casePin, IncumbentSourceSHA256: incumbent.SourceSHA256,
		IncumbentPlanSHA256: incumbent.PlanSHA256, Candidates: make([]ShortlistEvidence, len(candidates))}
	for i, doc := range candidates {
		receipt.Candidates[i] = ShortlistEvidence{CandidateIndex: i, SourceSHA256: doc.SourceSHA256, PlanSHA256: doc.PlanSHA256}
	}
	for _, example := range gate.cases {
		incumbentCorrect := false
		for i, p := range plans {
			if ctx.Err() != nil {
				return fail(al.Canceled)
			}
			got, code := evaluateComparedDraft(ctx, p, example)
			if ctx.Err() != nil {
				return fail(al.Canceled)
			}
			if code != "" {
				return fail(code)
			}
			value, _, e := draftData(got, gate.out)
			if e != nil {
				return fail(al.CodeOf(e))
			}
			correct := reflect.DeepEqual(value, example.Expected)
			if i == 0 {
				incumbentCorrect = correct
				continue
			}
			r := &receipt.Candidates[i-1]
			switch {
			case correct && !incumbentCorrect:
				r.Wins++
			case !correct && incumbentCorrect:
				r.Losses++
			default:
				r.Ties++
			}
		}
	}
	for i := range receipt.Candidates {
		r := &receipt.Candidates[i]
		r.TailNumerator, r.TailDenominator = shortlistTail(r.Wins, r.Losses)
		r.AdjustedNumerator = min(uint64(len(candidates))*r.TailNumerator, r.TailDenominator)
		r.AdjustedDenominator = r.TailDenominator
		r.PassesAlpha = 20*r.AdjustedNumerator <= r.AdjustedDenominator
		r.Evidence = "not_established"
		if r.Wins+r.Losses == 0 {
			r.Evidence = "no_discordance"
		}
		if r.PassesAlpha {
			r.Evidence = "passes_fixed_alpha"
		}
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return receipt, nil
}

// P(Binomial(wins+losses, 1/2) >= wins). n <= 32 keeps every
// coefficient, recurrence multiplication, and adjusted comparison exact.
func shortlistTail(wins, losses int) (uint64, uint64) {
	n := wins + losses
	var accum uint64
	choose := uint64(1)
	for k := 0; k <= n; k++ {
		if k >= wins {
			accum += choose
		}
		if k < n {
			choose = choose * uint64(n-k) / uint64(k+1)
		}
	}
	return accum, uint64(1) << n
}

func shortlistDocuments(incumbent ShortlistDocument, candidates []ShortlistDocument) ([]ShortlistDocument, error) {
	if len(candidates) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(candidates) > MaxShortlistCandidates {
		return nil, al.Reject(al.Limit)
	}
	docs := append([]ShortlistDocument{incumbent}, candidates...)
	seen := make(map[string]bool, len(docs))
	size := 0
	for _, doc := range docs {
		if len(doc.Document) == 0 || !validDigest(doc.SourceSHA256) || !validDigest(doc.PlanSHA256) {
			return nil, al.Reject(al.Invalid)
		}
		size += len(doc.Document)
		if len(doc.Document) > MaxDraftBytes || size > MaxShortlistDocuments {
			return nil, al.Reject(al.Limit)
		}
		if chainDigest(doc.Document) != doc.SourceSHA256 || seen[doc.PlanSHA256] {
			return nil, al.Reject(al.Conflict)
		}
		seen[doc.PlanSHA256] = true
	}

	return docs, nil
}

func compileShortlistPlan(ctx context.Context, atoms al.Snapshot, gate draftGate, doc ShortlistDocument) (*al.Plan, error) {
	p, e := gate.compileComparedDocument(ctx, atoms, doc.Document)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	if p.Hash() != doc.PlanSHA256 {
		return nil, al.Reject(al.Conflict)
	}
	if e = p.RequirePure(); e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	if len(p.Capabilities()) != 0 {
		return nil, al.Reject(al.Denied)
	}

	return p, nil
}

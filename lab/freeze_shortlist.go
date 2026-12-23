package lab

import (
	"bytes"
	"context"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

const MaxFrozenShortlistBytes = 8 << 10

type FrozenShortlistDocument struct {
	SourceSHA256 string `json:"source_sha256"`
	PlanSHA256   string `json:"plan_sha256"`
}

type FrozenShortlist struct {
	Schema           int                       `json:"schema"`
	Profile          string                    `json:"profile"`
	Metric           string                    `json:"metric"`
	FamilyAdjustment string                    `json:"family_adjustment"`
	AlphaNumerator   int                       `json:"alpha_numerator"`
	AlphaDenominator int                       `json:"alpha_denominator"`
	ContractSHA256   string                    `json:"contract_sha256"`
	Incumbent        FrozenShortlistDocument   `json:"incumbent"`
	Candidates       []FrozenShortlistDocument `json:"candidates"`
}

type FrozenShortlistConfirmation struct {
	ShortlistReport
	FrozenSHA256 string `json:"frozen_sha256"`
}

// FreezeDraftShortlist compiles a reviewed pure ordered roster without reading
// cases, executing atoms, or writing files. It cannot establish when an owner
// first encountered a case suite.
func FreezeDraftShortlist(ctx context.Context, atoms al.Snapshot, contractRaw []byte, contractPin string,
	incumbent ShortlistDocument, candidates []ShortlistDocument) (FrozenShortlist, error) {
	return freezeDraftShortlist(ctx, atoms, contractRaw, contractPin, incumbent, candidates, nil)
}

type frozenShortlistCompiled struct {
	contract DraftContract
	plans    []*al.Plan
}

func freezeDraftShortlist(ctx context.Context, atoms al.Snapshot, contractRaw []byte, contractPin string,
	incumbent ShortlistDocument, candidates []ShortlistDocument, prepared *frozenShortlistCompiled) (FrozenShortlist, error) {
	fail := func(code al.Code) (FrozenShortlist, error) { return FrozenShortlist{}, al.Reject(code) }
	if ctx == nil || !validDigest(contractPin) {
		return fail(al.Invalid)
	}
	if len(contractRaw) > MaxShortlistContractBytes {
		return fail(al.Limit)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if chainDigest(contractRaw) != contractPin {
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
	gate, e := newDraftContractGate(ctx, atoms, contract)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	out := FrozenShortlist{Schema: 1, Profile: "paired-shortlist-v1", Metric: "exact_paired_correctness", FamilyAdjustment: "bonferroni_all_candidates",
		AlphaNumerator: 1, AlphaDenominator: 20, ContractSHA256: contractPin, Candidates: make([]FrozenShortlistDocument, 0, len(candidates))}
	var plans []*al.Plan
	if prepared != nil {
		plans = make([]*al.Plan, 0, len(docs))
	}
	for i, doc := range docs {
		p, err := compileShortlistPlan(ctx, atoms, gate, doc)
		if err != nil {
			return fail(al.CodeOf(err))
		}
		if prepared != nil {
			plans = append(plans, p)
		}
		pin := FrozenShortlistDocument{SourceSHA256: doc.SourceSHA256, PlanSHA256: doc.PlanSHA256}
		if i == 0 {
			out.Incumbent = pin
		} else {
			out.Candidates = append(out.Candidates, pin)
		}
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if prepared != nil {
		*prepared = frozenShortlistCompiled{contract: contract, plans: plans}
	}
	return out, nil
}

// ConfirmFrozenDraftShortlist checks the exact artifact, roster, contract and
// pure plans before invoking readCases once. It then uses the unchanged
// confirmation evaluator; neither invocation publishes or selects a candidate.
func ConfirmFrozenDraftShortlist(ctx context.Context, atoms al.Snapshot, frozenRaw []byte, frozenPin string,
	contractRaw []byte, contractPin string, incumbent ShortlistDocument, candidates []ShortlistDocument,
	casesPin string, readCases func() ([]byte, error)) (FrozenShortlistConfirmation, error) {
	fail := func(code al.Code) (FrozenShortlistConfirmation, error) {
		return FrozenShortlistConfirmation{}, al.Reject(code)
	}
	if ctx == nil || readCases == nil || !validDigest(frozenPin) || !validDigest(casesPin) {
		return fail(al.Invalid)
	}
	if len(frozenRaw) > MaxFrozenShortlistBytes {
		return fail(al.Limit)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if chainDigest(frozenRaw) != frozenPin {
		return fail(al.Conflict)
	}
	want, e := FreezeDraftShortlist(ctx, atoms, contractRaw, contractPin, incumbent, candidates)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	canonical, e := json.Marshal(want)
	if e != nil {
		return fail(al.Failed)
	}
	if !bytes.Equal(append(canonical, '\n'), frozenRaw) {
		return fail(al.Conflict)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	raw, e := readCases()
	if e != nil {
		return fail(al.CodeOf(e))
	}
	report, e := ConfirmDraftShortlist(ctx, atoms, contractRaw, contractPin, raw, casesPin, incumbent, candidates)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	return FrozenShortlistConfirmation{ShortlistReport: report, FrozenSHA256: frozenPin}, nil
}

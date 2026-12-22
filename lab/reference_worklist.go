package lab

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	MaxReferenceWorklistObservations = 128
	MaxReferenceWorklistResults      = 32
	MaxReferenceWorklistReportBytes  = 1 << 20
)

// ReferenceObservation contains only caller-labeled synthetic outcome and
// symbolic lineage. The worklist does not verify that execution occurred.
type ReferenceObservation struct {
	Outcome string         `json:"outcome"`
	Trace   ReferenceTrace `json:"trace"`
}

type ReferenceWorklistOptions struct {
	MinCases    int `json:"min_cases"`
	MinFamilies int `json:"min_families"`
	MaxResults  int `json:"max_results"`
}

type ReferenceReviewItem struct {
	Status      string     `json:"status"`
	PlanHash    string     `json:"plan_hash"`
	Document    al.Formula `json:"document"`
	CaseCount   int        `json:"case_count"`
	FamilyCount int        `json:"family_count"`
}

type referenceReviewGroup struct {
	item      ReferenceReviewItem
	families  map[string]bool
	canonical []byte
}

// BuildReferenceWorklist groups identical typed reference programs from a
// mixed synthetic corpus. Steps and edges are normalized, but execution order,
// exact versions and port orientation are not inferred or rewritten.
// Failed traces are fully validated and never vote. Compiling a suggestion
// here does not execute, validate an oracle, approve or promote anything.
func BuildReferenceWorklist(ctx context.Context, s al.Snapshot, c DraftContract, obs []ReferenceObservation, options ReferenceWorklistOptions) ([]ReferenceReviewItem, error) {
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	fail := func(code al.Code) ([]ReferenceReviewItem, error) { return nil, al.Reject(code) }
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if len(obs) > MaxReferenceWorklistObservations || options.MaxResults > MaxReferenceWorklistResults ||
		options.MinCases > MaxReferenceWorklistObservations || options.MinFamilies > MaxReferenceWorklistObservations {
		return fail(al.Limit)
	}
	if options.MinCases < 3 || options.MinFamilies < 3 || options.MaxResults < 1 {
		return fail(al.Invalid)
	}
	g, e := newDraftContractGate(ctx, s, c)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	specs := make(map[string]al.Spec, len(g.specs))
	for _, spec := range g.specs {
		specs[spec.Key()] = spec
	}

	size := 0
	ids := make(map[string]bool, len(obs))
	for _, observation := range obs {
		t := observation.Trace
		if len(t.ID) > 256 || len(t.Family) > 256 {
			return fail(al.Limit)
		}
		if observation.Outcome != "succeeded" && observation.Outcome != "failed" || !motifLabelOK(t.ID) || !motifLabelOK(t.Family) || ids[t.ID] {
			return fail(al.Invalid)
		}
		ids[t.ID] = true
		size += len(t.ID) + len(t.Family) + len(observation.Outcome)
		if size > referenceMaxMetadata {
			return fail(al.Limit)
		}
		if e = referenceMetadataSize(ctx, t, &size); e != nil {
			return fail(al.CodeOf(e))
		}
	}
	groups := make(map[string]*referenceReviewGroup)
	for _, observation := range obs {
		f, e := referenceFormula(ctx, g, specs, observation.Trace)
		if e != nil {
			return fail(al.CodeOf(e))
		}
		raw, e := json.Marshal(f)
		if e != nil {
			return fail(al.Invalid)
		}
		p, e := g.compile(ctx, s, raw)
		if e != nil {
			return fail(al.CodeOf(e))
		}
		if observation.Outcome == "failed" {
			continue
		}
		hash := p.Hash()
		b := groups[hash]
		if b == nil {
			b = &referenceReviewGroup{item: ReferenceReviewItem{Status: "review_only", PlanHash: hash, Document: f},
				families: map[string]bool{}, canonical: raw}
			groups[hash] = b
		} else if !bytes.Equal(b.canonical, raw) {
			return fail(al.Conflict)
		}
		b.item.CaseCount++
		b.families[observation.Trace.Family] = true
	}
	out := make([]ReferenceReviewItem, 0)
	for _, b := range groups {
		b.item.FamilyCount = len(b.families)
		if b.item.CaseCount >= options.MinCases && b.item.FamilyCount >= options.MinFamilies {
			out = append(out, b.item)
		}
	}
	slices.SortFunc(out, func(a, b ReferenceReviewItem) int {
		if n := cmp.Compare(b.FamilyCount, a.FamilyCount); n != 0 {
			return n
		}
		if n := cmp.Compare(b.CaseCount, a.CaseCount); n != 0 {
			return n
		}
		return cmp.Compare(a.PlanHash, b.PlanHash)
	})
	out = out[:min(len(out), options.MaxResults)]
	raw, e := json.Marshal(out)
	if e != nil {
		return fail(al.Invalid)
	}
	if len(raw) > MaxReferenceWorklistReportBytes {
		return fail(al.Limit)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return out, nil
}

package lab

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

// ReferenceBreak records the affected version and zero-based positions in a
// host-owned regression suite. "pause_requested" is an offline recommendation.
// The host owns the decision and the actual pause.
type ReferenceBreak struct {
	Schema          int                 `json:"schema"`
	Status          string              `json:"status"`
	ParentSHA256    string              `json:"parent_sha256"`
	SuiteSHA256     string              `json:"suite_sha256"`
	Parent          DraftComparisonSide `json:"parent"`
	Counterexamples []int               `json:"counterexamples"`
}

func (b ReferenceBreak) digest() string {
	if len(b.Counterexamples) > MaxDraftCases || len(b.Status) > 32 || len(b.Parent.Status) > 32 ||
		!validDigest(b.ParentSHA256) || !validDigest(b.SuiteSHA256) || !validDigest(b.Parent.PlanHash) {
		return ""
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return ""
	}
	return chainDigest(raw)
}

// repairGate validates all rows and checks every prior identity before a
// handler runs. The returned cases and digests share the same normalized data.
func (f *FrozenReferenceDraft) repairGate(ctx context.Context, cases []Scenario, prior []splitIdentity) (draftGate, []splitIdentity, error) {
	w := f.wire
	if w.Schema != 2 {
		return draftGate{}, nil, al.Reject(al.Invalid)
	}
	c := DraftContract{Description: "reference repair", Inputs: w.Inputs, Outputs: w.Outputs, Allow: w.Allow}
	g, err := comparisonGate(ctx, f.snapshot, c, w.Document, nil, cases)
	if err != nil {
		return draftGate{}, nil, err
	}
	seen := map[string]bool{}
	ids := make([]splitIdentity, len(cases))
	for i, ex := range cases {
		if len(ex.Family) > 256 {
			return draftGate{}, nil, al.Reject(al.Limit)
		}
		if !motifLabelOK(ex.ID) || !motifLabelOK(ex.Family) {
			return draftGate{}, nil, al.Reject(al.Invalid)
		}
		ex.Input = g.cases[i].Input
		id := identify(ex)
		if !validDigest(id.Input) {
			return draftGate{}, nil, al.Reject(al.Invalid)
		}
		if _, found := slices.BinarySearch(w.SourceInputs, id.Input); found || seen[id.Input] {
			return draftGate{}, nil, al.Reject(al.Conflict)
		}
		for _, set := range [][]splitIdentity{w.Excluded, prior} {
			for _, old := range set {
				if id.ID == old.ID || id.Family == old.Family || id.Input == old.Input {
					return draftGate{}, nil, al.Reject(al.Conflict)
				}
			}
		}
		ids[i], seen[id.Input] = id, true
	}
	return g, ids, nil
}

func repairSuite(g draftGate, ids []splitIdentity) string {
	rows := make([]al.Inputs, len(g.cases))
	for i, ex := range g.cases {
		rows[i] = al.Inputs{"identity": ids[i], "expected": ex.Expected, "max_steps": ex.MaxSteps}
	}
	return Key(al.Inputs{"domain": "atomloom/reference-break/v1", "rows": rows})
}

// RecordReferenceBreak replays a pinned v2 draft on independent synthetic
// cases before a repair is proposed. Retain the digest separately. Keep the
// original cases locally for regression replay. No values enter the record.
func RecordReferenceBreak(ctx context.Context, s al.Snapshot, raw []byte, pin string, cases []Scenario) (ReferenceBreak, string, error) {
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	fail := func(code al.Code) (ReferenceBreak, string, error) { return ReferenceBreak{}, "", al.Reject(code) }
	f, err := OpenReferenceDraft(s, raw, pin)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	g, ids, err := f.repairGate(ctx, cases, nil)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	p, err := g.compile(ctx, s, f.wire.Document)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	b := ReferenceBreak{Schema: 1, Status: "pause_requested", ParentSHA256: pin, SuiteSHA256: repairSuite(g, ids), Parent: draftComparisonSide(p)}
	for i, ex := range g.cases {
		out, code := evaluateComparedDraft(ctx, p, ex)
		if ctx.Err() != nil || code == al.Canceled {
			return fail(al.Canceled)
		}
		if code == al.Denied {
			return fail(al.Denied)
		}
		if !b.Parent.add(out, ex.Expected, code) {
			b.Counterexamples = append(b.Counterexamples, i)
		}
	}
	if len(b.Counterexamples) == 0 {
		return fail(al.Invalid)
	}
	digest := b.digest()
	if digest == "" {
		return fail(al.Invalid)
	}
	return b, digest, nil
}

// ReferenceRepair holds two reconstructed plans and the union of all
// exclusions. It contains no regression inputs, expected outputs or labels.
type ReferenceRepair struct {
	parent, candidate *FrozenReferenceDraft
	excluded          []splitIdentity
	regression        DraftComparison
}

// OpenReferenceRepair replays the committed regression cases on both pinned
// drafts under one snapshot. Call it before opening any fresh cases. The
// candidate may have used the counterexample during its own calibration.
func OpenReferenceRepair(ctx context.Context, s al.Snapshot, parent []byte, candidate []byte, candidatePin string,
	broken ReferenceBreak, breakPin string, regression []Scenario) (*ReferenceRepair, error) {
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if !validDigest(breakPin) || broken.digest() != breakPin || broken.Schema != 1 || broken.Status != "pause_requested" || len(broken.Counterexamples) == 0 {
		return nil, al.Reject(al.Conflict)
	}
	broken.Counterexamples = slices.Clone(broken.Counterexamples)
	old, err := OpenReferenceDraft(s, parent, broken.ParentSHA256)
	if err != nil {
		return nil, err
	}
	next, err := OpenReferenceDraft(s, candidate, candidatePin)
	if err != nil {
		return nil, err
	}
	a, b := old.wire, next.wire
	if b.Schema != 2 || a.PlanHash == b.PlanHash || a.CatalogHash != b.CatalogHash || !slices.Equal(a.Allow, b.Allow) ||
		!maps.Equal(a.Inputs, b.Inputs) || !maps.Equal(a.Outputs, b.Outputs) {
		return nil, al.Reject(al.Conflict)
	}
	g, ids, err := old.repairGate(ctx, regression, nil)
	if err != nil {
		return nil, err
	}
	if repairSuite(g, ids) != broken.SuiteSHA256 {
		return nil, al.Reject(al.Conflict)
	}
	d := draftDetails{bytes: 2}
	report, err := g.compareWithCounters(ctx, s, a.Document, b.Document, nil, &d)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if report.Candidate.Correct != report.Cases {
		return nil, al.Reject(al.Invalid)
	}
	if report.Incumbent != broken.Parent || len(d.rows) != len(broken.Counterexamples) {
		return nil, al.Reject(al.Conflict)
	}
	for i, diff := range d.rows {
		if diff.CaseIndex != broken.Counterexamples[i] {
			return nil, al.Reject(al.Conflict)
		}
	}
	ids = append(ids, b.Excluded...)
	for _, input := range b.SourceInputs {
		ids = append(ids, splitIdentity{Input: input})
	}
	return &ReferenceRepair{parent: old, candidate: next, excluded: ids, regression: report}, nil
}

// Verify compares the same pinned pair on a disjoint suite. A failing
// candidate returns no successful report. This never promotes a draft.
func (r *ReferenceRepair) Verify(ctx context.Context, fresh []Scenario) (SplitDraftComparison, error) {
	if r == nil || r.parent == nil || r.candidate == nil {
		return SplitDraftComparison{}, al.Reject(al.Invalid)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	g, _, err := r.parent.repairGate(ctx, fresh, r.excluded)
	if err != nil {
		return SplitDraftComparison{}, err
	}
	report, err := g.compare(ctx, r.parent.snapshot, r.parent.wire.Document, r.candidate.wire.Document)
	if err != nil {
		return SplitDraftComparison{}, err
	}
	if ctx.Err() != nil {
		return SplitDraftComparison{}, al.Reject(al.Canceled)
	}
	if report.Candidate.Correct != report.Cases {
		return SplitDraftComparison{}, al.Reject(al.Invalid)
	}
	return SplitDraftComparison{Status: "draft_split_comparison", Regression: r.regression, Fresh: report}, nil
}

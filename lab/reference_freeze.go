package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

// MaxReferenceArtifactBytes bounds a canonical reference draft artifact.
const MaxReferenceArtifactBytes = 64 << 10

type referenceArtifact struct {
	Schema       int             `json:"schema"`
	Type         string          `json:"type"`
	Inputs       al.Ports        `json:"inputs"`
	Outputs      al.Ports        `json:"outputs"`
	Allow        []string        `json:"allow"`
	Document     json.RawMessage `json:"document"`
	PlanHash     string          `json:"plan_sha256"`
	CatalogHash  string          `json:"catalog_sha256"`
	TraceCount   int             `json:"trace_count"`
	CheckCount   int             `json:"check_count"`
	Excluded     []splitIdentity `json:"excluded"`
	SourceInputs []string        `json:"source_inputs,omitempty"`
}

func referenceArtifactSpecs(s al.Snapshot, w referenceArtifact) (map[string]al.Spec, string, error) {
	if !draftPorts(w.Inputs) || !draftPorts(w.Outputs) || len(w.Outputs) == 0 || len(w.Allow) == 0 || len(w.Allow) > 128 || !slices.IsSorted(w.Allow) {
		return nil, "", al.Reject(al.Invalid)
	}
	byKey := make(map[string]al.Spec, len(w.Allow))
	specs := make([]al.Spec, 0, len(w.Allow))
	for _, k := range w.Allow {
		if _, exists := byKey[k]; exists || !al.ValidOperationKey(k) {
			return nil, "", al.Reject(al.Invalid)
		}
		spec, ok := s.Lookup(k)
		if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 {
			return nil, "", al.Reject(al.Denied)
		}
		byKey[k] = spec
		specs = append(specs, spec)
	}
	return byKey, Key(al.Inputs{"atoms": specs}), nil
}

func referenceArtifactTrace(w referenceArtifact) (ReferenceTrace, error) {
	var trace ReferenceTrace
	f, e := al.Parse(w.Document)
	if e != nil {
		return trace, e
	}
	if len(f.Steps) == 0 || len(f.Steps) > referenceMaxSteps || !maps.Equal(f.Inputs, w.Inputs) {
		return trace, al.Reject(al.Invalid)
	}
	// A strict JSON pass gives access to reference values without decoding
	// numbers through float64 or adding an accessor to the public AST.
	raw, e := al.Decode(w.Document)
	if e != nil {
		return trace, e
	}
	m := raw.(al.Inputs)
	bindings := func(v any) (map[string]string, error) {
		in, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		refs := make(map[string]string, len(in))
		for port, raw := range in {
			x, ok := raw.(al.Inputs)
			if !ok || len(x) != 1 {
				return nil, al.Reject(al.Invalid)
			}
			ref, ok := x["ref"].(string)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			refs[port] = ref
		}
		return refs, nil
	}
	steps := m["steps"].([]any)
	for i, step := range f.Steps {
		if step.Control != nil || len(step.Depends) != 0 {
			return trace, al.Reject(al.Invalid)
		}
		b, e := bindings(steps[i].(al.Inputs)["with"])
		if e != nil {
			return trace, e
		}
		trace.Steps = append(trace.Steps, ReferenceStep{ID: step.ID, Use: step.Use, Bindings: b})
	}
	trace.Outputs, e = bindings(m["outputs"])
	return trace, e
}

func referenceArtifactExclusions(w referenceArtifact) error {
	if w.TraceCount < 3 || w.TraceCount > referenceMaxTraces || w.CheckCount < 1 || w.CheckCount > MaxDraftCases || len(w.Excluded) != w.TraceCount+w.CheckCount {
		return al.Reject(al.Invalid)
	}
	traceFamilies, checkFamilies := map[string]bool{}, map[string]bool{}
	traces := 0
	source := map[string]bool{}
	switch w.Schema {
	case 1:
		if len(w.SourceInputs) != 0 {
			return al.Reject(al.Invalid)
		}
	case 2:
		if len(w.SourceInputs) != w.TraceCount {
			return al.Reject(al.Invalid)
		}
		for i, digest := range w.SourceInputs {
			if !validDigest(digest) || (i > 0 && w.SourceInputs[i-1] >= digest) {
				return al.Reject(al.Invalid)
			}
			source[digest] = true
		}
	default:
		return al.Reject(al.Invalid)
	}
	for i, id := range w.Excluded {
		if !validDigest(id.ID) || !validDigest(id.Family) || i > 0 && w.Excluded[i-1].ID >= id.ID {
			return al.Reject(al.Invalid)
		}
		if id.Input == "" {
			traces++
			traceFamilies[id.Family] = true
		} else {
			if !validDigest(id.Input) {
				return al.Reject(al.Invalid)
			}
			if source[id.Input] {
				return al.Reject(al.Conflict)
			}
			checkFamilies[id.Family] = true
		}
	}
	if traces != w.TraceCount || len(traceFamilies) < 3 {
		return al.Reject(al.Invalid)
	}
	for family := range traceFamilies {
		if checkFamilies[family] {
			return al.Reject(al.Conflict)
		}
	}
	return nil
}

// FreezeReferenceDraft infers and checks one pure document and publishes
// neither the document nor caller data. Record the returned digest through a
// trusted channel before examining the freshly held-out cases.
func FreezeReferenceDraft(ctx context.Context, s al.Snapshot, c DraftContract, traces []ReferenceTrace, checks []Scenario) ([]byte, string, error) {
	return freezeReferenceDraft(ctx, s, c, traces, nil, checks, false)
}

// FreezeReferenceDraftWithSourceCases binds caller-supplied typed inputs, one
// per trace (identified by case ID and family). They are not evidence of an
// actual run. Only integrity metadata is stored; input digests are not private.
func FreezeReferenceDraftWithSourceCases(ctx context.Context, s al.Snapshot, c DraftContract, traces []ReferenceTrace, sourceCases, checks []Scenario) ([]byte, string, error) {
	return freezeReferenceDraft(ctx, s, c, traces, sourceCases, checks, true)
}

func freezeReferenceDraft(ctx context.Context, s al.Snapshot, c DraftContract, traces []ReferenceTrace, sourceCases, checks []Scenario, bindSource bool) ([]byte, string, error) {
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if len(traces) > referenceMaxTraces {
		return nil, "", al.Reject(al.Limit)
	}
	g, e := newDraftGate(ctx, s, c, checks)
	if e != nil {
		return nil, "", e
	}
	c = DraftContract{Description: c.Description, Inputs: g.in, Outputs: g.out, Allow: slices.Clone(c.Allow)}
	// Copy oracle values and exclusion identities before any handler can run.
	frozenChecks := make([]Scenario, len(checks))
	for i, check := range checks {
		check.Input, check.Expected = g.cases[i].Input, g.cases[i].Expected
		frozenChecks[i] = check
	}
	var sourceInputs []string
	if bindSource {
		sourceInputs, e = referenceSourceInputs(ctx, s, c, traces, sourceCases, frozenChecks)
		if e != nil {
			return nil, "", e
		}
	}
	frozenTraces := make([]ReferenceTrace, len(traces))
	for i, trace := range traces {
		frozenTraces[i] = trace
	}
	f, report, e := InferReferenceDraft(ctx, s, c, frozenTraces, frozenChecks)
	if e != nil {
		return nil, "", e
	}
	raw, e := json.Marshal(f)
	if e != nil {
		return nil, "", al.Reject(al.Invalid)
	}
	w := referenceArtifact{Schema: 1, Type: "reference_draft", Inputs: maps.Clone(c.Inputs), Outputs: maps.Clone(c.Outputs), Allow: slices.Clone(c.Allow), Document: raw,
		PlanHash: report.PlanHash, TraceCount: len(traces), CheckCount: len(checks)}
	if bindSource {
		w.Schema, w.SourceInputs = 2, sourceInputs
	}
	slices.Sort(w.Allow)
	_, w.CatalogHash, e = referenceArtifactSpecs(s, w)
	if e != nil {
		return nil, "", e
	}
	for _, trace := range frozenTraces {
		w.Excluded = append(w.Excluded, splitIdentity{ID: Key(al.Inputs{"case_id": trace.ID}), Family: Key(al.Inputs{"family": trace.Family})})
	}
	for _, check := range frozenChecks {
		w.Excluded = append(w.Excluded, identify(check))
	}
	slices.SortFunc(w.Excluded, func(a, b splitIdentity) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	if e = referenceArtifactExclusions(w); e != nil {
		return nil, "", e
	}
	raw, e = json.Marshal(w)
	if e != nil {
		return nil, "", al.Reject(al.Invalid)
	}
	if len(raw) > MaxReferenceArtifactBytes {
		return nil, "", al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, "", al.Reject(al.Canceled)
	}
	return raw, chainDigest(raw), nil
}

type FrozenReferenceDraft struct {
	snapshot al.Snapshot
	wire     referenceArtifact
}

// OpenReferenceDraft verifies a trusted independent digest, validates the
// live catalog and reconstructs the symbolic formula before fresh case I/O.
func OpenReferenceDraft(s al.Snapshot, raw []byte, pin string) (*FrozenReferenceDraft, error) {
	if len(raw) > MaxReferenceArtifactBytes {
		return nil, al.Reject(al.Limit)
	}
	if !validDigest(pin) || chainDigest(raw) != pin {
		return nil, al.Reject(al.Conflict)
	}
	var w referenceArtifact
	if _, e := al.Decode(raw); e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	if e := json.Unmarshal(raw, &w); e != nil || (w.Schema != 1 && w.Schema != 2) || w.Type != "reference_draft" || !validDigest(w.PlanHash) || !validDigest(w.CatalogHash) {
		return nil, al.Reject(al.Invalid)
	}
	if e := referenceArtifactExclusions(w); e != nil {
		return nil, e
	}
	specs, catalog, e := referenceArtifactSpecs(s, w)
	if e != nil {
		return nil, e
	}
	if catalog != w.CatalogHash {
		return nil, al.Reject(al.Conflict)
	}
	trace, e := referenceArtifactTrace(w)
	if e != nil {
		return nil, e
	}
	f, e := referenceFormula(context.Background(), draftGate{in: w.Inputs, out: w.Outputs}, specs, trace)
	if e != nil {
		return nil, e
	}
	p, e := al.Compile(s, f)
	if e != nil {
		return nil, e
	}
	if p.Hash() != w.PlanHash || !bytes.Equal(p.Canonical(), w.Document) {
		return nil, al.Reject(al.Conflict)
	}
	canonical, e := json.Marshal(w)
	if e != nil || !bytes.Equal(canonical, raw) {
		return nil, al.Reject(al.Invalid)
	}
	return &FrozenReferenceDraft{snapshot: s, wire: w}, nil
}

// Verify checks the pinned formula only; it never creates or promotes drafts.
func (f *FrozenReferenceDraft) Verify(ctx context.Context, fresh []Scenario) (DraftReport, error) {
	if f == nil {
		return DraftReport{}, al.Reject(al.Invalid)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	c := DraftContract{Description: "frozen reference draft", Inputs: f.wire.Inputs, Outputs: f.wire.Outputs, Allow: f.wire.Allow}
	g, e := newDraftGate(ctx, f.snapshot, c, fresh)
	if e != nil {
		return DraftReport{}, e
	}
	seen := map[string]bool{}
	for i, s := range fresh {
		if len(s.Family) > 256 {
			return DraftReport{}, al.Reject(al.Limit)
		}
		if !motifLabelOK(s.ID) || !motifLabelOK(s.Family) || len(s.Allowed) != 0 || s.State != "" || !s.AsOf.IsZero() {
			return DraftReport{}, al.Reject(al.Invalid)
		}
		s.Input = g.cases[i].Input
		current := identify(s)
		if f.wire.Schema == 2 {
			if _, found := slices.BinarySearch(f.wire.SourceInputs, current.Input); found || seen[current.Input] {
				return DraftReport{}, al.Reject(al.Conflict)
			}
			seen[current.Input] = true
		}
		for _, old := range f.wire.Excluded {
			if current.ID == old.ID || current.Family == old.Family || current.Input == old.Input {
				return DraftReport{}, al.Reject(al.Conflict)
			}
		}
	}
	return g.check(ctx, f.snapshot, f.wire.Document)
}

// RequireSourceBoundPlan admits a separately pinned plan for editable
// Workspace handoff. Schema 1 lacks declared source-input fingerprints and
// cannot satisfy this stronger handoff. This is an inspection-only gate.
func (f *FrozenReferenceDraft) RequireSourceBoundPlan(pin string) error {
	if f == nil || !validDigest(pin) {
		return al.Reject(al.Invalid)
	}
	if f.wire.PlanHash != pin {
		return al.Reject(al.Conflict)
	}
	if f.wire.Schema != 2 {
		return al.Reject(al.Denied)
	}
	return nil
}

// VerifySourceBoundDocument checks fresh cases with the existing frozen
// reference verifier. Only a successful check returns a detached copy of
// the canonical proposal. It does not verify whether declared source cases
// actually executed, approve the proposal, or execute an editor sample.
func (f *FrozenReferenceDraft) VerifySourceBoundDocument(ctx context.Context, pin string, fresh []Scenario) (DraftReport, []byte, error) {
	if e := f.RequireSourceBoundPlan(pin); e != nil {
		return DraftReport{}, nil, e
	}
	report, e := f.Verify(ctx, fresh)
	if e != nil {
		return DraftReport{}, nil, e
	}
	if report.Status != "draft" || report.PlanHash != pin {
		return DraftReport{}, nil, al.Reject(al.Conflict)
	}
	if ctx.Err() != nil {
		return DraftReport{}, nil, al.Reject(al.Canceled)
	}
	return report, bytes.Clone(f.wire.Document), nil
}

package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"reflect"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

// CachePairDraft is an independent review artifact, not deployment authority.
type CachePairDraft struct {
	Schema           int    `json:"schema"`
	Status           string `json:"status"`
	SourceSHA256     string `json:"source_sha256"`
	SourcePlanSHA256 string `json:"source_plan_sha256"`
	DraftPlanSHA256  string `json:"draft_plan_sha256"`
	DraftSHA256      string `json:"draft_sha256"`
	Operation        string `json:"operation"`
	First            string `json:"first"`
	Second           string `json:"second"`
	Formula          string `json:"formula"`
}

type CachePairDraftRequest struct {
	ExpectedSource string
	ExpectedPlan   string
	First          string
	Second         string
}

// DraftCachePair uses only the stock registry. It does not accept a host
// registry, packages, execution options or cases and never runs a handler.
func DraftCachePair(ctx context.Context, document []byte, req CachePairDraftRequest) (CachePairDraft, error) {
	if ctx == nil || ctx.Err() != nil {
		if ctx == nil {
			return CachePairDraft{}, al.Reject(al.Invalid)
		}
		return CachePairDraft{}, al.Reject(al.Canceled)
	}
	return draftCachePair(ctx, std.Registry().Snapshot(), document, req)
}

func cachePairEligible(op string) bool {
	return op == "csv.decode_typed@1.0.0" || op == "object.get_int64@1.0.0"
}

func validCachePairStep(id string) bool {
	if len(id) == 0 || len(id) > 64 {
		return false
	}
	for i, b := range []byte(id) {
		letter := b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z'
		if !letter && (i == 0 || !(b >= '0' && b <= '9' || b == '_' || b == '-')) {
			return false
		}
	}
	return true
}

func draftCachePair(ctx context.Context, s al.Snapshot, document []byte, req CachePairDraftRequest) (CachePairDraft, error) {
	fail := func(code al.Code) (CachePairDraft, error) { return CachePairDraft{}, al.Reject(code) }
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if len(document) > MaxDraftBytes {
		return fail(al.Limit)
	}
	if !validDigest(req.ExpectedSource) || !validDigest(req.ExpectedPlan) ||
		!validCachePairStep(req.First) || !validCachePairStep(req.Second) || req.First == req.Second {
		return fail(al.Invalid)
	}
	document = bytes.Clone(document)
	if chainDigest(document) != req.ExpectedSource {
		return fail(al.Conflict)
	}
	f, err := al.Parse(document)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	if len(f.Steps) > draftSteps {
		return fail(al.Limit)
	}
	first, second := -1, -1
	for i, step := range f.Steps {
		if ctx.Err() != nil {
			return fail(al.Canceled)
		}
		spec, ok := s.Lookup(step.Use)
		if step.Control != nil || !(cachePairEligible(step.Use) || step.Use == "records.count@1.0.0") ||
			!ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 {
			return fail(al.Denied)
		}
		if step.ID == req.First {
			first = i
		}
		if step.ID == req.Second {
			second = i
		}
	}
	incumbent, err := al.Compile(s, f)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	if incumbent.Hash() != req.ExpectedPlan {
		return fail(al.Conflict)
	}
	if first < 0 || second <= first {
		return fail(al.Invalid)
	}
	a, b := f.Steps[first], f.Steps[second]
	if a.Use != b.Use || !reflect.DeepEqual(a.With, b.With) {
		return fail(al.Invalid)
	}
	if !cachePairEligible(a.Use) {
		return fail(al.Denied)
	}
	if err := incumbent.RequirePure(); err != nil {
		return fail(al.CodeOf(err))
	}
	originalA, err := json.Marshal(a.With)
	if err != nil {
		return fail(al.Failed)
	}
	originalB, err := json.Marshal(b.With)
	if err != nil || !bytes.Equal(originalA, originalB) {
		return fail(al.Invalid)
	}
	for _, i := range []int{first, second} {
		f.Steps[i].Control = &al.Control{Op: "cache"}
	}
	updated, err := al.Compile(s, f)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	if err := updated.RequirePure(); err != nil {
		return fail(al.CodeOf(err))
	}
	if updated.Hash() == incumbent.Hash() || !maps.Equal(incumbent.Inputs(), updated.Inputs()) ||
		!maps.Equal(incumbent.Outputs(), updated.Outputs()) {
		return fail(al.Conflict)
	}
	raw := updated.Canonical()
	if len(raw) > MaxDraftBytes {
		return fail(al.Limit)
	}
	roundtrip, err := al.Parse(raw)
	if err != nil || !reflect.DeepEqual(roundtrip, f) {
		return fail(al.Failed)
	}
	// Prove that stripping exactly the two added cache controls yields the
	// incumbent canonical document including every argument/edge/terminal.
	for _, i := range []int{first, second} {
		roundtrip.Steps[i].Control = nil
	}
	restored, err := json.Marshal(roundtrip)
	if err != nil || !bytes.Equal(restored, incumbent.Canonical()) {
		return fail(al.Failed)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return CachePairDraft{Schema: 1, Status: "review_only", SourceSHA256: req.ExpectedSource,
		SourcePlanSHA256: req.ExpectedPlan, DraftPlanSHA256: updated.Hash(), DraftSHA256: chainDigest(raw),
		Operation: a.Use, First: a.ID, Second: b.ID, Formula: string(raw)}, nil
}

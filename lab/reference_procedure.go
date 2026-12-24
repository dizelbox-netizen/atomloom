package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

// The capsule is an explicit local reusable candidate, not a signature,
// automatic installation, or proof that its author actually ran fresh cases.
const MaxReferenceProcedureBytes = 80 << 10
const MaxReferenceProcedureFreshBytes = 1 << 20

type referenceProcedureWire struct {
	Schema          int             `json:"schema"`
	Type            string          `json:"type"`
	ID              string          `json:"id"`
	Version         string          `json:"version"`
	ReferenceSHA256 string          `json:"reference_sha256"`
	PlanSHA256      string          `json:"plan_sha256"`
	CatalogSHA256   string          `json:"catalog_sha256"`
	FreshSHA256     string          `json:"fresh_sha256"`
	FreshCases      int             `json:"fresh_cases"`
	Reference       json.RawMessage `json:"reference"`
}

type ReferenceProcedure struct {
	wire   referenceProcedureWire
	pin    string
	frozen *FrozenReferenceDraft
}

type ReferenceProcedureIdentity struct {
	Schema          int             `json:"schema"`
	Status          string          `json:"status"`
	ID              string          `json:"id"`
	Version         string          `json:"version"`
	ProcedureSHA256 string          `json:"procedure_sha256"`
	ReferenceSHA256 string          `json:"reference_sha256"`
	PlanSHA256      string          `json:"plan_sha256"`
	CatalogSHA256   string          `json:"catalog_sha256"`
	FreshSHA256     string          `json:"fresh_sha256"`
	FreshCases      int             `json:"fresh_cases"`
	Inputs          al.Ports        `json:"inputs"`
	Outputs         al.Ports        `json:"outputs"`
	Document        json.RawMessage `json:"document"`
}

func ValidReferenceProcedureIdentity(id, version string) bool {
	return len(id) > 0 && len(id) <= 64 && !strings.Contains(id, ".") && len(version) <= 29 && al.ValidOperationKey(id+"@"+version)
}

// PrepareProcedure performs the existing source-bound fresh check exactly
// once, on the explicit raw pinned fresh examples (2..64). The frozen
// reference must already have passed independently pinned OpenReferenceDraft.
// The caller still independently reviews and retains the returned capsule pin.
func (f *FrozenReferenceDraft) PrepareProcedure(ctx context.Context, referencePin, planPin, id, version string, freshRaw []byte, freshPin string) ([]byte, string, error) {
	fail := func(c al.Code) ([]byte, string, error) { return nil, "", al.Reject(c) }
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if !ValidReferenceProcedureIdentity(id, version) || !validDigest(referencePin) || !validDigest(freshPin) {
		return fail(al.Invalid)
	}
	if e := f.RequireSourceBoundPlan(planPin); e != nil {
		return nil, "", e
	}
	raw, e := json.Marshal(f.wire)
	if e != nil {
		return fail(al.Invalid)
	}
	if chainDigest(raw) != referencePin {
		return fail(al.Conflict)
	}
	if len(freshRaw) > MaxReferenceProcedureFreshBytes {
		return fail(al.Limit)
	}
	freshRaw = bytes.Clone(freshRaw)
	if chainDigest(freshRaw) != freshPin {
		return fail(al.Conflict)
	}
	examples, e := decodeReceiptHoldout(freshRaw, MaxDraftCases)
	if e != nil {
		return nil, "", e
	}
	report, document, e := f.VerifySourceBoundDocument(ctx, planPin, examples)
	if e != nil {
		return nil, "", e
	}
	if report.Cases != len(examples) || !bytes.Equal(document, f.wire.Document) {
		return fail(al.Conflict)
	}
	w := referenceProcedureWire{1, "reference_procedure", id, version, referencePin, planPin, f.wire.CatalogHash, freshPin, report.Cases, raw}
	b, e := json.Marshal(w)
	if e != nil {
		return fail(al.Invalid)
	}
	if len(b) > MaxReferenceProcedureBytes {
		return fail(al.Limit)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return b, chainDigest(b), nil
}

// OpenReferenceProcedure checks an independently retained digest, canonical
// closed bytes, and the nested frozen reference against current stock
// descriptor catalog and externally supplied semantic plan pin. It never
// reads fresh examples or runs any handlers.
func OpenReferenceProcedure(ctx context.Context, s al.Snapshot, raw []byte, pin, planPin string) (*ReferenceProcedure, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(raw) > MaxReferenceProcedureBytes {
		return nil, al.Reject(al.Limit)
	}
	if !validDigest(pin) || !validDigest(planPin) {
		return nil, al.Reject(al.Invalid)
	}
	raw = bytes.Clone(raw)
	if chainDigest(raw) != pin {
		return nil, al.Reject(al.Conflict)
	}
	if _, e := al.Decode(raw); e != nil {
		return nil, e
	}
	var w referenceProcedureWire
	if e := json.Unmarshal(raw, &w); e != nil || w.Schema != 1 || w.Type != "reference_procedure" || !ValidReferenceProcedureIdentity(w.ID, w.Version) || !validDigest(w.ReferenceSHA256) || !validDigest(w.PlanSHA256) || !validDigest(w.CatalogSHA256) || !validDigest(w.FreshSHA256) || w.FreshCases < 2 || w.FreshCases > MaxDraftCases {
		return nil, al.Reject(al.Invalid)
	}
	canonical, e := json.Marshal(w)
	if e != nil || !bytes.Equal(canonical, raw) {
		return nil, al.Reject(al.Invalid)
	}
	if w.PlanSHA256 != planPin {
		return nil, al.Reject(al.Conflict)
	}
	frozen, e := OpenReferenceDraft(s, w.Reference, w.ReferenceSHA256)
	if e != nil {
		return nil, e
	}
	if e = frozen.RequireSourceBoundPlan(planPin); e != nil {
		return nil, e
	}
	if frozen.wire.CatalogHash != w.CatalogSHA256 {
		return nil, al.Reject(al.Conflict)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return &ReferenceProcedure{w, pin, frozen}, nil
}

// Identity returns detached metadata and an editable document, not raw source
// cases or a claim that this candidate is safe on arbitrary unseen inputs.
func (p *ReferenceProcedure) Identity() (ReferenceProcedureIdentity, error) {
	if p == nil || p.frozen == nil {
		return ReferenceProcedureIdentity{}, al.Reject(al.Invalid)
	}
	w := p.wire
	f := p.frozen.wire
	return ReferenceProcedureIdentity{1, "pinned_reference_procedure", w.ID, w.Version, p.pin, w.ReferenceSHA256, w.PlanSHA256, w.CatalogSHA256, w.FreshSHA256, w.FreshCases, maps.Clone(f.Inputs), maps.Clone(f.Outputs), bytes.Clone(f.Document)}, nil
}

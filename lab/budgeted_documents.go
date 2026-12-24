package lab

import (
	"context"
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

// Budgeted scored experiments accept only native flat JSON or a self-contained
// portable JSON bundle. Other Lab profiles retain their existing flat policy.
// A bundle carries no file, registry, pack, network or permission import.
func parseBudgetedDocument(raw []byte) (textdsl.Bundle, bool, error) {
	var zero textdsl.Bundle
	if len(raw) > MaxDraftBytes {
		return zero, false, al.Reject(al.Limit)
	}
	// Decode first: malformed JSON, duplicate keys and inexact numeric tokens
	// may never be disguised as an unrecognized bundle or a flat formula.
	v, e := al.Decode(raw)
	if e != nil {
		return zero, false, al.Reject(al.CodeOf(e))
	}
	m, ok := v.(al.Inputs)
	if !ok {
		return zero, false, al.Reject(al.Invalid)
	}
	_, entry := m["entry"]
	_, defs := m["definitions"]
	if !entry && !defs {
		return zero, false, nil
	}
	if e = CheckExperimentScalarJSON(raw); e != nil {
		return zero, true, e
	}
	b, recognized, e := textdsl.ParseBundleDocumentJSON(raw)
	if e != nil {
		return zero, true, al.Reject(al.CodeOf(e))
	}
	if !recognized {
		return zero, true, al.Reject(al.Invalid)
	}
	if len(b.Definitions) > 24 {
		return zero, true, al.Reject(al.Limit)
	}
	count := len(b.Entry.Steps) + 1
	if len(b.Entry.Steps) > draftSteps {
		return zero, true, al.Reject(al.Limit)
	}
	for _, f := range b.Definitions {
		if len(f.Steps) > draftSteps {
			return zero, true, al.Reject(al.Limit)
		}
		count += len(f.Steps) + 1
		if count > 1024 {
			return zero, true, al.Reject(al.Limit)
		}
	}
	return b, true, nil
}

// ValidateBudgetedExperimentDocument validates the structural JSON format for
// explicit project import; the caller still must run the typed pure gate.
// This is never an authorization or execution method.
func ValidateBudgetedExperimentDocument(raw []byte) error {
	_, bundle, e := parseBudgetedDocument(raw)
	if e != nil {
		return e
	}
	if !bundle {
		_, e = al.Parse(raw)
	}
	return e
}

func (g draftGate) compileBudgetedDocument(ctx context.Context, s al.Snapshot, raw []byte) (*al.Plan, error) {
	fail := func(e error) (*al.Plan, error) { return nil, al.Reject(al.CodeOf(e)) }
	if ctx == nil {
		return fail(al.Reject(al.Invalid))
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	b, recognized, e := parseBudgetedDocument(raw)
	if e != nil {
		return fail(e)
	}
	if !recognized {
		// Preserve flat policy, exact plan identity and canonical artifact bytes.
		return g.compile(ctx, s, raw)
	}
	allowed := func(key string) bool {
		if _, ok := b.Definitions[key]; ok {
			return true
		}
		return g.allow[key]
	}
	validate := func(f al.Formula) error {
		for _, step := range f.Steps {
			if !allowed(step.Use) {
				return al.Reject(al.Denied)
			}
			if step.Control != nil {
				for _, alt := range step.Control.Cases {
					if !allowed(alt) {
						return al.Reject(al.Denied)
					}
				}
			}
		}
		return nil
	}
	// All supplied definitions, including unreachable ones, must use only
	// declared local keys or explicit allowed pure native snapshot operations.
	// Bundle.Compiler rejects shadowing any established snapshot operation.
	c, e := b.Compiler(al.Compiler{Atoms: s})
	if e != nil {
		return fail(e)
	}
	if e = validate(b.Entry); e != nil {
		return fail(e)
	}
	for _, key := range slices.Sorted(maps.Keys(b.Definitions)) {
		if ctx.Err() != nil {
			return fail(al.Reject(al.Canceled))
		}
		f := b.Definitions[key]
		if e = validate(f); e != nil {
			return fail(e)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(b.Definitions)) {
		if ctx.Err() != nil {
			return fail(al.Reject(al.Canceled))
		}
		p, e := c.Compile(b.Definitions[key])
		if e != nil {
			return fail(e)
		}
		if e = p.RequirePure(); e != nil {
			return fail(e)
		}
	}
	p, e := c.Compile(b.Entry)
	if e != nil {
		return fail(e)
	}
	if e = p.RequirePure(); e != nil {
		return fail(e)
	}
	if !maps.Equal(p.Inputs(), g.in) || !maps.Equal(p.Explain().Outputs, g.out) {
		return fail(al.Reject(al.Invalid))
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	return p, nil
}

// CompileBudgetedExperimentDocument is the same compile-only typed candidate
// gate used by selection and frozen reopen. It may be used by Studio Inspect.
func CompileBudgetedExperimentDocument(ctx context.Context, s al.Snapshot, contract DraftContract, raw []byte) (*al.Plan, error) {
	if ctx == nil {
		return nil, al.Reject(al.Invalid)
	}
	g, e := newDraftContractGate(ctx, s, contract)
	if e != nil {
		return nil, e
	}
	return g.compileBudgetedDocument(ctx, s, raw)
}

// CompileBudgetedExperimentScorer applies the same exact Object,Object->Int
// scorer contract and independently supplied semantic plan hash.
func CompileBudgetedExperimentScorer(ctx context.Context, s al.Snapshot, spec ExperimentScorer, raw []byte) (*al.Plan, error) {
	p, e := CompileBudgetedExperimentDocument(ctx, s, DraftContract{
		Description: "Exact integer scoring of actual and expected outputs",
		Inputs:      al.Ports{"actual": al.Object, "expected": al.Object}, Outputs: al.Ports{"score": al.Int}, Allow: spec.Allow,
	}, raw)
	if e != nil {
		return nil, e
	}
	if p.Hash() != spec.PlanSHA256 {
		return nil, al.Reject(al.Conflict)
	}
	return p, nil
}

// PortableJSON includes every resolved nested definition needed by the
// frozen plan. It returns the identical legacy Canonical bytes for flat
// plans. Unused supplied definitions were checked before selection but are
// not part of the executable frozen plan. Reopen requires this exact form.
func budgetedPortable(p *al.Plan) ([]byte, error) {
	raw, e := p.PortableJSON()
	if e != nil {
		return nil, e
	}
	if len(raw) > MaxDraftBytes {
		return nil, al.Reject(al.Limit)
	}
	return raw, nil
}

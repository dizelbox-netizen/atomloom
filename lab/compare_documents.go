package lab

import (
	"context"
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

// Only paired replay accepts authored text and bundles. Other Lab APIs may store a
// flat canonical formula and must not discard nested definitions silently.
func (g draftGate) compileComparedDocument(ctx context.Context, atoms al.Snapshot, raw []byte) (*al.Plan, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(raw) > MaxDraftBytes {
		return nil, al.Reject(al.Limit)
	}
	var bundle textdsl.Bundle
	var recognized bool
	var err error
	if textdsl.IsBundle(raw) {
		recognized = true
		bundle, err = textdsl.ParseBundle(raw)
	} else if textdsl.IsTextDocument(raw) {
		f, e := textdsl.Parse(raw)
		if e != nil {
			return nil, al.Reject(al.CodeOf(e))
		}
		return g.compileParsed(atoms, f)
	} else {
		bundle, recognized, err = textdsl.ParseBundleDocumentJSON(raw)
	}
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	if !recognized {
		return g.compile(ctx, atoms, raw)
	}
	allowed := func(key string) bool {
		if _, ok := bundle.Definitions[key]; ok {
			return true
		}
		return g.allow[key]
	}
	count := 0
	validate := func(f al.Formula) error {
		count += len(f.Steps) + 1
		if count > draftSteps {
			return al.Reject(al.Limit)
		}
		for _, s := range f.Steps {
			if !allowed(s.Use) {
				return al.Reject(al.Denied)
			}
			if s.Control != nil {
				for _, alt := range s.Control.Cases {
					if !allowed(alt) {
						return al.Reject(al.Denied)
					}
				}
			}
		}
		return nil
	}
	if e := validate(bundle.Entry); e != nil {
		return nil, e
	}
	for _, key := range slices.Sorted(maps.Keys(bundle.Definitions)) {
		f := bundle.Definitions[key]
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if e := validate(f); e != nil {
			return nil, e
		}
	}
	p, err := bundle.Compile(al.Compiler{Atoms: atoms})
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	if !maps.Equal(p.Inputs(), g.in) || !maps.Equal(p.Explain().Outputs, g.out) {
		return nil, al.Reject(al.Invalid)
	}
	return p, nil
}

package textdsl

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	al "github.com/dizelbox-netizen/atomloom"
)

const MaxDefinitionContractBytes = 256 << 10

// DefinitionContract contains typed metadata, not source or sample values.
type DefinitionContract struct {
	Schema      int                `json:"schema"`
	BundleSHA   string             `json:"bundle_sha256"`
	EntryPlan   string             `json:"entry_plan_sha256"`
	Operation   string             `json:"operation"`
	Contract    al.FormulaContract `json:"contract"`
}

// InspectDefinitionContract compiles one exact declared definition in the
// stock bundle closure without dispatch. The supplied pins identify, not approve.
func InspectDefinitionContract(ctx context.Context, atoms al.Snapshot, raw []byte, expectedBundle, expectedEntry, operation string) (DefinitionContract, error) {
	refuse := func(code al.Code) (DefinitionContract, error) { return DefinitionContract{}, al.Reject(code) }
	if ctx == nil || !validOutputDraftPin(expectedBundle) || !validOutputDraftPin(expectedEntry) || !al.ValidOperationKey(operation) {
		return refuse(al.Invalid)
	}
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	if len(raw) > MaxDefinitionContractBytes {
		return refuse(al.Limit)
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != expectedBundle {
		return refuse(al.Conflict)
	}
	base := al.Compiler{Atoms: atoms}
	entry, selected, err := compileReviewedDefinition(ctx, base, raw, expectedEntry, operation)
	if err != nil {
		return refuse(al.CodeOf(err))
	}
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	return DefinitionContract{
		Schema: 1, BundleSHA: expectedBundle, EntryPlan: entry.Hash(), Operation: operation,
		Contract: selected.Contract(),
	}, nil
}

// The selected operation must be declared in this bundle. Never look it up
// in the stock registry or detach/render a new source to discover its plan.
func compileReviewedDefinition(ctx context.Context, base al.Compiler, raw []byte, expectedEntry, operation string) (*al.Plan, *al.Plan, error) {
	b, err := ParseBundle(raw)
	if err != nil {
		return nil, nil, err
	}
	entry, err := b.Compile(base)
	if err != nil {
		return nil, nil, err
	}
	if err = entry.RequirePure(); err != nil {
		return nil, nil, err
	}
	if entry.Hash() != expectedEntry {
		return nil, nil, al.Reject(al.Conflict)
	}
	if ctx.Err() != nil {
		return nil, nil, al.Reject(al.Canceled)
	}
	f, exists := b.Definitions[operation]
	if !exists {
		return nil, nil, al.Reject(al.Invalid)
	}
	local, err := b.Compiler(base)
	if err != nil {
		return nil, nil, err
	}
	selected, err := local.Compile(f)
	if err != nil {
		return nil, nil, err
	}
	if err = selected.RequirePure(); err != nil {
		return nil, nil, err
	}
	return entry, selected, nil
}

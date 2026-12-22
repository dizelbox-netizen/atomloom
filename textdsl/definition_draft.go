package textdsl

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	al "github.com/dizelbox-netizen/atomloom"
)

// DefinitionDraftRequest pins the original authored document, its entry plan,
// and one exact named definition's independently reviewed plan.
type DefinitionDraftRequest struct {
	ExpectedSource     string
	ExpectedEntry      string
	Operation          string
	ExpectedDefinition string
}

// DefinitionDraft contains editable source only. It preserves the selected
// definition's literals and name, not original comments or discarded siblings.
type DefinitionDraft struct {
	Formula        string `json:"formula"`
	Operation      string `json:"operation"`
	SourceSHA256   string `json:"source_sha256"`
	EntryPlan      string `json:"entry_plan_sha256"`
	DefinitionPlan string `json:"definition_plan_sha256"`
}

const maxDefinitionDraftBytes = 256 << 10

// DeriveDefinitionDraft validates the complete original authored bundle and
// detaches one pure definition and its compiler-resolved helper closure. It
// recompiles the rendered draft with only the supplied atoms; no atom executes.
func DeriveDefinitionDraft(ctx context.Context, atoms al.Snapshot, raw []byte, req DefinitionDraftRequest) (DefinitionDraft, error) {
	refuse := func(code al.Code) (DefinitionDraft, error) { return DefinitionDraft{}, al.Reject(code) }
	if ctx == nil || !validOutputDraftPin(req.ExpectedSource) || !validOutputDraftPin(req.ExpectedEntry) ||
		!validOutputDraftPin(req.ExpectedDefinition) || !al.ValidOperationKey(req.Operation) {
		return refuse(al.Invalid)
	}
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	if len(raw) > MaxBytes {
		return refuse(al.Limit)
	}
	digest := sha256.Sum256(raw)
	if hex.EncodeToString(digest[:]) != req.ExpectedSource {
		return refuse(al.Conflict)
	}
	base := al.Compiler{Atoms: atoms}
	entry, selected, err := compileReviewedDefinition(ctx, base, raw, req.ExpectedEntry, req.Operation)
	if err != nil {
		return refuse(al.CodeOf(err))
	}
	if selected.Hash() != req.ExpectedDefinition {
		return refuse(al.Conflict)
	}
	transport, err := selected.PortableJSON()
	if err != nil {
		return refuse(al.CodeOf(err))
	}
	source, err := RenderDocumentJSON(transport)
	if err != nil {
		return refuse(al.CodeOf(err))
	}
	if len(source) > maxDefinitionDraftBytes {
		return refuse(al.Limit)
	}
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	roundTrip, err := CompileWorkflowDocument(source, base)
	if err != nil {
		return refuse(al.CodeOf(err))
	}
	if err = roundTrip.RequirePure(); err != nil {
		return refuse(al.CodeOf(err))
	}
	if roundTrip.Hash() != selected.Hash() || !roundTrip.MatchesInterface(selected.Inputs(), selected.Outputs()) {
		return refuse(al.Conflict)
	}
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	return DefinitionDraft{
		Formula: string(source), Operation: req.Operation, SourceSHA256: req.ExpectedSource,
		EntryPlan: entry.Hash(), DefinitionPlan: selected.Hash(),
	}, nil
}

package textdsl

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	al "github.com/dizelbox-netizen/atomloom"
)

const MaxDefinitionImportBytes = 256 << 10

// DefinitionImportRequest pins two exact authored documents and the respective
// destination entry and standalone definition plans. Operation is caller-owned.
type DefinitionImportRequest struct {
	ExpectedBundle     string
	ExpectedEntry      string
	ExpectedSource     string
	ExpectedDefinition string
	Operation          string
}

// DefinitionImport is editable source, not an installation or a dispatch receipt.
type DefinitionImport struct {
	Formula          string `json:"formula"`
	Operation        string `json:"operation"`
	BundleSHA256     string `json:"bundle_sha256"`
	SourceSHA256     string `json:"source_sha256"`
	EntryPlan        string `json:"entry_plan_sha256"`
	DefinitionPlan   string `json:"definition_plan_sha256"`
}

// ImportDefinitionDraft appends one standalone pure flat definition. Existing
// destination bytes are preserved as an exact prefix and its entry is unchanged.
func ImportDefinitionDraft(ctx context.Context, atoms al.Snapshot, destination, source []byte, req DefinitionImportRequest) (DefinitionImport, error) {
	reject := func(code al.Code) (DefinitionImport, error) { return DefinitionImport{}, al.Reject(code) }
	if ctx == nil || !validOutputDraftPin(req.ExpectedBundle) || !validOutputDraftPin(req.ExpectedEntry) ||
		!validOutputDraftPin(req.ExpectedSource) || !validOutputDraftPin(req.ExpectedDefinition) ||
		!al.ValidOperationKey(req.Operation) {
		return reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return reject(al.Canceled)
	}
	if len(destination) > MaxDefinitionImportBytes || len(source) > MaxDefinitionImportBytes {
		return reject(al.Limit)
	}
	bundleSHA, sourceSHA := sha256.Sum256(destination), sha256.Sum256(source)
	if hex.EncodeToString(bundleSHA[:]) != req.ExpectedBundle || hex.EncodeToString(sourceSHA[:]) != req.ExpectedSource {
		return reject(al.Conflict)
	}
	if IsBundle(source) {
		return reject(al.Denied)
	}
	b, err := ParseBundle(destination)
	if err != nil {
		return reject(al.CodeOf(err))
	}
	if _, exists := b.Definitions[req.Operation]; exists {
		return reject(al.Conflict)
	}
	if _, exists := atoms.Lookup(req.Operation); exists {
		return reject(al.Conflict)
	}

	base := al.Compiler{Atoms: atoms}
	entry, err := b.Compile(base)
	if err != nil {
		return reject(al.CodeOf(err))
	}
	if err = entry.RequirePure(); err != nil {
		return reject(al.CodeOf(err))
	}
	if entry.Hash() != req.ExpectedEntry {
		return reject(al.Conflict)
	}
	if ctx.Err() != nil {
		return reject(al.Canceled)
	}
	f, err := Parse(source)
	if err != nil {
		return reject(al.CodeOf(err))
	}
	definition, err := base.Compile(f)
	if err != nil {
		return reject(al.CodeOf(err))
	}
	if err = definition.RequirePure(); err != nil {
		return reject(al.CodeOf(err))
	}
	if definition.Hash() != req.ExpectedDefinition {
		return reject(al.Conflict)
	}

	// Both separators terminate any trailing line comment before new syntax.
	header, footer := "\ndef "+req.Operation+" {\n", "\n}\n"
	size := len(destination) + len(header) + len(source) + len(footer)
	if size > MaxDefinitionImportBytes {
		return reject(al.Limit)
	}
	updated := make([]byte, 0, size)
	updated = append(updated, destination...)
	updated = append(updated, header...)
	updated = append(updated, source...)
	updated = append(updated, footer...)
	if ctx.Err() != nil {
		return reject(al.Canceled)
	}
	added, err := ParseBundle(updated)
	if err != nil {
		return reject(al.CodeOf(err))
	}
	addedEntry, err := added.Compile(base)
	if err != nil {
		return reject(al.CodeOf(err))
	}
	if err = addedEntry.RequirePure(); err != nil {
		return reject(al.CodeOf(err))
	}
	if addedEntry.Hash() != entry.Hash() || !addedEntry.MatchesInterface(entry.Inputs(), entry.Outputs()) {
		return reject(al.Conflict)
	}
	local, err := added.Compiler(base)
	if err != nil {
		return reject(al.CodeOf(err))
	}
	imported, exists := added.Definitions[req.Operation]
	if !exists || len(added.Definitions) != len(b.Definitions)+1 {
		return reject(al.Conflict)
	}
	p, err := local.Compile(imported)
	if err != nil {
		return reject(al.CodeOf(err))
	}
	if err = p.RequirePure(); err != nil {
		return reject(al.CodeOf(err))
	}
	if p.Hash() != definition.Hash() || !p.MatchesInterface(definition.Inputs(), definition.Outputs()) {
		return reject(al.Conflict)
	}
	if ctx.Err() != nil {
		return reject(al.Canceled)
	}
	return DefinitionImport{Formula: string(updated), Operation: req.Operation, BundleSHA256: req.ExpectedBundle,
		SourceSHA256: req.ExpectedSource, EntryPlan: entry.Hash(), DefinitionPlan: definition.Hash()}, nil
}

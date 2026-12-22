package textdsl

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"

	al "github.com/dizelbox-netizen/atomloom"
)

// ImportDefinitionBundle appends a reviewed authored entry as one operation
// along with its exact statically reached helper definitions. It does not
// replace, recalculate, rename or identify an existing definition by similarity.
func ImportDefinitionBundle(ctx context.Context, atoms al.Snapshot, destination, source []byte, req DefinitionImportRequest) (DefinitionImport, error) {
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
	if !IsBundle(source) {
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
	from, err := ParseBundle(source)
	if err != nil {
		return reject(al.CodeOf(err))
	}
	if len(from.Definitions) == 0 {
		return reject(al.Denied)
	}
	for key := range from.Definitions {
		if key == req.Operation {
			return reject(al.Conflict)
		}
		if _, exists := b.Definitions[key]; exists {
			return reject(al.Conflict)
		}
		if _, exists := atoms.Lookup(key); exists {
			return reject(al.Conflict)
		}
	}
	definition, err := from.Compile(base)
	if err != nil {
		return reject(al.CodeOf(err))
	}
	if err = definition.RequirePure(); err != nil {
		return reject(al.CodeOf(err))
	}
	if definition.Hash() != req.ExpectedDefinition {
		return reject(al.Conflict)
	}

	portable, err := definition.PortableJSON()
	if err != nil {
		return reject(al.CodeOf(err))
	}
	reachable, bundled, err := ParseBundleDocumentJSON(portable)
	if err != nil {
		return reject(al.CodeOf(err))
	}
	if !bundled || len(reachable.Definitions) != len(from.Definitions) {
		return reject(al.Denied)
	}
	for key := range from.Definitions {
		if _, exists := reachable.Definitions[key]; !exists {
			return reject(al.Denied)
		}
	}

	// The source parser has authenticated the declaration spans. The two
	// separators isolate any trailing line comment in the original documents.
	appendDefinition := func(out []byte, key string, body []byte) ([]byte, bool) {
		header, footer := "\ndef "+key+" {\n", "\n}\n"
		if len(out)+len(header)+len(body)+len(footer) > MaxDefinitionImportBytes {
			return nil, false
		}
		out = append(out, header...)
		out = append(out, body...)
		out = append(out, footer...)
		return out, true
	}
	updated := append([]byte(nil), destination...)
	for _, decl := range from.Declarations {
		key := decl.Key
		if key == "" {
			key = req.Operation
		}
		var fits bool
		updated, fits = appendDefinition(updated, key, source[decl.Start:decl.End])
		if !fits {
			return reject(al.Limit)
		}
	}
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
	if !exists || len(added.Definitions) != len(b.Definitions)+len(from.Definitions)+1 {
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
	exact, err := p.PortableJSON()
	if err != nil {
		return reject(al.CodeOf(err))
	}
	if !bytes.Equal(exact, portable) {
		return reject(al.Conflict)
	}
	if ctx.Err() != nil {
		return reject(al.Canceled)
	}
	return DefinitionImport{Formula: string(updated), Operation: req.Operation, BundleSHA256: req.ExpectedBundle,
		SourceSHA256: req.ExpectedSource, EntryPlan: entry.Hash(), DefinitionPlan: definition.Hash()}, nil
}

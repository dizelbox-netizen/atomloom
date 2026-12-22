package studio

import (
	"encoding/json"
	"net/http"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

// prepareDefinitionImport returns detached editable source; no editor mutation or dispatch.
func (wb *local) prepareDefinitionImport(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) { definitionImportError(w, status, code) }
	if !definitionImportOrigin(r, deny) {
		return
	}
	bundle, bundleOK := m["bundle"].(string)
	source, sourceOK := m["definition"].(string)
	bundlePin, bundlePinOK := m["expected_bundle"].(string)
	entry, entryOK := m["expected_entry"].(string)
	sourcePin, sourcePinOK := m["expected_source"].(string)
	child, childOK := m["expected_definition"].(string)
	op, opOK := m["operation"].(string)
	action, _ := m["action"].(string)
	if len(m) != 8 || (action != "prepare_definition_import" && action != "prepare_definition_import_bundle") ||
		!bundleOK || !sourceOK ||
		!bundlePinOK || !entryOK || !sourcePinOK || !childOK || !opOK ||
		!labSplitPin(bundlePin) || !labSplitPin(entry) || !labSplitPin(sourcePin) || !labSplitPin(child) || !al.ValidOperationKey(op) {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	ctx := r.Context()
	if ctx.Err() != nil {
		deny(http.StatusUnprocessableEntity, al.Canceled)
		return
	}
	if len(bundle) > maxFormula || len(source) > maxFormula {
		deny(http.StatusRequestEntityTooLarge, al.Limit)
		return
	}
	// The browser textarea normalizes CR or CRLF to LF; never accept an
	// editor draft whose verified bytes could change when applied.
	if strings.ContainsRune(bundle, '\r') || strings.ContainsRune(source, '\r') {
		deny(http.StatusUnprocessableEntity, al.Invalid)
		return
	}
	importDraft := textdsl.ImportDefinitionDraft
	if action == "prepare_definition_import_bundle" {
		importDraft = textdsl.ImportDefinitionBundle
	}
	draft, err := importDraft(ctx, wb.snapshot, []byte(bundle), []byte(source), textdsl.DefinitionImportRequest{
		ExpectedBundle: bundlePin, ExpectedEntry: entry, ExpectedSource: sourcePin, ExpectedDefinition: child, Operation: op,
	})
	if err != nil {
		deny(http.StatusUnprocessableEntity, al.CodeOf(err))
		return
	}
	newBundle, err := textdsl.ParseBundle([]byte(draft.Formula))
	if err != nil || !definitionDraftBundleFits(newBundle) {
		deny(http.StatusUnprocessableEntity, al.Limit)
		return
	}
	wire, err := json.Marshal(draft)
	if err != nil {
		deny(http.StatusInternalServerError, al.Failed)
		return
	}
	if len(wire) > maxResponse {
		deny(http.StatusUnprocessableEntity, al.Limit)
		return
	}
	if ctx.Err() != nil {
		deny(http.StatusUnprocessableEntity, al.Canceled)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(wire)
}

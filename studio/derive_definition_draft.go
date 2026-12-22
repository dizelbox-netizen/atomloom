package studio

import (
	"encoding/json"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func definitionDraftBundleFits(b textdsl.Bundle) bool {
	if len(b.Entry.Steps) > maxSteps {
		return false
	}
	for _, f := range b.Definitions {
		if len(f.Steps) > maxSteps {
			return false
		}
	}
	return true
}

func (wb *local) deriveDefinitionDraft(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(al.Inputs{"error": al.Inputs{"code": code}})
	}
	if r.Method != http.MethodPost || r.URL.Path != "/api/authoring" ||
		r.URL.EscapedPath() != "/api/authoring" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	if origins := r.Header.Values("Origin"); len(origins) != 1 || origins[0] != "http://"+r.Host {
		deny(http.StatusForbidden, al.Denied)
		return
	}
	source, sourceOK := m["formula"].(string)
	rawPin, rawOK := m["expected_source"].(string)
	entryPin, entryOK := m["expected_entry"].(string)
	definitionPin, definitionOK := m["expected_definition"].(string)
	operation, operationOK := m["operation"].(string)
	if len(m) != 6 || m["action"] != "derive_definition_draft" || !sourceOK || !rawOK || !entryOK ||
		!definitionOK || !operationOK || !labSplitPin(rawPin) || !labSplitPin(entryPin) ||
		!labSplitPin(definitionPin) || !al.ValidOperationKey(operation) {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	ctx := r.Context()
	if ctx.Err() != nil {
		deny(http.StatusUnprocessableEntity, al.Canceled)
		return
	}
	if len(source) > maxFormula {
		deny(http.StatusRequestEntityTooLarge, al.Limit)
		return
	}
	if visualBundleIdentity(source) != rawPin {
		deny(http.StatusUnprocessableEntity, al.Conflict)
		return
	}
	raw := []byte(source)
	bundle, err := textdsl.ParseBundle(raw)
	if err != nil {
		deny(http.StatusUnprocessableEntity, al.CodeOf(err))
		return
	}
	if !definitionDraftBundleFits(bundle) {
		deny(http.StatusUnprocessableEntity, al.Limit)
		return
	}
	draft, err := textdsl.DeriveDefinitionDraft(ctx, wb.snapshot, raw, textdsl.DefinitionDraftRequest{
		ExpectedSource: rawPin, ExpectedEntry: entryPin, Operation: operation, ExpectedDefinition: definitionPin,
	})
	if err != nil {
		deny(http.StatusUnprocessableEntity, al.CodeOf(err))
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

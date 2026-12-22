package studio

import (
	"encoding/json"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

// deriveOutputDraft only accepts the exact authored source and its two pins.
// It neither takes sample inputs nor executes, saves or publishes a draft.
func (wb *local) deriveOutputDraft(w http.ResponseWriter, r *http.Request, m al.Inputs) {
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
	sourcePin, sourcePinOK := m["expected_source"].(string)
	planPin, planPinOK := m["expected_plan"].(string)
	output, outputOK := m["output"].(string)
	name, nameOK := m["name"].(string)
	if len(m) != 6 || m["action"] != "derive_output_draft" || !sourceOK || !sourcePinOK || !planPinOK ||
		!outputOK || !nameOK || !labSplitPin(sourcePin) || !labSplitPin(planPin) ||
		!authorID.MatchString(output) || !authorID.MatchString(name) {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	if len(source) > maxFormula {
		deny(http.StatusRequestEntityTooLarge, al.Limit)
		return
	}
	raw := []byte(source)
	if !isTextFormula(source) || textdsl.IsBundle(raw) {
		deny(http.StatusUnprocessableEntity, al.Invalid)
		return
	}
	ctx := r.Context()
	if ctx.Err() != nil {
		deny(http.StatusUnprocessableEntity, al.Canceled)
		return
	}
	// Apply Studio's narrower step bound before the native compile; the
	// native derivation still owns the exact pins, schema and purity.
	authored, err := textdsl.Parse(raw)
	if err != nil {
		deny(http.StatusUnprocessableEntity, al.CodeOf(err))
		return
	}
	if len(authored.Steps) > maxSteps {
		deny(http.StatusUnprocessableEntity, al.Limit)
		return
	}
	draft, err := textdsl.DeriveOutputDraft(ctx, wb.snapshot, raw, textdsl.OutputDraftRequest{
		ExpectedSource: sourcePin, ExpectedPlan: planPin, Output: output, Name: name,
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
	if len(draft.Formula) > maxFormula || len(wire) > maxResponse {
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

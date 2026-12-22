package studio

import (
	"encoding/json"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func (wb *local) reviewListingRecipe(w http.ResponseWriter, r *http.Request, request al.Inputs) {
	recipe, ok := request["recipe"].(al.Inputs)
	if len(request) != 2 || !ok {
		respondError(w, http.StatusBadRequest, al.Reject(al.Invalid))
		return
	}
	raw, err := json.Marshal(recipe)
	if err != nil {
		respondError(w, http.StatusBadRequest, al.Reject(al.Invalid))
		return
	}
	view, err := lab.ReviewListingRecipe(r.Context(), wb.snapshot, raw)
	if err != nil {
		draftInspectorError(w, err)
		return
	}
	respondJSON(w, al.Inputs{
		"status": view.Status, "mode": view.Mode, "coverage": view.Coverage,
		"fields": view.Fields, "inputs": view.Inputs, "plan_sha256": view.PlanSHA256,
		"canonical": view.Canonical,
	})
}

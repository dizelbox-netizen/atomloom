package studio

import (
	"net/http"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

func (wb *local) builtinExample(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		respondError(w, 403, al.Reject(al.Denied))
		return
	}
	id, ok := m["id"].(string)
	if len(m) != 2 || !ok {
		respondError(w, 400, al.Reject(al.Invalid))
		return
	}
	formula, inputs, found, e := loadLegacyGallery(id)
	if e != nil {
		respondError(w, 422, al.Reject(al.CodeOf(e)))
		return
	}
	if !found {
		item, exists := managedGallery[id]
		if !exists || !validManagedGalleryItem(id, item) {
			respondError(w, 404, al.Reject(al.Unavailable))
			return
		}
		formula, inputs = item.fixture()
		if !strings.HasPrefix(formula, managedGallerySourcePrefix(item.meta.Format)) {
			respondError(w, 422, al.Reject(al.Invalid))
			return
		}
	}
	if formula == "" || inputs == "" || len(formula) > maxLazyGalleryFormula || len(inputs) > maxLazyGalleryInputs {
		respondError(w, 422, al.Reject(al.Limit))
		return
	}
	respondJSON(w, al.Inputs{"id": id, "formula": formula, "inputs": inputs})
}

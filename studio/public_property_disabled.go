//go:build atomloom_experimental_no_property_demo

package studio

import (
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
)

func configurePublicProperty(_ *local) {}

func (wb *local) handlePublicProperty(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/public-property" {
		if _, admitted := admitPublicPropertyAPI(w, r); !admitted {
			return
		}
	} else if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		respondError(w, http.StatusMethodNotAllowed, al.Reject(al.Denied))
		return
	}
	respondError(w, http.StatusNotFound, al.Reject(al.Unavailable))
}

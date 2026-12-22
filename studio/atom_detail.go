package studio

import (
	"maps"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
)

func (wb *local) atomDetail(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		respondError(w, 403, al.Reject(al.Denied))
		return
	}
	key, ok := m["operation"].(string)
	if !ok || len(m) != 2 || !al.ValidOperationKey(key) {
		respondError(w, 400, al.Reject(al.Invalid))
		return
	}
	spec, ok := wb.snapshot.Lookup(key)
	info := studioOperationInfo[key]
	if !ok || !authorPure(spec) || info.domain {
		respondError(w, 404, al.Reject(al.Unavailable))
		return
	}
	respondJSON(w, al.Inputs{"atom": spec, "summary": info.summary})
}

// stockAtomContract rules out profile-only descriptors and semantics hidden
// behind a domain operation, even if a similarly named operation is present.
func stockAtomContract(s al.Snapshot, spec al.Spec) bool {
	stock, ok := s.Lookup(spec.Key())
	return ok && !studioOperationInfo[spec.Key()].domain && authorPure(spec) && authorPure(stock) &&
		stock.Output == spec.Output && maps.Equal(stock.Inputs, spec.Inputs)
}

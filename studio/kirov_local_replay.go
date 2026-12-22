package studio

import (
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	replay "github.com/dizelbox-netizen/atomloom/examples/kirov-local-replay"
)

func (wb *local) kirovLocalReplay(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		respondError(w, 403, al.Reject(al.Denied))
		return
	}
	if len(m) != 1 {
		respondError(w, 400, al.Reject(al.Invalid))
		return
	}
	source, inputs, err := replay.Fixture()
	if err != nil {
		respondError(w, 422, al.Reject(al.CodeOf(err)))
		return
	}
	plan, bundled, err := wb.compilePreviewDocument(source)
	if err != nil {
		respondError(w, 422, al.Reject(al.CodeOf(err)))
		return
	}
	if !bundled || plan.RequirePure() != nil || len(plan.Capabilities()) != 0 {
		respondError(w, 422, al.Reject(al.Denied))
		return
	}
	value, err := al.Decode([]byte(inputs))
	if err != nil {
		respondError(w, 422, al.Reject(al.CodeOf(err)))
		return
	}
	sample, ok := value.(al.Inputs)
	if !ok {
		respondError(w, 422, al.Reject(al.Invalid))
		return
	}
	if err := plan.ValidateInputs(sample); err != nil {
		respondError(w, 422, al.Reject(al.CodeOf(err)))
		return
	}
	respondJSON(w, al.Inputs{"formula": source, "inputs": inputs, "hash": plan.Hash()})
}

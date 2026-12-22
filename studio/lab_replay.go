package studio

import (
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

// The native/CLI suite can be larger; Studio leaves room for lossless JSON
// framing and the separately bounded contract and formula in its 1 MiB body.
const maxStudioReplayCases = 256 << 10

func (wb *local) labReplayFormula(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		respondError(w, http.StatusForbidden, al.Reject(al.Denied))
		return
	}
	contract, a := m["contract"].(string)
	source, b := m["formula"].(string)
	suite, c := m["cases"].(string)
	planPin, d := m["expected_plan"].(string)
	suitePin, e := m["expected_cases"].(string)
	if len(m) != 6 || !a || !b || !c || !d || !e || !labSplitPin(planPin) || !labSplitPin(suitePin) {
		respondError(w, http.StatusBadRequest, al.Reject(al.Invalid))
		return
	}
	if len(contract) > 64<<10 || len(source) > lab.MaxDraftBytes || len(suite) > maxStudioReplayCases {
		respondError(w, http.StatusRequestEntityTooLarge, al.Reject(al.Limit))
		return
	}
	fail := func(err error) {
		status := http.StatusUnprocessableEntity
		switch al.CodeOf(err) {
		case al.Limit:
			status = http.StatusRequestEntityTooLarge
		case al.Conflict:
			status = http.StatusConflict
		}
		respondError(w, status, al.Reject(al.CodeOf(err)))
	}
	value, err := al.Decode([]byte(contract))
	if err != nil {
		fail(err)
		return
	}
	shape, err := lab.DecodeDraftContract(value)
	if err != nil {
		fail(err)
		return
	}
	report, err := lab.ReplayFormula(r.Context(), wb.snapshot, shape, []byte(source), []byte(suite), planPin, suitePin)
	if err != nil {
		fail(err)
		return
	}
	respondJSON(w, al.Inputs{"report": report})
}

// Both stock-replay build variants enforce the same closed bootstrap admission.
func admitLabStockReplay(w http.ResponseWriter, r *http.Request, m al.Inputs) bool {
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		respondError(w, http.StatusForbidden, al.Reject(al.Denied))
		return false
	}
	if len(m) != 1 {
		respondError(w, http.StatusBadRequest, al.Reject(al.Invalid))
		return false
	}
	return true
}

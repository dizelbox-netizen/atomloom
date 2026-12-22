package studio

import (
	"maps"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func (wb *local) visualRenameStep(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	reject := func(status int, err error) { respondError(w, status, al.Reject(al.CodeOf(err))) }
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		reject(403, al.Reject(al.Denied))
		return
	}
	source, srcOK := m["formula"].(string)
	pin, pinOK := m["expected_plan"].(string)
	old, oldOK := m["old"].(string)
	next, nextOK := m["new"].(string)
	if len(m) != 5 || !srcOK || !pinOK || !oldOK || !nextOK || !labSplitPin(pin) ||
		!authorID.MatchString(old) || !authorID.MatchString(next) ||
		!isTextFormula(source) || textdsl.IsBundle([]byte(source)) {
		reject(400, al.Reject(al.Invalid))
		return
	}
	if len(source) > maxFormula {
		reject(413, al.Reject(al.Limit))
		return
	}
	plan, err := wb.compileVisualFlat([]byte(source))
	if err != nil {
		reject(422, err)
		return
	}
	if plan.Hash() != pin {
		reject(422, al.Reject(al.Conflict))
		return
	}
	renamed, err := textdsl.RenameStep([]byte(source), old, next)
	if err != nil {
		reject(422, err)
		return
	}
	if len(renamed) > maxFormula {
		reject(413, al.Reject(al.Limit))
		return
	}
	updated, err := wb.compileVisualFlat(renamed)
	if err != nil {
		reject(422, err)
		return
	}
	if !maps.Equal(plan.Inputs(), updated.Inputs()) || !maps.Equal(plan.Outputs(), updated.Outputs()) {
		reject(422, al.Reject(al.Invalid))
		return
	}
	respondJSON(w, al.Inputs{"formula": string(renamed), "hash": updated.Hash()})
}

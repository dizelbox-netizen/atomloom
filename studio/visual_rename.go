package studio

import (
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func (wb *local) visualRenameInput(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	reject := func(status int, e error) { respondError(w, status, al.Reject(al.CodeOf(e))) }
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		reject(403, al.Reject(al.Denied))
		return
	}
	source, srcOK := m["formula"].(string)
	old, oldOK := m["old"].(string)
	new, newOK := m["new"].(string)
	if len(m) != 4 || !srcOK || !oldOK || !newOK || !authorID.MatchString(old) || !authorID.MatchString(new) ||
		!isTextFormula(source) || textdsl.IsBundle([]byte(source)) {
		reject(400, al.Reject(al.Invalid))
		return
	}
	if len(source) > maxFormula {
		reject(413, al.Reject(al.Limit))
		return
	}
	if _, e := wb.compileVisualFlat([]byte(source)); e != nil {
		reject(422, e)
		return
	}
	next, e := textdsl.RenameInput([]byte(source), old, new)
	if e != nil {
		reject(422, e)
		return
	}
	if len(next) > maxFormula {
		reject(413, al.Reject(al.Limit))
		return
	}
	plan, e := wb.compileVisualFlat(next)
	if e != nil {
		reject(422, e)
		return
	}
	respondJSON(w, al.Inputs{"formula": string(next), "hash": plan.Hash()})
}

func (wb *local) compileVisualFlat(raw []byte) (*al.Plan, error) {
	f, e := textdsl.Parse(raw)
	if e != nil {
		return nil, e
	}
	if len(f.Steps) > maxSteps {
		return nil, al.Reject(al.Limit)
	}
	p, e := al.Compile(wb.snapshot, f)
	if e != nil {
		return nil, e
	}
	if e = p.RequirePure(); e != nil {
		return nil, e
	}
	return p, nil
}

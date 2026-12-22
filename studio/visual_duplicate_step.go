package studio

import (
	"maps"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func duplicateVisualProfile(decl []textdsl.Declaration, steps int) bool {
	if steps < 1 || steps >= maxSteps {
		return false
	}
	for _, d := range decl {
		switch d.Keyword {
		case "input", "output", "let":
		default:
			return false
		}
	}
	return true
}

func (wb *local) visualDuplicateStep(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	reject := func(status int, code al.Code, reason string) {
		respondError(w, status, &al.Error{Code: code, Stage: "duplicate_step_" + reason})
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		reject(403, al.Denied, "authority")
		return
	}
	source, srcOK := m["formula"].(string)
	pin, pinOK := m["expected_plan"].(string)
	id, idOK := m["id"].(string)
	next, nextOK := m["new"].(string)
	bundled := textdsl.IsBundle([]byte(source))
	section, sectionOK := m["section"].(string)
	bundlePin, bundlePinOK := m["expected_bundle"].(string)
	shape := !bundled && len(m) == 5 || bundled && len(m) == 7 &&
		sectionOK && al.ValidOperationKey(section) && bundlePinOK && labSplitPin(bundlePin)
	if !shape || !srcOK || !pinOK || !idOK || !nextOK || !labSplitPin(pin) ||
		!authorID.MatchString(id) || !authorID.MatchString(next) || !isTextFormula(source) {
		reject(400, al.Invalid, "unsupported")
		return
	}
	if len(source) > maxFormula {
		reject(413, al.Limit, "limit")
		return
	}
	if bundled {
		wb.visualDuplicateNamedSection(w, source, section, bundlePin, pin, id, next, reject)
		return
	}
	plan, e := wb.compileVisualFlat([]byte(source))
	if e != nil {
		reject(422, al.CodeOf(e), "original")
		return
	}
	if plan.Hash() != pin {
		reject(422, al.Conflict, "stale")
		return
	}
	decl, e := textdsl.Declarations([]byte(source))
	if e != nil {
		reject(422, al.CodeOf(e), "original")
		return
	}
	steps := len(plan.Explain().Nodes)
	if steps >= maxSteps {
		reject(422, al.Limit, "limit")
		return
	}
	if !duplicateVisualProfile(decl, steps) {
		reject(422, al.Denied, "unsupported")
		return
	}
	changed, e := textdsl.DuplicatePlainStep([]byte(source), id, next)
	if e != nil {
		reject(422, al.CodeOf(e), "selection")
		return
	}
	if len(changed) > maxFormula {
		reject(413, al.Limit, "limit")
		return
	}
	updated, e := wb.compileVisualFlat(changed)
	if e != nil {
		reject(422, al.CodeOf(e), "replacement")
		return
	}
	if !maps.Equal(plan.Inputs(), updated.Inputs()) || !maps.Equal(plan.Outputs(), updated.Outputs()) {
		reject(422, al.Conflict, "contract")
		return
	}
	respondJSON(w, al.Inputs{"formula": string(changed), "hash": updated.Hash()})
}

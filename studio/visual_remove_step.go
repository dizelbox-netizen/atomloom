package studio

import (
	"errors"
	"maps"
	"net/http"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func removalError(code al.Code, reason string) error {
	return &al.Error{Code: code, Stage: "remove_step_" + reason}
}

func removeLast(err error) bool {
	var detail *al.Error
	return errors.As(err, &detail) && detail.Stage == "remove_step_last"
}

// unusedVisualSteps uses compiler-proven dependencies (data and explicit
// after) and output references. V1 does not offer removal beside controls.
func unusedVisualSteps(decl []textdsl.Declaration, graph graphView) ([]string, error) {
	used := make(map[string]bool, len(graph.Steps))
	n := 0
	for _, d := range decl {
		switch d.Keyword {
		case "let":
			n++
		case "input", "output":
		default:
			return nil, removalError(al.Denied, "unsupported")
		}
	}
	if n != len(graph.Steps) {
		return nil, removalError(al.Failed, "unavailable")
	}
	if n < 2 {
		return nil, removalError(al.Conflict, "last")
	}
	for _, step := range graph.Steps {
		if step.Control != "" || step.Effect != al.Pure {
			return nil, removalError(al.Denied, "unsupported")
		}
		for _, dep := range step.Dependencies {
			used[dep] = true
		}
	}
	for _, ref := range graph.OutputRefs {
		if id, ok := strings.CutPrefix(ref, "steps."); ok {
			used[id] = true
		}
	}
	eligible := make([]string, 0, n)
	for _, d := range decl {
		if d.Keyword == "let" && !used[d.Name] {
			eligible = append(eligible, d.Name)
		}
	}
	return eligible, nil
}

func (wb *local) visualRemoveStep(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	reject := func(status int, err error) { respondError(w, status, err) }
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		reject(403, al.Reject(al.Denied))
		return
	}
	source, srcOK := m["formula"].(string)
	pin, pinOK := m["expected_plan"].(string)
	id, idOK := m["id"].(string)
	bundled := textdsl.IsBundle([]byte(source))
	section, sectionOK := m["section"].(string)
	bundlePin, bundleOK := m["expected_bundle"].(string)
	shape := !bundled && len(m) == 4 || bundled && len(m) == 6 &&
		sectionOK && al.ValidOperationKey(section) && bundleOK && labSplitPin(bundlePin)
	if !shape || !srcOK || !pinOK || !idOK || !labSplitPin(pin) || !authorID.MatchString(id) ||
		!isTextFormula(source) {
		reject(400, removalError(al.Invalid, "unsupported"))
		return
	}
	if len(source) > maxFormula {
		reject(413, al.Reject(al.Limit))
		return
	}
	if bundled {
		wb.visualRemoveNamedSection(w, source, section, bundlePin, pin, id, func(status int, code al.Code, reason string) {
			reject(status, removalError(code, reason))
		})
		return
	}
	plan, e := wb.compileVisualFlat([]byte(source))
	if e != nil {
		reject(422, al.Reject(al.CodeOf(e)))
		return
	}
	if plan.Hash() != pin {
		reject(422, removalError(al.Conflict, "stale"))
		return
	}
	decl, e := textdsl.Declarations([]byte(source))
	if e != nil {
		reject(422, al.Reject(al.CodeOf(e)))
		return
	}
	graph, e := compiledGraph(plan, plan.Canonical())
	if e != nil {
		reject(422, al.Reject(al.CodeOf(e)))
		return
	}
	eligible, e := unusedVisualSteps(decl, graph)
	if e != nil {
		reject(422, e)
		return
	}
	var span *textdsl.Declaration
	for i, d := range decl {
		if d.Keyword == "let" && d.Name == id {
			span = &decl[i]
			break
		}
	}
	if span == nil {
		reject(422, removalError(al.Invalid, "unknown"))
		return
	}
	found := false
	for _, step := range eligible {
		if step == id {
			found = true
			break
		}
	}
	if !found {
		reject(422, removalError(al.Conflict, "referenced"))
		return
	}
	if span.Start < 0 || span.Start >= span.End || span.End > len(source) || source[span.End-1] != ';' {
		reject(422, removalError(al.Failed, "unavailable"))
		return
	}
	updatedSource := source[:span.Start] + source[span.End:]
	updated, e := wb.compileVisualFlat([]byte(updatedSource))
	if e != nil {
		reject(422, removalError(al.CodeOf(e), "replacement"))
		return
	}
	if !maps.Equal(plan.Inputs(), updated.Inputs()) || !maps.Equal(plan.Outputs(), updated.Outputs()) {
		reject(422, removalError(al.Conflict, "contract"))
		return
	}
	respondJSON(w, al.Inputs{"formula": updatedSource, "hash": updated.Hash()})
}

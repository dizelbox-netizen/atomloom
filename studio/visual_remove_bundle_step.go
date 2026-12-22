package studio

import (
	"net/http"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func (wb *local) visualRemoveNamedSection(w http.ResponseWriter, source, section, bundlePin, pin, id string, reject func(int, al.Code, string)) {
	if visualBundleIdentity(source) != bundlePin {
		reject(422, al.Conflict, "stale")
		return
	}
	original, e := textdsl.ParseBundle([]byte(source))
	if e != nil {
		reject(422, al.CodeOf(e), "original")
		return
	}
	var span *textdsl.BundleDeclaration
	for i, b := range original.Declarations {
		if b.Key == section {
			span = &original.Declarations[i]
			break
		}
	}
	if span == nil || span.Start < 0 || span.Start >= span.End || span.End >= len(source) || source[span.End] != '}' {
		reject(422, al.Invalid, "selection")
		return
	}
	compiler := al.Compiler{Atoms: wb.snapshot}
	originalLib, selected, e := pureRewireBundlePlans(original, compiler, section)
	if e != nil {
		reject(422, al.CodeOf(e), "original")
		return
	}
	if selected.Hash() != pin {
		reject(422, al.Conflict, "stale")
		return
	}
	body := source[span.Start:span.End]
	decl, e := textdsl.Declarations([]byte(body))
	if e != nil {
		reject(422, al.CodeOf(e), "original")
		return
	}
	graph, e := compiledGraph(selected, selected.Canonical())
	if e != nil {
		reject(422, al.CodeOf(e), "original")
		return
	}
	eligible, e := unusedVisualSteps(decl, graph)
	if e != nil {
		if removeLast(e) {
			reject(422, al.Conflict, "last")
		} else {
			reject(422, al.CodeOf(e), "unsupported")
		}
		return
	}
	if !slices.Contains(eligible, id) {
		reject(422, al.Conflict, "referenced")
		return
	}
	var changed string
	found := false
	for _, stmt := range decl {
		if stmt.Keyword == "let" && stmt.Name == id && stmt.Start >= 0 && stmt.Start < stmt.End &&
			stmt.End <= len(body) && body[stmt.End-1] == ';' {
			changed = body[:stmt.Start] + body[stmt.End:]
			found = true
			break
		}
	}
	if !found {
		reject(422, al.Failed, "unavailable")
		return
	}
	result := source[:span.Start] + changed + source[span.End:]
	updated, e := textdsl.ParseBundle([]byte(result))
	if e != nil {
		reject(422, al.CodeOf(e), "replacement")
		return
	}
	updatedLib, updatedSelected, e := pureRewireBundlePlans(updated, compiler, section)
	if e != nil {
		reject(422, al.CodeOf(e), "replacement")
		return
	}
	beforeEntry, e := originalLib.Compile(original.Entry)
	if e != nil {
		reject(422, al.CodeOf(e), "original")
		return
	}
	afterEntry, e := updatedLib.Compile(updated.Entry)
	if e != nil {
		reject(422, al.CodeOf(e), "replacement")
		return
	}
	if !samePlanPorts(selected, updatedSelected) || !samePlanPorts(beforeEntry, afterEntry) {
		reject(422, al.Conflict, "contract")
		return
	}
	respondJSON(w, al.Inputs{"formula": result, "hash": updatedSelected.Hash()})
}

package studio

import (
	"maps"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func (wb *local) visualDuplicateNamedSection(w http.ResponseWriter, source, section, bundlePin, pin, id, next string, reject func(int, al.Code, string)) {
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
	steps := len(original.Definitions[section].Steps)
	if steps >= maxSteps {
		reject(422, al.Limit, "limit")
		return
	}
	body := source[span.Start:span.End]
	decl, e := textdsl.Declarations([]byte(body))
	if e != nil {
		reject(422, al.CodeOf(e), "original")
		return
	}
	if !duplicateVisualProfile(decl, steps) {
		reject(422, al.Denied, "unsupported")
		return
	}
	changed, e := textdsl.DuplicatePlainStep([]byte(body), id, next)
	if e != nil {
		reject(422, al.CodeOf(e), "selection")
		return
	}
	if len(source)-len(body)+len(changed) > maxFormula {
		reject(413, al.Limit, "limit")
		return
	}
	result := source[:span.Start] + string(changed) + source[span.End:]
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

func samePlanPorts(before, after *al.Plan) bool {
	return maps.Equal(before.Inputs(), after.Inputs()) && maps.Equal(before.Outputs(), after.Outputs())
}

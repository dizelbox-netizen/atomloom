package studio

import (
	"fmt"
	"maps"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

// Insert before the first let/output and only after existing input declarations.
// An unusual interleaving stays read-only rather than being normalized.
func unusedInputInsertAnchor(decl []textdsl.Declaration) (int, bool) {
	first := -1
	for _, row := range decl {
		switch row.Keyword {
		case "input":
			if first >= 0 {
				return 0, false
			}
		case "let", "output":
			if first < 0 {
				first = row.Start
			}
		default:
			return 0, false
		}
	}
	return first, first >= 0
}

func (wb *local) visualAddUnusedPort(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	fail := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if !definitionImportOrigin(r, fail) {
		return
	}
	raw, rok := m["formula"].(string)
	section, sok := m["section"].(string)
	bundlePin, bok := m["expected_bundle"].(string)
	entryPin, eok := m["expected_entry_plan"].(string)
	defPin, dok := m["expected_definition_plan"].(string)
	input := m["action"] == "visual_add_unused_input"
	field, fields := "output", 9
	if input {
		field, fields = "input", 8
	}
	name, nok := m[field].(string)
	ref, fok := m["reference"].(string)
	kind, kok := m["kind"].(string)
	if len(m) != fields || (!input && m["action"] != "visual_add_unused_output") || !rok || !sok || !bok || !eok || !dok ||
		!nok || (!input && !fok) || !kok || !al.ValidOperationKey(section) || !authorID.MatchString(name) ||
		!labSplitPin(bundlePin) || !labSplitPin(entryPin) || !labSplitPin(defPin) ||
		!al.ValidPorts(al.Ports{name: al.Kind(kind)}) {
		fail(400, al.Invalid)
		return
	}
	if len(raw) > maxFormula {
		fail(413, al.Limit)
		return
	}
	deny := func(code al.Code) { fail(422, code) }
	if r.Context().Err() != nil {
		deny(al.Canceled)
		return
	}
	if visualBundleIdentity(raw) != bundlePin {
		deny(al.Conflict)
		return
	}
	bundle, err := textdsl.ParseBundle([]byte(raw))
	if err != nil {
		deny(al.CodeOf(err))
		return
	}
	if !definitionDraftBundleFits(bundle) || !visualDefinitionUnused(bundle, section) ||
		!rewireLetsOnly(bundle.Definitions[section]) {
		deny(al.Denied)
		return
	}
	base := al.Compiler{Atoms: wb.snapshot}
	entry, err := bundle.Compile(base)
	if err != nil {
		deny(al.CodeOf(err))
		return
	}
	prior, err := visualLocalCallPlans(bundle, base)
	if err != nil {
		deny(al.CodeOf(err))
		return
	}
	selected := prior[section]
	if entry.Hash() != entryPin || entry.RequirePure() != nil || selected == nil || selected.Hash() != defPin {
		deny(al.Conflict)
		return
	}
	expectedInputs, expectedOutputs := selected.Inputs(), selected.Outputs()
	if expectedInputs == nil {
		expectedInputs = al.Ports{}
	}
	if expectedOutputs == nil {
		expectedOutputs = al.Ports{}
	}
	ports := expectedOutputs
	if input {
		ports = expectedInputs
	}
	if _, exists := ports[name]; exists {
		deny(al.Conflict)
		return
	}
	ports[name] = al.Kind(kind)
	var span textdsl.BundleDeclaration
	for _, d := range bundle.Declarations {
		if d.Key == section {
			span = d
			break
		}
	}
	if span.Start >= span.End || span.End >= len(raw) {
		deny(al.Invalid)
		return
	}
	body := raw[span.Start:span.End]
	decl, err := textdsl.Declarations([]byte(body))
	if err != nil {
		deny(al.CodeOf(err))
		return
	}
	var offset int
	var eligible bool
	var declaration string
	valid := input
	if input {
		offset, eligible = unusedInputInsertAnchor(decl)
		declaration = fmt.Sprintf("input %s:%s;", name, kind)
	} else {
		graph, err := compiledGraph(selected, selected.Canonical())
		if err != nil {
			deny(al.CodeOf(err))
			return
		}
		var carriers []namedInsertCarrier
		offset, carriers, eligible = namedAtomInsertion(decl, graph)
		for _, carrier := range carriers {
			if carrier.Ref == ref && carrier.Kind == al.Kind(kind) {
				valid = true
				break
			}
		}
		declaration = fmt.Sprintf("output %s = $%s;", name, ref)
	}
	at := span.Start + offset
	suffix, layoutOK := namedAtomInsertionLayout(raw, at)
	if !eligible || !layoutOK || offset >= len(body) {
		deny(al.Denied)
		return
	}
	if !valid {
		deny(al.Invalid)
		return
	}
	statement := declaration + suffix
	if len(raw)+len(statement) > maxFormula {
		fail(413, al.Limit)
		return
	}
	nextSource := raw[:at] + statement + raw[at:]
	updated, err := textdsl.ParseBundle([]byte(nextSource))
	if err != nil {
		deny(al.CodeOf(err))
		return
	}
	root, err := updated.Compile(base)
	if err != nil {
		deny(al.CodeOf(err))
		return
	}
	after, err := visualLocalCallPlans(updated, base)
	if err != nil {
		deny(al.CodeOf(err))
		return
	}
	next := after[section]
	if root.Hash() != entryPin || root.RequirePure() != nil || len(after) != len(prior) || next == nil ||
		!maps.Equal(next.Inputs(), expectedInputs) || !maps.Equal(next.Outputs(), expectedOutputs) {
		deny(al.Conflict)
		return
	}
	for key, plan := range prior {
		if key != section && (after[key] == nil || after[key].Hash() != plan.Hash()) {
			deny(al.Conflict)
			return
		}
	}
	if r.Context().Err() != nil {
		deny(al.Canceled)
		return
	}
	respondJSON(w, al.Inputs{"formula": nextSource, "hash": next.Hash()})
}

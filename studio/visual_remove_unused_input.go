package studio

import (
	"encoding/json"
	"maps"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func unusedInputSpans(source string, span textdsl.BundleDeclaration) (map[string][2]int, error) {
	if span.Start < 0 || span.Start >= span.End || span.End >= len(source) {
		return nil, al.Reject(al.Invalid)
	}
	decl, err := textdsl.UnusedInputDeclarations([]byte(source[span.Start:span.End]))
	if err != nil {
		return nil, err
	}
	out := make(map[string][2]int, len(decl))
	for _, row := range decl {
		out[row.Name] = [2]int{span.Start + row.Start, span.Start + row.End}
	}
	return out, nil
}

func attachUnusedInputSpans(reply al.Inputs, source string, span textdsl.BundleDeclaration) {
	spans, err := unusedInputSpans(source, span)
	if err != nil || len(spans) == 0 {
		return
	}
	reply["unused_input_spans"] = spans
	if wire, err := json.Marshal(reply); err != nil || len(wire) > maxResponse {
		delete(reply, "unused_input_spans")
	}
}

func uncalledOutputSpans(span textdsl.BundleDeclaration, decl []textdsl.Declaration) map[string][2]int {
	ports := map[string][2]int{}
	for _, row := range decl {
		if row.Keyword == "output" {
			ports[row.Name] = [2]int{span.Start + row.Start, span.Start + row.End}
		}
	}
	return ports
}

func attachUncalledOutputSpans(reply al.Inputs, span textdsl.BundleDeclaration, decl []textdsl.Declaration, outputs al.Ports) {
	if len(outputs) < 2 {
		return
	}
	spans := uncalledOutputSpans(span, decl)
	if len(spans) != len(outputs) {
		return
	}
	reply["uncalled_output_spans"] = spans
	if wire, err := json.Marshal(reply); err != nil || len(wire) > maxResponse {
		delete(reply, "uncalled_output_spans")
	}
}

func attachUncalledOutputNameSpans(reply al.Inputs, source string, span textdsl.BundleDeclaration) {
	if span.Start < 0 || span.Start >= span.End || span.End >= len(source) {
		return
	}
	ranges, err := textdsl.OutputNameRanges([]byte(source[span.Start:span.End]))
	if err != nil || len(ranges) == 0 {
		return
	}
	for name, site := range ranges {
		ranges[name] = [2]int{span.Start + site[0], span.Start + site[1]}
	}
	reply["uncalled_output_name_spans"] = ranges
	if wire, err := json.Marshal(reply); err != nil || len(wire) > maxResponse {
		delete(reply, "uncalled_output_name_spans")
	}
}

func (wb *local) visualEditUncalledPort(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	fail := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if !definitionImportOrigin(r, fail) {
		return
	}
	raw, rok := m["formula"].(string)
	section, sok := m["section"].(string)
	removeOutput := m["action"] == "visual_remove_uncalled_output"
	renameOutput := m["action"] == "visual_rename_uncalled_output"
	output := removeOutput || renameOutput
	field := "input"
	if output {
		field = "output"
	}
	port, iok := m[field].(string)
	bundlePin, bok := m["expected_bundle"].(string)
	entryPin, eok := m["expected_entry_plan"].(string)
	defPin, dok := m["expected_definition_plan"].(string)
	renameInput := m["action"] == "visual_rename_uncalled_input"
	rename := renameInput || renameOutput
	newName, newOK := m["new"].(string)
	fields := 7
	if rename {
		fields++
		if !newOK || newName == port || !authorID.MatchString(newName) {
			fail(400, al.Invalid)
			return
		}
	}
	if len(m) != fields || (!rename && !removeOutput && m["action"] != "visual_remove_unused_input") || !rok || !sok || !iok || !bok || !eok || !dok ||
		!al.ValidOperationKey(section) || !authorID.MatchString(port) || !labSplitPin(bundlePin) ||
		!labSplitPin(entryPin) || !labSplitPin(defPin) {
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
	if !definitionDraftBundleFits(bundle) || !visualDefinitionUnused(bundle, section) {
		deny(al.Denied)
		return
	}
	base := al.Compiler{Atoms: wb.snapshot}
	root, err := bundle.Compile(base)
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
	if root.Hash() != entryPin || root.RequirePure() != nil || selected == nil || selected.Hash() != defPin {
		deny(al.Conflict)
		return
	}
	var span textdsl.BundleDeclaration
	for _, row := range bundle.Declarations {
		if row.Key == section {
			span = row
			break
		}
	}
	var nextSource string
	var cut [2]int
	var sites [][2]int
	expectedInputs, expectedOutputs := selected.Inputs(), selected.Outputs()
	if rename {
		ports := expectedInputs
		if renameOutput {
			ports = expectedOutputs
		}
		kind, provided := ports[port]
		if _, collision := ports[newName]; collision {
			deny(al.Conflict)
			return
		}
		if !provided || span.Start >= span.End || span.End >= len(raw) {
			deny(al.Invalid)
			return
		}
		body := []byte(raw[span.Start:span.End])
		if renameOutput {
			ranges, err := textdsl.OutputNameRanges(body)
			if err != nil {
				deny(al.CodeOf(err))
				return
			}
			site, ok := ranges[port]
			if !ok {
				deny(al.Invalid)
				return
			}
			cut = [2]int{span.Start + site[0], span.Start + site[1]}
			nextSource = raw[:cut[0]] + newName + raw[cut[1]:]
		} else {
			sites, err = textdsl.InputRenameSites(body, port)
			if err != nil {
				deny(al.CodeOf(err))
				return
			}
			if len(sites) == 0 || len(sites) > 256 {
				deny(al.Limit)
				return
			}
			rewritten, err := textdsl.RenameInput(body, port, newName)
			if err != nil {
				deny(al.CodeOf(err))
				return
			}
			for i := range sites {
				sites[i][0] += span.Start
				sites[i][1] += span.Start
			}
			nextSource = raw[:span.Start] + string(rewritten) + raw[span.End:]
		}
		ports[newName] = kind
	} else if removeOutput {
		if span.Start >= span.End || span.End >= len(raw) || len(expectedOutputs) < 2 {
			deny(al.Denied)
			return
		}
		decl, err := textdsl.Declarations([]byte(raw[span.Start:span.End]))
		if err != nil {
			deny(al.CodeOf(err))
			return
		}
		ports := uncalledOutputSpans(span, decl)
		var ok bool
		cut, ok = ports[port]
		if !ok {
			deny(al.Invalid)
			return
		}
		nextSource = raw[:cut[0]] + raw[cut[1]:]
	} else {
		spans, err := unusedInputSpans(raw, span)
		if err != nil {
			deny(al.CodeOf(err))
			return
		}
		var ok bool
		cut, ok = spans[port]
		if !ok {
			deny(al.Denied)
			return
		}
		nextSource = raw[:cut[0]] + raw[cut[1]:]
	}
	if output {
		delete(expectedOutputs, port)
	} else {
		delete(expectedInputs, port)
	}
	if len(nextSource) > maxFormula {
		fail(413, al.Limit)
		return
	}
	updated, err := textdsl.ParseBundle([]byte(nextSource))
	if err != nil {
		deny(al.CodeOf(err))
		return
	}
	nextRoot, err := updated.Compile(base)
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
	if nextRoot.Hash() != entryPin || nextRoot.RequirePure() != nil || len(after) != len(prior) || next == nil ||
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
	if renameInput {
		respondJSON(w, al.Inputs{"spans": sites, "entry_plan_sha256": entryPin, "hash": next.Hash()})
		return
	}
	respondJSON(w, al.Inputs{"start": cut[0], "end": cut[1], "entry_plan_sha256": entryPin, "hash": next.Hash()})
}

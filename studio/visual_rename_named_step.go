package studio

import (
	"encoding/json"
	"maps"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func attachNamedStepRename(reply al.Inputs, bundle textdsl.Bundle, raw string, span textdsl.BundleDeclaration, base al.Compiler) {
	if _, err := visualLocalCallPlans(bundle, base); err != nil {
		return
	}
	sites, err := absoluteNamedStepRenameSites(raw, span)
	if err != nil || len(sites) == 0 {
		return
	}
	reply["named_step_rename"] = sites
	if wire, err := json.Marshal(reply); err != nil || len(wire) > maxResponse {
		delete(reply, "named_step_rename")
	}
}

func absoluteNamedStepRenameSites(raw string, span textdsl.BundleDeclaration) (map[string][][2]int, error) {
	if span.Start < 0 || span.Start >= span.End || span.End >= len(raw) {
		return nil, al.Reject(al.Invalid)
	}
	sites, err := textdsl.StepRenameInventory([]byte(raw[span.Start:span.End]))
	if err != nil {
		return nil, err
	}
	for _, row := range sites {
		for i := range row {
			row[i][0] += span.Start
			row[i][1] += span.Start
		}
	}
	return sites, nil
}

func (wb *local) visualRenameNamedStep(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	fail := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if !definitionImportOrigin(r, fail) {
		return
	}
	raw, rok := m["formula"].(string)
	section, sok := m["section"].(string)
	old, ook := m["step"].(string)
	next, nok := m["new"].(string)
	rawPin, bok := m["expected_bundle"].(string)
	entryPin, eok := m["expected_entry_plan"].(string)
	selectedPin, dok := m["expected_definition_plan"].(string)
	if len(m) != 8 || !rok || !sok || !ook || !nok || !bok || !eok || !dok || old == next ||
		!authorID.MatchString(old) || !authorID.MatchString(next) || !al.ValidOperationKey(section) ||
		!labSplitPin(rawPin) || !labSplitPin(entryPin) || !labSplitPin(selectedPin) {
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
	if visualBundleIdentity(raw) != rawPin {
		deny(al.Conflict)
		return
	}
	b, err := textdsl.ParseBundle([]byte(raw))
	if err != nil || !definitionDraftBundleFits(b) {
		deny(al.Invalid)
		return
	}
	base := al.Compiler{Atoms: wb.snapshot}
	root, err := b.Compile(base)
	if err != nil || root.RequirePure() != nil || root.Hash() != entryPin {
		deny(al.Conflict)
		return
	}
	prior, err := visualLocalCallPlans(b, base)
	selected := prior[section]
	if err != nil || selected == nil || selected.Hash() != selectedPin {
		deny(al.Conflict)
		return
	}
	var span textdsl.BundleDeclaration
	for _, d := range b.Declarations {
		if d.Key == section {
			span = d
			break
		}
	}
	inventory, err := absoluteNamedStepRenameSites(raw, span)
	if err != nil || len(inventory[old]) == 0 {
		deny(al.Denied)
		return
	}
	body, err := textdsl.RenameStep([]byte(raw[span.Start:span.End]), old, next)
	if err != nil {
		deny(al.CodeOf(err))
		return
	}
	if len(raw)-(span.End-span.Start)+len(body) > maxFormula {
		fail(413, al.Limit)
		return
	}
	proposal := raw[:span.Start] + string(body) + raw[span.End:]
	updated, err := textdsl.ParseBundle([]byte(proposal))
	if err != nil || !definitionDraftBundleFits(updated) {
		deny(al.Invalid)
		return
	}
	newRoot, err := updated.Compile(base)
	if err != nil || newRoot.RequirePure() != nil || !maps.Equal(newRoot.Inputs(), root.Inputs()) ||
		!maps.Equal(newRoot.Outputs(), root.Outputs()) {
		deny(al.Conflict)
		return
	}
	after, err := visualLocalCallPlans(updated, base)
	if err != nil || len(after) != len(prior) {
		deny(al.Conflict)
		return
	}
	for key, plan := range prior {
		if after[key] == nil || !maps.Equal(after[key].Inputs(), plan.Inputs()) || !maps.Equal(after[key].Outputs(), plan.Outputs()) {
			deny(al.Conflict)
			return
		}
	}
	if r.Context().Err() != nil {
		deny(al.Canceled)
		return
	}
	respondJSON(w, al.Inputs{"spans": inventory[old], "entry_plan_sha256": newRoot.Hash(), "hash": after[section].Hash()})
}

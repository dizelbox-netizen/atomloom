package studio

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func attachCalledInputRename(reply al.Inputs, b textdsl.Bundle, raw, section string, base al.Compiler) {
	if visualDefinitionUnused(b, section) {
		return
	}
	if _, err := visualLocalCallPlans(b, base); err != nil {
		return
	}
	inputs := map[string][][2]int{}
	// Bound this optional inspection work independently of request size.
	if len(b.Definitions[section].Inputs) > 16 {
		return
	}
	for _, port := range slices.Sorted(maps.Keys(b.Definitions[section].Inputs)) {
		if sites, _, err := textdsl.CalledInputRenameSites([]byte(raw), section, port); err == nil {
			inputs[port] = sites
		}
	}
	if len(inputs) > 0 {
		reply["called_input_rename"] = inputs
		if body, err := json.Marshal(reply); err != nil || len(body) > maxResponse {
			delete(reply, "called_input_rename")
		}
	}
}

func (wb *local) visualRenameCalledInput(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	fail := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if !definitionImportOrigin(r, fail) {
		return
	}
	raw, rok := m["formula"].(string)
	section, sok := m["section"].(string)
	port, pok := m["input"].(string)
	next, nok := m["new"].(string)
	rawPin, bok := m["expected_bundle"].(string)
	entryPin, eok := m["expected_entry_plan"].(string)
	selectedPin, dok := m["expected_definition_plan"].(string)
	if len(m) != 8 || !rok || !sok || !pok || !nok || !bok || !eok || !dok || port == next ||
		!authorID.MatchString(port) || !authorID.MatchString(next) || !al.ValidOperationKey(section) ||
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
	p := prior[section]
	if err != nil || p == nil || p.Hash() != selectedPin {
		deny(al.Conflict)
		return
	}
	inputs := p.Inputs()
	kind, exists := inputs[port]
	if _, collision := inputs[next]; !exists || collision {
		deny(al.Conflict)
		return
	}
	sites, callers, err := textdsl.CalledInputRenameSites([]byte(raw), section, port)
	if err != nil {
		deny(al.CodeOf(err))
		return
	}
	proposal, ok := replaceCalledInputSites(raw, port, next, sites)
	if !ok {
		deny(al.Limit)
		return
	}
	reverse, count, err := textdsl.CalledInputRenameSites([]byte(proposal), section, next)
	if err != nil || count != callers {
		deny(al.Conflict)
		return
	}
	if original, ok := replaceCalledInputSites(proposal, next, port, reverse); !ok || original != raw {
		deny(al.Conflict)
		return
	}
	updated, err := textdsl.ParseBundle([]byte(proposal))
	if err != nil || !definitionDraftBundleFits(updated) {
		deny(al.Invalid)
		return
	}
	newRoot, err := updated.Compile(base)
	if err != nil || newRoot.RequirePure() != nil || (!maps.Equal(newRoot.Inputs(), root.Inputs()) || !maps.Equal(newRoot.Outputs(), root.Outputs())) {
		deny(al.Conflict)
		return
	}
	after, err := visualLocalCallPlans(updated, base)
	if err != nil || len(after) != len(prior) {
		deny(al.Conflict)
		return
	}
	delete(inputs, port)
	inputs[next] = kind
	for key, plan := range prior {
		want := plan.Inputs()
		if key == section {
			want = inputs
		}
		if after[key] == nil || !maps.Equal(after[key].Inputs(), want) || !maps.Equal(after[key].Outputs(), plan.Outputs()) {
			deny(al.Conflict)
			return
		}
	}
	if r.Context().Err() != nil {
		deny(al.Canceled)
		return
	}
	respondJSON(w, al.Inputs{"spans": sites, "caller_count": callers,
		"entry_plan_sha256": newRoot.Hash(), "hash": after[section].Hash()})
}

func replaceCalledInputSites(raw, old, next string, sites [][2]int) (string, bool) {
	size := len(raw) + len(sites)*(len(next)-len(old))
	if size > maxFormula || size < 0 {
		return "", false
	}
	var out strings.Builder
	out.Grow(size)
	cursor := 0
	for _, site := range sites {
		start, end := site[0], site[1]
		if start < cursor || end != start+len(old) || end > len(raw) || raw[start:end] != old {
			return "", false
		}
		out.WriteString(raw[cursor:start])
		out.WriteString(next)
		cursor = end
	}
	out.WriteString(raw[cursor:])
	return out.String(), true
}

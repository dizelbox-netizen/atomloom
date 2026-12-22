package studio

import (
	"encoding/json"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func visualDefinitionUnused(bundle textdsl.Bundle, key string) bool {
	if _, ok := bundle.Definitions[key]; !ok {
		return false
	}
	hasCall := func(doc al.Formula) bool {
		for _, step := range doc.Steps {
			if step.Use == key {
				return true
			}
			if step.Control != nil {
				for _, target := range step.Control.Cases {
					if target == key {
						return true
					}
				}
			}
		}
		return false
	}
	if hasCall(bundle.Entry) {
		return false
	}
	// Include definitions not reachable from entry and all possible branches.
	for _, doc := range bundle.Definitions {
		if hasCall(doc) {
			return false
		}
	}
	return true
}

func attachUnusedDefinitionRemoval(reply al.Inputs, bundle textdsl.Bundle, raw, key string, base al.Compiler) {
	if !visualDefinitionUnused(bundle, key) {
		return
	}
	if _, err := visualLocalCallPlans(bundle, base); err != nil {
		return
	}
	start, end, err := textdsl.BundleDefinitionRange([]byte(raw), key)
	if err != nil {
		return
	}
	reply["unused_definition_span"] = al.Inputs{"start": start, "end": end}
	if body, err := json.Marshal(reply); err != nil || len(body) > maxResponse {
		delete(reply, "unused_definition_span")
	}
}

func (wb *local) visualRemoveUnusedDefinition(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	fail := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if !definitionImportOrigin(r, fail) {
		return
	}
	raw, sourceOK := m["formula"].(string)
	key, keyOK := m["section"].(string)
	bundlePin, bundleOK := m["expected_bundle"].(string)
	entryPin, entryOK := m["expected_entry_plan"].(string)
	localPin, localOK := m["expected_definition_plan"].(string)
	if len(m) != 6 || m["action"] != "visual_remove_unused_definition" || !sourceOK || !keyOK ||
		!bundleOK || !entryOK || !localOK || !al.ValidOperationKey(key) || !labSplitPin(bundlePin) ||
		!labSplitPin(entryPin) || !labSplitPin(localPin) {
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
	if !definitionDraftBundleFits(bundle) || !visualDefinitionUnused(bundle, key) {
		deny(al.Denied)
		return
	}
	base := al.Compiler{Atoms: wb.snapshot}
	before, err := bundle.Compile(base)
	if err != nil {
		deny(al.CodeOf(err))
		return
	}
	if before.Hash() != entryPin || before.RequirePure() != nil {
		deny(al.Conflict)
		return
	}
	prior, err := visualLocalCallPlans(bundle, base)
	if err != nil {
		deny(al.CodeOf(err))
		return
	}
	if prior[key] == nil || prior[key].Hash() != localPin {
		deny(al.Conflict)
		return
	}
	start, end, err := textdsl.BundleDefinitionRange([]byte(raw), key)
	if err != nil {
		deny(al.CodeOf(err))
		return
	}
	changed, err := textdsl.ParseBundle([]byte(raw[:start] + raw[end:]))
	if err != nil {
		deny(al.CodeOf(err))
		return
	}
	after, err := changed.Compile(base)
	if err != nil {
		deny(al.CodeOf(err))
		return
	}
	if after.Hash() != entryPin || after.RequirePure() != nil || len(changed.Definitions) != len(prior)-1 {
		deny(al.Conflict)
		return
	}
	remaining, err := visualLocalCallPlans(changed, base)
	if err != nil {
		deny(al.CodeOf(err))
		return
	}
	for operation, plan := range remaining {
		if operation == key || prior[operation] == nil || prior[operation].Hash() != plan.Hash() {
			deny(al.Conflict)
			return
		}
	}
	if r.Context().Err() != nil {
		deny(al.Canceled)
		return
	}
	respondJSON(w, al.Inputs{"start": start, "end": end, "entry_plan_sha256": entryPin})
}

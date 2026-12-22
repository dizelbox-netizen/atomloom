package studio

import (
	"encoding/json"
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

type visualInsertLocalTarget struct {
	Key    string   `json:"key"`
	Plan   string   `json:"plan_sha256"`
	Inputs al.Ports `json:"inputs"`
}

// Check statically reachable calls, including every alternate control target.
// An inserted edge to a definition that already reaches its new caller would
// form a recursive dependency even if it sat behind an untaken branch.
func visualInsertLocalCycle(b textdsl.Bundle, caller, target string) bool {
	seen := make(map[string]bool, len(b.Definitions))
	var visit func(string) bool
	visit = func(key string) bool {
		if key == caller {
			return true
		}
		if seen[key] {
			return false
		}
		seen[key] = true
		f, exists := b.Definitions[key]
		if !exists {
			return false
		}
		for _, step := range f.Steps {
			if visit(step.Use) {
				return true
			}
			if step.Control != nil {
				for _, branch := range step.Control.Cases {
					if visit(branch) {
						return true
					}
				}
			}
		}
		return false
	}
	return visit(target)
}

func attachVisualInsertLocalCalls(reply al.Inputs, bundle textdsl.Bundle, section, entryPin string, plans map[string]*al.Plan) {
	targets := []visualInsertLocalTarget{}
	for _, key := range slices.Sorted(maps.Keys(plans)) {
		if visualInsertLocalCycle(bundle, section, key) {
			continue
		}
		plan := plans[key]
		inputs := plan.Inputs()
		if len(inputs) > 16 {
			continue
		}
		if inputs == nil {
			inputs = al.Ports{}
		}
		targets = append(targets, visualInsertLocalTarget{key, plan.Hash(), inputs})
	}
	if len(targets) == 0 {
		return
	}
	reply["insert_local_calls"] = al.Inputs{"entry_plan_sha256": entryPin, "targets": targets}
	if body, err := json.Marshal(reply); err != nil || len(body) > maxResponse {
		delete(reply, "insert_local_calls")
	}
}

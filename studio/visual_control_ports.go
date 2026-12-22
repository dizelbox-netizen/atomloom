package studio

import (
	"encoding/json"
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

type visualControlPortTarget struct {
	Role      string   `json:"role"`
	Operation string   `json:"operation"`
	Plan      string   `json:"plan_sha256"`
	Inputs    al.Ports `json:"inputs"`
	Outputs   al.Ports `json:"outputs"`
}

// A group is emitted only when every resolved role matches a pure local plan.
// These are declared possible targets, never observations of a run.
func attachVisualControlPortContracts(reply al.Inputs, caller *al.Plan, plans map[string]*al.Plan) {
	groups := make(map[string][]visualControlPortTarget)
	for _, node := range caller.Explain().Nodes {
		if node.Control == nil || (node.Control.Op != "if" && node.Control.Op != "parallel") ||
			node.Atom.Effect != al.Pure || len(node.Targets) < 2 || len(node.Targets) > 8 ||
			len(node.Targets) != len(node.Plans) || node.Targets["main"].Name == "" {
			continue
		}
		if node.Control.Op == "if" && (len(node.Targets) != 2 || node.Targets["else"].Name == "") {
			continue
		}
		roles := []string{"main"}
		for _, role := range slices.Sorted(maps.Keys(node.Targets)) {
			if role != "main" {
				roles = append(roles, role)
			}
		}
		rows := make([]visualControlPortTarget, 0, len(roles))
		for _, role := range roles {
			descriptor := node.Targets[role]
			key := descriptor.Key()
			target := plans[key]
			if target == nil || target.Hash() != node.Plans[role] || descriptor.Effect != al.Pure {
				break
			}
			inputs, outputs := target.Inputs(), target.Outputs()
			if len(inputs) > 16 || len(outputs) > 16 {
				break
			}
			if inputs == nil {
				inputs = al.Ports{}
			}
			rows = append(rows, visualControlPortTarget{role, key, target.Hash(), inputs, outputs})
		}
		if len(rows) != len(roles) {
			continue
		}
		if len(groups) == 16 {
			return // The authoring reply itself must never be crowded out.
		}
		groups[node.ID] = rows
	}
	if len(groups) == 0 {
		return
	}
	reply["control_port_contracts"] = groups
	if body, err := json.Marshal(reply); err != nil || len(body) > maxResponse {
		delete(reply, "control_port_contracts")
	}
}

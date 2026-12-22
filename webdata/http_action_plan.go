package webdata

import (
	"encoding/json"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

func actionDepends(edges map[string][]string, step, source string) bool {
	seen := map[string]bool{}
	queue := []string{step}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if id == source {
			return true
		}
		if !seen[id] {
			seen[id] = true
			queue = append(queue, edges[id]...)
		}
	}
	return false
}

// Execution dependencies establish the request order. Data references alone
// must connect the final observation to the Boolean verification output.
func checkActionPlan(program httpProgram, o HTTPActionOptions) error {
	view := program.view
	if view.Outputs["verified"] != al.Bool {
		return al.Reject(al.Invalid)
	}
	deps := map[string][]string{}
	prior := len(o.Gets) - 1
	i := 0
	post := false
	for _, n := range view.Nodes {
		if len(n.Plans) != 0 {
			return al.Reject(al.Denied)
		}
		deps[n.ID] = n.Dependencies
		if n.Atom.Effect == al.Pure {
			continue
		}
		switch n.Atom.Key() {
		case getKey:
			if i >= len(o.Gets) || o.Gets[i].Step != n.ID || post != (i == prior) ||
				n.Control != nil && (post || n.Control.Op != "assert") {
				return al.Reject(al.Denied)
			}
			i++
		case postKey:
			if n.ID != o.Post.Step || n.Control != nil || post || i != prior {
				return al.Reject(al.Denied)
			}
			post = true
		default:
			return al.Reject(al.Denied)
		}
	}
	last := o.Gets[prior].Step
	if !post || i != len(o.Gets) || !actionDepends(deps, last, o.Post.Step) {
		return al.Reject(al.Denied)
	}
	for _, g := range o.Gets[:prior] {
		if !actionDepends(deps, o.Post.Step, g.Step) {
			return al.Reject(al.Denied)
		}
	}
	type link struct {
		Ref string `json:"ref"`
	}
	var doc struct {
		Steps []struct {
			ID   string          `json:"id"`
			With map[string]link `json:"with"`
		} `json:"steps"`
		Outputs map[string]link `json:"outputs"`
	}
	if json.Unmarshal(program.plan.Canonical(), &doc) != nil {
		return al.Reject(al.Invalid)
	}
	data := map[string][]string{}
	for _, step := range doc.Steps {
		for _, x := range step.With {
			if ref, ok := strings.CutPrefix(x.Ref, "steps."); ok {
				data[step.ID] = append(data[step.ID], ref)
			}
		}
	}
	result, ok := strings.CutPrefix(doc.Outputs["verified"].Ref, "steps.")
	if !ok || !actionDepends(data, result, last) {
		return al.Reject(al.Denied)
	}
	return nil
}

package studio

import (
	"encoding/json"
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	visualCallDAGNodes = 128
	visualCallDAGEdges = 256
	visualCallDAGDepth = 8
	visualCallDAGBytes = 16 << 10
)

type visualCallDAG struct {
	Schema int                 `json:"schema"`
	Source string              `json:"source_sha256"`
	Entry  string              `json:"entry_plan_sha256"`
	Root   string              `json:"root"`
	Plans  []visualCallDAGPlan `json:"sections"`
}

type visualCallDAGPlan struct {
	Key     string              `json:"key"`
	Hash    string              `json:"hash"`
	Inputs  al.Ports            `json:"inputs"`
	Outputs al.Ports            `json:"outputs"`
	Steps   []visualCallDAGStep `json:"steps"`
}

type visualCallDAGStep struct {
	ID           string              `json:"id"`
	Operation    string              `json:"operation"`
	Output       al.Kind             `json:"output"`
	Control      string              `json:"control"`
	Dependencies []string            `json:"dependencies"`
	Targets      []visualCallDAGEdge `json:"targets"`
}

type visualCallDAGEdge struct {
	Role      string `json:"role"`
	Operation string `json:"operation"`
	Plan      string `json:"plan_sha256"` // Empty only for a compiled native target.
}

func visualPlanHasLocalEdges(p *al.Plan) bool {
	for _, n := range p.Explain().Nodes {
		if len(n.Plans) > 0 {
			return true
		}
	}
	return false
}

func attachVisualCallDAG(reply al.Inputs, raw, section, entry string, root *al.Plan, locals map[string]*al.Plan) {
	dag, ok := buildVisualCallDAG(raw, section, entry, root, locals)
	if !ok {
		return
	}
	if body, err := json.Marshal(dag); err != nil || len(body) > visualCallDAGBytes {
		return
	}
	reply["call_dag"] = dag
	if body, err := json.Marshal(reply); err != nil || len(body) > maxResponse {
		delete(reply, "call_dag")
	}
}

func buildVisualCallDAG(raw, section, entry string, root *al.Plan, locals map[string]*al.Plan) (visualCallDAG, bool) {
	result := visualCallDAG{Schema: 1, Source: visualBundleIdentity(raw), Entry: entry, Root: section}
	if root == nil || root.RequirePure() != nil || !labSplitPin(entry) ||
		(section == "" && root.Hash() != entry) ||
		(section != "" && (locals[section] == nil || locals[section].Hash() != root.Hash())) {
		return result, false
	}
	visiting := map[string]bool{}
	height := map[string]int{}
	nodes, edges := 0, 0
	var visit func(string, *al.Plan, int) (int, bool)
	visit = func(key string, p *al.Plan, depth int) (int, bool) {
		if visiting[key] || depth > visualCallDAGDepth {
			return 0, false
		}
		if h, ok := height[key]; ok {
			return h, depth+h <= visualCallDAGDepth
		}
		if len(result.Plans) >= 25 || p.RequirePure() != nil || !labSplitPin(p.Hash()) {
			return 0, false
		}
		visiting[key] = true
		plan := visualCallDAGPlan{Key: key, Hash: p.Hash(), Inputs: p.Inputs(), Outputs: p.Outputs(), Steps: []visualCallDAGStep{}}
		if len(plan.Inputs) > 128 || len(plan.Outputs) > 128 {
			return 0, false
		}
		index := len(result.Plans)
		result.Plans = append(result.Plans, plan)
		maxChild := 0
		for _, n := range p.Explain().Nodes {
			nodes++
			edges += len(n.Targets)
			if nodes > visualCallDAGNodes || edges > visualCallDAGEdges || !authorID.MatchString(n.ID) ||
				len(n.Targets) == 0 || len(n.Dependencies) > 128 || n.Targets["main"].Key() != n.Atom.Key() {
				return 0, false
			}
			for role, hash := range n.Plans {
				if _, ok := n.Targets[role]; !ok || !labSplitPin(hash) {
					return 0, false
				}
			}
			step := visualCallDAGStep{ID: n.ID, Operation: n.Atom.Key(), Output: n.Atom.Output,
				Dependencies: append([]string{}, n.Dependencies...), Targets: []visualCallDAGEdge{}}
			keys := []string{"main"}
			if n.Control != nil {
				step.Control = n.Control.Op
				for _, role := range slices.Sorted(maps.Keys(n.Targets)) {
					if role != "main" {
						keys = append(keys, role)
					}
				}
			} else if len(n.Targets) != 1 {
				return 0, false
			}
			for _, role := range keys {
				spec := n.Targets[role]
				use, hash := spec.Key(), n.Plans[role]
				if !authorID.MatchString(role) || !al.ValidOperationKey(use) || !authorPure(spec) {
					return 0, false
				}
				label := role
				if n.Control == nil {
					label = "call"
				}
				step.Targets = append(step.Targets, visualCallDAGEdge{Role: label, Operation: use, Plan: hash})
				child := locals[use]
				if hash == "" {
					if child != nil {
						return 0, false
					}
					continue
				}
				if child == nil || child.Hash() != hash {
					return 0, false
				}
				h, ok := visit(use, child, depth+1)
				if !ok {
					return 0, false
				}
				maxChild = max(maxChild, h+1)
			}
			plan.Steps = append(plan.Steps, step)
		}
		result.Plans[index] = plan
		delete(visiting, key)
		height[key] = maxChild
		return maxChild, true
	}
	_, ok := visit(section, root, 0)
	return result, ok && len(result.Plans) > 1
}

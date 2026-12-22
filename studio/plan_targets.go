package studio

import (
	"encoding/json"
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

type compiledTarget struct {
	Role           string `json:"role"`
	Operation      string `json:"operation"`
	IterationLimit int    `json:"iteration_limit,omitempty"`
}

func graphControlTargets(nodes []al.Node) map[string][]compiledTarget {
	result := make(map[string][]compiledTarget)
	for _, n := range nodes {
		if n.Control == nil || len(n.Targets) == 0 {
			continue
		}
		rows := make([]compiledTarget, 0, len(n.Targets))
		if primary, ok := n.Targets["main"]; ok {
			row := compiledTarget{Role: "main", Operation: primary.Key()}
			if n.Control.Op == "iterate" && n.Control.Iterations >= 1 && n.Control.Iterations <= al.MaxIterations {
				row.IterationLimit = n.Control.Iterations
			}
			rows = append(rows, row)
		}
		for _, role := range slices.Sorted(maps.Keys(n.Targets)) {
			if role == "main" {
				continue
			}
			rows = append(rows, compiledTarget{Role: role, Operation: n.Targets[role].Key()})
		}
		result[n.ID] = rows
	}
	return result
}

func attachGraphControlTargets(reply al.Inputs, targets map[string][]compiledTarget) {
	if len(targets) == 0 {
		return
	}
	graph, ok := reply["graph"].(graphView)
	if !ok {
		return
	}
	richer := graph
	richer.ControlTargets = targets
	reply["graph"] = richer
	encoded, e := json.Marshal(reply)
	if e != nil || len(encoded) > maxResponse {
		reply["graph"] = graph
	}
}

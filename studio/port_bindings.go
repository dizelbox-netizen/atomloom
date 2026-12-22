package studio

import (
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

// Only validated reference paths are included; a missing Ref denotes a fixed
// argument. In particular, the shape and contents of a literal are not included.
type compiledPortBinding struct {
	Port string  `json:"port"`
	Kind al.Kind `json:"kind"`
	Ref  string  `json:"ref,omitempty"`
}

func attachGraphPortBindings(reply al.Inputs, bindings map[string][]compiledPortBinding) {
	if len(bindings) == 0 {
		return
	}
	graph, ok := reply["graph"].(graphView)
	if !ok {
		return
	}
	richer := graph
	richer.PortBindings = bindings
	reply["graph"] = richer
	encoded, err := json.Marshal(reply)
	if err != nil || len(encoded) > maxResponse {
		reply["graph"] = graph
	}
}

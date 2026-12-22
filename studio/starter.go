package studio

import (
	"net/http"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const maxStarterInputs = 16

func (wb *local) starter(w http.ResponseWriter, m al.Inputs) {
	invalid := func() { respondError(w, http.StatusBadRequest, al.Reject(al.Invalid)) }
	name, nameOK := m["name"].(string)
	output, outputOK := m["output"].(string)
	source, sourceOK := m["source"].(string)
	inputs, inputsOK := m["inputs"].(al.Inputs)
	if len(m) != 5 || !nameOK || !authorID.MatchString(name) || !outputOK || !authorID.MatchString(output) ||
		!sourceOK || !inputsOK || len(inputs) == 0 {
		invalid()
		return
	}
	if len(inputs) > maxStarterInputs {
		respondError(w, http.StatusRequestEntityTooLarge, al.Reject(al.Limit))
		return
	}
	ports := make(al.Ports, len(inputs))
	for port, raw := range inputs {
		k, ok := raw.(string)
		if !ok || !authorID.MatchString(port) {
			invalid()
			return
		}
		kind := al.Kind(k)
		switch kind {
		case al.Bool, al.String, al.Int, al.Object, al.Array, al.Records, al.Money, al.Null:
			ports[port] = kind
		default:
			invalid()
			return
		}
	}
	port, prefixed := strings.CutPrefix(source, "inputs.")
	if _, declared := ports[port]; !prefixed || !declared {
		invalid()
		return
	}
	f := al.New(name, ports)
	f.Outputs[output] = al.Ref(source)
	plan, err := al.Compile(wb.snapshot, f)
	if err != nil {
		respondError(w, http.StatusUnprocessableEntity, err)
		return
	}
	respondJSON(w, al.Inputs{"formula": string(plan.Canonical())})
}
